package repository

import (
	"context"

	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
)

type TagTreeRelate interface {
	base.Repo[*entity.TagTreeRelate]

	// SelectRelateIdsByTagPaths 根据标签路径查询相关联的id（使用 ctx 绑定连接，事务内可见未提交变更）
	SelectRelateIdsByTagPaths(ctx context.Context, relateType entity.TagRelateType, tagPaths ...string) ([]uint64, error)

	// SelectTeamAccountIdsByTagIds 查询与指定标签节点存在团队关联的团队成员账号id（去重升序）
	SelectTeamAccountIdsByTagIds(ctx context.Context, tagIds []uint64) ([]uint64, error)

	// SelectTagPathsByAccountId 根据账号id获取该账号可访问操作的标签codePaths（走 ctx 连接，事务内可见未提交变更）
	//
	// 必须回报错误：这批路径决定账号的可操作资源范围，SQL 失败被当成「没有范围」会让鉴权静默失效
	SelectTagPathsByAccountId(ctx context.Context, accountId uint64) ([]string, error)

	// SelectTagPathsByRelate 根据关联信息查询对应的关联的标签路径（走 ctx 连接）
	SelectTagPathsByRelate(ctx context.Context, relateType entity.TagRelateType, relateId uint64) ([]string, error)
}
