import {
    fieldOf,
    isNodeEmpty,
    operatorOf,
    scenarioOf,
    segmentOf,
    SEVERITY_FORBIDDEN,
    SEVERITY_LABEL_KEYS,
    SEVERITY_REQUIRED,
    type CheckConfig,
    type CustomCondition,
    type Decision,
    type PolicyCheck,
    type PolicyField,
    type PolicySchema,
    type PolicyScenario,
    type PolicySimulateInput,
    type RuleNode,
    type Severity,
    type TriggerPolicy,
} from './policyModel';

// ── 自然语句派生 ─────────────────────────────────────────────────

export type Translate = (key: string, params?: Record<string, unknown>) => string;

/** 把条件树翻成人话片段，如「语句类型 属于 [更新, 删除]」 */
export function describeNode(node: RuleNode | null | undefined, scenario: PolicyScenario | null, translate: Translate): string {
    if (!node || isNodeEmpty(node)) return '';
    if (node.kind === 'segment') {
        // 条件组名称是管理员自拟的展示文本，不是 i18n key，原样展示即可
        const segment = segmentOf(scenario, node.ref);
        return `〔${segment ? segment.name : `${node.ref}？`}〕`;
    }
    if (node.kind === 'group') {
        // 分组只负责用自己的连接词拼子句，不加书名号：
        // 书名号统一由最外层包裹，否则嵌套两层就渲染成「「…」」，多条件时整句读不通
        const parts = (node.items ?? [])
            .map((item) => {
                const text = describeNode(item, scenario, translate);
                // 含多个子句的嵌套分组必须加括号：子组的「且」并入父组的「或」列表而不加标记，
                // 读出来的语义会与真实求值不一致
                if (!text || item.kind !== 'group' || (item.items?.length ?? 0) < 2) return text;
                return `（${text}）`;
            })
            .filter(Boolean);
        if (parts.length === 0) return '';
        // 「均不满足」分组的语义是取反，句面必须把它说出来：只拼子句会把「不满足 X」读成「满足 X」，
        // 规则解读、列表悬停摘要与策略变更历史就会与真实判定相反
        if (node.logic === 'none') return translate('flow.policy.noneGroup', { conditions: parts.join(translate('flow.policy.joinAnd')) });
        if (parts.length === 1) return parts[0];
        return parts.join(translate(node.logic === 'any' ? 'flow.policy.joinOr' : 'flow.policy.joinAnd'));
    }

    const field = fieldOf(scenario, node.field);
    const operator = operatorOf(field, node.op);
    if (!field || !operator) return '';
    return `${translateOr(translate, field.titleKey, field.key)} ${translateOr(translate, operator.labelKey, operator.name)} ${describeValue(node.value, field, translate)}`;
}

/** 文案缺失时回退原始取值：后端新增枚举值/场景不应让界面出现裸 i18n key */
function translateOr(translate: Translate, key: string, fallback: string): string {
    const text = translate(key);
    return text === key ? fallback : text;
}

function describeValue(value: unknown, field: PolicyField, translate: Translate): string {
    const labelOfOption = (raw: unknown) => translateOr(translate, `flow.option.${field.key}.${String(raw)}`, String(raw));
    if (value === undefined || value === null || value === '') return '';
    if (Array.isArray(value)) {
        if (value.length === 2 && field.ops.some((op) => op.name === 'between') && !Array.isArray(value[0])) {
            return `${String(value[0])} ~ ${String(value[1])}`;
        }
        return `[${value.map((item) => labelOfOption(item)).join(', ')}]`;
    }
    if (typeof value === 'boolean') return translate(value ? 'common.yes' : 'common.no');
    if (field.type === 'enum' || field.options?.length) return labelOfOption(value);
    return String(value);
}

/** 检查项配置的一句话描述：参数必须带上，否则「指定语句类型需处置」看不出管的是哪几种语句 */
function checkRuleText(config: CheckConfig, schema: PolicySchema | null, translate: Translate): string {
    const scenario = scenarioOf(schema, config.bizType);
    const check = scenario?.checks.find((item) => item.key === config.key);
    const title = check ? translate(check.titleKey) : config.key;
    const params = Object.entries(config.params ?? {})
        .map(([key, value]) => `${key}=${Array.isArray(value) ? value.join(',') : String(value)}`)
        .join(', ');
    return `${title}${params ? ` (${params})` : ''} → ${translate(SEVERITY_LABEL_KEYS[config.severity])}`;
}

/** 自定义条件的一句话描述。摘要与变更差异共用：两处各写一遍就会出现「列表看到的」与「时间线记下的」不一致 */
function customRuleText(custom: CustomCondition, schema: PolicySchema | null, translate: Translate): string {
    const scenario = scenarioOf(schema, custom.bizType);
    const when = describeNode(custom.when, scenario, translate);
    const unless = describeNode(custom.unless, scenario, translate);
    const parts: string[] = [];
    if (when) parts.push(`${translate('flow.policy.when')} 「${when}」 → ${translate(SEVERITY_LABEL_KEYS[custom.severity])}`);
    if (unless) parts.push(`${translate('flow.policy.unless')} 「${unless}」 → ${translate('flow.policy.exempted')}`);
    return parts.join(' ');
}

/** 整份策略的一句话摘要，用于编辑页实时回显与列表页 tooltip */
export function describePolicy(policy: TriggerPolicy, schema: PolicySchema | null, translate: Translate, bizType?: string): string[] {
    const lines: string[] = [];
    const belongs = (item: string) => !bizType || item === bizType;
    for (const config of policy.checks ?? []) {
        if (!belongs(config.bizType)) continue;
        // 后端只把出现在策略里的检查项视为已配置，所以这里必须跳过未登记的项
        if (!scenarioOf(schema, config.bizType)?.checks.some((item) => item.key === config.key)) continue;
        lines.push(checkRuleText(config, schema, translate));
    }
    for (const custom of policy.customs ?? []) {
        if (!belongs(custom.bizType)) continue;
        const text = customRuleText(custom, schema, translate);
        if (text) lines.push(text);
    }
    if (lines.length === 0) {
        lines.push(`${translate('flow.policy.noRule')} → ${translate(SEVERITY_LABEL_KEYS[policy.defaultSeverity])}`);
    }
    return lines;
}

/** 策略变更差异的一行 */
export interface PolicyDiffLine {
    kind: 'added' | 'removed' | 'changed';
    text: string;
}

/** 把策略摊成「规则标识 -> 规则描述」，描述里带上处置级别，diff 才能同时反映开关与级别变化 */
function ruleMapOf(policy: TriggerPolicy | null | undefined, schema: PolicySchema | null, translate: Translate): Map<string, string> {
    const rules = new Map<string, string>();
    if (!policy) return rules;

    for (const config of policy.checks ?? []) {
        rules.set(`check:${config.bizType}:${config.key}`, checkRuleText(config, schema, translate));
    }

    for (const custom of policy.customs ?? []) {
        const text = customRuleText(custom, schema, translate);
        if (text) rules.set(`custom:${custom.bizType}`, text);
    }

    rules.set('defaultSeverity', `${translate('flow.policy.defaultSeverity')} → ${translate(SEVERITY_LABEL_KEYS[policy.defaultSeverity])}`);
    return rules;
}

/** 逐条对比前后两份策略，只输出真正变化的行。
 *
 * 未变动的规则不进时间线：一份配了十条规则的流程改了一个级别，
 * 时间线若把十条都列出来，改动本身反而被淹没在里面
 */
export function diffPolicy(
    before: TriggerPolicy | null | undefined,
    after: TriggerPolicy | null | undefined,
    schema: PolicySchema | null,
    translate: Translate
): PolicyDiffLine[] {
    const previous = ruleMapOf(before, schema, translate);
    const current = ruleMapOf(after, schema, translate);
    const lines: PolicyDiffLine[] = [];

    for (const [key, text] of current) {
        const old = previous.get(key);
        if (old === undefined) lines.push({ kind: 'added', text });
        else if (old !== text) lines.push({ kind: 'changed', text: `${old} ⇒ ${text}` });
    }
    for (const [key, text] of previous) {
        if (!current.has(key)) lines.push({ kind: 'removed', text });
    }
    return lines;
}

/** 列表页摘要徽标：场景 + 该场景下最严的处置级别。只需策略本身，无需下发 schema */
export function policySummary(policy: TriggerPolicy | null | undefined): { bizType: string; severity: Severity }[] {
    if (!policy) return [];
    const byScenario = new Map<string, Severity>();
    const raise = (bizType: string, severity: Severity) => {
        const current = byScenario.get(bizType);
        if (current === undefined || severity > current) byScenario.set(bizType, severity);
    };
    for (const config of policy.checks ?? []) raise(config.bizType, config.severity);
    for (const custom of policy.customs ?? []) {
        if (!isNodeEmpty(custom.when)) raise(custom.bizType, custom.severity);
    }
    if (byScenario.size === 0) raise('*', policy.defaultSeverity);
    return [...byScenario.entries()].map(([bizType, severity]) => ({ bizType, severity }));
}

/** 试算结论的展示级别 */
export function decisionSeverityLabel(decision: Decision, translate: Translate): string {
    return translate(SEVERITY_LABEL_KEYS[decision.severity]);
}

/** 结论是否要求提工单：与后端 Decision.RequiresApproval 同口径 */
export function decisionRequiresApproval(decision: Decision | null): boolean {
    return decision?.severity === SEVERITY_REQUIRED;
}

export function decisionIsForbidden(decision: Decision | null): boolean {
    return decision?.severity === SEVERITY_FORBIDDEN;
}

/** 试算必填项是否都已填写 */
export function simulateReady(inputs: PolicySimulateInput[] | undefined, raw: Record<string, string>): boolean {
    return (inputs ?? []).every((input) => !input.required || String(raw[input.key] ?? '').trim() !== '');
}

/** 场景名：与编辑器展示同名，避免出现第二套叫法 */
function bizTypeLabel(bizType: string, t: Translate): string {
    const key = `flow.bizTypeName.${bizType}`;
    const label = t(key);
    return label === key ? bizType : label;
}

/**
 * 把问题的机器定位路径翻成人能读懂的位置。
 *
 * PolicyIssue.source 必须保持机器可读（checks[no_where@db_sql_exec_flow].params.min），
 * 它要把问题定位回具体控件；但直接把它显示出来等于将后端字段路径丢给管理员看
 */
export function labelIssueSource(source: string, schema: PolicySchema | null, t: Translate): string {
    if (source === 'defaultSeverity') {
        return t('flow.policy.field.defaultSeverity');
    }
    const head = /^(checks|customs)\[([^\]]+)\](.*)$/.exec(source);
    if (!head) {
        return source;
    }
    const [, kind, inner, rest] = head;
    const [name, bizType = name] = inner.includes('@') ? inner.split('@') : [inner, inner];
    const scenario = scenarioOf(schema, kind === 'checks' ? bizType : name);
    const check = kind === 'checks' ? scenario?.checks.find((item) => item.key === name) : undefined;
    const labels = [bizTypeLabel(kind === 'checks' ? bizType : name, t)];
    labels.push(check ? t(check.titleKey) : kind === 'customs' ? t('flow.policy.field.customRule') : name);
    const tail = rest.replace(/^\./, '');
    if (tail) {
        labels.push(tailLabel(tail, t, check));
    }
    return labels.filter(Boolean).join(' · ');
}

function tailLabel(tail: string, t: Translate, check?: PolicyCheck): string {
    // 按段翻：定位路径可以任意嵌套（when.items[0].value、items[2].op…），
    // 逐段处理才能不管深浅都给成人话，也不会出现「翻了一半仍露出后端字段名」
    const known: Record<string, string> = {
        severity: 'flow.policy.field.severity',
        when: 'flow.policy.field.when',
        unless: 'flow.policy.field.unless',
        op: 'flow.policy.field.op',
        value: 'flow.policy.field.value',
        field: 'flow.policy.field.field',
    };
    const labels: string[] = [];
    const tokens = tail.split(/[.\]]+/).filter(Boolean);
    for (let i = 0; i < tokens.length; i++) {
        const token = tokens[i];
        const item = /^items\[(\d+)$/.exec(token);
        if (item) {
            labels.push(t('flow.policy.field.item', { index: Number(item[1]) + 1 }));
            continue;
        }
        if (token === 'params') {
            const name = tokens[++i];
            const declared = check?.params?.find((param) => param.key === name);
            labels.push(t('flow.policy.field.param', { name: declared ? t(declared.titleKey) : name }));
            continue;
        }
        // 未知段原样保留：宁可露一个字段名，也不要把「是哪一条」的信息弄丢
        labels.push(known[token] ? t(known[token]) : token);
    }
    return labels.join(' · ');
}
