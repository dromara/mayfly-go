package repository

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
)

type Team interface {
	base.Repo[*entity.Team]

	GetPageList(ctx context.Context, condition *entity.TeamQuery, orderBy ...string) (*model.PageResult[*entity.Team], error)

	// SelectTeamIdsByAccountId 账号当前有效的团队 id 列表。
	//
	// “有效”必须含团队有效期过滤：过期团队仍能查出成员关系，但它已不再授予任何资源，
	// 若把它算作授权主体，对象级策略会跟着过期团队继续生效。
	SelectTeamIdsByAccountId(ctx context.Context, accountId uint64) ([]uint64, error)
}
