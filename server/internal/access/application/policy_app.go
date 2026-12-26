package application

import (
	"context"
	"errors"
	"fmt"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/domain/repository"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/stringx"
)

// PolicyRuleApp 规则粒度配置面（授权策略页）：一条规则可挂多个资源节点、配置多个对象名模式
// （存储按「作用域 × 模式」展开成同组记录），整组一起看、一起改、一起删。
type PolicyRuleApp interface {
	// ListRules 按条件分页查询规则，分页与总数都按规则计
	ListRules(ctx context.Context, condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRule], error)
	// SaveRule 新增或修改一条规则：按「作用域集合 × 模式集合」展开成组内记录，整组一起生效。
	// 成功后把规则代表行 id、分组与状态回写到 rule（调用方据此回写表单 id）。
	SaveRule(ctx context.Context, rule *entity.PolicyRule) error
	// ChangeRuleStatus 整组启用/禁用：禁用即完全不参与裁决，但配置原样留着（可随时再启用）。
	// 与 SaveRule 是两个入口：状态不在规则表单里，改状态也不该重写其它字段
	ChangeRuleStatus(ctx context.Context, id uint64, status int8) error
	// DeleteRule 按规则删除：id 是组代表行，删除覆盖该规则挂的全部作用域
	DeleteRule(ctx context.Context, id uint64) error
	// GetRule 取一条规则（编辑回显整组作用域）
	GetRule(ctx context.Context, id uint64) (*entity.PolicyRule, error)
	// MatchProbe 试算一组结构化对象名模式会命中哪些对象名（配置面预览专用）。
	// 与判定链同一套种类 codec 编译与匹配器，避免配置面复刻一份匹配语义。
	MatchProbe(ctx context.Context, kindKey, matcher string, patterns []entity.PatternFields, names []string) (*entity.PatternProbeResult, error)
}

// PolicyRecordApp 记录粒度配置面（业务模块的数据面配置视图，如表/列 ACL 开关）：
// 操作对象就是「当前这个资源上的这一条规则」，没有跨节点聚合的概念。
//
// 与 PolicyRuleApp 分开声明（ISP）：配置页拿不到数据面单行写入口，数据面适配层也拿不到
// 跨作用域的规则重写入口；两者写同一张表，组不变式（每组恰好一个代表行）由实现共同维护。
type PolicyRecordApp interface {
	// ListByScope 某具体作用域下的某类策略
	ListByScope(ctx context.Context, scopeType int8, scopeRef, kind string) ([]*entity.PolicyRecord, error)
	GetById(ctx context.Context, id uint64) (*entity.PolicyRecord, error)
	// Save 保存单条策略记录：新建时恒由服务端自成一组（忽略调用方传入的分组与代表位）；
	// 更新只允许单行组（历史无组行会就地迁移成独立分组），若记录属于挂多个作用域的同组规则则拒绝，
	// 避免只改组内一行造成组字段分叉或跨作用域越权改写；状态不在此入口变更。
	Save(ctx context.Context, record *entity.PolicyRecord) error
	// Delete 删除单条策略记录：只删这一行，不连带同组其它节点（删代表行会把代表位转给同组剩余最小行）
	Delete(ctx context.Context, id uint64) error
}

type policyAppImpl struct {
	policyRepo        repository.Policy           `inject:"T"`
	policyCache       PolicyCache                 `inject:"T"`
	policyInvalidator PolicyInvalidationPublisher `inject:"T"`
}

var _ PolicyRuleApp = (*policyAppImpl)(nil)
var _ PolicyRecordApp = (*policyAppImpl)(nil)

// ListRules 按规则分页，再回灌每个分组的全部作用域。
//
// 分页只查代表行，因此页内规则数与 total 都是用户看到的规则数；作用域必须整组取回，
// 否则列表上「一条规则挂 3 个节点」会显示成「3 条规则各挂 1 个节点」。
func (a *policyAppImpl) ListRules(ctx context.Context, condition *entity.PolicyQuery) (*model.PageResult[*entity.PolicyRule], error) {
	if condition == nil {
		// 条件为空不是「看全部」：调用方漏传条件时静默返回全量，等于把「忘了过滤」变成
		// 一次合法的全表扫描，且调用方无法从结果上察觉。
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyQueryRequired)
	}
	page, err := a.policyRepo.PageRules(ctx, condition)
	if err != nil {
		return nil, err
	}
	res := &model.PageResult[*entity.PolicyRule]{Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, List: []*entity.PolicyRule{}}
	if len(page.List) == 0 {
		return res, nil
	}
	groups := make([]string, 0, len(page.List))
	for _, head := range page.List {
		if head.ScopeGroup == "" {
			// 无组标识的历史行按自身成组：读取路径不能因为缺标识就丢规则，也不能把它与别的
			// 无组记录并成一条（那会凭空造出一条谁都没配过的规则）
			head.ScopeGroup = legacyGroup(head.Id)
		}
		groups = append(groups, head.ScopeGroup)
	}
	records, err := a.policyRepo.ListByGroups(ctx, groups...)
	if err != nil {
		return nil, err
	}
	byGroup := make(map[string][]*entity.PolicyRecord, len(groups))
	for _, record := range records {
		byGroup[record.ScopeGroup] = append(byGroup[record.ScopeGroup], record)
	}
	for _, head := range page.List {
		records := byGroup[head.ScopeGroup]
		if len(records) == 0 {
			// 无组标识的历史行库里 scope_group 为空，按组 ID 查不到它：直接以该行为整组，
			// 否则规则会从列表整体消失（看不见也改不动，但仍在参与裁决）。
			records = []*entity.PolicyRecord{head}
		}
		rule := entity.NewPolicyRule(records)
		if rule == nil {
			continue
		}
		res.List = append(res.List, rule)
	}
	return res, nil
}

func (a *policyAppImpl) GetRule(ctx context.Context, id uint64) (*entity.PolicyRule, error) {
	if id == 0 {
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyIdRequired)
	}
	head, err := a.getPolicyRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	group := head.ScopeGroup
	if group == "" {
		group = legacyGroup(id)
	}
	records, err := a.policyRepo.ListByGroups(ctx, group)
	if err != nil {
		return nil, err
	}
	// 历史行可能还没有组标识（迁移未跑完的中间态）：此时按 id 取到的就是全部
	if len(records) == 0 {
		fallback := *head
		fallback.ScopeGroup = group
		return entity.NewPolicyRule([]*entity.PolicyRecord{&fallback}), nil
	}
	return entity.NewPolicyRule(records), nil
}

func (a *policyAppImpl) ListByScope(ctx context.Context, scopeType int8, scopeRef, kind string) ([]*entity.PolicyRecord, error) {
	return a.policyRepo.ListByScope(ctx, scopeType, scopeRef, kind)
}

func (a *policyAppImpl) GetById(ctx context.Context, id uint64) (*entity.PolicyRecord, error) {
	record, err := a.policyRepo.GetById(ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return record, nil
}

// Save 保存单条策略记录：先自检再落库。
//
// 记录粒度入口的边界固定为「一条自有分组里的单行」：
//   - 新建恒由服务端生成新分组并置为唯一代表行（忽略调用方传入的分组/代表位），
//     既不会误挂进别的规则组，也不会造出双代表行或无代表行；
//   - 更新只允许组内仅一行的记录（含无组标识历史行，就地迁移为独立分组）；
//     挂多个作用域的同组规则字段必须整组一致，只改一行会造成组字段分叉、
//     甚至越过当前资源的配置权限改到别的资源节点，因此拒绝并交回规则粒度入口整体编辑；
//   - 更新保留既有状态，状态只由整组启停入口 ChangeRuleStatus 写。
func (a *policyAppImpl) Save(ctx context.Context, record *entity.PolicyRecord) error {
	if record == nil {
		return errorx.NewBizI(ctx, imsg.ErrPolicyEmpty)
	}
	if err := record.ValidateAndNormalize(); err != nil {
		return policyError(ctx, err)
	}
	if record.Id == 0 {
		record.ScopeGroup = newScopeGroup()
		record.ScopeHead = 1
		// 数据面的记录多由代码直接构造（不带状态）：落库前把「未指定」写成启用，库里不留 0
		record.Status = entity.NormalizePolicyStatus(record.Status)
		if err := a.policyRepo.Insert(ctx, record); err != nil {
			return err
		}
		a.invalidateCache(ctx)
		return nil
	}

	// 更新必须是已存在的策略：否则 GORM 对 0 行的更新不会报错，接口会「保存成功」
	// 而实际没有任何规则生效，排查时只能看到一条空结果。
	// 定位分组、规模校验与写入在同一事务：并发删除/组内新增不会在看与写之间漏过。
	err := base.Tx(ctx, func(txCtx context.Context) error {
		existing, err := a.getPolicyRecord(txCtx, record.Id)
		if err != nil {
			return err
		}
		group := existing.ScopeGroup
		if group == "" {
			group = legacyGroup(existing.Id)
		}
		groupRows, err := a.policyRepo.ListByGroups(txCtx, group)
		if err != nil {
			return err
		}
		if existing.ScopeGroup == "" && !containsRecordId(groupRows, existing.Id) {
			// 无组标识历史行的 scope_group 仍为空，按组查询查不到自己：并入组内参与规模判断
			groupRows = append(groupRows, existing)
		}
		if len(groupRows) > 1 {
			return errorx.NewBizI(txCtx, imsg.ErrPolicyGroupSharedRecord)
		}
		if len(groupRows) == 0 || groupRows[0].Id != existing.Id {
			// 组内已无目标行（并发删除/组标识被改动）：不能静默成功
			return errorx.NewBizI(txCtx, imsg.ErrPolicyNotFound)
		}

		// 显式列更新写入全部策略字段（零值也写入）并排除 status/scope_head：
		// 状态只由整组启停入口维护，不随记录粒度保存改写
		record.ScopeGroup = group
		record.ScopeHead = 1
		record.Status = entity.NormalizePolicyStatus(existing.Status)
		if err := a.policyRepo.UpdateById(txCtx, record, policyRecordUpdateColumns...); err != nil {
			return err
		}
		// 收尾重写代表位并核验目标行仍存活：并发删除时置 1 落不到行会报错，不会静默成功
		return a.applyGroupHead(txCtx, group, record.Id)
	})
	if err != nil {
		return err
	}
	a.invalidateCache(ctx)
	return nil
}

// Delete 删除单条策略记录。
//
// 删掉代表行时必须把代表位转给同组剩下的最小 id 行，否则其余行会在规则列表里集体消失。
func (a *policyAppImpl) Delete(ctx context.Context, id uint64) error {
	if id == 0 {
		return errorx.NewBizI(ctx, imsg.ErrPolicyIdRequired)
	}
	err := base.Tx(ctx, func(txCtx context.Context) error {
		target, err := a.getPolicyRecord(txCtx, id)
		if err != nil {
			return err
		}
		if target.ScopeGroup == "" {
			return a.policyRepo.DeleteById(txCtx, id)
		}
		rest, err := a.groupRecordsExcept(txCtx, target.ScopeGroup, id)
		if err != nil {
			return err
		}
		headId := minId(rest)
		if err := a.policyRepo.DeleteById(txCtx, id); err != nil {
			return err
		}
		return a.applyGroupHead(txCtx, target.ScopeGroup, headId)
	})
	if err != nil {
		return err
	}
	a.invalidateCache(ctx)
	return nil
}

// SaveRule 保存一条规则：先整组自检，再按「作用域 × 模式」 diff 落库。
//
// 一条规则可挂多个资源节点并配置多个对象名模式，存储展开为同组记录行（作用域 × 模式 笛卡尔积）；
// 同一作用域下的多个模式、同一模式下的多个作用域都各自成行，任一（作用域，模式）行命中即生效。
//
// 自检必须先于写库：一条写反效果的策略不会在运行时报错，只会静默改变授权面，事后只能靠审计
// 翻出来。任一作用域、任一模式非法就整体失败——落一半会让用户以为规则已按填写的组合生效。
func (a *policyAppImpl) SaveRule(ctx context.Context, rule *entity.PolicyRule) error {
	if rule == nil {
		return errorx.NewBizI(ctx, imsg.ErrPolicyEmpty)
	}
	// 规则级一次校验并产出规范化模式：按「作用域 × 模式」逐条重复校验会在每条记录上
	// 重跑 codec 解码与正则编译（N×M 次），且未规范化的字段会让保存 diff 认不出同一模式。
	refs, patterns, err := rule.ValidateAndNormalize()
	if err != nil {
		return policyError(ctx, err)
	}
	records := make([]*entity.PolicyRecord, 0, len(refs)*len(patterns))
	for _, ref := range refs {
		for _, pattern := range patterns {
			records = append(records, rule.ToRecord(ref, pattern))
		}
	}

	// 事务内定位分组、读组内现状并落库 diff：分组标识由服务端签发，新建恒开新组
	//（忽略调用方传入的 ScopeGroup，避免带着旧组标识误并入/改写别的规则组），
	// 编辑只能沿用目标行所在分组。
	var (
		group  string
		status int8
		headId uint64
	)
	err = base.Tx(ctx, func(txCtx context.Context) error {
		group = newScopeGroup()
		var existings []*entity.PolicyRecord
		if rule.Id != 0 {
			loadedGroup, rows, err := a.loadRuleGroup(txCtx, rule.Id)
			if err != nil {
				return err
			}
			group = loadedGroup
			existings = rows
		}
		status = ruleGroupStatus(rule.Status, existings)
		plan := planRuleSave(records, existings, group, status)
		var err error
		headId, err = a.applyRuleSavePlan(txCtx, group, plan)
		return err
	})
	if err != nil {
		return err
	}
	// 回写代表行 id 与组信息：编辑时若删掉了原代表行，组代表可能已经换成同组另一行
	//（或新增多模式时首次得到 id）；不回写会让调用方仍拿着已删除的旧 id，重试即报规则不存在。
	rule.Id = headId
	rule.ScopeGroup = group
	rule.Status = status
	a.invalidateCache(ctx)
	return nil
}

// ChangeRuleStatus 整组启用/禁用。
//
// 必须整组一起写：一条规则挂多个资源节点，只改代表行会出现「列表说已禁用、库里同组其它行
// 还在拦」——用户看到的与生效的变成两批规则，而这正是「为什么它还拦着我」最难查的一种分叉。
// 因此这里是一句按组的 UPDATE（而不是逐行读-改-写），一个语句内完成，不会留下半禁用中间态。
//
// 不走 SaveRule：启用/禁用不该顺带重写模式、主体与审计字段，也不该因表单未携带状态而被
// 归零；两个入口各管一类变更，操作日志也能看出是「停了这条规则」而不是「改了这条规则」。
func (a *policyAppImpl) ChangeRuleStatus(ctx context.Context, id uint64, status int8) error {
	if id == 0 {
		return errorx.NewBizI(ctx, imsg.ErrPolicyIdRequired)
	}
	// 这个入口只认两个显式取值：0（未指定）在这里没有任何意义，按未验证入参处理
	if status != entity.PolicyStatusEnabled && status != entity.PolicyStatusDisabled {
		return errorx.NewBizI(ctx, imsg.ErrPolicyStatusInvalid, "status", status)
	}
	err := base.Tx(ctx, func(txCtx context.Context) error {
		target, err := a.getPolicyRecord(txCtx, id)
		if err != nil {
			return err
		}
		// 按组更新的前提是组标识非空：Eq 遇零值会跳过整条条件，空串会把全表改成同一个状态。
		// 因此无组标识的历史行（迁移未跑完的中间态）走主键精确更新，与 legacyGroup 的「自成一组」口径一致
		cond := model.NewCond()
		if target.ScopeGroup != "" {
			cond.Eq("scope_group", target.ScopeGroup)
		} else {
			cond.Eq("id", id)
		}
		affected, err := a.policyRepo.UpdateColsByCond(txCtx, base.NewPatch().Set("status", status), cond)
		if err != nil {
			return err
		}
		if affected == 0 {
			// 影响 0 行有两种可能：状态本来就与目标一致（重复点同一侧、前端重试），或这条规则
			// 在事务内仍被并发删了（MySQL 只回报真正被改的行，两种情形分不开）。
			// 因此要回查一次：把「已停用」误报成「规则不存在」与把「已被删」当成成功都是说谎
			live, err := a.policyRepo.CountByCond(txCtx, cond)
			if err != nil {
				return err
			}
			if live == 0 {
				return errorx.NewBizI(txCtx, imsg.ErrPolicyNotFound)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.invalidateCache(ctx)
	return nil
}

// DeleteRule 删除一条规则：按分组删除，用户删的是「这条规则」而不是它挂的某一个节点。
func (a *policyAppImpl) DeleteRule(ctx context.Context, id uint64) error {
	if id == 0 {
		return errorx.NewBizI(ctx, imsg.ErrPolicyIdRequired)
	}
	err := base.Tx(ctx, func(txCtx context.Context) error {
		target, err := a.getPolicyRecord(txCtx, id)
		if err != nil {
			return err
		}
		if target.ScopeGroup == "" {
			return a.policyRepo.DeleteById(txCtx, id)
		}
		return a.policyRepo.DeleteByGroups(txCtx, target.ScopeGroup)
	})
	if err != nil {
		return err
	}
	a.invalidateCache(ctx)
	return nil
}

// applyGroupHead 重写分组代表位：先把整组清零，再把 headId 那一行置 1。
//
// 按组清扫而不是逐行改「本次处理到的记录」：与本次保存并发的旁路写入仍可能给组里留下
// 本次没碰到的行，它若还带着 scope_head=1，同一条规则会在列表里出现两次——列表按代表行
// 分页，「页大小与 total 都是规则数」这个前提就此失效。
//
// 反过来「有存活行却没有代表行」更贵：规则从列表集体隐身（看不见也就改不动、删不掉），
// 而库里它仍在参与判定，等于授权面被静默改掉。因此收尾必须核验，宁可让这次保存报错。
func (a *policyAppImpl) applyGroupHead(ctx context.Context, group string, headId uint64) error {
	if group == "" {
		return nil
	}
	if _, err := a.policyRepo.UpdateColsByCond(ctx, base.NewPatch().Set("scope_head", 0), model.NewCond().Eq("scope_group", group)); err != nil {
		return err
	}
	if headId == 0 {
		// 调用方认为组已整体删空（删掉了最后一行）：核验一下，别把「还有存活行」当成空组
		live, err := a.policyRepo.CountByCond(ctx, model.NewCond().Eq("scope_group", group))
		if err != nil {
			return err
		}
		if live > 0 {
			return errorx.NewBizI(ctx, imsg.ErrPolicyGroupHeadLost)
		}
		return nil
	}
	// 置 1 之前整组已被清零，因此这次更新必然改到 0→1：改到 0 行只可能是那一行已被别处删掉
	//（驱动口径下写回相同值也算 0 行，这里不存在该歧义）
	affected, err := a.policyRepo.UpdateColsByCond(ctx, base.NewPatch().Set("scope_head", 1), model.NewCond().Eq("scope_group", group).Eq("id", headId))
	if err != nil {
		return err
	}
	if affected == 0 {
		return errorx.NewBizI(ctx, imsg.ErrPolicyGroupHeadLost)
	}
	return nil
}

// groupRecordsExcept 取组内除指定行以外的记录（按 id 升序）
func (a *policyAppImpl) groupRecordsExcept(ctx context.Context, group string, exceptId uint64) ([]*entity.PolicyRecord, error) {
	records, err := a.policyRepo.ListByGroups(ctx, group)
	if err != nil {
		return nil, err
	}
	rest := make([]*entity.PolicyRecord, 0, len(records))
	for _, record := range records {
		if record.Id == exceptId {
			continue
		}
		rest = append(rest, record)
	}
	return rest, nil
}

func (a *policyAppImpl) invalidateCache(ctx context.Context) {
	// 缓存失效属于写后副作用：登记到事务提交后执行，避免嵌套事务未提交就失效/广播，
	// 让其他请求读到旧快照（非事务上下文由 AfterCommit 立即执行）。
	if err := base.AfterCommit(ctx, func(cbCtx context.Context) error {
		// 写成功即失效本实例的候选集：否则最长一个 TTL 内「刚配好不生效/刚删掉还在拦」
		if a.policyCache != nil {
			a.policyCache.Invalidate()
		}
		// 跨实例广播：其他实例收到后立即失效本机候选集；未配 Redis / 发布失败退回 TTL。
		// 发布异步且失败不阻断写操作（写库已成功，不能因缓存通知失败回滚业务结果）。
		if a.policyInvalidator != nil {
			a.policyInvalidator.PublishInvalidation(cbCtx)
		}
		return nil
	}); err != nil {
		logx.WarnfContext(ctx, "[access] invalidate policy cache after commit failed: %v", err)
	}
}

// minId 取若干记录里最小的非零 id，没有可用行时返回 0
func minId(groups ...[]*entity.PolicyRecord) uint64 {
	var min uint64
	for _, records := range groups {
		for _, record := range records {
			if record.Id == 0 {
				continue
			}
			if min == 0 || record.Id < min {
				min = record.Id
			}
		}
	}
	return min
}

// groupStatus 同组的启用状态：取组内代表行，没有代表行时退化为第一条（入参按 id 升序）。
//
// 整组状态由 ChangeRuleStatus 一个语句写入，理论上不会分歧；一旦分歧（历史脏行），以代表行为准：
// 列表展示的就是那一行，保存时按它回写才不会把界面上看到的状态改掉。
func groupStatus(records []*entity.PolicyRecord) int8 {
	for _, record := range records {
		if record.ScopeHead == 1 {
			return entity.NormalizePolicyStatus(record.Status)
		}
	}
	return entity.NormalizePolicyStatus(records[0].Status)
}

func newScopeGroup() string {
	return "g" + stringx.RandLower(18)
}

// legacyGroup 无组标识的历史记录按自身立组（与迁移回填口径一致）
func legacyGroup(id uint64) string {
	return fmt.Sprintf("g%d", id)
}

// policyError 把结构化校验错误按请求语言渲染成业务错误：配置页在英文界面下弹中文拒绝，
// 管理员既看不懂也定位不到字段。
func policyError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if policyErr := entity.AsPolicyError(err); policyErr != nil {
		return errorx.NewBiz(policyErr.Reason(ctx))
	}
	return errorx.NewBiz(err.Error())
}
