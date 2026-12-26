<template>
    <div class="nested-control w-full">
        <!-- 对象：按子字段定义栅格渲染，支持任意层级递归嵌套 -->
        <template v-if="field.type === 'object'">
            <div v-if="visibleChildren.length" class="nested-grid">
                <div v-for="cf in visibleChildren" :key="cf.prop" class="nested-field" :style="fieldStyle(cf)">
                    <div class="nested-field-label">
                        <span v-if="isItemRequired(cf.item, contextForm)" class="required-mark">*</span>
                        <span>{{ fieldLabel(cf.field) }}</span>
                    </div>
                    <NestedControl
                        v-if="isNestedField(cf.field)"
                        :field="cf.field"
                        :raw-label="rawLabel"
                        :root-form="rootForm"
                        :model-value="objectValue[cf.prop]"
                        @update:model-value="(v) => setChildValue(cf.prop, v)"
                    />
                    <component
                        v-else-if="getSimpleControl(controlNameOf(cf.field))"
                        :is="getSimpleControl(controlNameOf(cf.field))"
                        :model-value="objectValue[cf.prop]"
                        @update:model-value="setChildValueOf(cf.prop)"
                    />
                    <AutoFormControl
                        v-else
                        :item="cf.item"
                        :form="contextForm"
                        :model-value="objectValue[cf.prop]"
                        @update:model-value="(v) => setChildValue(cf.prop, v)"
                    />
                    <div v-if="cf.field.description" class="nested-field-desc">{{ descriptionText(cf.field) }}</div>
                </div>
            </div>
        </template>

        <!-- 数组 -->
        <template v-else>
            <!-- 标量数组（字符串等）：标签输入器，回车添加、点叉删除 -->
            <el-input-tag
                v-if="arrayKind === 'scalar' && isTagScalar"
                :model-value="tagsValue"
                :placeholder="placeholderText"
                clearable
                class="w-full"
                @update:model-value="onTagsUpdate"
            />
            <!-- 标量数组（其他控件）：动态行 -->
            <div v-else-if="arrayKind === 'scalar'" class="flex flex-col gap-2">
                <div v-for="(row, idx) in arrayRows" :key="idx" class="array-row">
                    <div class="flex-1 min-w-0">
                        <AutoFormControl
                            :item="scalarItem"
                            :form="emptyForm"
                            :model-value="row"
                            @update:model-value="(v) => updateRow(idx, v)"
                        />
                    </div>
                    <el-button class="array-remove-btn" link type="danger" :disabled="arrayRows.length <= minItems" @click="removeRow(idx)">
                        {{ $t('common.delete') }}
                    </el-button>
                </div>
                <div v-if="!arrayRows.length" class="text-xs text-muted-foreground">{{ $t('resource.arrayEmpty') }}</div>
                <div v-if="canAdd">
                    <el-button class="array-add-btn" link type="primary" @click="addRow">+ {{ addText }}</el-button>
                </div>
            </div>
            <!-- 对象数组 / 数组套数组：卡片行递归渲染 -->
            <template v-else>
                <div v-for="(row, idx) in arrayRows" :key="idx" class="array-card">
                    <div class="array-card-header">
                        <span class="text-xs text-muted-foreground">{{ fieldLabel(field) }} #{{ idx + 1 }}</span>
                        <el-button class="array-remove-btn" link type="danger" :disabled="arrayRows.length <= minItems" @click="removeRow(idx)">
                            {{ $t('common.delete') }}
                        </el-button>
                    </div>
                    <NestedControl
                        :field="rowField"
                        :raw-label="rawLabel"
                        :root-form="rootForm"
                        :model-value="row"
                        @update:model-value="(v) => updateRow(idx, v)"
                    />
                </div>
                <div v-if="!arrayRows.length" class="text-xs text-muted-foreground">{{ $t('resource.arrayEmpty') }}</div>
                <div v-if="canAdd">
                    <el-button class="array-add-btn" link type="primary" @click="addRow">+ {{ addText }}</el-button>
                </div>
            </template>
        </template>
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { AutoFormControl, buildDefaultForm, type AutoFormItem } from '@/components/auto-form';
import { isItemRequired, isItemVisible } from '@/components/auto-form/shared';
import { compileNestedItems, controlNameOf, isNestedField, type CompiledField } from '../../model/schema';
import type { ResourceSchemaField } from '../../types';
import { getSimpleControl } from './registry';

/**
 * 嵌套字段共享控件（object / array）
 *
 * 完全由后端下发的 ResourceSchemaField（children/item/itemType/minItems/maxItems）驱动：
 * - object：按 children 递归渲染子字段（对象套对象/对象套数组均可）；
 * - array：标量数组用标签输入器或动态行，对象数组/数组套数组按卡片行递归渲染；
 * - 新增字段类型只需后端扩展 schema，本控件与页面无需任何资源类型分支。
 */
defineOptions({ name: 'NestedControl' });

const props = defineProps<{
    /** 字段定义（含 children / item / itemType / minItems / maxItems / addLabel） */
    field: ResourceSchemaField;
    /** 标签是否按原文展示（自定义属性为 true） */
    rawLabel?: boolean;
    /** 顶层表单上下文（供嵌套子字段的条件显隐 when 读取顶层字段如 variant） */
    rootForm?: Record<string, unknown>;
}>();

/** 字段值：object 为对象，array 为数组 */
const modelValue = defineModel<unknown>();

const { t } = useI18n();

const children = computed(() => props.field.children ?? []);
const compiledChildren = computed(() => compileNestedItems(children.value, props.rawLabel));

/** 对象值：缺省按空对象处理（首次编辑时通过 emit 写回父级） */
const objectValue = computed<Record<string, unknown>>(() => {
    const v = modelValue.value;
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
});

/** 子字段上下文：顶层表单 + 当前对象值（条件显隐/联动回调同时可读顶层与兄弟字段） */
const contextForm = computed<Record<string, unknown>>(() => ({ ...(props.rootForm ?? {}), ...objectValue.value }));

const visibleChildren = computed(() => compiledChildren.value.fields.filter((cf) => isItemVisible(cf.item, contextForm.value)));

const arrayRows = computed<unknown[]>(() => (Array.isArray(modelValue.value) ? modelValue.value : []));

/** 数组元素形态：object（children 声明元素字段）/ array（item 声明复合元素）/ scalar */
const arrayKind = computed<'object' | 'array' | 'scalar'>(() => {
    if (children.value.length) {
        return 'object';
    }
    if (props.field.item) {
        return 'array';
    }
    return 'scalar';
});

/** 标量数组是否可用标签输入器（字符串/默认输入类型） */
const isTagScalar = computed(() => {
    const itemType = props.field.itemType;
    return !itemType || itemType === 'input' || itemType === 'string' || itemType === 'tags';
});

const minItems = computed(() => props.field.minItems ?? 0);
const maxItems = computed(() => props.field.maxItems ?? 0);
const canAdd = computed(() => !maxItems.value || arrayRows.value.length < maxItems.value);

const tagsValue = computed<string[]>(() => arrayRows.value.map((v) => (v === undefined || v === null ? '' : String(v))));

/** 标量数组非标签模式的元素字段配置（复用 schema 编译层的选项/规则映射） */
const scalarItem = computed<AutoFormItem>(() =>
    compileNestedItems(
        [
            {
                prop: 'value',
                label: props.field.label,
                type: props.field.itemType || 'input',
                placeholder: props.field.placeholder,
                rawLabel: props.field.rawLabel,
                options: props.field.options,
                min: props.field.min,
                max: props.field.max,
                rules: props.field.rules,
                secret: false,
            },
        ],
        props.rawLabel
    ).items[0]
);

/** 对象数组的合成行字段定义（复用对象渲染分支递归渲染元素子字段） */
const objectRowField = computed<ResourceSchemaField>(() => ({
    prop: props.field.prop,
    label: props.field.label,
    type: 'object',
    secret: false,
    children: props.field.children,
}));

/** 数组元素字段定义：对象数组用合成 object 字段，数组套数组用 item 定义 */
const rowField = computed<ResourceSchemaField>(() => {
    if (arrayKind.value === 'object') {
        return objectRowField.value;
    }
    return props.field.item ?? { prop: props.field.prop, label: props.field.label, type: 'object', secret: false, children: [] };
});

const emptyForm = {};

const labelText = (label?: string): string => {
    if (!label) {
        return '';
    }
    return props.rawLabel ? label : t(label);
};

const fieldLabel = (field: ResourceSchemaField): string => (props.rawLabel || field.rawLabel ? field.label ?? '' : labelText(field.label));

const descriptionText = (field: ResourceSchemaField): string => {
    const desc = field.description ?? '';
    return props.rawLabel || field.rawLabel ? desc : t(desc);
};

const placeholderText = computed(() => {
    if (props.field.placeholder) {
        return t(props.field.placeholder);
    }
    const label = fieldLabel(props.field);
    return label ? t('common.pleaseInput', { label }) : '';
});

const addText = computed(() => (props.field.addLabel ? t(props.field.addLabel) : t('resource.arrayAdd')));

/** 子字段栅格跨度：嵌套复合字段独占整行，其余按 2 列均分 */
const fieldStyle = (cf: CompiledField): Record<string, string> => {
    const span = cf.field.span ?? 12;
    return { gridColumn: span >= 24 || isNestedField(cf.field) ? '1 / -1' : '' };
};

const setChildValue = (prop: string, value: unknown) => {
    modelValue.value = { ...objectValue.value, [prop]: value };
};

/** 子字段值写回（柯里化，供动态控件组件的事件绑定使用） */
const setChildValueOf = (prop: string) => (value: unknown) => setChildValue(prop, value);

/** 对象数组新行缺省值：复用 AutoForm 默认值构建，嵌套复合字段补空对象/空数组 */
const defaultRow = (): Record<string, unknown> => {
    const base: Record<string, unknown> = { ...buildDefaultForm(compiledChildren.value.items) };
    for (const cf of compiledChildren.value.fields) {
        if (base[cf.prop] !== undefined) {
            continue;
        }
        if (cf.field.type === 'array') {
            base[cf.prop] = [];
        } else if (cf.field.type === 'object') {
            base[cf.prop] = {};
        }
    }
    return base;
};

const addRow = () => {
    if (!canAdd.value) {
        return;
    }
    const rows = [...arrayRows.value];
    if (arrayKind.value === 'object') {
        rows.push(defaultRow());
    } else if (arrayKind.value === 'array') {
        rows.push([]);
    } else {
        rows.push(buildDefaultForm([scalarItem.value]).value);
    }
    modelValue.value = rows;
};

const updateRow = (idx: number, value: unknown) => {
    const rows = [...arrayRows.value];
    rows[idx] = value;
    modelValue.value = rows;
};

const removeRow = (idx: number) => {
    if (arrayRows.value.length <= minItems.value) {
        return;
    }
    const rows = [...arrayRows.value];
    rows.splice(idx, 1);
    modelValue.value = rows;
};

/** 标量数组标签值归一：去首尾空白、丢弃空项（与后端节点列表归一化一致） */
const onTagsUpdate = (value: string[]) => {
    const next = (value ?? []).map((s) => String(s).trim()).filter(Boolean);
    modelValue.value = next;
};
</script>

<style scoped>
.nested-control {
    min-width: 0;
}

.nested-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px 12px;
    padding: 10px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
}

.nested-field {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
}

.nested-field-label {
    font-size: var(--font-size-xs, 12px);
    line-height: 1.4;
    color: var(--el-text-color-regular);
}

.required-mark {
    margin-right: 2px;
    color: var(--el-color-danger);
}

.nested-field-desc {
    font-size: var(--font-size-xs, 12px);
    color: var(--el-text-color-secondary);
}

.array-row {
    display: flex;
    align-items: center;
    gap: 8px;
}

.array-card {
    padding: 8px 10px;
    margin-bottom: 8px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
}

.array-card-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 6px;
}
</style>
