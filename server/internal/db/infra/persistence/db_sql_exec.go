package persistence

import (
	"context"
	"strings"
	"time"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

type dbSQLExecRepoImpl struct {
	base.RepoImpl[*entity.DbSQLExec]
}

var _ repository.DbSQLExec = (*dbSQLExecRepoImpl)(nil)

func newDbSQLExecRepo() repository.DbSQLExec {
	return &dbSQLExecRepoImpl{}
}

// 分页获取
func (d *dbSQLExecRepoImpl) GetPageList(ctx context.Context, condition *entity.DbSQLExecQuery, orderBy ...string) (*model.PageResult[*entity.DbSQLExec], error) {
	// 可见库范围必须由调用方注入；空集合直接返回空页（fail-closed）。
	// 不能把「未注入」当成「不过滤」：执行记录里有行级旧值/新值，那等于把全平台业务数据摊开
	if len(condition.ScopeDbCodes) == 0 {
		return model.NewEmptyPageResult[*entity.DbSQLExec](), nil
	}
	qd := model.NewCond().
		In("db_code", condition.ScopeDbCodes).
		Eq("db_code", condition.DbCode).
		// 表名用包含匹配：执行记录里的表名带前缀/大小写差异（如 t_order、order_info），
		// 精确等值要求用户先猜中全名，作为筛选条件几乎不可用
		Like(auditIdent("table"), condition.Table).
		Eq("type", condition.Type).
		Eq("creator_id", condition.CreatorId).
		Eq("flow_biz_key", condition.FlowBizKey).
		In("status", condition.Status).
		Like(auditIdent("sql"), condition.Keyword).
		Ge("create_time", condition.StartTime).
		Le("create_time", condition.EndTime).
		RLike("db", condition.Db).OrderBy(orderBy...)
	for _, dbCode := range collx.SortedKeys(condition.DeniedTables) {
		denied := condition.DeniedTables[dbCode]
		if len(denied) == 0 {
			continue
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(denied)), ",")
		args := make([]any, 0, len(denied)+1)
		args = append(args, dbCode)
		for _, table := range denied {
			args = append(args, strings.ToLower(table))
		}
		qd.And("NOT (db_code = ? AND LOWER("+auditIdent("table")+") IN ("+placeholders+"))", args...)
	}
	return d.PageByCond(ctx, qd, condition.PageParam)
}

// ListAuditTables 只读窄列，避免为了预计算 ACL 把大段 OldValue/NewValue 全拉进内存。
func (d *dbSQLExecRepoImpl) ListAuditTables(ctx context.Context, dbCodes []string) ([]*entity.DbSQLExec, error) {
	if len(dbCodes) == 0 {
		return nil, nil
	}
	rows := make([]*entity.DbSQLExec, 0)
	err := gormx.DB(ctx).Model(&entity.DbSQLExec{}).
		Distinct("db_code", auditIdent("table")).
		Where("db_code IN ?", dbCodes).
		Find(&rows).Error
	return rows, err
}

// auditIdent 给审计查询里的保留字列名（table/sql）按当前元数据库方言加引用符；
// 引用规则统一由 gormx.QuoteIdent 委托给 GORM Dialector，不在业务仓储里判断方言名。
func auditIdent(name string) string {
	return gormx.QuoteIdent(gormx.DB(context.Background()), name)
}

// DeleteBefore 物理删除早于 cutoff 的执行记录。
//
// 用 Unscoped：审计保留期要的是「表不再增长」，软删只是把行标记为不可见；
// 若改成软删，清理任务会永远"成功"却一行都没真正释放。
func (d *dbSQLExecRepoImpl) DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res := gormx.DB(ctx).Unscoped().Where("create_time < ?", cutoff).Delete(&entity.DbSQLExec{})
	return res.RowsAffected, res.Error
}
