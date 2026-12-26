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

// collectionDecider 集合判定只需要裁决方法（ISP）：门面 Access 自然满足
type collectionDecider interface {
	Decide(ctx context.Context, obj accessentity.Object) accessentity.Verdict
	DecideAll(ctx context.Context, objs []accessentity.Object) []accessentity.Verdict
	HasObjectPolicies(ctx context.Context, scope accessentity.Scope, kinds ...string) (bool, error)
	// RowFilters 行级谓词（mongo.row）：返回父对象名 → 过滤文档列表
	RowFilters(ctx context.Context, scope accessentity.Scope, kind string, action accessentity.Action, parents []string) (map[string][]string, error)
}

// tagPathReader 资源标签路径读取的窄接口（ISP）
type tagPathReader interface {
	ListTagPathByTypeAndCode(ctx context.Context, resourceType int8, resourceCode string) ([]string, error)
}

// CollectionAcl mongo 集合访问判定（数据面唯一入口）
type CollectionAcl interface {
	// AssertAllowed 判定当前账号能否访问该集合
	AssertAllowed(ctx context.Context, mongo *mgm.MongoInfo, database, collection string) error
	// FilterCollections 过滤出当前账号可见的集合（集合清单/补全）
	FilterCollections(ctx context.Context, mongo *mgm.MongoInfo, database string, collections []string) ([]string, error)
	// HasRules 该实例是否配置了集合/行级策略（删除库、服务端脚本等实例级风险动作据此 fail-closed）
	HasRules(ctx context.Context, mongo *mgm.MongoInfo) (bool, error)
	// RowFilters 该集合命中的行级过滤文档（mongo.row 策略的 Filter，JSON 文档字符串）；无策略返回 nil。
	// 调用方必须把过滤文档安全合并进只读查询；无法安全合并/改写的操作（写入、导出、跳集合命令）必须拒绝。
	RowFilters(ctx context.Context, mongo *mgm.MongoInfo, database, collection string) ([]string, error)
	// HasRowRules 该实例是否配置了任一行级过滤策略（多表/跨集合管道的 fail-closed 前置）
	HasRowRules(ctx context.Context, mongo *mgm.MongoInfo) (bool, error)
}

type collectionAclAppImpl struct {
	accessApp collectionDecider `inject:"T"`
	tagApp    tagPathReader     `inject:"T"`
}

var _ CollectionAcl = (*collectionAclAppImpl)(nil)

// collectionScope 实例 → 策略作用域（实例编码 + 标签路径）
func (a *collectionAclAppImpl) collectionScope(ctx context.Context, mongo *mgm.MongoInfo) (accessentity.Scope, error) {
	scope := accessentity.Scope{Type: int8(tagentity.TagTypeMongo), Ref: mongo.Code}
	if a.tagApp != nil {
		paths, err := a.tagApp.ListTagPathByTypeAndCode(ctx, int8(tagentity.TagTypeMongo), mongo.Code)
		if err != nil {
			return accessentity.Scope{}, err
		}
		scope.Paths = paths
	}
	return scope, nil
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
	scope, err := a.collectionScope(ctx, mongo)
	if err != nil {
		return err
	}
	verdict := a.accessApp.Decide(ctx, accessentity.Object{
		Scope:  scope,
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
	scope, err := a.collectionScope(ctx, mongo)
	if err != nil {
		return nil, err
	}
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
	// 行级过滤也是集合策略：删库/服务端脚本同样属于无法静态应用行过滤的绕过通道，必须一并 fail-closed
	scope, err := a.collectionScope(ctx, mongo)
	if err != nil {
		return false, err
	}
	return a.accessApp.HasObjectPolicies(ctx, scope, AccessKindMongoCollection, AccessKindMongoRow)
}

// RowFilters 集合命中的行级过滤文档（mongo.row）；无策略或非登录上下文返回 nil
func (a *collectionAclAppImpl) RowFilters(ctx context.Context, mongo *mgm.MongoInfo, database, collection string) ([]string, error) {
	if mongo == nil || mongo.Code == "" {
		return nil, nil
	}
	if a.accessApp == nil {
		return nil, errorx.NewBiz("mongo collection acl dependency is not initialized")
	}
	name := collectionObjectName(database, collection)
	scope, err := a.collectionScope(ctx, mongo)
	if err != nil {
		return nil, err
	}
	filters, err := a.accessApp.RowFilters(ctx, scope, AccessKindMongoRow, accessentity.ActionAccess, []string{name})
	if err != nil {
		return nil, err
	}
	return filters[name], nil
}

// HasRowRules 实例是否存在任一行级过滤策略（聚合跨集合/写阶段等高危形态的 fail-closed 判断）
func (a *collectionAclAppImpl) HasRowRules(ctx context.Context, mongo *mgm.MongoInfo) (bool, error) {
	if mongo == nil || mongo.Code == "" {
		return false, nil
	}
	if a.accessApp == nil {
		return false, errorx.NewBiz("mongo collection acl dependency is not initialized")
	}
	scope, err := a.collectionScope(ctx, mongo)
	if err != nil {
		return false, err
	}
	return a.accessApp.HasObjectPolicies(ctx, scope, AccessKindMongoRow)
}

// assertCollection 供数据面各入口复用的薄包装（mongo 为 conn.Info）
func (m *mongoDataAppImpl) assertCollection(ctx context.Context, conn *mgm.MongoConn, database, collection string) error {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return nil
	}
	return m.collectionAcl.AssertAllowed(ctx, conn.Info, database, collection)
}

// collectionRowFilters 该集合命中的行级过滤文档（无策略或未注入 ACL 实现时为 nil）
func (m *mongoDataAppImpl) collectionRowFilters(ctx context.Context, conn *mgm.MongoConn, database, collection string) ([]string, error) {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return nil, nil
	}
	return m.collectionAcl.RowFilters(ctx, conn.Info, database, collection)
}

// hasRowFilterRules 实例内是否存在行级过滤策略（无 ACL 实现时视为无）
func (m *mongoDataAppImpl) hasRowFilterRules(ctx context.Context, conn *mgm.MongoConn) (bool, error) {
	if m.collectionAcl == nil || conn == nil || conn.Info == nil {
		return false, nil
	}
	return m.collectionAcl.HasRowRules(ctx, conn.Info)
}

// assertNoRowFilteredWrite 写路径前置：集合配置了行级过滤时禁止写入/修改/删除（写进去的行同样受过滤且无法校验）
func (m *mongoDataAppImpl) assertNoRowFilteredWrite(ctx context.Context, conn *mgm.MongoConn, database, collection string) error {
	filters, err := m.collectionRowFilters(ctx, conn, database, collection)
	if err != nil {
		return err
	}
	if len(filters) > 0 {
		return errorx.NewBizI(ctx, imsg.ErrMongoRowFilterWriteDenied)
	}
	return nil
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
