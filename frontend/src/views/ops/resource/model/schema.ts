/**
 * 资源 schema 编译层：TypeDesc → AutoForm 字段（编辑抽屉）+ 列表列描述
 *
 * 内置属性与自定义属性走同一套编译：后端 SchemaField 已携带 rawLabel/control/when/group/
 * listVisible/searchable/children/itemType 等元数据，这里只做「后端字段 → AutoFormItem」与
 * 「字段 key ↔ 表单值路径」映射，不出现任何具体资源类型分支（开闭原则）。
 *
 * 嵌套能力：object 字段值为对象、array 字段值为数组，二者由共享控件递归渲染（见 NestedFieldsForm），
 * 子字段定义来自 field.children，因此支持任意层级的对象/列表嵌套而不需要改动编译层。
 */
import type { AutoFormItem } from '@/components/auto-form/types';
import { i18n } from '@/i18n';
import { variantIconOf } from './variantIcon';
import type { ResourceSchemaField, ResourceTypeDesc, ResourceVO } from '../types';

/** 规则失败提示：显式 message 优先（i18n key 或原文），否则使用默认 key。
 * 返回求值函数延迟翻译（async-validator 支持函数 message），语言切换后校验时取最新文案 */
const ruleMessage = (message: string | undefined, defaultKey: string) => (): string => i18n.global.t(message ?? defaultKey);

/** 字段值来源：公共列 / 内置 extra / 自定义 extra.custom / 敏感值 secret */
export type ResourceFieldSource = 'common' | 'extra' | 'custom' | 'secret';

export interface CompiledField {
    /** 表单扁平字段名（AutoForm 只认顶层 prop，嵌套值经映射层读写） */
    prop: string;
    source: ResourceFieldSource;
    /** 业务键（extra key / custom key / 公共列名） */
    key: string;
    field: ResourceSchemaField;
    item: AutoFormItem;
}

export interface CompiledResourceSchema {
    fields: CompiledField[];
    items: AutoFormItem[];
    /** 列表可见列（schema 字段中 listVisible 的） */
    listFields: CompiledField[];
    /** 可检索字段（除 host 外的 searchable 字段，用于筛选条） */
    searchableFields: CompiledField[];
}

/** 分组展示顺序（未知分组排在后面） */
const GROUP_ORDER = ['endpoint', 'conn', 'tls', 'ssh', 'proxy', 'terminal', 'custom'];

export const groupWeight = (group: string) => {
    const idx = GROUP_ORDER.indexOf(group);
    return idx === -1 ? GROUP_ORDER.length : idx;
};

/** 字段所属展示分组：自定义属性（rawLabel）统一归 custom，其余吃后端 group，缺省 other */
export function groupOfField(field: ResourceSchemaField): string {
    return field.rawLabel ? 'custom' : field.group || 'other';
}

/** 分组标题 i18n key（与编辑表单分组同源键；消费方缺键时自行回退） */
export function groupLabelKey(group: string): string {
    return `resource.group.${group}`;
}

/**
 * 分组内字段展示权重：子类型排首位，其余保持后端声明顺序。
 *
 * 为什么只排表单而不改后端下发顺序：列属性（host/port/variant/隧道）的 `ColumnFieldWhen` 与各内置
 * 属性的 `Variants` 都以 variant 为条件，先定子类型再填同组其余字段才是因果顺序；而后端 Fields 顺序
 * 同时是列表列序与筛选条字段序的真源，在那里改会把表现层偏好写进数据契约。
 */
const groupFieldWeight = (field: ResourceSchemaField): number => (field.prop === 'variant' ? 0 : 1);

/** 分组内展示顺序（稳定排序：同权重字段保持原相对次序） */
export function orderGroupFields<T extends { field: ResourceSchemaField }>(fields: T[]): T[] {
    return [...fields].sort((a, b) => groupFieldWeight(a.field) - groupFieldWeight(b.field));
}

/**
 * 端点列属性的展示宽度（24 栅格制）：子类型与端口都是短值，不该与主机地址平分整行。
 *
 * 主机地址不吃定值，而是补满同一行剩余空间（见 `applyColumnSpans`）：有端口时
 * `子类型(6) + 主机地址(12) + 端口(6) = 24` 正好一行；无端口时（redis/mongo 这类把端口
 * 写进地址列的类型）主机地址自然撑到 18/24，不会留出一段无意义空白。
 */
const COLUMN_SPAN: Record<string, number> = { variant: 6, port: 6, sshTunnelMachineCode: 12 };

/** 主机地址列宽下限：再窄就装不下 IPv6 / 多节点串 */
const HOST_MIN_SPAN = 12;

/**
 * 给分组内的列属性补上展示宽度（后端已声明 span 的字段不覆盖）。
 *
 * 与子类型排序同层：宽度是表单布局知识，而后端 `Fields` 顺序/字段定义同时喂给列表列、
 * 筛选条与 OpenAPI 契约生成，不该为了“端口框短一点”去改数据契约。
 */
export function applyColumnSpans(fields: CompiledField[]): void {
    const props = new Set(fields.map((f) => f.field.prop));
    // 同行固定宽的字段合计（主机地址以外的列属性）
    const fixed = ['variant', 'port'].reduce((sum, prop) => sum + (props.has(prop) ? COLUMN_SPAN[prop] : 0), 0);
    const hostSpan = Math.max(HOST_MIN_SPAN, 24 - fixed);
    for (const f of fields) {
        if (f.item.span != null) {
            continue;
        }
        if (f.field.prop === 'host') {
            f.item.span = hostSpan;
            continue;
        }
        const span = COLUMN_SPAN[f.field.prop];
        if (span != null) {
            f.item.span = span;
        }
    }
}

/** 公共列字段（不入 schema，固定由抽屉公共分组承载） */
const COMMON_PROPS = new Set(['name', 'remark', 'tags', 'variant', 'host', 'port', 'sshTunnelMachineCode']);

/**
 * 是否敏感值字段。
 *
 * 以后端显式下发的 `secret` 标志为准：敏感属性可以配模块级控件（如 kubeconfig 编辑器），
 * 此时 type/control 都不是 password/tlsMaterial，靠启发式会把密文当普通字段写进 extra。
 * 标志缺省（历史缓存的旧 schema）时才回落启发式。
 */
export function isSecretField(field: ResourceSchemaField): boolean {
    if (typeof field.secret === 'boolean') {
        return field.secret;
    }
    return field.type === 'password' || field.type === 'tlsMaterial' || field.control === 'password' || field.control === 'tlsMaterial';
}

/** 是否为嵌套对象/列表字段（由共享控件递归渲染） */
export function isNestedField(field: ResourceSchemaField): boolean {
    return field.type === 'object' || field.type === 'array';
}

/**
 * 字段对应的共享控件名（空串表示原生 AutoForm 控件渲染）。
 * 新增共享控件只需后端下发 control / 新 type 并在此映射到注册表 key，页面无需改动。
 */
export function controlNameOf(field: ResourceSchemaField): string {
    if (field.control) {
        return field.control;
    }
    if (isSecretField(field)) {
        return 'password';
    }
    if (isNestedField(field)) {
        return field.type as string;
    }
    return '';
}

/** 是否需要共享特殊控件渲染（secret / tlsMaterial / machineSelector / object / array） */
export function needsSharedControl(field: ResourceSchemaField): boolean {
    return controlNameOf(field) !== '';
}

/** 生成扁平字段名：extra/custom 加前缀避免与公共列/彼此冲突 */
export function fieldPropOf(field: ResourceSchemaField): { prop: string; source: ResourceFieldSource; key: string } {
    const key = field.prop;
    // 敏感值优先：自定义 secret 属性也走 secret_ 前缀，不能因 rawLabel 落到 custom_ 分支
    if (isSecretField(field)) {
        return { prop: `secret_${key}`, source: 'secret', key };
    }
    // 自定义属性优先于公共列：后端允许自定义 attrKey 与 name/remark/tags 同名，
    // 若先按公共列判定会把 extra.custom 的值误读/误写到公共字段上
    if (field.rawLabel) {
        return { prop: `custom_${key}`, source: 'custom', key };
    }
    if (COMMON_PROPS.has(key)) {
        return { prop: key, source: 'common', key };
    }
    return { prop: `extra_${key}`, source: 'extra', key };
}

/** 应用字段通用属性（选项、校验、显隐、日期格式等） */
function applyFieldProps(item: AutoFormItem, field: ResourceSchemaField, rawLabel: boolean, resourceType?: number): void {
    if (field.options?.length) {
        // 自定义属性的枚举项是用户原文，raw 避免恰好撞上同名 i18n key 被误翻译；
        // 内置属性也可逐项声明 raw（如机器 SSH 算法候选名），两者取或。
        // 图标按「本资源类型 + 选项值」经解析注册表取（子类型下拉与列表/筛选/详情同源），
        // 解析器按类型登记，别的类型同名选项不会串图标；本层仍零具体类型知识
        item.options = field.options.map((o) => ({
            value: o.value,
            label: o.label,
            raw: rawLabel || !!o.raw,
            icon: variantIconOf(resourceType, String(o.value)),
        }));
    }
    if (field.type === 'date') {
        item.props = { valueFormat: 'YYYY-MM-DD' };
    } else if (field.type === 'datetime') {
        item.props = { valueFormat: 'YYYY-MM-DD HH:mm:ss' };
    }
    if (field.type === 'multiEnum') {
        item.multiple = true;
    }
    if (field.rules?.required) {
        item.required = true;
    }
    const rules: NonNullable<AutoFormItem['rules']> = [];
    if (field.rules?.minLength != null || field.rules?.maxLength != null) {
        rules.push({
            min: field.rules.minLength,
            max: field.rules.maxLength,
            message: ruleMessage(field.rules.message, 'common.lengthRuleMsg'),
            trigger: 'blur',
        });
    }
    if (field.rules?.pattern) {
        try {
            rules.push({ pattern: new RegExp(field.rules.pattern), message: ruleMessage(field.rules.message, 'common.patternRuleMsg'), trigger: 'blur' });
        } catch {
            // 非法正则由后端权威校验兜底，不得让整个 schema 编译抛错白屏
        }
    }
    if (rules.length) {
        item.rules = rules;
    }
    if (field.when?.field && field.when.in?.length) {
        const when = field.when;
        item.when = (form) => isWhenMatched(when, form);
    }
    // 嵌套/列表字段：递归校验子字段必填与规则（后端仍会做权威校验）
    if (isNestedField(field)) {
        item.validate = (value, form) => validateFieldValue(field, value, form) ?? true;
    }
}

/** 条件显隐判定：when.field 取值命中 when.in 才显示（字段缺省 when 视为显示） */
function isWhenMatched(when: ResourceSchemaField['when'], form?: Record<string, unknown>): boolean {
    if (!when?.field || !when.in?.length) {
        return true;
    }
    return when.in.some((v) => String(v) === String(form?.[when.field]));
}

function toAutoFormItem(field: ResourceSchemaField, resourceType?: number): { item: AutoFormItem; prop: string; source: ResourceFieldSource; key: string } {
    const { prop, source, key } = fieldPropOf(field);
    return { item: buildItem(field, prop, !!field.rawLabel, resourceType), prop, source, key };
}

/**
 * 编译嵌套子字段（object 的子属性 / array 对象元素的字段）：
 * 子字段 prop 即对象内的键名，不加 extra/custom 前缀；来源由父字段统一决定。
 */
export function compileNestedItems(
    fields: ResourceSchemaField[],
    rawLabel = false
): { fields: CompiledField[]; items: AutoFormItem[] } {
    const compiled: CompiledField[] = [];
    for (const field of fields ?? []) {
        compiled.push({
            prop: field.prop,
            source: rawLabel || field.rawLabel ? 'custom' : 'extra',
            key: field.prop,
            field,
            item: buildItem(field, field.prop, rawLabel || !!field.rawLabel),
        });
    }
    return { fields: compiled, items: compiled.map((f) => f.item) };
}

/** 字段 → AutoFormItem（顶层与嵌套共用，避免两处重复铺设控件/校验/显隐元数据） */
function buildItem(field: ResourceSchemaField, prop: string, rawLabel: boolean, resourceType?: number): AutoFormItem {
    const control = needsSharedControl(field);
    const nested = isNestedField(field);
    const item: AutoFormItem = {
        prop,
        label: field.label,
        type: control ? 'custom' : ((field.type as AutoFormItem['type']) || 'input'),
        slot: control ? prop : undefined,
        placeholder: field.placeholder,
        description: field.description,
        defaultValue: field.defaultValue,
        rows: field.rows,
        span: field.span ?? (nested ? 24 : undefined),
        min: field.min,
        max: field.max,
        rawLabel,
        control: controlNameOf(field) || undefined,
    };
    applyFieldProps(item, field, rawLabel, resourceType);
    return item;
}

/** 编译资源表单 schema 与列表列描述 */
export function compileResourceSchema(desc?: ResourceTypeDesc): CompiledResourceSchema {
    const schema = desc?.schema;
    const fields: CompiledField[] = [];
    if (schema?.fields?.length) {
        for (const field of schema.fields) {
            // 资源类型下传：选项图标按「本类型 + 值」解析（嵌套子字段不传，不会误挂类型图标）
            const { item, prop, source, key } = toAutoFormItem(field, desc?.type);
            fields.push({ prop, source, key, field, item });
        }
    }
    // 按分组组织：分组项（type='group'）包裹后续字段；自定义属性统一归到「自定义属性」分组
    const grouped = new Map<string, CompiledField[]>();
    for (const f of fields) {
        const group = groupOfField(f.field);
        const list = grouped.get(group) ?? [];
        list.push(f);
        grouped.set(group, list);
    }
    const sortedGroups = Array.from(grouped.keys()).sort((a, b) => groupWeight(a) - groupWeight(b));
    const items: AutoFormItem[] = [];
    for (const group of sortedGroups) {
        const groupFields = grouped.get(group) ?? [];
        if (!groupFields.length) {
            continue;
        }
        items.push({ type: 'group', label: groupLabelKey(group) });
        const ordered = orderGroupFields(groupFields);
        // 列属性按内容长短分配宽度（主机地址吃掉同行剩余，端口/子类型只占窄格）
        applyColumnSpans(ordered);
        for (const f of ordered) {
            items.push(f.item);
        }
    }
    const listFields = fields.filter((f) => f.field.listVisible);
    const searchableFields = fields.filter((f) => f.field.searchable && f.field.prop !== 'host');
    return { fields, items, listFields, searchableFields };
}

/**
 * 列表单元格展示值（列表列 key → 资源行值）。
 *
 * 列 key 是后端下发的运行期元数据，TS 无法把它收窄到行上的已知字段，故只有这里按索引取值一次；
 * 调用方传具名资源行类型即可，不该再各自写断言。
 */
export function resolveListValue(row: Pick<ResourceVO, 'extra'>, field: CompiledField): unknown {
    if (field.source === 'common') {
        return (row as Record<string, unknown>)[field.key];
    }
    if (field.source === 'extra') {
        return row.extra?.[field.key];
    }
    if (field.source === 'custom') {
        return row.extra?.custom?.[field.key];
    }
    return undefined;
}

// ── 字段展示格式化（列表单元格 / 详情抽屉共用，t 由调用方传入以保持本模块无 i18n 依赖） ──

type Translate = (key: string) => string;

/** 字段展示名：rawLabel（自定义属性）为用户原文，不翻译 */
export function fieldLabelOf(field: ResourceSchemaField, key: string, t: Translate): string {
    const label = field.label ?? key;
    return field.rawLabel ? label : t(label);
}

/** 枚举项显示名：逐项 raw 优先，其次字段级 rawLabel（列表/筛选/表单同口径的唯一实现） */
function optionLabelOf(field: ResourceSchemaField, option: { label: string; raw?: boolean }, t: Translate): string {
    return field.rawLabel || option.raw ? String(option.label) : t(String(option.label));
}

/**
 * 字段值展示：空值占位、数组递归、布尔、枚举 label（逐项 raw 优先，其次字段级 rawLabel）。
 * 对象值退 JSON（嵌套对象/列表在单元格里无法拆行展示）。
 */
export function formatFieldValue(v: unknown, field: ResourceSchemaField | undefined, t: Translate): string {
    if (v === undefined || v === null || v === '') {
        return '-';
    }
    if (Array.isArray(v)) {
        return v.length ? v.map((item) => formatFieldValue(item, field, t)).join(', ') : '-';
    }
    if (typeof v === 'boolean') {
        return v ? t('common.yes') : t('common.no');
    }
    if (field?.options?.length) {
        const opt = field.options.find((o) => String(o.value) === String(v));
        if (opt?.label) {
            return optionLabelOf(field, opt, t);
        }
    }
    if (typeof v === 'object') {
        try {
            return JSON.stringify(v);
        } catch {
            return String(v);
        }
    }
    return String(v);
}

/**
 * 字段的可筛选候选：有声明 options 的字段（枚举 / 多选枚举 / 内置下拉）返回「值 + 显示名」，
 * 其余返回空数组（调用方据此回落成文本输入）。
 *
 * 显示名解析与 formatFieldValue 完全同口径（逐项 raw 优先，其次字段级 rawLabel），
 * 否则同一枚举在编辑表单、列表单元格、筛选下拉里会出现三种写法。
 */
export function fieldFilterOptions(field: ResourceSchemaField | undefined, t: Translate): { value: string; label: string }[] {
    if (!field?.options?.length) {
        return [];
    }
    return field.options.map((o) => ({
        value: String(o.value),
        label: optionLabelOf(field, o, t),
    }));
}

/** 连接地址展示（host:port）；无 host 返回占位 */
export function addrTextOf(row: { host?: string; port?: number }): string {
    if (!row.host) {
        return '-';
    }
    return row.port ? `${row.host}:${row.port}` : row.host;
}

/**
 * 子类型筛选候选项：值 + 文案键 + 图标。
 *
 * 图标走与编辑表单/列表地址列/详情同一注册表（按资源类型登记），未登记图标解析器的类型
 * 自然无图标、不报错；筛选条不自己拼选项，避免与 schema 编译层出现两份取源。
 */
export function variantFilterOptions(desc: ResourceTypeDesc | undefined): { value: string; label: string; icon?: string }[] {
    if (!desc?.variants?.length) {
        return [];
    }
    return desc.variants.map((v) => ({
        value: v.value,
        label: v.label,
        icon: variantIconOf(desc.type, v.value),
    }));
}

/** 子类型展示文案：未声明或与类型名重复（如机器的 SSH）时回退 '-'，调用方据此决定是否成行 */
export function variantTextOf(row: ResourceVO, desc: ResourceTypeDesc | undefined, t: Translate): string {
    const v = row.variant ? desc?.variants?.find((x) => x.value === row.variant) : undefined;
    if (!v) {
        return row.variant || '-';
    }
    const vt = t(v.label);
    return vt === (desc ? t(desc.label) : '') ? '-' : vt;
}

// ── 嵌套值校验（与后端 validateValue 的必填/长度/规则约束对齐，供 AutoForm 字段级校验使用） ──

function isBlankValue(v: unknown): boolean {
    if (v === undefined || v === null || v === '') {
        return true;
    }
    if (Array.isArray(v)) {
        return v.length === 0;
    }
    if (typeof v === 'object') {
        return Object.keys(v).length === 0;
    }
    return false;
}

function validateObjectChildren(children: ResourceSchemaField[], value: unknown, form?: Record<string, unknown>): string | undefined {
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
        return 'resource.nestedInvalid';
    }
    const obj = value as Record<string, unknown>;
    // 子字段上下文：父级上下文（如顶层 variant）+ 当前对象兄弟字段，供条件显隐/联动使用
    const ctx: Record<string, unknown> = { ...(form ?? {}), ...obj };
    for (const child of children) {
        if (!isWhenMatched(child.when, ctx)) {
            continue;
        }
        const v = obj[child.prop];
        if (child.rules?.required && isBlankValue(v)) {
            return 'resource.nestedInvalid';
        }
        if (!isBlankValue(v)) {
            const err = validateFieldValue(child, v, ctx);
            if (err) {
                return err;
            }
        }
    }
    return undefined;
}

function validateFieldValue(field: ResourceSchemaField, value: unknown, form?: Record<string, unknown>): string | undefined {
    if (field.type === 'object') {
        if (isBlankValue(value)) {
            return field.rules?.required ? 'resource.nestedInvalid' : undefined;
        }
        return validateObjectChildren(field.children ?? [], value, form);
    }
    if (field.type === 'array') {
        const arr = Array.isArray(value) ? value : [];
        if (field.rules?.required && arr.length === 0) {
            return 'resource.arrayRequired';
        }
        if (field.minItems && arr.length < field.minItems) {
            return 'resource.arrayRequired';
        }
        if (field.maxItems && arr.length > field.maxItems) {
            return 'resource.arrayTooMany';
        }
        if (field.children?.length) {
            for (const item of arr) {
                const err = validateObjectChildren(field.children, item, form);
                if (err) {
                    return err;
                }
            }
        }
        if (field.item) {
            for (const item of arr) {
                const err = validateFieldValue(field.item, item, form);
                if (err) {
                    return err;
                }
            }
        }
        return undefined;
    }
    if (typeof value === 'string') {
        if (field.rules?.minLength && value.length < field.rules.minLength) {
            return 'resource.nestedInvalid';
        }
        if (field.rules?.maxLength && value.length > field.rules.maxLength) {
            return 'resource.nestedInvalid';
        }
        if (field.rules?.pattern) {
            try {
                if (!new RegExp(field.rules.pattern).test(value)) {
                    return 'resource.nestedInvalid';
                }
            } catch {
                // 非法正则由后端校验兜底
            }
        }
    }
    return undefined;
}
