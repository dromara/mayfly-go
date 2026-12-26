package entity

import (
	"mayfly-go/internal/access/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/model"
	"strings"
)

// PolicyStatus 策略的启用/禁用状态。只两态，且值与仓内其它启用位（告警规则/通知策略等）同形：
// 1=启用、-1=禁用，避开零值——零值在 GORM 默认更新与条件过滤里都是「未设置」，
// 拿它当业务态会让「漏填」静默变成一种状态。
const (
	// PolicyStatusEnabled 参与裁决（也是历史行的回填值）
	PolicyStatusEnabled int8 = 1
	// PolicyStatusDisabled 停用：完全不参与裁决，但配置留着
	PolicyStatusDisabled int8 = -1
)

// PolicyRecord 对象级授权策略的持久化形态（t_resource_policy）。
//
// 一行 = 一个作用域 × 一个对象名模式 + 一个主体类型下的一批主体 + 一个效果。主体用「类型 + id 列表」
// 而不是一行一个主体：同一条策略授给多个团队/角色时只需一条记录，避免 N 份等价规则在
// 冲突裁决时互相干扰，也让「改这条策略」是一处改而不是 N 处改。
//
// 作用域却是例外：一条规则勾选多个资源节点时必须拆成 N 行（见 ScopeGroup）——判定侧靠
// `scope_ref IN (对象的全部祖先路径)` 走复合索引取候选，把多路径塞进一列就只能改用
// LIKE 分段匹配，既丢索引又会子串假命中。
type PolicyRecord struct {
	model.Model

	// ScopeType 作用域资源类型，取值 consts.ResourceType*
	ScopeType int8 `json:"scopeType" gorm:"not null;index:idx_access_policy_scope;comment:作用域资源类型"`
	// ScopeRef 资源编码或标签路径；标签路径沿子树继承（挂在库上的规则覆盖库下所有表）
	ScopeRef string `json:"scopeRef" gorm:"size:700;not null;index:idx_access_policy_scope,length:255;comment:作用域资源编码或标签路径"`
	// ScopeGroup 规则分组：一条规则勾选的多个资源节点与配置的多个对象名模式按「作用域 × 模式」
	// 展开成的一批记录共享同一组标识，配置面按组聚合成「一条规则」展示与编辑
	// （保存/删除都以组为单位，不会出现只改到部分节点或部分模式）。
	// 恒非空：历史记录由迁移回填成各自一组。默认值必须声明——已有数据上
	// `ADD COLUMN NOT NULL` 在 PostgreSQL 会直接报错（column contains null values）。
	ScopeGroup string `json:"scopeGroup" gorm:"size:40;not null;default:'';index:idx_access_policy_group;comment:作用域分组标识"`
	// ScopeHead 是否为组内代表行（组内最小 id）。列表按代表行分页，因此一个组必须恰好有一行
	// 为 1：否则「按规则数分页」会变成「按记录数分页」，同一条规则被拆到两页各显示一次。
	ScopeHead int8 `json:"scopeHead" gorm:"not null;default:0;index:idx_access_policy_head;comment:组内代表行，1=是"`
	// ObjectKind 对象种类注册键（由资源模块声明，如 table/column/namespace）
	ObjectKind string `json:"objectKind" gorm:"size:50;not null;index:idx_access_policy_kind;comment:对象种类注册键"`
	// Pattern 对象名模式的结构化字段（JSON 持久化，键集合由种类声明的 PatternSpec.Fields 决定）：
	//   - db.table/db.row: {"table":"t_order"}（允许通配值如 * / t_*）
	//   - db.column: {"table":"t_order","column":"phone"}
	//   - mongo.collection: {"database":"app","collection":"users"}
	//   - machine.command: {"regex":"^rm\\s+-rf"}
	// serializer:json 把结构化字段序列化为 JSON 文本落库；判定/试算读取时由种类专属
	// PatternCodec 解码成结构体再编译为规范匹配串。
	Pattern PatternFields `json:"pattern" gorm:"type:text;serializer:json;not null;comment:对象名模式(结构化JSON)"`
	// Filter 行级谓词（SQL 片段）；是否允许携带由种类的 FilterMode 声明，非空要求效果为 allow，否则语义冲突
	Filter string `json:"filter" gorm:"size:1000;comment:行级谓词SQL片段"`
	// Matcher 匹配器键，空表示沿用种类声明
	Matcher string `json:"matcher" gorm:"size:20;comment:匹配器键，空表示沿用种类声明"`
	// SubjectType 主体类型（account/team/role/all）。类型必须对应真实的主体解析实现，
	// 否则等于允许存一条永远不命中的规则（白名单见 Validate）。
	SubjectType string `json:"subjectType" gorm:"size:20;not null;comment:主体类型"`
	// SubjectIds 主体 id 列表。空集表示不命中任何人——「所有人」必须显式表达，
	// 不能让漏填主体变成隐式放开。
	SubjectIds []uint64 `json:"subjectIds" gorm:"type:json;serializer:json;comment:主体id列表，空表示不命中任何人"`
	// Actions 生效动作，空表示该种类下全部动作
	Actions []Action `json:"actions" gorm:"type:json;serializer:json;comment:生效动作，空表示全部"`
	Effect  Effect   `json:"effect" gorm:"size:10;not null;comment:allow/deny"`
	Remark  string   `json:"remark" gorm:"size:255;comment:备注"`
	// Status 启用/禁用（见 PolicyStatusEnabled / PolicyStatusDisabled）。
	//
	// 恒带默认值声明：已有数据上 `ADD COLUMN NOT NULL` 在 PostgreSQL 会直接报错（同 ScopeGroup）。
	// 零值按「启用」处理（见 Enabled）：本列之前的存量行与数据面直接构造的记录都是 0，
	// 若把 0 读成禁用，升级瞬间会把所有已配的 deny 保护静默关掉——那是比报错贵得多的错。
	Status int8 `json:"status" gorm:"not null;default:1;comment:状态 1:启用 -1:禁用"`
}

// Enabled 该记录是否参与裁决：只有显式禁用才算停用，其余值（含零值）一律按启用。
//
// 判据取「!= 禁用」而不是「== 启用」：脏值（手工改库写成 2）不能变成一个谁都没配过的停用态，
// 让保护面因一个不认识的取值而静默消失。
func (r *PolicyRecord) Enabled() bool {
	return r.Status != PolicyStatusDisabled
}

func (PolicyRecord) TableName() string {
	return "t_resource_policy"
}

// ToPolicy 转为裁决用的策略：主体 id 列表按 SubjectType 展开
func (r *PolicyRecord) ToPolicy() Policy {
	subjects := make([]Subject, 0, len(r.SubjectIds))
	if SubjectType(r.SubjectType) == SubjectAll {
		// 全员主体是一条语义，不是一串 id
		subjects = append(subjects, Subject{Type: SubjectAll})
	} else {
		for _, id := range r.SubjectIds {
			subjects = append(subjects, Subject{Type: SubjectType(r.SubjectType), Id: id})
		}
	}
	// 结构化模式解码成种类专属结构体并按生效匹配器编译：判定链只消费编译结果，
	// 展示走编译出的可读文本（未注册种类/脏数据回退为字段值拼接，保证仍有可读文本）。
	pattern := PatternFieldsText(r.Pattern)
	display := pattern
	if kind, ok := GetKind(r.ObjectKind); ok {
		if compiled, err := kind.CompilePattern(r.Pattern); err == nil {
			matcher := kind.MatcherOrDefault()
			if r.Matcher != "" {
				matcher = r.Matcher
			}
			pattern = EffectivePattern(matcher, compiled)
			display = compiled.Display
		} else {
			display = kind.displayPatternFallback(r.Pattern)
		}
	}
	return Policy{
		Id:             r.Id,
		Scope:          Scope{Type: r.ScopeType, Ref: r.ScopeRef},
		Kind:           r.ObjectKind,
		Matcher:        r.Matcher,
		Pattern:        pattern,
		PatternDisplay: display,
		Subjects:       subjects,
		Actions:        r.Actions,
		Effect:         r.Effect,
		Filter:         r.Filter,
		Disabled:       !r.Enabled(),
	}
}

// Validate 保存前自检。
//
// 授权策略是安全边界：一条写错的效果方向（把 deny 存成 allow）或一个未注册的匹配器
// （匹配恒不命中导致「配了等于没配」）都不会在运行时报错，只会静默改变授权面，
// 因此宁可存不进去。
//
// 拒绝原因一律走 PolicyError（MsgId + 插值参数）而不是拼死的中文串：配置页在英文界面下
// 弹中文拒绝，管理员既看不懂也定位不到字段。
func (r *PolicyRecord) Validate() error {
	_, err := r.validate()
	return err
}

// ValidateAndNormalize 保存前自检，并按种类 codec 规范化模式字段（就地回写）。
//
// 写入口统一走这里：语义相同但空字段/首尾空白不同的模式落到库里应是同一个键，
// 否则规则内去重与保存 diff 会把它们当成两条不同记录（多模式改写下同一模式可能重复落行）。
func (r *PolicyRecord) ValidateAndNormalize() error {
	r.ScopeRef = NormalizeScopeRef(r.ScopeRef)
	normalized, err := r.validate()
	if err != nil {
		return err
	}
	r.Pattern = normalized
	return nil
}

// validate 单条记录自检并返回规范化后的模式字段（Validate 只取错误，不回写调用方字段）。
func (r *PolicyRecord) validate() (PatternFields, error) {
	kind, err := validatePolicyScopeAndKind(r.ScopeType, r.ScopeRef, r.ObjectKind)
	if err != nil {
		return nil, err
	}
	normalized, err := validatePolicyPattern(kind, r.Matcher, r.Pattern)
	if err != nil {
		return nil, err
	}
	if err := r.validateRuleFields(kind); err != nil {
		return nil, err
	}
	return normalized, nil
}

// validatePolicyScopeAndKind 校验作用域类型/引用与对象种类的父子挂载关系。
func validatePolicyScopeAndKind(scopeType int8, scopeRef, objectKind string) (*ObjectKind, error) {
	if !consts.IsResourceType(scopeType) {
		return nil, invalidPolicy("scopeType", imsg.ErrPolicyScopeTypeInvalid, "scopeType", scopeType)
	}
	if scopeRef == "" {
		return nil, invalidPolicy("scopeRef", imsg.ErrPolicyScopeRequired)
	}
	kind, ok := GetKind(objectKind)
	if !ok {
		return nil, invalidPolicy("objectKind", imsg.ErrPolicyKindNotRegistered, "kind", objectKind)
	}
	parentMatched := false
	for _, parent := range kind.Parent {
		if parent == scopeType {
			parentMatched = true
			break
		}
	}
	if !parentMatched {
		return nil, invalidPolicy("scopeType", imsg.ErrPolicyKindParentMismatch, "kind", objectKind, "scopeType", scopeType)
	}
	return kind, nil
}

// validatePolicyPattern 校验单个对象名模式并返回种类 codec 规范化后的持久化字段。
//
// 结构化模式按种类 codec 解码/编译：未知字段、缺必填字段在此拒绝——存进去一条字段名拼错、
// 永远不命中的规则等于静默放大授权面。解码只做一次同时产出编译结果，校验与保存写库
// 共用这份结果，不会在「作用域 × 模式」展开时重复解码。
func validatePolicyPattern(kind *ObjectKind, matcherOverride string, fields PatternFields) (PatternFields, error) {
	if len(fields) == 0 {
		return nil, invalidPolicy("pattern", imsg.ErrPolicyPatternRequired)
	}
	codec := kind.patternCodec()
	value, err := codec.Decode(fields)
	if err != nil {
		return nil, err
	}
	compiled := codec.Compile(kind, value)
	if matcherOverride != "" && !MatcherRegistered(matcherOverride) {
		return nil, invalidPolicy("matcher", imsg.ErrPolicyMatcherNotRegistered, "matcher", matcherOverride)
	}
	// 生效匹配器由策略覆盖种类声明；校验必须用与判定同一份判定串（正则取原文、
	// 其余取归一化串），否则会接受一条判定时编不动的正则或误拒合法正则。
	matcher := Policy{Matcher: matcherOverride}.EffectiveMatcher(kind)
	effectivePattern := EffectivePattern(matcher, compiled)
	if effectivePattern == "" {
		return nil, invalidPolicy("pattern", imsg.ErrPolicyPatternRequired)
	}
	// 正则必须当场能编译——存进去一条编不动的模式等于让这条策略在判定链上静默不命中
	//（保存侧不报错，运行期也不会报错）。
	if matcher == MatchRegex {
		if err := ValidateRegexPattern(effectivePattern); err != nil {
			return nil, invalidPolicy("pattern", imsg.ErrPolicyPatternInvalidRegex, "pattern", compiled.Display, "error", err.Error())
		}
	}
	// 精确与前缀匹配器逐字符比较，模式里的 * 与 ? 只是普通字符：这种组合对任何真实对象名
	// 都不可能成立（表/列/集合名不含这两个字符），存进去是一条「配了却永不生效」的规则——
	// deny 形同虚设等于放大授权面，比保存报错贵得多。种类默认就是精确/前缀，因此只有把匹配器
	// 显式改成它们（或规则本由数据面按真实对象名写入）才会走到这里，报错即指明改哪两处。
	if (matcher == MatchExact || matcher == MatchPrefix) && strings.ContainsAny(effectivePattern, "*?") {
		return nil, invalidPolicy("matcher", imsg.ErrPolicyPatternWildcard, "matcher", matcher, "pattern", compiled.Display)
	}
	return codec.Encode(value), nil
}

// validateRuleFields 除作用域与模式之外的公共字段校验（动作/主体/效果/状态/谓词）。
func (r *PolicyRecord) validateRuleFields(kind *ObjectKind) error {
	if r.SubjectType == "" {
		return invalidPolicy("subjectType", imsg.ErrPolicySubjectTypeRequired)
	}
	// 主体类型白名单：只接受当前确实有主体解析实现的类型。
	// 存得进去但永远不命中（如无解析实现的类型）是比报错更贵的错——策略看着配了、实际不生效
	subjectType := SubjectType(r.SubjectType)
	switch subjectType {
	case SubjectAccount, SubjectTeam, SubjectRole:
	case SubjectAll:
		// 全员不需要 id 列表：带上 id 只会让人误以为限定了几个主体
		if len(r.SubjectIds) != 0 {
			return invalidPolicy("subjectIds", imsg.ErrPolicySubjectAllWithIds)
		}
	default:
		return invalidPolicy("subjectType", imsg.ErrPolicySubjectTypeUnsupported, "subjectType", r.SubjectType)
	}
	if subjectType != SubjectAll && len(r.SubjectIds) == 0 {
		return invalidPolicy("subjectIds", imsg.ErrPolicySubjectEmpty)
	}
	for _, id := range r.SubjectIds {
		if id == 0 {
			return invalidPolicy("subjectIds", imsg.ErrPolicySubjectIdZero)
		}
	}
	for _, action := range r.Actions {
		if !kind.Accepts(action) {
			return invalidPolicy("actions", imsg.ErrPolicyActionNotAccepted, "kind", r.ObjectKind, "action", action)
		}
	}
	switch r.Effect {
	case EffectAllow, EffectDeny:
	default:
		return invalidPolicy("effect", imsg.ErrPolicyEffectInvalid, "effect", r.Effect)
	}
	// 状态只接受三种已知取值：存一个认不出的值进来，配置页会显示一个空状态标签，
	// 而判定侧按「非禁用即启用」处理，两边读出的结论不一样（授权面静改变）。
	switch r.Status {
	case PolicyStatusEnabled, PolicyStatusDisabled, 0:
	default:
		return invalidPolicy("status", imsg.ErrPolicyStatusInvalid, "status", r.Status)
	}
	// 高频重建的对象没有稳定名字，allow 名单在下次重建即失效：这类种类只能靠父级/标签
	// 兜底，不允许配置对象级 allow（deny 仍可配，用来钉住某个已知名字）。
	if kind.Volatile && r.Effect == EffectAllow {
		return invalidPolicy("effect", imsg.ErrPolicyVolatileAllow, "kind", r.ObjectKind)
	}
	filter := strings.TrimSpace(r.Filter)
	switch kind.FilterMode {
	case "", FilterNone:
		if filter != "" {
			return invalidPolicy("filter", imsg.ErrPolicyFilterUnsupported, "kind", r.ObjectKind)
		}
	case FilterRequired:
		if filter == "" {
			return invalidPolicy("filter", imsg.ErrPolicyFilterRequired, "kind", r.ObjectKind)
		}
	}
	if filter != "" && r.Effect != EffectAllow {
		return invalidPolicy("filter", imsg.ErrPolicyFilterDeny)
	}
	return nil
}
