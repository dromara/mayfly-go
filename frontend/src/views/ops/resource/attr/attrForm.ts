import type { Ref } from 'vue';
import { defineFormItems, type AutoFormItem, type AutoFormSelectOption } from '@/components/auto-form/types';
import { ALL_TYPES } from '../model/typeAxis';
import type { AttrDataType, AttrDataTypeCaps, AttrDefSpec, BigIntLike, ResourceAttrDef, ResourceAttrDefSaveReq } from '../types';

/** 自定义属性定义编辑表单模型 */
export interface AttrDefForm {
    id?: BigIntLike;
    resourceType: number;
    attrKey: string;
    label: string;
    dataType: AttrDataType;
    required: boolean;
    uniqueAttr: boolean;
    searchable: boolean;
    listVisible: boolean;
    groupKey: string;
    sort: number;
    /** 枚举项编辑文本（每行「值=显示名」，提交时转为 JSON 数组） */
    options: string;
    rules: string;
    defaultValue: string;
    description: string;
}

/** 服务端能力声明判据（/resource-attrs/datatypes 下发）：未下发时一律按不允许保守处理 */
export interface AttrCapabilities {
    capsOf: (dt?: AttrDataType) => AttrDataTypeCaps | undefined;
    canSearchable: (dt?: AttrDataType) => boolean;
    canUnique: (dt?: AttrDataType) => boolean;
    canListVisible: (dt?: AttrDataType) => boolean;
    canDefaultValue: (dt?: AttrDataType) => boolean;
    needsOptions: (dt?: AttrDataType) => boolean;
    canNumericRules: (dt?: AttrDataType) => boolean;
    canStringRules: (dt?: AttrDataType) => boolean;
    canRules: (dt?: AttrDataType) => boolean;
}

export function createAttrCapabilities(spec: Ref<AttrDefSpec | null>): AttrCapabilities {
    const capsOf = (dt?: AttrDataType) => spec.value?.dataTypes.find((d) => d.value === dt);
    const canSearchable = (dt?: AttrDataType) => capsOf(dt)?.searchable ?? false;
    const canUnique = (dt?: AttrDataType) => capsOf(dt)?.unique ?? false;
    const canListVisible = (dt?: AttrDataType) => capsOf(dt)?.listVisible ?? false;
    const canDefaultValue = (dt?: AttrDataType) => capsOf(dt)?.defaultValue ?? false;
    const needsOptions = (dt?: AttrDataType) => capsOf(dt)?.requiresOptions ?? false;
    const canNumericRules = (dt?: AttrDataType) => capsOf(dt)?.rulesNumeric ?? false;
    const canStringRules = (dt?: AttrDataType) => capsOf(dt)?.rulesString ?? false;
    const canRules = (dt?: AttrDataType) => canNumericRules(dt) || canStringRules(dt);
    return { capsOf, canSearchable, canUnique, canListVisible, canDefaultValue, needsOptions, canNumericRules, canStringRules, canRules };
}

export const parseOptionLines = (text: string): { value: string; label: string }[] | null => {
    const lines = (text ?? '')
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean);
    const out: { value: string; label: string }[] = [];
    for (const line of lines) {
        const idx = line.indexOf('=');
        if (idx <= 0) {
            return null;
        }
        const value = line.slice(0, idx).trim();
        const label = line.slice(idx + 1).trim();
        if (!value || !label) {
            return null;
        }
        out.push({ value, label });
    }
    return out;
};

export const optionsToLines = (options: string): string => {
    if (!options) {
        return '';
    }
    try {
        const parsed = JSON.parse(options);
        if (!Array.isArray(parsed)) {
            return '';
        }
        return parsed.map((o: { value?: unknown; label?: unknown } | null) => `${o?.value ?? ''}=${o?.label ?? ''}`).join('\n');
    } catch {
        return '';
    }
};

/**
 * 按服务端能力声明收口非法组合：类型不支持的位一律置 false。
 *
 * 保留「唯一 ⇒ 可检索」这条跨字段不变量（与类型无关，后端同样校验），
 * 其余判断不再出现具体类型名——新增类型不用改这里。
 */
export const applyAttrConstraints = (form: AttrDefForm, caps: AttrCapabilities) => {
    if (!caps.canSearchable(form.dataType)) {
        form.searchable = false;
    }
    if (!caps.canUnique(form.dataType)) {
        form.uniqueAttr = false;
    }
    if (!caps.canListVisible(form.dataType)) {
        form.listVisible = false;
    }
    if (!caps.canDefaultValue(form.dataType)) {
        form.defaultValue = '';
    }
    // 字段已隐藏的配置一并清空：只隐藏不清理会把上一类型填的 options/rules 原样提交，被后端拒绝
    if (!caps.needsOptions(form.dataType)) {
        form.options = '';
    }
    if (!caps.canRules(form.dataType)) {
        form.rules = '';
    }
    if (form.uniqueAttr) {
        form.searchable = true;
    }
};

export interface AttrFormDeps {
    caps: AttrCapabilities;
    spec: () => AttrDefSpec | null;
    dataTypeOptions: () => { value: AttrDataType; labelKey: string }[];
    resourceTypeOptions: () => AutoFormSelectOption[];
    /** 归属类型是否可在新建时选择：仅「全部类型」筛选下允许选择，具体类型页签/编辑态固定归属 */
    canPickResourceType: () => boolean;
}

export function buildAttrFormItems(deps: AttrFormDeps): AutoFormItem[] {
    const { capsOf, canSearchable, canUnique, canListVisible, canDefaultValue, needsOptions, canRules } = deps.caps;
    return defineFormItems<AttrDefForm>([
        {
            prop: 'resourceType',
            label: 'resource.attr.resourceType',
            type: 'select',
            required: true,
            disabled: (f) => !!f.id || !deps.canPickResourceType(),
            options: () => Promise.resolve(deps.resourceTypeOptions()),
        },
        {
            prop: 'attrKey',
            label: 'resource.attr.attrKey',
            required: true,
            disabled: (f) => !!f.id,
            placeholder: 'resource.attr.attrKeyPlaceholder',
            tooltip: 'resource.attr.keyLockedTip',
            validate: (v) => {
                const key = String(v ?? '').trim();
                // 正则与保留键都取服务端声明（同一份真源），界面不再抄一份
                const pattern = deps.spec()?.keyPattern;
                if (!pattern) {
                    // 契约未到位时不拦（提交仍会被后端校验兜住），避免拿空正则把所有输入判非法
                    return true;
                }
                let matched = true;
                try {
                    matched = new RegExp(pattern).test(key);
                } catch {
                    // 服务端下发了非法正则时不拦，交由后端权威校验兜底
                }
                if (!matched) {
                    return 'resource.attr.attrKeyPlaceholder';
                }
                return key !== deps.spec()?.reservedKey || 'resource.attr.attrKeyPlaceholder';
            },
        },
        { prop: 'label', label: 'resource.attr.label', required: true, placeholder: 'resource.attr.labelPlaceholder' },
        {
            prop: 'dataType',
            label: 'resource.attr.dataType',
            type: 'select',
            required: true,
            disabled: (f) => !!f.id,
            // 函数形式取选项：契约在 setup 期只建一次，写成数组快照会拿到空列表
            options: () => Promise.resolve(deps.dataTypeOptions().map((d) => ({ value: d.value, label: d.labelKey }))),
            onChange: (_val, form) => applyAttrConstraints(form, deps.caps),
        },
        { prop: 'required', label: 'resource.attr.required', type: 'switch' },
        {
            prop: 'uniqueAttr',
            label: 'resource.attr.uniqueAttr',
            type: 'switch',
            tooltip: 'resource.attr.uniqueSearchableTip',
            disabled: (f) => !canUnique(f.dataType),
            onChange: (val, form) => {
                if (val) {
                    form.searchable = true;
                }
            },
        },
        {
            prop: 'searchable',
            label: 'resource.attr.searchable',
            type: 'switch',
            disabled: (f) => !canSearchable(f.dataType),
            onChange: (val, form) => {
                if (!val) {
                    form.uniqueAttr = false;
                }
            },
        },
        { prop: 'listVisible', label: 'resource.attr.listVisible', type: 'switch', disabled: (f) => !canListVisible(f.dataType) },
        { prop: 'groupKey', label: 'resource.attr.groupKey', placeholder: 'resource.attr.groupKeyPlaceholder' },
        { prop: 'sort', label: 'resource.attr.sort', type: 'number', defaultValue: 0 },
        {
            prop: 'options',
            label: 'resource.attr.options',
            type: 'textarea',
            rows: 4,
            when: (f) => needsOptions(f.dataType),
            required: (f) => needsOptions(f.dataType),
            placeholder: 'resource.attr.optionsPlaceholder',
            description: 'resource.attr.optionsTip',
            validate: (v, f) => {
                if (!needsOptions(f.dataType)) {
                    return true;
                }
                return parseOptionLines(String(v ?? '')) !== null || 'resource.attr.optionsInvalid';
            },
        },
        {
            prop: 'rules',
            label: 'resource.attr.rules',
            type: 'textarea',
            rows: 2,
            placeholder: 'resource.attr.rulesPlaceholder',
            when: (f) => canRules(f.dataType),
            description: 'resource.attr.rulesTip',
        },
        {
            prop: 'defaultValue',
            label: 'resource.attr.defaultValue',
            when: (f) => canDefaultValue(f.dataType),
        },
        {
            prop: 'description',
            label: 'resource.attr.description',
            type: 'textarea',
            rows: 2,
            placeholder: 'resource.attr.descriptionPlaceholder',
        },
    ]);
}

export const initialAttrForm = (resourceType: number, defaultDataType: AttrDataType): AttrDefForm => ({
    resourceType,
    attrKey: '',
    label: '',
    dataType: defaultDataType,
    required: false,
    uniqueAttr: false,
    searchable: false,
    listVisible: false,
    groupKey: '',
    sort: 0,
    options: '',
    rules: '',
    defaultValue: '',
    description: '',
});

export const attrDefToForm = (row: ResourceAttrDef): AttrDefForm => ({
    id: row.id,
    resourceType: row.resourceType,
    attrKey: row.attrKey,
    label: row.label,
    dataType: row.dataType,
    required: !!row.required,
    uniqueAttr: !!row.uniqueAttr,
    searchable: !!row.searchable,
    listVisible: !!row.listVisible,
    groupKey: row.groupKey ?? '',
    sort: row.sort ?? 0,
    options: optionsToLines(row.options ?? ''),
    rules: row.rules ?? '',
    defaultValue: row.defaultValue ?? '',
    description: row.description ?? '',
});

/** 表单 → 保存请求；枚举项文本非法时返回 null 由调用方提示 */
export function toAttrSaveReq(form: AttrDefForm, caps: AttrCapabilities): ResourceAttrDefSaveReq | null {
    const payload: ResourceAttrDefSaveReq = {
        id: form.id || undefined,
        resourceType: form.resourceType,
        attrKey: (form.attrKey ?? '').trim(),
        label: (form.label ?? '').trim(),
        dataType: form.dataType,
        required: !!form.required,
        uniqueAttr: !!form.uniqueAttr,
        searchable: !!form.searchable,
        listVisible: !!form.listVisible,
        groupKey: (form.groupKey ?? '').trim(),
        sort: Number(form.sort ?? 0) || 0,
        rules: caps.canRules(form.dataType) ? (form.rules ?? '').trim() : '',
        defaultValue: caps.canDefaultValue(form.dataType) ? (form.defaultValue ?? '').trim() : '',
        description: (form.description ?? '').trim(),
        options: '',
    };
    if (caps.needsOptions(form.dataType)) {
        const opts = parseOptionLines(form.options ?? '');
        if (!opts) {
            return null;
        }
        payload.options = JSON.stringify(opts);
    }
    return payload;
}

/** 归属类型选项：0=所有类型通用（全局定义），其余为已注册资源类型 */
export function buildResourceTypeOptions(types: { type: number; label: string }[]): AutoFormSelectOption[] {
    return [{ value: ALL_TYPES, label: 'resource.attr.globalType' }, ...types.map((d) => ({ value: d.type, label: d.label }))];
}
