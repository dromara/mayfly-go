package sqlexec

// db 对象级策略的作用域还原与列遮盖能力。
//
// 统一存储后，表/列访问控制不再有独立规则表：所有规则都是 t_resource_policy 上的
// db.table / db.column 两类策略。这个文件只负责把数据库 id 还原成策略作用域
// （库编码 + 库的标签路径），以及把策略裁决结果提供给结果集出口做遮盖。

import (
	"context"
	"time"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

const (
	// AccessKindDbTable 表对象种类：名字 = 归一化后的表名
	AccessKindDbTable = "db.table"
	// AccessKindDbColumn 列对象种类：名字 = 表名.列名（如 t_account.phone）
	AccessKindDbColumn = "db.column"
	// AccessKindDbRow 行级谓词种类：Pattern 是表名，Filter 是 SQL 谓词
	AccessKindDbRow = "db.row"
)

// aclScopeTtl 作用域还原结果的缓存时长。
//
// 每次语句执行都要把 dbCode 还原成库编码与标签路径，直查会把往返放大到语句级；
// 库编码与挂载路径是低频变更，10 秒延迟与旧的规则快照同口径。
const aclScopeTtl = 10 * time.Second

// dbCodeReader 库编码读取的窄接口（ISP：IOC 按方法集匹配，无需依赖整个 Db 仓储）
type dbCodeReader interface {
	GetByCode(ctx context.Context, code string) (*entity.Db, error)
}

// tagPathReader 资源标签路径读取的窄接口
type tagPathReader interface {
	ListTagPathByTypeAndCode(ctx context.Context, resourceType int8, resourceCode string) ([]string, error)
}

type cachedPolicyScope struct {
	scope   accessentity.Scope
	expires time.Time
}

var _ PolicyColumnMasker = (*tableAclAppImpl)(nil)

// policyScope 把库 id 还原成策略作用域：库编码（精确引用）+ 库的标签路径（子树引用）。
//
// 两种引用都要带：配置面按库配的规则用编码精确命中；挂在标签/实例上的规则靠路径前缀
// 覆盖到库下的表。只给编码会让父节点规则失效，只给路径会让「库移动到别处」后旧规则仍生效。
func (a *tableAclAppImpl) policyScope(ctx context.Context, dbCode string) (accessentity.Scope, error) {
	if a.dbRepo == nil {
		return accessentity.Scope{}, errorx.NewBiz("db repository is not available")
	}
	now := time.Now()
	a.scopeMu.RLock()
	cached, ok := a.scopeCache[dbCode]
	a.scopeMu.RUnlock()
	if ok && now.Before(cached.expires) {
		return cached.scope, nil
	}

	db, err := a.dbRepo.GetByCode(ctx, dbCode)
	if err != nil {
		return accessentity.Scope{}, err
	}
	if db == nil || db.Code == "" {
		return accessentity.Scope{}, errorx.NewBiz("db not found")
	}
	scope := accessentity.Scope{Type: int8(tagentity.TagTypeDb), Ref: db.Code}
	if a.tagApp != nil {
		paths, err := a.tagApp.ListTagPathByTypeAndCode(ctx, int8(tagentity.TagTypeDb), db.Code)
		if err != nil {
			return accessentity.Scope{}, err
		}
		scope.Paths = paths
	}

	a.scopeMu.Lock()
	if a.scopeCache == nil {
		a.scopeCache = make(map[string]cachedPolicyScope)
	}
	a.scopeCache[dbCode] = cachedPolicyScope{scope: scope, expires: time.Now().Add(aclScopeTtl)}
	a.scopeMu.Unlock()
	return scope, nil
}

// DeniedPolicyColumns 结果集出口的按名遮盖集合（可选能力接口 PolicyColumnMasker）。
//
// 产物出口与解析盲区拿不到完整的表/列归属：此时按策略模式判定列名，
// 带表前缀的规则按尾段参与匹配（宁过遮不漏）。
func (a *tableAclAppImpl) DeniedPolicyColumns(ctx context.Context, dbCode string, columns []string) (map[string]struct{}, error) {
	if dbCode == "" || len(columns) == 0 {
		return map[string]struct{}{}, nil
	}
	if a.accessApp == nil {
		return nil, errAclNotReady()
	}
	scope, err := a.policyScope(ctx, dbCode)
	if err != nil {
		return nil, err
	}
	return a.accessApp.DeniedNames(ctx, scope, AccessKindDbColumn, accessentity.ActionAccess, nil, columns)
}

// policyTableObjects 把表名清单构造成策略判定对象（名字按 ACL 口径归一化）
func policyTableObjects(scope accessentity.Scope, tables []string) []accessentity.Object {
	objects := make([]accessentity.Object, 0, len(tables))
	for _, table := range tables {
		name := aclTableKey(table)
		if name == "" {
			continue
		}
		objects = append(objects, accessentity.Object{
			Scope:  scope,
			Kind:   AccessKindDbTable,
			Name:   name,
			Action: accessentity.ActionAccess,
		})
	}
	return objects
}
