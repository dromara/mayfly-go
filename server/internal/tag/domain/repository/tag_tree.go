package repository

import (
	"context"

	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
)

type TagTree interface {
	base.Repo[*entity.TagTree]

	// SelectByCondition 根据条件查询
	SelectByCondition(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error
}
