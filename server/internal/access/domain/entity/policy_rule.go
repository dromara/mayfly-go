package entity

import (
	"mayfly-go/internal/access/imsg"
	"slices"
	"time"
)

// maxPolicyRuleRecords 单条规则按「作用域 × 模式」展开后的记录数上限：判定路径逐行匹配、
// 保存路径逐行落库，超限规则会放大写入与判定成本。
const maxPolicyRuleRecords = 500

// PolicyRule 配置面的一条授权规则：一条规则可以挂多个资源节点（作用域）并配置多个对象名模式，
// 存储上是「作用域 × 模式」展开后的同组 N 行记录。
//
// 为什么不在一列里存多个路径或多个模式：判定路径靠 `scope_ref IN (对象的全部祖先路径)` 走
// (scope_type, scope_ref) 复合索引取候选，存的对象名模式也要逐行编译匹配；多值塞进一列就
// 只能改用 LIKE 分段匹配 / 解析后再拆——既丢索引又会子串假命中（`.../db` 命中 `.../db2`，
// 是权限放大）。因此拆行存储 + 配置面聚合，任一（作用域，模式）行命中即视为这条规则命中。
//
// 除 ScopeRef 与 Pattern 之外的字段在组内保持一致（由整组保存保证）：分组只是配置面的聚合视图，
// 不参与裁决，判定仍是逐行独立进行。
type PolicyRule struct {
	// Id 组代表行的 id：编辑与删除都以它定位整组
	Id uint64

	// ScopeGroup 作用域分组标识，空表示由保存方生成
	ScopeGroup string

	ScopeType int8
	// ScopeRefs 规则挂载的资源节点（编码或标签路径），至少一个；多个节点即「勾选多个资源」
	ScopeRefs []string
	// Patterns 规则配置的对象名模式集合，至少一个；多个模式同属一条规则，任一命中即生效
	Patterns    []PatternFields
	ObjectKind  string
	Filter      string
	Matcher     string
	SubjectType string
	SubjectIds  []uint64
	Actions     []Action
	Effect      Effect
	Remark      string
	// Status 整组启用/禁用（见 PolicyStatusEnabled / PolicyStatusDisabled）。组内必须一致，
	// 因此它只能由「整组启停」这一个入口写（见应用层 ChangeRuleStatus）：规则表单不携带状态，
	// 保存时沿用库里同组的现值，否则禁用中的规则加一个作用域节点就会出现半启用。
	// 零值表示「未指定」，落库前由 NormalizePolicyStatus 落成启用。
	Status int8

	CreateTime *time.Time
	Creator    string
}

// NewPolicyRule 由同组记录构造规则视图。
//
// 字段基准取代表行（scope_head=1）；没有代表行时退化为取第一条并保留其顺序，
// 这种情况由保存路径修复，读取路径不能因为一条脏数据就把整条规则丢掉。
func NewPolicyRule(records []*PolicyRecord) *PolicyRule {
	if len(records) == 0 {
		return nil
	}
	base := records[0]
	for _, record := range records {
		if record.ScopeHead == 1 {
			base = record
			break
		}
	}
	// 组内是「作用域 × 模式」展开的笛卡尔积：各自去重保序，避免列表与编辑回显出现重复项。
	refs := make([]string, 0, len(records))
	seenRefs := make(map[string]bool, len(records))
	patterns := make([]PatternFields, 0, len(records))
	seenPatterns := make(map[string]bool, len(records))
	for _, record := range records {
		if !seenRefs[record.ScopeRef] {
			seenRefs[record.ScopeRef] = true
			refs = append(refs, record.ScopeRef)
		}
		key := record.Pattern.Key()
		if !seenPatterns[key] {
			seenPatterns[key] = true
			patterns = append(patterns, record.Pattern.Clone())
		}
	}
	return &PolicyRule{
		Id:          base.Id,
		ScopeGroup:  base.ScopeGroup,
		ScopeType:   base.ScopeType,
		ScopeRefs:   refs,
		Patterns:    patterns,
		ObjectKind:  base.ObjectKind,
		Filter:      base.Filter,
		Matcher:     base.Matcher,
		SubjectType: base.SubjectType,
		SubjectIds:  slices.Clone(base.SubjectIds),
		Actions:     slices.Clone(base.Actions),
		Effect:      base.Effect,
		Remark:      base.Remark,
		Status:      base.Status,
		CreateTime:  base.CreateTime,
		Creator:     base.Creator,
	}
}

// ScopeRefSet 去重后的规范小写作用域集合（保序）：重复勾选同一节点不应生成两条等价记录。
func (r *PolicyRule) ScopeRefSet() []string {
	seen := make(map[string]bool, len(r.ScopeRefs))
	refs := make([]string, 0, len(r.ScopeRefs))
	for _, raw := range r.ScopeRefs {
		ref := NormalizeScopeRef(raw)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	return refs
}

// PatternSet 去重后的对象名模式集合（保序）：重复配置同一模式不应生成多条等价记录。
//
// 值原样保留（含空项）：空模式交给逐条记录校验拒绝，不能在去重时静默丢掉导致「配了却没存」。
func (r *PolicyRule) PatternSet() []PatternFields {
	seen := make(map[string]bool, len(r.Patterns))
	patterns := make([]PatternFields, 0, len(r.Patterns))
	for _, pattern := range r.Patterns {
		key := pattern.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		patterns = append(patterns, pattern.Clone())
	}
	return patterns
}

// ValidateRule 规则级完整校验（作用域与模式非空 + 公共字段与每个模式合法）。
func (r *PolicyRule) ValidateRule() error {
	_, _, err := r.ValidateAndNormalize()
	return err
}

// ValidateAndNormalize 规则级完整校验，返回去重保序后的作用域集合与规范化模式集合。
//
// 规则存储按「作用域 × 模式」展开：校验必须只在规则层做一次（公共字段一次、每个模式
// 只解码/编译/规范化一次），不能按笛卡尔积重复校验——那会让 N 个节点 × M 个正则的保存
// 每次都编译 N×M 次正则。返回规范化后的模式（各 codec 按自身口径去空白、省略空字段）
// 同时保证空字段/首尾空白差异落到库里是同一行键，规则内去重与编辑 diff 都能稳定命中同一行；
// 大小写等有展示意义的差异仍按 codec 声明保留。
func (r *PolicyRule) ValidateAndNormalize() ([]string, []PatternFields, error) {
	// 空作用域/空模式集合必须先于记录字段报错（与原 ValidateRule + 逐条校验的顺序一致）
	refs := r.ScopeRefSet()
	if len(refs) == 0 {
		return nil, nil, invalidPolicy("scopeRef", imsg.ErrPolicyScopeRequired)
	}
	if len(r.Patterns) == 0 {
		return nil, nil, invalidPolicy("pattern", imsg.ErrPolicyPatternRequired)
	}
	kind, err := validatePolicyScopeAndKind(r.ScopeType, refs[0], r.ObjectKind)
	if err != nil {
		return nil, nil, err
	}
	// 先按原始键去重再校验：逐条编译只做一次，且组合数上限在编译前拦截
	uniquePatterns := r.PatternSet()
	if len(refs)*len(uniquePatterns) > maxPolicyRuleRecords {
		return nil, nil, invalidPolicy("patterns", imsg.ErrPolicyRuleTooLarge, "max", maxPolicyRuleRecords, "actual", len(refs)*len(uniquePatterns))
	}
	patterns := make([]PatternFields, 0, len(uniquePatterns))
	seen := make(map[string]bool, len(uniquePatterns))
	for _, fields := range uniquePatterns {
		normalized, err := validatePolicyPattern(kind, r.Matcher, fields)
		if err != nil {
			return nil, nil, err
		}
		key := normalized.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		patterns = append(patterns, normalized)
	}
	probe := r.ToRecord(refs[0], nil)
	if err := probe.validateRuleFields(kind); err != nil {
		return nil, nil, err
	}
	return refs, patterns, nil
}

// ToRecord 以规则为模板展开成「某个作用域 × 某个模式」的记录行。
func (r *PolicyRule) ToRecord(scopeRef string, pattern PatternFields) *PolicyRecord {
	return &PolicyRecord{
		ScopeType:   r.ScopeType,
		ScopeRef:    scopeRef,
		ScopeGroup:  r.ScopeGroup,
		ObjectKind:  r.ObjectKind,
		Pattern:     pattern.Clone(),
		Filter:      r.Filter,
		Matcher:     r.Matcher,
		SubjectType: r.SubjectType,
		SubjectIds:  slices.Clone(r.SubjectIds),
		Actions:     slices.Clone(r.Actions),
		Effect:      r.Effect,
		Remark:      r.Remark,
		Status:      r.Status,
	}
}

// NormalizePolicyStatus 把「未指定」(0) 落成启用，其余值只在「显式禁用」时保留禁用。
//
// 写入侧必须过一次：库里留着 0 会让「启用」筛选与 Enabled() 判据各说各话（前者按 =1 过滤就
// 看不见 0 行），也让状态列的展示无值可对。判据与 Enabled() 同形——认不出的取值按启用处理，
// 一个脏值不该凭空关掉一条保护规则。
func NormalizePolicyStatus(status int8) int8 {
	if status == PolicyStatusDisabled {
		return PolicyStatusDisabled
	}
	return PolicyStatusEnabled
}
