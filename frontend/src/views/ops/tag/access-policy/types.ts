// 对象级授权策略（超管配置面）的类型契约：字段与后端 form/VO 的 json tag 一一对应

/** 对象名模式的结构化字段表（持久化 JSON 的对象形态，键集合由种类 PatternSpec.fields 声明） */
export type PatternFields = Record<string, string>;

export interface AccessPolicy {
    id: number;
    /** 作用域分组：同一次勾选生成的多行共享同一分组，列表已按它聚合成一条规则 */
    scopeGroup?: string;
    scopeType: number;
    /** 规则挂载的资源节点集合（目录 / 具体资源 / 子资源任意层级），至少一个 */
    scopeRefs: string[];
    objectKind: string;
    /** 可读展示串（后端按种类 codec 生成，多个模式以逗号拼接；仅用于展示） */
    pattern: string;
    /** 结构化模式列表：一条规则可配置多个模式，编辑回填与保存的唯一数据源 */
    patterns: PatternFields[];
    matcher?: string;
    /** 行级谓词：仅 filterMode != 'none' 的对象种类可配置 */
    filter?: string;
    subjectType: 'account' | 'team' | 'role' | 'all';
    subjectIds: number[];
    actions: string[];
    effect: 'allow' | 'deny';
    remark?: string;
    /** 启用/禁用（1/-1，见 POLICY_STATUS）：禁用即完全不参与裁决，但配置留着 */
    status: number;
}

export interface AccessPolicyForm {
    id?: number;
    scopeType: number;
    /** 可勾选多个资源节点；保存时按节点展开成同组的多行，编辑与删除都以整组为单位 */
    scopeRefs: string[];
    objectKind: string;
    /**
     * 对象名模式列表：每项是一份结构化字段表（JSON 对象），多个模式同属一条规则（任一命中即生效）。
     */
    patterns: PatternFields[];
    subjectType: string;
    subjectIds: number[];
    actions: string[];
    effect: string;
    remark?: string;
    /** 以下两项按库里的值原样回传（见 AccessPolicySave 的注释） */
    matcher?: string;
    filter?: string;
}

/** 保存体：与后端 form.PolicySave 一一对应（一条规则多个结构化模式，一次请求整组保存） */
export interface AccessPolicySave {
    /** 组代表行 id：传了就是改整条规则，不传就是新建 */
    id?: number;
    scopeType: number;
    scopeRefs: string[];
    objectKind: string;
    patterns: PatternFields[];
    /**
     * 名字匹配器：不传表示用对象种类声明的默认匹配器。
     *
     * 编辑必须原样带上：保存侧是 `Select("*")` 全字段更新，没带的字段会被写成空串，
     * 一条显式声明 regex 的规则改完其它字段后静默退回种类默认匹配器（授权面静默改变）。
     */
    matcher?: string;
    filter?: string;
    subjectType: string;
    subjectIds: number[];
    actions: string[];
    effect: string;
    remark?: string;
}

export interface AccessKind {
    key: string;
    actions: string[];
    parent: number[];
    defaultEffect: string;
    /** none：不接受行级谓词；optional：可选；required：必填 */
    filterMode: 'none' | 'optional' | 'required';
    /** 默认名字匹配器（exact/prefix/glob/regex）：配置页据此提示对象名模式的语法 */
    matcher?: string;
    /** 对象名的限定符分隔符（空表示不分层） */
    qualifierSep?: string;
    /** 对象名模式的输入形态声明（单一真源在后端注册表，前端不按种类 key 分支） */
    pattern?: PatternSpec;
}

/** 对象名模式的一项字段声明（对应后端 api.PatternFieldVO） */
export interface PatternField {
    /** 持久化 JSON 的字段键（table / column / database / collection / regex / value …） */
    key: string;
    /** 候选源键（空 = 自由输入）；未知源键退化为手输 */
    candidates: string;
    /** 是否允许通配值（* / ?） */
    wildcard: boolean;
}

/** 对象名模式的结构化形态声明（对应后端 api.PatternSpecVO） */
export interface PatternSpec {
    /** 模式字段链（自顶向下，如 表 → 列）；后端对未声明种类下默认 value 字段 */
    fields: PatternField[];
    /** 拼接多层字段的分隔符（后端已按限定符兜底） */
    separator?: string;
    /** 该种类的默认匹配器标识：据此选提示文案 */
    syntax?: string;
    /** 一键填入的常用取值 */
    quickAdd?: string[];
    /** 试算样例（无候选清单时用它实时演示命中与误伤） */
    samples?: string[];
    /** 只有一种成立的匹配语义：隐藏「匹配方式」并沿用种类默认 */
    matcherLocked?: boolean;
}

/** 模式试算请求（对应后端 form.PolicyProbe） */
export interface AccessProbeForm {
    objectKind: string;
    matcher?: string;
    patterns: PatternFields[];
    names: string[];
}

/** 一条模式的试算结果（对应后端 api.PatternHitVO） */
export interface AccessProbePattern {
    /** 可读展示串（按种类 codec 生成） */
    pattern: string;
    /** 结构化字段回显：前端按稳定键对齐结果，不依赖展示串拼接顺序 */
    patternFields: PatternFields;
    /** 该模式不可用（正则无法编译）：逐条回而不整体报错 */
    error?: string;
    hits: boolean[];
    count: number;
}

export interface AccessProbeResult {
    matcher: string;
    names: string[];
    patterns: AccessProbePattern[];
}

/** 列表查询条件：字段名与后端 PolicyQuery 的 form tag 一一对应，不填即不过滤 */
export interface AccessPolicyQuery {
    scopeType?: number;
    scopeRef?: string;
    objectKind?: string;
    effect?: string;
    subjectType?: string;
    /** 启用状态：不填即不限（取 1/-1，零值在后端就是「没选」） */
    status?: number;
    /** 按对象名模式或备注模糊匹配 */
    keyword?: string;
    pageNum?: number;
    pageSize?: number;
}

/** 判定解释请求：字段名与后端 form.PolicyExplain 的 json tag 一一对应 */
export interface AccessExplainForm {
    /** 0 = 无登录账号（系统任务）：以全员主体（all）参与策略裁决，未命中策略时回落资源树 */
    accountId: number;
    scopeType: number;
    scopeRef?: string;
    scopePaths?: string[];
    /** 留空表示解释「资源本体」（作用域可达性），与真实判定里种类为空的语义一致 */
    objectKind?: string;
    name?: string;
    action: string;
}

export interface AccessExplainSubject {
    type: string;
    id: number;
}

/** 一条候选策略及其落选/命中原因（why 由后端按判定阶段给出） */
export interface AccessExplainHit {
    policyId: number;
    effect: string;
    pattern: string;
    matcher: string;
    scopeType: number;
    scopeRef: string;
    specificity: number;
    matched: boolean;
    why: string;
    decisive: boolean;
    /** 该策略当前处于禁用态：诊断面要把它与「配了但没命中」区分开 */
    disabled: boolean;
}

export interface AccessExplainResult {
    allowed: boolean;
    reason: string;
    policyId: number;
    specificity: number;
    detail: string;
    /** 资源树回退给出的原始拒绝文案（仅作用域拒绝时非空） */
    scopeError: string;
    subjects: AccessExplainSubject[];
    candidates: number;
    allowList: boolean;
    hits: AccessExplainHit[];
}

/** 判定诊断弹窗打开时的初始条件：带出列表搜索栏已选的项，免二次选择 */
export interface AccessExplainSeed {
    scopeType?: number;
    scopeRef?: string;
    objectKind?: string;
}
