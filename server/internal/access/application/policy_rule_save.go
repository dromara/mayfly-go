package application

import (
	"context"
	"errors"
	"sort"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
)

// policyRecordUpdateColumns 规则记录编辑时写入的列。
//
// 显式列更新：status 只由整组启停入口 ChangeRuleStatus 维护，不随规则编辑覆盖
// （避免编辑读到的旧状态压过并发启停写入）；scope_head 由 applyGroupHead 单独维护。
var policyRecordUpdateColumns = []string{
	"scope_type", "scope_ref", "scope_group", "object_kind", "pattern",
	"filter", "matcher", "subject_type", "subject_ids", "actions", "effect", "remark",
	"modifier", "modifier_id", "update_time",
}

// getPolicyRecord 按 id 取规则记录：不存在统一报 ErrPolicyNotFound，
// 避免把 ORM 的未找到哨兵透给接口层。
func (a *policyAppImpl) getPolicyRecord(ctx context.Context, id uint64) (*entity.PolicyRecord, error) {
	record, err := a.policyRepo.GetById(ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errorx.NewBizI(ctx, imsg.ErrPolicyNotFound)
		}
		return nil, err
	}
	if record == nil {
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyNotFound)
	}
	return record, nil
}

// ruleRecordKey 组内记录的唯一键：作用域引用 + 模式。
type ruleRecordKey struct {
	scopeRef string
	pattern  string
}

func ruleRecordKeyOf(record *entity.PolicyRecord) ruleRecordKey {
	return ruleRecordKey{scopeRef: record.ScopeRef, pattern: record.Pattern.Key()}
}

// ruleSavePlan 一条规则保存时的整组 diff 结果。
type ruleSavePlan struct {
	keeps   []*entity.PolicyRecord
	inserts []*entity.PolicyRecord
	deletes []uint64
}

// loadRuleGroup 取规则当前所在分组与整组记录（按 id 升序）。
// 无组标识的历史行按自身立组，并在按组查不到自己时补回。
func (a *policyAppImpl) loadRuleGroup(ctx context.Context, id uint64) (string, []*entity.PolicyRecord, error) {
	existing, err := a.getPolicyRecord(ctx, id)
	if err != nil {
		return "", nil, err
	}
	group := existing.ScopeGroup
	var legacyExisting *entity.PolicyRecord
	if group == "" {
		group = legacyGroup(existing.Id)
		legacyExisting = existing
	}
	existings, err := a.policyRepo.ListByGroups(ctx, group)
	if err != nil {
		return "", nil, err
	}
	if legacyExisting != nil && !containsRecordId(existings, legacyExisting.Id) {
		existings = append(existings, legacyExisting)
		sort.SliceStable(existings, func(i, j int) bool { return existings[i].Id < existings[j].Id })
	}
	return group, existings, nil
}

func containsRecordId(records []*entity.PolicyRecord, id uint64) bool {
	for _, record := range records {
		if record.Id == id {
			return true
		}
	}
	return false
}

// ruleGroupStatus 本次保存后的整组状态：编辑沿用库里同组现值（规则表单不携带状态），
// 新建才接受规则声明状态。
func ruleGroupStatus(declared int8, existings []*entity.PolicyRecord) int8 {
	if len(existings) > 0 {
		return groupStatus(existings)
	}
	return entity.NormalizePolicyStatus(declared)
}

// planRuleSave 按「作用域 × 模式」把本次规则记录与组内现状求 diff：
// 已有键复用行（继承主键与创建审计，状态统一取整组状态），新键插入，组内多余行删除。
func planRuleSave(records, existings []*entity.PolicyRecord, group string, status int8) ruleSavePlan {
	byKey := make(map[ruleRecordKey]*entity.PolicyRecord, len(existings))
	for _, existing := range existings {
		// existings 按 id 升序：同组同（作用域，模式）只应有一行，重复行（并发旁路写入的历史遗留）
		// 以最小 id 为准，否则下面算 diff 时只会记住最后那条，早先那条既不更新也不删除
		key := ruleRecordKeyOf(existing)
		if _, ok := byKey[key]; ok {
			continue
		}
		byKey[key] = existing
	}
	plan := ruleSavePlan{
		keeps:   make([]*entity.PolicyRecord, 0, len(records)),
		inserts: make([]*entity.PolicyRecord, 0, len(records)),
		deletes: make([]uint64, 0, len(existings)),
	}
	wanted := make(map[ruleRecordKey]bool, len(records))
	for _, record := range records {
		record.ScopeGroup = group
		record.Status = status
		key := ruleRecordKeyOf(record)
		wanted[key] = true
		if existing := byKey[key]; existing != nil {
			// 更新必须是已存在的策略：GORM 对 0 行的更新不报错，接口会「保存成功」而规则没变。
			// 又因为默认更新会跳过零值字段（把主体改成全员、清空 Filter/Matcher/Remark 时旧值会
			// 留在库里），这里继承创建审计字段后用显式列写入全部策略字段。
			record.Id = existing.Id
			record.CreateTime = existing.CreateTime
			record.CreatorId = existing.CreatorId
			record.Creator = existing.Creator
			record.IsDeleted = existing.IsDeleted
			record.DeleteTime = existing.DeleteTime
			plan.keeps = append(plan.keeps, record)
			continue
		}
		plan.inserts = append(plan.inserts, record)
	}
	for _, existing := range existings {
		key := ruleRecordKeyOf(existing)
		keep := byKey[key]
		// 取消勾选的节点或删除的模式必须删掉：留着就是一条仍在生效但界面上已不存在的规则
		//（授权面与配置面分叉）；同（作用域，模式）的重复行顺手收掉
		if !wanted[key] || (keep != nil && keep.Id != existing.Id) {
			plan.deletes = append(plan.deletes, existing.Id)
		}
	}
	return plan
}

// applyRuleSavePlan 在同一事务内落库 diff：更新保留行、删除多余行、插入新行，最后重写组代表位。
// 代表行取保留行与新增行里的最小 id（新增行 id 落库后回填，一定大于既有行）。
func (a *policyAppImpl) applyRuleSavePlan(ctx context.Context, group string, plan ruleSavePlan) (uint64, error) {
	for _, record := range plan.keeps {
		if err := a.policyRepo.UpdateById(ctx, record, policyRecordUpdateColumns...); err != nil {
			return 0, err
		}
	}
	for _, id := range plan.deletes {
		if err := a.policyRepo.DeleteById(ctx, id); err != nil {
			return 0, err
		}
	}
	for _, record := range plan.inserts {
		if err := a.policyRepo.Insert(ctx, record); err != nil {
			return 0, err
		}
	}
	headId := minId(plan.keeps, plan.inserts)
	if err := a.applyGroupHead(ctx, group, headId); err != nil {
		return 0, err
	}
	return headId, nil
}
