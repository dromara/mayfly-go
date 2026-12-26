package persistence

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"time"
)

type teamRepoImpl struct {
	base.RepoImpl[*entity.Team]
}

var _ repository.Team = (*teamRepoImpl)(nil)

func newTeamRepo() repository.Team {
	return &teamRepoImpl{}
}

func (p *teamRepoImpl) GetPageList(ctx context.Context, condition *entity.TeamQuery, orderBy ...string) (*model.PageResult[*entity.Team], error) {
	qd := model.NewCond().
		Like("name", condition.Name).
		OrderBy(orderBy...)
	return p.PageByCond(ctx, qd, condition.PageParam)
}

// SelectTeamIdsByAccountId 账号当前有效的团队 id 列表。
//
// 与 SelectTagPathsByAccountId 的团队口径保持一致（同一套有效期过滤）：两处不一致会让
// 「能访问资源」与「策略命中团队」分属不同团队集合，排查时无法解释。
// 有效期为空（NULL）表示不设起止限制，视为始终有效；原生 SQL 只用 MySQL 与 SQLite 的方言交集，
// 时间参数由 Go 侧传入。
func (p *teamRepoImpl) SelectTeamIdsByAccountId(ctx context.Context, accountId uint64) ([]uint64, error) {
	var res []uint64
	sql := `
SELECT DISTINCT(t2.team_id)
FROM t_team_member t2
JOIN t_team t3 ON t3.id = t2.team_id
	AND (t3.validity_start_date IS NULL OR t3.validity_start_date < ?)
	AND (t3.validity_end_date IS NULL OR t3.validity_end_date > ?)
WHERE
	t2.account_id = ?
	AND t2.is_deleted = 0
	AND t3.is_deleted = 0
ORDER BY
	t2.team_id`
	now := time.Now()
	if err := p.SelectBySQL(ctx, sql, &res, now, now, accountId); err != nil {
		return nil, err
	}
	return res, nil
}
