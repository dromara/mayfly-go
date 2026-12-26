package application

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"sort"
	"strings"
)

// 资源标签树整树对账的变更规划与落库：
// 同 codePath 节点原地改名；换父标签（分组）的子树按根分支配对、以相对路径后缀复用既有行，
// 只原地改写 code_path（及名称），不再软删旧子树后重新插入，避免伪删除行与自增 id 堆积。

// tagTreeMove 跨分组迁移节点：复用 oldTag 行 id，改写为 newTag 的 code_path（名称变更一并更新）
type tagTreeMove struct {
	oldTag *entity.TagTree
	newTag *entity.TagTree
}

// tagTreeRename 同 codePath 节点改名：原地更新 name
type tagTreeRename struct {
	tag     *entity.TagTree
	newName string
}

// resourceTagPlan 单个资源子树的一次对账计划
type resourceTagPlan struct {
	addTags    []*entity.TagTree
	moveTags   []tagTreeMove
	renameTags []tagTreeRename
	delTags    []*entity.TagTree
}

func (p *resourceTagPlan) isEmpty() bool {
	return len(p.addTags) == 0 && len(p.moveTags) == 0 && len(p.renameTags) == 0 && len(p.delTags) == 0
}

// buildResourceTagPlan 根据期望子树（newTags）、既有子树（oldSubtree，含旧根及后代）、旧根行（oldRoots）
// 与本次挂载的父标签（parentTags）规划变更：
//   - 根路径未变的保留分支：按完整 codePath 比对，缺则增、多则删、同名路径名称变更原地改名；
//   - 根路径变更的迁移分支：旧根与新根按 codePath 升序一一配对，分支内按「相对根的路径后缀」
//     匹配期望节点，命中的复用旧行（改写 code_path，名称变更一并更新），未命中的旧节点删除、
//     新节点新增；多出的旧分支整体删除，多出的新分支整体新增。
func buildResourceTagPlan(newTags, oldSubtree, oldRoots, parentTags []*entity.TagTree, rootType entity.TagType, rootCode string) *resourceTagPlan {
	plan := &resourceTagPlan{}

	oldRootPaths := make([]string, 0, len(oldRoots))
	oldRootSet := make(map[string]struct{}, len(oldRoots))
	for _, root := range oldRoots {
		if root == nil || root.CodePath == "" {
			continue
		}
		oldRootPaths = append(oldRootPaths, root.CodePath)
		oldRootSet[root.CodePath] = struct{}{}
	}

	// 期望子树根路径由父标签协议唯一确定（每个父标签下一个资源根），不依赖后代扫描
	newRootPaths := make([]string, 0, len(parentTags))
	newRootSet := make(map[string]struct{}, len(parentTags))
	for _, parentTag := range parentTags {
		if parentTag == nil || parentTag.CodePath == "" {
			continue
		}
		rootPath := string(entity.CodePath(parentTag.CodePath).AppendResource(rootType, rootCode))
		if _, ok := newRootSet[rootPath]; ok {
			continue
		}
		newRootPaths = append(newRootPaths, rootPath)
		newRootSet[rootPath] = struct{}{}
	}

	oldSubtreeByRoot := groupTagSubtreeByRoot(oldSubtree, oldRootPaths)
	newSubtreeByRoot := groupTagSubtreeByRoot(newTags, newRootPaths)

	var retainedRoots, movedOldRoots, addedNewRoots []string
	for rootPath := range oldRootSet {
		if _, ok := newRootSet[rootPath]; ok {
			retainedRoots = append(retainedRoots, rootPath)
		} else {
			movedOldRoots = append(movedOldRoots, rootPath)
		}
	}
	for rootPath := range newRootSet {
		if _, ok := oldRootSet[rootPath]; !ok {
			addedNewRoots = append(addedNewRoots, rootPath)
		}
	}
	sort.Strings(retainedRoots)
	sort.Strings(movedOldRoots)
	sort.Strings(addedNewRoots)

	// 保留分支沿用逐 codePath 对账
	for _, rootPath := range retainedRoots {
		planRetainedBranch(plan, oldSubtreeByRoot[rootPath], newSubtreeByRoot[rootPath])
	}

	// 迁移分支按排序配对；多出的旧分支整体删除、多出的新分支整体新增
	pairCount := min(len(movedOldRoots), len(addedNewRoots))
	for i := 0; i < pairCount; i++ {
		planMovedBranch(plan, movedOldRoots[i], addedNewRoots[i], oldSubtreeByRoot[movedOldRoots[i]], newSubtreeByRoot[addedNewRoots[i]])
	}
	for _, rootPath := range movedOldRoots[pairCount:] {
		plan.delTags = append(plan.delTags, oldSubtreeByRoot[rootPath]...)
	}
	for _, rootPath := range addedNewRoots[pairCount:] {
		plan.addTags = append(plan.addTags, newSubtreeByRoot[rootPath]...)
	}

	// 输出顺序固定，保证日志与批量写入顺序确定可复现
	sort.Slice(plan.addTags, func(i, j int) bool { return plan.addTags[i].CodePath < plan.addTags[j].CodePath })
	sort.Slice(plan.moveTags, func(i, j int) bool { return plan.moveTags[i].oldTag.CodePath < plan.moveTags[j].oldTag.CodePath })
	sort.Slice(plan.renameTags, func(i, j int) bool { return plan.renameTags[i].tag.Id < plan.renameTags[j].tag.Id })
	sort.Slice(plan.delTags, func(i, j int) bool { return plan.delTags[i].CodePath < plan.delTags[j].CodePath })
	return plan
}

// groupTagSubtreeByRoot 按根路径前缀把子树节点归组；根路径按长度降序匹配，避免前缀重叠时误归
func groupTagSubtreeByRoot(tags []*entity.TagTree, rootPaths []string) map[string][]*entity.TagTree {
	sortedRoots := append([]string(nil), rootPaths...)
	sort.Slice(sortedRoots, func(i, j int) bool {
		if len(sortedRoots[i]) != len(sortedRoots[j]) {
			return len(sortedRoots[i]) > len(sortedRoots[j])
		}
		return sortedRoots[i] < sortedRoots[j]
	})
	grouped := make(map[string][]*entity.TagTree, len(sortedRoots))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		for _, rootPath := range sortedRoots {
			if entity.CodePath(rootPath).CanAccess(tag.CodePath) {
				grouped[rootPath] = append(grouped[rootPath], tag)
				break
			}
		}
	}
	return grouped
}

// planRetainedBranch 保留分支：同 codePath 复用原行，仅同步名称；缺量新增、多量删除
func planRetainedBranch(plan *resourceTagPlan, oldTags, newTags []*entity.TagTree) {
	oldByPath := collx.ArrayToMap(oldTags, func(val *entity.TagTree) string { return val.CodePath })
	newByPath := collx.ArrayToMap(newTags, func(val *entity.TagTree) string { return val.CodePath })
	for codePath, oldTag := range oldByPath {
		newTag, ok := newByPath[codePath]
		if !ok {
			plan.delTags = append(plan.delTags, oldTag)
			continue
		}
		if oldTag.Name != newTag.Name {
			plan.renameTags = append(plan.renameTags, tagTreeRename{tag: oldTag, newName: newTag.Name})
		}
	}
	for codePath, newTag := range newByPath {
		if _, ok := oldByPath[codePath]; !ok {
			plan.addTags = append(plan.addTags, newTag)
		}
	}
}

// planMovedBranch 迁移分支：旧节点按相对根的路径后缀映射到新根，命中则复用旧行，否则删除；
// 新分支中未被任何旧节点命中的节点新增
func planMovedBranch(plan *resourceTagPlan, oldRootPath, newRootPath string, oldTags, newTags []*entity.TagTree) {
	newByPath := collx.ArrayToMap(newTags, func(val *entity.TagTree) string { return val.CodePath })
	matchedPaths := make(map[string]struct{}, len(oldTags))
	for _, oldTag := range oldTags {
		targetPath := newRootPath + strings.TrimPrefix(oldTag.CodePath, oldRootPath)
		newTag, ok := newByPath[targetPath]
		if !ok {
			plan.delTags = append(plan.delTags, oldTag)
			continue
		}
		matchedPaths[targetPath] = struct{}{}
		plan.moveTags = append(plan.moveTags, tagTreeMove{oldTag: oldTag, newTag: newTag})
	}
	for codePath, newTag := range newByPath {
		if _, ok := matchedPaths[codePath]; !ok {
			plan.addTags = append(plan.addTags, newTag)
		}
	}
}

// applyResourceTagPlan 在单个事务中落库对账计划：新增 → 迁移改前缀 → 改名 → 删除（并清理关联），
// 提交后失效涉及资源的标签路径短缓存及受影响团队成员的账号标签路径缓存
func (p *tagTreeAppImpl) applyResourceTagPlan(ctx context.Context, plan *resourceTagPlan) error {
	return p.Tx(ctx, func(ctx context.Context) error {
		if len(plan.addTags) > 0 {
			logx.DebugfContext(ctx, "SaveResourceTag - add tag[%v]", tagTreeCodePaths(plan.addTags))
			if err := p.BatchInsert(ctx, plan.addTags); err != nil {
				return err
			}
		}

		// 换分组节点原地改写 code_path（复用旧行 id，不产生软删行）
		for _, mv := range plan.moveTags {
			values := &entity.TagTree{CodePath: strings.ToLower(mv.newTag.CodePath)}
			if mv.oldTag.Name != mv.newTag.Name {
				values.Name = mv.newTag.Name
			}
			if err := p.UpdateByCond(ctx, values, model.NewCond().Eq(model.IdColumn, mv.oldTag.Id)); err != nil {
				return err
			}
		}

		for _, rename := range plan.renameTags {
			if err := p.UpdateByCond(ctx, &entity.TagTree{Name: rename.newName}, model.NewCond().Eq(model.IdColumn, rename.tag.Id)); err != nil {
				return err
			}
		}

		// 迁移改写了 code_path、删除会清理关联：关联团队成员的账号路径缓存若仍持旧路径，
		// 会在 TTL 内继续按旧路径鉴权。必须在清理关联前用事务连接查出受影响账号，提交后失效。
		var affectedAccountIds []uint64
		if affectedTagIds := plan.movedOrDeletedTagIds(); len(affectedTagIds) > 0 {
			var err error
			affectedAccountIds, err = p.tagTreeRelateApp.GetTeamAccountIdsByTagIds(ctx, affectedTagIds)
			if err != nil {
				return err
			}
		}

		var delTagIds []uint64
		if len(plan.delTags) > 0 {
			logx.DebugfContext(ctx, "SaveResourceTag - delete tag[%v]", tagTreeCodePaths(plan.delTags))
			for _, delTag := range plan.delTags {
				if delTag != nil && delTag.Id != 0 {
					delTagIds = append(delTagIds, delTag.Id)
				}
			}
			if len(delTagIds) > 0 {
				if err := p.DeleteById(ctx, delTagIds...); err != nil {
					return err
				}
			}
		}

		// 仅清理被删除节点的关联信息；迁移节点复用旧行 id，原有关联继续指向同一节点，随行保留
		if len(delTagIds) > 0 {
			if err := p.tagTreeRelateApp.DeleteByCond(ctx, model.NewCond().In("tag_id", delTagIds)); err != nil {
				return err
			}
		}

		// 资源标签已变更，失效涉及资源的标签路径短缓存（提交后执行，避免失效早于提交被并发读回旧值）
		return base.AfterCommit(ctx, func(context.Context) error {
			for _, tag := range plan.touchedTags() {
				delResourceTagPaths(int8(tag.Type), tag.Code)
			}
			for _, accountId := range affectedAccountIds {
				delAccountTagPaths(accountId)
			}
			return nil
		})
	})
}

// movedOrDeletedTagIds 返回会改变账号授权路径的节点 id：
// 迁移节点改写了 code_path，删除节点移除了授权关联；仅新增或改名的节点不影响既有路径
func (p *resourceTagPlan) movedOrDeletedTagIds() []uint64 {
	ids := make([]uint64, 0, len(p.moveTags)+len(p.delTags))
	for _, mv := range p.moveTags {
		if mv.oldTag != nil && mv.oldTag.Id != 0 {
			ids = append(ids, mv.oldTag.Id)
		}
	}
	for _, tag := range p.delTags {
		if tag != nil && tag.Id != 0 {
			ids = append(ids, tag.Id)
		}
	}
	return collx.ArrayDeduplicate(ids)
}

// touchedTags 返回对账涉及的全部节点（用于失效标签路径缓存）
func (p *resourceTagPlan) touchedTags() []*entity.TagTree {
	seen := make(map[tagResourceKey]struct{})
	out := make([]*entity.TagTree, 0)
	appendTag := func(tag *entity.TagTree) {
		if tag == nil {
			return
		}
		key := tagResourceKey{tagType: tag.Type, code: tag.Code}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, tag)
	}
	for _, tag := range p.addTags {
		appendTag(tag)
	}
	for _, mv := range p.moveTags {
		appendTag(mv.newTag)
		appendTag(mv.oldTag)
	}
	for _, rename := range p.renameTags {
		appendTag(rename.tag)
	}
	for _, tag := range p.delTags {
		appendTag(tag)
	}
	return out
}

type tagResourceKey struct {
	tagType entity.TagType
	code    string
}

func tagTreeCodePaths(tags []*entity.TagTree) []string {
	return collx.ArrayMap(tags, func(tag *entity.TagTree) string { return tag.CodePath })
}
