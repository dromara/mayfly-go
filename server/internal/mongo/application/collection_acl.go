package application

// mongo 集合级对象策略：注册 mongo.collection 种类，并在所有集合入口做判定。
//
// 作用域是 mongo 实例（编码 + 标签路径），对象名是「库.集合」（Mongo 名称区分大小写，
// 这里只做去空白，不做小写归一）。注册与判定点必须同批：只注册不接线会让配置静默空转。

import (
	"context"
	"strings"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/mongo/imsg"
	"mayfly-go/internal/mongo/mgm"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

// collectionDecider 集合判定只需要裁决三方法（ISP）：门面 Access 自然满足
type collectionDecider interface {
	Decide(ctx context.Context, obj accessentity.Object) accessentity.Verdict
	DecideAll(ctx context.Context, objs []accessentity.Object) []accessentity.Verdict
	HasObjectPolicies(ctx context.Context, scope accessentity.Scope, kinds ...string) (bool, error)
}

// tagPathReader 资源标签路径读取的窄接口（ISP）
type tagPathReader interface {
	ListTagPathByTypeAndCode(resourceType int8, resourceCode string) []string
}

// CollectionAcl mongo 集合访问判定（数据面唯一入口）
type CollectionAcl interface {
	// AssertAllowed 判定当前账号能否访问该集合
	AssertAllowed(ctx context.Context, mongo *mgm.MongoInfo, database, collection string) error
	// FilterCollections 过滤出当前账号可见的集合（集合清单/补全）
	FilterCollections(ctx context.Context, mongo *mgm.MongoInfo, database string, collections []string) ([]string, error)
	// HasRules 该实例是否配置了集合策略（删除库等实例级破坏动作据此 fail-closed）
	HasRules(ctx context.Context, mongo *mgm.MongoInfo) (bool, error)
}

type collectionAclAppImpl struct {
	accessApp collectionDecider `inject:"T"`
	tagApp    tagPathReader     `inject:"T"`
}

var _ CollectionAcl = (*collectionAclAppImpl)(nil)

// collectionScope 实例 → 策略作用域（实例编码 + 标签路径）
func (a *collectionAclAppImpl) collectionScope(mongo *mgm.MongoInfo) accessentity.Scope {
	scope := accessentity.Scope{Type: int8(tagentity.TagTypeMongo), Ref: mongo.Code}
	if a.tagApp != nil {
		scope.Paths = a.tagApp.ListTagPathByTypeAndCode(int8(tagentity.TagTypeMongo), mongo.Code)
	}
	return scope
}

func collectionObjectName(database, collection string) string {
	return strings.TrimSpace(database) + "." + strings.TrimSpace(collection)
}

func (a *collectionAclAppImpl) AssertAllowed(ctx context.Context, mongo *mgm.MongoInfo, database, collection string) error {
	if mongo == nil || mongo.Code == "" {
		return nil
	}
	if a.accessApp == nil {
		return errorx.NewBiz("mongo collection acl dependency is not initialized")
	}
	name := collectionObjectName(database, collection)
	verdict := a.accessApp.Decide(ctx, accessentity.Object{
		Scope:  a.collectionScope(mongo),
		Kind:   AccessKindMongoCollection,
		Name:   name,
		Action: accessentity.ActionAccess,
	})
	if verdict.Allowed {
		return nil
	}
	switch verdict.Reason {
	case accessentity.ReasonPolicyDeny, accessentity.ReasonDefaultDeny:
		return errorx.NewBizI(ctx, imsg.ErrMongoCollectionAccessDenied, "collection", name)
	default:
		return accessapp.VerdictError(ctx, verdict)
	}
}

func (a *collectionAclAppImpl) FilterCollections(ctx context.Context, mongo *mgm.MongoInfo, database string, collections []string) ([]string, error) {
	if mongo == nil || mongo.Code == "" || len(collections) == 0 {
		return collections, nil
	}
	if a.accessApp == nil {
		return nil, errorx.NewBiz("mongo collection acl dependency is not initialized")
	}
	scope := a.collectionScope(mongo)
	objects := make([]accessentity.Object, 0, len(collections))
	for _, collection := range collections {
		objects = append(objects, accessentity.Object{
			Scope:  scope,
			Kind:   AccessKindMongoCollection,
			Name:   collectionObjectName(database, collection),
			Action: accessentity.ActionAccess,
		})
	}
	verdicts := a.accessApp.DecideAll(ctx, objects)
	kept := make([]string, 0, len(collections))
	for i, verdict := range verdicts {
		if verdict.Allowed {
			kept = append(kept, collections[i])
			continue
		}
		switch verdict.Reason {
		case accessentity.ReasonPolicyDeny, accessentity.ReasonDefaultDeny:
			continue
		default:
			return nil, accessapp.VerdictError(ctx, verdict)
		}
	}
	return kept, nil
}

func (a *collectionAclAppImpl) HasRules(ctx context.Context, mongo *mgm.MongoInfo) (bool, error) {
	if mongo == nil || mongo.Code == "" {
		return false, nil
	}
	if a.accessApp == nil {
		return false, errorx.NewBiz("mongo collection acl dependency is not initialized")
	}
	return a.accessApp.HasObjectPolicies(ctx, a.collectionScope(mongo), AccessKindMongoCollection)
}

// assertCollection 供数据面各入口复用的薄包装（mongo 为 conn.Info）
func (m *mongoDataAppImpl) assertCollection(ctx context.Context, conn *mgm.MongoConn, database, collection string) error {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return nil
	}
	return m.collectionAcl.AssertAllowed(ctx, conn.Info, database, collection)
}

// filterCollections 集合清单过滤（保留可见集合）
func (m *mongoDataAppImpl) filterCollections(ctx context.Context, conn *mgm.MongoConn, database string, collections []string) ([]string, error) {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return collections, nil
	}
	return m.collectionAcl.FilterCollections(ctx, conn.Info, database, collections)
}

// assertNoCollectionPolicies 库级破坏动作的 fail-closed 前置：实例存在任一集合策略就拒绝。
//
// 删库/命令控制台的 dropDatabase 都无法用「集合对象」表达，若放行等于绕过集合保护。
func (m *mongoDataAppImpl) assertNoCollectionPolicies(ctx context.Context, conn *mgm.MongoConn, database string) error {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return nil
	}
	hasRules, err := m.collectionAcl.HasRules(ctx, conn.Info)
	if err != nil {
		return err
	}
	if hasRules {
		return errorx.NewBizI(ctx, imsg.ErrMongoCollectionAccessDenied, "collection", database)
	}
	return nil
}

// assertNoScriptWithPolicies 服务端 JavaScript 的 fail-closed 前置。
//
// $where/$function/$accumulator 在服务端执行任意 JS，可访问其它集合并把结果带回，
// 静态目标解析无法覆盖；配置了集合策略时只能拒绝。未配置策略时保持原有能力。
func (m *mongoDataAppImpl) assertNoScriptWithPolicies(ctx context.Context, conn *mgm.MongoConn, docs ...any) error {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return nil
	}
	found := false
	for _, doc := range docs {
		if hasScriptOperator(doc) {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	hasRules, err := m.collectionAcl.HasRules(ctx, conn.Info)
	if err != nil {
		return err
	}
	if hasRules {
		return errorx.NewBizI(ctx, imsg.ErrMongoScriptUnsupported)
	}
	return nil
}
