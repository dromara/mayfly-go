package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

type TagTreeRelate interface {
	base.App[*entity.TagTreeRelate]

	// RelateTag 关联标签
	RelateTag(ctx context.Context, relateType entity.TagRelateType, relateId uint64, tagCodePaths ...string) error

	// GetRelateIds 根据标签路径获取对应关联的id
	// GetGovernRelateIds 取资源标签路径上挂载的「治理配置」关联（流程定义、机器命令规则集）。
	//
	// 这里刻意不按操作者的标签可见性收窄：治理回答的是「这个资源被怎么管」，是资源自身的属性。
	// 若按可见性过滤，当资源同时挂在操作者看不到的标签下、而策略恰好打在那个标签上时，
	// 这次操作就会静默不受治理——安全控制的生效与否不能取决于谁在操作。
	// 需要按可见性过滤的是「列数据给谁看」那类查询（见 filterCodePaths 的其他调用点）
	GetGovernRelateIds(ctx context.Context, relateType entity.TagRelateType, tagPaths ...string) ([]uint64, error)

	// GetTagPathsByAccountId 根据账号id获取该账号可操作的标签code路径
	//
	// 必须回报错误：这结果决定账号的可操作资源范围，查询失败当「无范围」会让鉴权静默失效
	GetTagPathsByAccountId(ctx context.Context, accountId uint64) ([]string, error)

	// GetTeamAccountIdsByTagIds 获取与指定标签节点关联（团队授权）的团队成员账号id（去重升序），
	// 用于资源标签节点迁移/删除后失效受影响账号的标签路径缓存
	GetTeamAccountIdsByTagIds(ctx context.Context, tagIds []uint64) ([]uint64, error)

	// GetTagPathsByRelate 根据关联信息获取关联的标签codePaths
	GetTagPathsByRelate(ctx context.Context, relateType entity.TagRelateType, relateId uint64) ([]string, error)

	// FillTagInfo 填充关联的标签信息
	FillTagInfo(ctx context.Context, relateType entity.TagRelateType, relates ...entity.IRelateTag) error
}

// tagTreeForRelate 标签关联所需的最小标签树能力（ISP）：权限校验与按条件批量查标签
type tagTreeForRelate interface {
	CanAccess(ctx context.Context, accountId uint64, tagPath ...string) error
	ListByQuery(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error
}

type tagTreeRelateAppImpl struct {
	base.AppImpl[*entity.TagTreeRelate, repository.TagTreeRelate]

	tagTreeApp tagTreeForRelate `inject:"T"`
}

var _ TagTreeRelate = (*tagTreeRelateAppImpl)(nil)

func (tr *tagTreeRelateAppImpl) RelateTag(ctx context.Context, relateType entity.TagRelateType, relateId uint64, tagCodePaths ...string) error {
	// 去空白/空项、小写归一并按首次出现序去重：冲突判定、权限校验与标签命中数校验共用同一份规范路径
	tagCodePaths = normalizeTagCodePaths(tagCodePaths)
	if hasConflictPath(tagCodePaths) {
		return errorx.NewBizI(ctx, imsg.ErrConflictingCodePath)
	}

	if len(tagCodePaths) > 0 {
		// 校验当前操作者是否拥有待关联的每个标签路径（CanAccess 可变参数为「任一命中」语义，
		// 必须逐个校验，防止「有权 A + 无权 B」组合借 A 通过校验后关联到 B 路径），
		// 防止越权关联他人标签路径下的资源
		if la := contextx.GetLoginAccount(ctx); la != nil && la.Id != consts.AdminId {
			for _, tagCodePath := range tagCodePaths {
				if err := tr.tagTreeApp.CanAccess(ctx, la.Id, tagCodePath); err != nil {
					return err
				}
			}
		}
	}

	return tr.Tx(ctx, func(txCtx context.Context) error {
		var tags []*entity.TagTree
		if len(tagCodePaths) > 0 {
			// 读走 ctx 事务连接：可见事务内写入且不占用连接池
			if err := tr.tagTreeApp.ListByQuery(txCtx, &entity.TagTreeQuery{CodePaths: tagCodePaths}, &tags); err != nil {
				return err
			}
			if len(tags) != len(tagCodePaths) {
				return errorx.NewBizI(txCtx, imsg.ErrRelateTagPathInvalid)
			}
		}

		oldRelates, err := tr.GetRepo().SelectByCond(txCtx, &entity.TagTreeRelate{RelateType: relateType, RelateId: relateId})
		if err != nil {
			return err
		}
		oldTagIds := collx.ArrayMap[*entity.TagTreeRelate, uint64](oldRelates, func(val *entity.TagTreeRelate) uint64 {
			return val.TagId
		})
		newTagIds := collx.ArrayMap[*entity.TagTree, uint64](tags, func(val *entity.TagTree) uint64 {
			return val.Id
		})
		addTagIds, delTagIds, _ := collx.ArrayCompare(newTagIds, oldTagIds)

		if len(addTagIds) > 0 {
			trs := make([]*entity.TagTreeRelate, 0, len(addTagIds))
			for _, tagId := range addTagIds {
				trs = append(trs, &entity.TagTreeRelate{
					TagId:      tagId,
					RelateType: relateType,
					RelateId:   relateId,
				})
			}
			if err := tr.BatchInsert(txCtx, trs); err != nil {
				return err
			}
		}

		if len(delTagIds) > 0 {
			if err := tr.DeleteByCond(txCtx, model.NewCond().Eq("relate_type", relateType).Eq("relate_id", relateId).In("tag_id", delTagIds)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (tr *tagTreeRelateAppImpl) GetGovernRelateIds(ctx context.Context, relateType entity.TagRelateType, tagPaths ...string) ([]uint64, error) {
	possibleTagPaths := make([]string, 0, len(tagPaths))
	for _, tagPath := range tagPaths {
		// 追加可能关联的标签路径，如tagPath = tag1/tag2/1|xxx/，需要获取所有关联的自身及父标签（tag1/  tag1/tag2/ tag1/tag2/1|xxx）
		possibleTagPaths = append(possibleTagPaths, entity.CodePath(tagPath).GetAllPath()...)
	}
	if len(possibleTagPaths) == 0 {
		return nil, nil
	}
	return tr.GetRepo().SelectRelateIdsByTagPaths(ctx, relateType, collx.ArrayDeduplicate(possibleTagPaths)...)
}

func (tr *tagTreeRelateAppImpl) GetTagPathsByAccountId(ctx context.Context, accountId uint64) ([]string, error) {
	return tr.GetRepo().SelectTagPathsByAccountId(ctx, accountId)
}

func (tr *tagTreeRelateAppImpl) GetTeamAccountIdsByTagIds(ctx context.Context, tagIds []uint64) ([]uint64, error) {
	return tr.GetRepo().SelectTeamAccountIdsByTagIds(ctx, tagIds)
}

func (tr *tagTreeRelateAppImpl) GetTagPathsByRelate(ctx context.Context, relateType entity.TagRelateType, relateId uint64) ([]string, error) {
	return tr.GetRepo().SelectTagPathsByRelate(ctx, relateType, relateId)
}

func (tr *tagTreeRelateAppImpl) FillTagInfo(ctx context.Context, relateType entity.TagRelateType, relates ...entity.IRelateTag) error {
	if len(relates) == 0 {
		return nil
	}

	// 关联id -> 关联信息
	relateIds2Relate := collx.ArrayToMap(relates, func(rt entity.IRelateTag) uint64 {
		return rt.GetRelateId()
	})

	relateTags, err := tr.GetRepo().SelectByCond(ctx, model.NewCond().Eq("relate_type", relateType).In("relate_id", collx.MapKeys(relateIds2Relate)))
	if err != nil {
		return err
	}
	if len(relateTags) == 0 {
		return nil
	}

	tagIds := collx.ArrayDeduplicate(collx.ArrayMap(relateTags, func(rt *entity.TagTreeRelate) uint64 {
		return rt.TagId
	}))
	var tags []*entity.TagTree
	if err := tr.tagTreeApp.ListByQuery(ctx, &entity.TagTreeQuery{Ids: tagIds}, &tags); err != nil {
		return err
	}

	tagId2Tag := collx.ArrayToMap(tags, func(t *entity.TagTree) uint64 {
		return t.Id
	})
	for _, rt := range relateTags {
		relate := relateIds2Relate[rt.RelateId]
		tag := tagId2Tag[rt.TagId]
		if relate != nil && tag != nil {
			// 赋值标签信息
			relate.SetTagInfo(entity.ResourceTag{CodePath: tag.CodePath, TagId: tag.Id})
		}
	}
	return nil
}
