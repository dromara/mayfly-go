package persistence

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/pkg/base"
	"time"
)

type tagTreeRelateRepoImpl struct {
	base.RepoImpl[*entity.TagTreeRelate]
}

var _ repository.TagTreeRelate = (*tagTreeRelateRepoImpl)(nil)

func newTagTreeRelateRepo() repository.TagTreeRelate {
	return &tagTreeRelateRepoImpl{}
}

// SelectRelateIdsByTagPaths 根据标签路径查询相关联的id，使用 ctx 绑定的事务连接
func (tr *tagTreeRelateRepoImpl) SelectRelateIdsByTagPaths(ctx context.Context, relateType entity.TagRelateType, tagPaths ...string) ([]uint64, error) {
	var res []uint64
	sql := `
SELECT
	t1.relate_id
FROM
	t_tag_tree_relate t1
JOIN t_tag_tree t ON
	t.id = t1.tag_id
WHERE
	t1.relate_type = ?
	AND t.code_path in ?
	AND t.is_deleted = 0
	AND t1.is_deleted = 0
ORDER BY
	t.code_path
	`
	if err := tr.SelectBySQL(ctx, sql, &res, relateType, tagPaths); err != nil {
		return res, err
	}
	return res, nil
}

// SelectTeamAccountIdsByTagIds 查询与指定标签节点存在团队关联的团队成员账号id（去重升序）：
// 资源标签节点迁移/删除会改动团队授权对应的 code_path 或清理关联，需据此失效相关账号的标签路径缓存。
func (tr *tagTreeRelateRepoImpl) SelectTeamAccountIdsByTagIds(ctx context.Context, tagIds []uint64) ([]uint64, error) {
	if len(tagIds) == 0 {
		return nil, nil
	}
	var res []uint64
	sql := `
SELECT
	DISTINCT(t1.account_id)
FROM t_tag_tree_relate t2
JOIN t_team_member t1 ON t1.team_id = t2.relate_id
	AND t1.is_deleted = 0
WHERE
	t2.relate_type = ?
	AND t2.tag_id IN ?
	AND t2.is_deleted = 0
ORDER BY
	t1.account_id
	`
	if err := tr.SelectBySQL(ctx, sql, &res, entity.TagRelateTypeTeam, tagIds); err != nil {
		return nil, err
	}
	return res, nil
}

// SelectTagPathsByAccountId 账号可见标签路径裸 SQL 读入口：走 ctx 连接，SQL 错误如实回报（失败关闭）
func (tr *tagTreeRelateRepoImpl) SelectTagPathsByAccountId(ctx context.Context, accountId uint64) ([]string, error) {
	var res []string
	sql := `
SELECT
	DISTINCT(t.code_path)
FROM t_tag_tree_relate t1
JOIN t_team_member t2 ON t1.relate_id = t2.team_id
JOIN t_team t3 ON t3.id = t2.team_id
	AND (t3.validity_start_date IS NULL OR t3.validity_start_date < ?)
	AND (t3.validity_end_date IS NULL OR t3.validity_end_date > ?)
JOIN t_tag_tree t ON t.id = t1.tag_id
WHERE
	t1.relate_type = ?
	AND t2.account_id = ?
	AND t1.is_deleted = 0
	AND t2.is_deleted = 0
	AND t.is_deleted = 0
ORDER BY
	t.code_path
	`
	now := time.Now()
	if err := tr.SelectBySQL(ctx, sql, &res, now, now, entity.TagRelateTypeTeam, accountId); err != nil {
		return nil, err
	}
	return res, nil
}

// SelectTagPathsByRelate 根据关联信息查询对应的关联的标签路径（走 ctx 连接）
func (tr *tagTreeRelateRepoImpl) SelectTagPathsByRelate(ctx context.Context, relateType entity.TagRelateType, relateId uint64) ([]string, error) {
	var res []string
	sql := `
SELECT
	DISTINCT(t.code_path)
FROM
	t_tag_tree_relate t1
JOIN t_tag_tree t ON
	t.id = t1.tag_id
WHERE
	t1.relate_id = ?
	AND t1.relate_type = ?
	AND t.is_deleted = 0
	AND t1.is_deleted = 0
ORDER BY
	t.code_path
	`
	if err := tr.SelectBySQL(ctx, sql, &res, relateId, relateType); err != nil {
		return nil, err
	}
	return res, nil
}
