package api

import (
	"mayfly-go/internal/access/api/form"
	"mayfly-go/internal/access/application"
	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"strings"
	"time"

	"github.com/spf13/cast"
)

// AccessPolicy 对象级授权策略的配置入口。
//
// 只开给管理员：策略决定「谁能碰哪些表/子对象」，配置权本身就是最高权限。
// 在还没有独立的配置权限模型之前，用超管兜住比造一个可被授予的按钮码安全——
// 按钮码一旦被勾进某个角色，等于把改写授权面的能力交出去。
type AccessPolicy struct {
	policyApp application.PolicyRuleApp `inject:"T"`
	explainer application.Explainer     `inject:"T"`
}

func (a *AccessPolicy) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", a.List),
		req.NewGet("/kinds", a.Kinds),
		req.NewPost("/probe", a.Probe),
		req.NewPost("/explain", a.Explain),
		req.NewPost("", a.Save).Log(req.NewLogSaveI(imsg.LogPolicySave)),
		// 启停走独立接口（与仓内其它列表的启用/禁用同形）：状态不在规则表单里，
		// 拼在 Save 里会让「改个备注」顺带把禁用中的规则启用
		req.NewPut(":id/:status", a.ChangeStatus).Log(req.NewLogSaveI(imsg.LogPolicyChangeStatus)),
		req.NewDelete(":id", a.Delete).Log(req.NewLogSaveI(imsg.LogPolicyDelete)),
	}

	return req.NewConfs("/access-policies", reqs[:]...)
}

// KindVO 对象种类声明（配置页下拉数据源）
type KindVO struct {
	Key           string               `json:"key"`
	Actions       []entity.Action      `json:"actions"`
	Parent        []int8               `json:"parent"`
	DefaultEffect entity.DefaultEffect `json:"defaultEffect"`
	FilterMode    entity.FilterMode    `json:"filterMode"`
	// Matcher 默认名字匹配器：配置页据此提示对象名模式的语法（如正则）
	Matcher string `json:"matcher"`
	// QualifierSep 对象名的限定符分隔符（空表示不分层）：配置页展示「表.列」这类形态时要用
	QualifierSep string `json:"qualifierSep"`
	// Pattern 对象名模式的输入形态声明（见 PatternSpec）
	Pattern PatternSpecVO `json:"pattern"`
}

// PatternFieldVO 对象名模式的一项结构化字段声明（配置页据此渲染对应控件）。
type PatternFieldVO struct {
	// Key 字段键（持久化 JSON 的键，如 table / column / database / collection / regex）
	Key string `json:"key"`
	// Candidates 字段候选源键（空 = 自由输入）；取值来自已登记候选源
	Candidates string `json:"candidates"`
	// Wildcard 该字段允许通配模式（* / ?）
	Wildcard bool `json:"wildcard"`
}

// PatternSpecVO 对象名模式的结构化形态声明（单一真源在种类注册项，前端不再按种类 key 写分支）。
//
// 为什么必须在后端声明：新增一种子资源时，若「表选择 / 表→列级联 / 正则表达式」这类输入
// 形态写在前端，前端就持有一份种类枚举（第二真源），后端注册了新种类而前端不知道，
// 就会静默退化回通用输入框。字段 schema 随注册项走，前端只消费形态，不感知种类。
type PatternSpecVO struct {
	// Fields 模式的结构化字段（自顶向下，如 表 → 列）；空表示默认单字段 value 自由文本
	Fields []PatternFieldVO `json:"fields"`
	// Separator 多字段拼成可读对象名的分隔符（已按 QualifierSep 兜底，前端不需再推）
	Separator string `json:"separator"`
	// Syntax 该种类默认的匹配器标识（glob/regex/exact/prefix）：前端据此选提示文案
	Syntax string `json:"syntax"`
	// QuickAdd 常用取值的一键标签（命令形态即危险命令集，表形态即 * / t_*）
	QuickAdd []string `json:"quickAdd"`
	// Samples 试算样例：用户填完模式后可直接看到「这些真实名字会不会命中」
	Samples []string `json:"samples"`
	// MatcherLocked 该种类只有一种成立的匹配语义：配置页隐藏「匹配方式」并沿用种类默认
	MatcherLocked bool `json:"matcherLocked"`
}

// Kinds 已注册对象种类
// @router /api/access-policies/kinds [get]
func (a *AccessPolicy) Kinds(rc *req.Ctx) {
	requireAdmin(rc)
	kinds := entity.Kinds()
	vos := make([]*KindVO, 0, len(kinds))
	for _, kind := range kinds {
		vos = append(vos, toKindVO(kind))
	}
	rc.ResData = vos
}

// toKindVO 种类声明的出口视图：数组字段恒为数组。
//
// 种类可以声明「不限定动作」（Actions 为空表示接受任意动作）与「不限定父类型」，
// 这类声明的切片是 nil，序列化成 null；而前端按非空数组消费（actions.length /
// parent.includes），null 会让新增弹窗整片渲染失败。
func toKindVO(kind *entity.ObjectKind) *KindVO {
	actions := kind.Actions
	if actions == nil {
		actions = []entity.Action{}
	}
	parent := kind.Parent
	if parent == nil {
		parent = []int8{}
	}
	// 零值 FilterMode 语义等同 none（见 FilterNone 注释）：出口统一成显式取值，
	// 前端按 'none' / 'optional' / 'required' 三态消费，不让空串成为第四种形态。
	filterMode := kind.FilterMode
	if filterMode == "" {
		filterMode = entity.FilterNone
	}
	return &KindVO{
		Key:           kind.Key,
		Actions:       actions,
		Parent:        parent,
		DefaultEffect: kind.DefaultEffect,
		FilterMode:    filterMode,
		Matcher:       kind.MatcherOrDefault(),
		QualifierSep:  kind.QualifierSep,
		Pattern:       toPatternSpecVO(kind),
	}
}

// toPatternSpecVO 把种类声明的结构化形态出口化：数组字段恒为数组，与 KindVO 其它字段同一口径。
func toPatternSpecVO(kind *entity.ObjectKind) PatternSpecVO {
	fields := make([]PatternFieldVO, 0, len(kind.Pattern.Fields))
	if len(kind.Pattern.Fields) == 0 {
		// 未声明字段的种类走默认单字段 value codec：字段键同样下发，前端始终按字段 schema 渲染
		fields = append(fields, PatternFieldVO{Key: entity.PatternValueKey})
	} else {
		for _, field := range kind.Pattern.Fields {
			fields = append(fields, PatternFieldVO{Key: field.Key, Candidates: field.Candidates, Wildcard: field.Wildcard})
		}
	}
	return PatternSpecVO{
		Fields:        fields,
		Separator:     kind.Pattern.SeparatorOrDefault(kind.QualifierSep),
		Syntax:        kind.MatcherOrDefault(),
		QuickAdd:      nonNilStrings(kind.Pattern.QuickAdd),
		Samples:       nonNilStrings(kind.Pattern.Samples),
		MatcherLocked: kind.Pattern.MatcherLocked,
	}
}

// nonNilStrings 空切片统一序列化成 []：前端按非空数组消费，null 会让形态渲染整片报错
func nonNilStrings(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// List 按条件分页查询对象级授权规则
// @router /api/access-policies [get]
func (a *AccessPolicy) List(rc *req.Ctx) {
	requireAdmin(rc)
	// 条件实体自带 form tag（含内嵌的分页参数）：缺 tag 时 Gin 会静默退回字段名，
	// 条件绑不进来而接口照返 200，界面上的搜索框就成了摆设
	condition := rc.BindQuery[entity.PolicyQuery]()
	res, err := a.policyApp.ListRules(rc.MetaCtx, condition)
	biz.ErrIsNil(err)
	rc.ResData = &model.PageResult[*PolicyRuleVO]{Total: res.Total, PageNum: res.PageNum, PageSize: res.PageSize, List: toRuleVOs(res.List)}
}

// toRuleVOs 规则列表的出口转换：nil 规则直接跳过而不是吐一个 null 元素。
//
// 聚合层在组里没有任何记录时会返回 nil（历史脏行/并发删除），前端按 row.scopeRefs.length 消费，
// null 元素会让整张表渲染失败。
func toRuleVOs(rules []*entity.PolicyRule) []*PolicyRuleVO {
	vos := make([]*PolicyRuleVO, 0, len(rules))
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		vos = append(vos, toRuleVO(rule))
	}
	return vos
}

// PolicyRuleVO 配置面的一条规则：一条规则可挂多个资源节点并配置多个对象名模式，因此作用域与模式都是数组。
//
// 数组字段恒为数组（actions/subjectIds/scopeRefs/patterns）：库里 NULL 或空集时 Go 的 nil 切片
// 会序列化成 null，而前端按非空数组消费（row.actions.join）——一次渲染抛错整张表就空了。
// 空数组本就是合法语义（空 actions = 该种类下全部动作，空 subjectIds = 全员主体）。
type PolicyRuleVO struct {
	Id         uint64   `json:"id"`
	ScopeGroup string   `json:"scopeGroup"`
	ScopeType  int8     `json:"scopeType"`
	ScopeRefs  []string `json:"scopeRefs"`
	ObjectKind string   `json:"objectKind"`
	// Pattern 可读展示串：多个模式按顺序以逗号拼接（由结构化模式按种类 codec 格式化）
	Pattern string `json:"pattern"`
	// Patterns 结构化对象名模式列表（字段键由种类声明；编辑回填的唯一数据源）
	Patterns    []entity.PatternFields `json:"patterns"`
	Filter      string                 `json:"filter"`
	Matcher     string                 `json:"matcher"`
	SubjectType string                 `json:"subjectType"`
	SubjectIds  []uint64               `json:"subjectIds"`
	Actions     []entity.Action        `json:"actions"`
	Effect      entity.Effect          `json:"effect"`
	Remark      string                 `json:"remark"`
	// Status 启用/禁用（1/-1）。恒为显式取值：写入侧由 NormalizePolicyStatus 兜掉零值，
	// 前端 EnumTag 才能按值匹配到文案（零值匹配不到会渲染成一个红叉）
	Status     int8       `json:"status"`
	CreateTime *time.Time `json:"createTime"`
	Creator    string     `json:"creator"`
}

func toRuleVO(rule *entity.PolicyRule) *PolicyRuleVO {
	if rule == nil {
		return nil
	}
	refs := rule.ScopeRefs
	if refs == nil {
		refs = []string{}
	}
	actions := rule.Actions
	if actions == nil {
		actions = []entity.Action{}
	}
	subjectIds := rule.SubjectIds
	if subjectIds == nil {
		subjectIds = []uint64{}
	}
	patterns := rule.PatternSet()
	if patterns == nil {
		patterns = []entity.PatternFields{}
	}
	displays := make([]string, 0, len(patterns))
	for _, fields := range patterns {
		displays = append(displays, entity.DisplayPattern(rule.ObjectKind, fields))
	}
	return &PolicyRuleVO{
		Id:          rule.Id,
		ScopeGroup:  rule.ScopeGroup,
		ScopeType:   rule.ScopeType,
		ScopeRefs:   refs,
		ObjectKind:  rule.ObjectKind,
		Pattern:     strings.Join(displays, ", "),
		Patterns:    patterns,
		Filter:      rule.Filter,
		Matcher:     rule.Matcher,
		SubjectType: rule.SubjectType,
		SubjectIds:  subjectIds,
		Actions:     actions,
		Effect:      rule.Effect,
		Remark:      rule.Remark,
		Status:      entity.NormalizePolicyStatus(rule.Status),
		CreateTime:  rule.CreateTime,
		Creator:     rule.Creator,
	}
}

// Save 新增或修改一条规则（可挂多个作用域）
// @router /api/access-policies [post]
func (a *AccessPolicy) Save(rc *req.Ctx) {
	requireAdmin(rc)
	save := rc.BindJson[form.PolicySave]()
	// 宽容类型的宽容只在解码侧：这里显式落到实体的强类型字段，不依赖拷贝器的隐式转换。
	patterns := make([]entity.PatternFields, 0, len(save.Patterns))
	for _, pattern := range save.Patterns {
		patterns = append(patterns, pattern.Clone())
	}
	rule := &entity.PolicyRule{
		Id:          uint64(save.Id),
		ScopeType:   save.ScopeType,
		ScopeRefs:   save.ScopeRefs,
		ObjectKind:  save.ObjectKind,
		Patterns:    patterns,
		Matcher:     save.Matcher,
		SubjectType: save.SubjectType,
		SubjectIds:  []uint64(save.SubjectIds),
		Actions:     save.Actions,
		Effect:      save.Effect,
		Remark:      save.Remark,
		Filter:      save.Filter,
	}
	biz.ErrIsNil(a.policyApp.SaveRule(rc.MetaCtx, rule))
	// 返回代表行 id：新增多模式一次只需一条规则一个请求，前端在部分失败后重试时
	// 用已返回的 id 更新已创建的规则，避免重复插入。
	rc.ResData = rule.Id
}

// Delete 删除一条规则（含它挂的全部作用域）
// @router /api/access-policies/:id [delete]
func (a *AccessPolicy) Delete(rc *req.Ctx) {
	requireAdmin(rc)
	biz.ErrIsNil(a.policyApp.DeleteRule(rc.MetaCtx, cast.ToUint64(rc.PathParam("id"))))
}

// ChangeStatus 启用/禁用一条规则（整组生效）
// @router /api/access-policies/:id/:status [put]
func (a *AccessPolicy) ChangeStatus(rc *req.Ctx) {
	requireAdmin(rc)
	id := cast.ToUint64(rc.PathParam("id"))
	// 取值合法性在应用层判（那里也是唯一写状态的地方）：这里再校一遍就是第二个真源，
	// 加一种状态时两处会不同步地报错
	status := int8(rc.PathParamInt("status"))
	rc.ReqParam = collx.Kvs("id", id, "status", status)
	biz.ErrIsNil(a.policyApp.ChangeRuleStatus(rc.MetaCtx, id, status))
}

// Probe 试算对象名模式会命中哪些对象名（配置页的命中预览与正则试算）
// @router /api/access-policies/probe [post]
func (a *AccessPolicy) Probe(rc *req.Ctx) {
	// 与策略配置同门槛（超管）：它能枚举「某个库有哪些表/列会被某条模式命中」，
	// 等于一张保护面清单，不能对任意登录账号开放。
	requireAdmin(rc)
	probe := rc.BindJson[form.PolicyProbe]()
	res, err := a.policyApp.MatchProbe(rc.MetaCtx, probe.ObjectKind, probe.Matcher, probe.Patterns, probe.Names)
	biz.ErrIsNil(err)
	rc.ResData = toProbeVO(res)
}

type PatternProbeVO struct {
	Matcher  string         `json:"matcher"`
	Names    []string       `json:"names"`
	Patterns []PatternHitVO `json:"patterns"`
}

type PatternHitVO struct {
	// Pattern 可读展示串
	Pattern string `json:"pattern"`
	// PatternFields 结构化字段原样回显（前端按稳定序列化值对齐试算结果）
	PatternFields entity.PatternFields `json:"patternFields"`
	// Error 该条模式不可用（字段缺失 / 正则无法编译）：逐条回而不整体报错，界面才能把红标落在写错的那一项
	Error string `json:"error"`
	Hits  []bool `json:"hits"`
	Count int    `json:"count"`
}

// toProbeVO 试算出口：数组字段恒为数组（前端按下标对齐渲染，null 直接报错）
func toProbeVO(res *entity.PatternProbeResult) *PatternProbeVO {
	vo := &PatternProbeVO{
		Matcher:  res.Matcher,
		Names:    nonNilStrings(res.Names),
		Patterns: make([]PatternHitVO, 0, len(res.Patterns)),
	}
	for _, probe := range res.Patterns {
		vo.Patterns = append(vo.Patterns, PatternHitVO{
			Pattern:       probe.Pattern,
			PatternFields: probe.Fields.Clone(),
			Error:         probe.Error,
			Hits:          nonNilBools(probe.Hits),
			Count:         probe.Count,
		})
	}
	return vo
}

func nonNilBools(items []bool) []bool {
	if items == nil {
		return []bool{}
	}
	return items
}

// Explain 为什么是这个结论（诊断面）
// @router /api/access-policies/explain [post]
func (a *AccessPolicy) Explain(rc *req.Ctx) {
	// 解释结果会列出候选策略的 id/模式与资源树拒绝文案，等于一张「保护面清单」，
	// 必须与策略配置同门槛（超管），否则任何登录账号都能拿它探测保护名单。
	requireAdmin(rc)
	explainForm := rc.BindJson[form.PolicyExplain]()
	biz.IsTrueI(rc.MetaCtx, explainForm.ScopeRef != "" || len(explainForm.ScopePaths) > 0, imsg.ErrExplainScopeRequired)

	res, err := a.explainer.Explain(rc.MetaCtx, uint64(explainForm.AccountId), entity.Object{
		Scope: entity.Scope{
			Type:  explainForm.ScopeType,
			Ref:   explainForm.ScopeRef,
			Paths: explainForm.ScopePaths,
		},
		Kind:   explainForm.ObjectKind,
		Name:   explainForm.Name,
		Action: entity.Action(explainForm.Action),
	})
	biz.ErrIsNil(err)
	rc.ResData = toExplainVO(res)
}

// ExplainVO 判定解释的响应体。
type ExplainVO struct {
	Allowed     bool          `json:"allowed"`
	Reason      entity.Reason `json:"reason"`
	PolicyId    uint64        `json:"policyId"`
	Specificity int           `json:"specificity"`
	Detail      string        `json:"detail"`
	// ScopeError 资源树回退给出的原始错误文案（仅 scope-deny 时非空）
	ScopeError string        `json:"scopeError"`
	Subjects   []SubjectVO   `json:"subjects"`
	Candidates int           `json:"candidates"`
	AllowList  bool          `json:"allowList"`
	Hits       []PolicyHitVO `json:"hits"`
}

type SubjectVO struct {
	Type entity.SubjectType `json:"type"`
	Id   uint64             `json:"id"`
}

type PolicyHitVO struct {
	PolicyId    uint64        `json:"policyId"`
	Effect      entity.Effect `json:"effect"`
	Pattern     string        `json:"pattern"`
	Matcher     string        `json:"matcher"`
	ScopeType   int8          `json:"scopeType"`
	ScopeRef    string        `json:"scopeRef"`
	Specificity int           `json:"specificity"`
	Matched     bool          `json:"matched"`
	Why         string        `json:"why"`
	Decisive    bool          `json:"decisive"`
	// Disabled 该策略当前处于禁用态：诊断面要把它显式回显（而不是只靠 why 文案），
	// 否则运维看到的是「没命中」，看不出「命中了但这条规则被关着」
	Disabled bool `json:"disabled"`
}

func toExplainVO(res *application.ExplainResult) *ExplainVO {
	vo := &ExplainVO{
		Allowed:     res.Verdict.Allowed,
		Reason:      res.Verdict.Reason,
		PolicyId:    res.Verdict.PolicyId,
		Specificity: res.Verdict.Specificity,
		Detail:      res.Verdict.Detail,
		Candidates:  res.Candidates,
		AllowList:   res.AllowList,
		Subjects:    make([]SubjectVO, 0, len(res.Subjects)),
		Hits:        make([]PolicyHitVO, 0, len(res.Hits)),
	}
	if res.Verdict.Cause != nil {
		vo.ScopeError = res.Verdict.Cause.Error()
	}
	for _, subject := range res.Subjects {
		vo.Subjects = append(vo.Subjects, SubjectVO{Type: subject.Type, Id: subject.Id})
	}
	for _, hit := range res.Hits {
		vo.Hits = append(vo.Hits, PolicyHitVO{
			PolicyId:    hit.PolicyId,
			Effect:      hit.Effect,
			Pattern:     hit.Pattern,
			Matcher:     hit.Matcher,
			ScopeType:   hit.ScopeType,
			ScopeRef:    hit.ScopeRef,
			Specificity: hit.Specificity,
			Matched:     hit.Matched,
			Why:         hit.Why,
			Decisive:    hit.Decisive,
			Disabled:    hit.Disabled,
		})
	}
	return vo
}

// requireAdmin 策略配置的超管门槛。
//
// 与 db 脱敏配置同形（handler 内 requireAdmin）：这类开关的性质是「改授权面」，
// 用角色按钮码授予等于把安全边界交给一次误勾选。
func requireAdmin(rc *req.Ctx) {
	la := rc.GetLoginAccount()
	biz.IsTrueI(rc.MetaCtx, la != nil && la.Id == consts.AdminId, imsg.ErrPolicyAdminOnly)
}
