<template>
    <div class="resource-attr-manage h-full flex min-h-0">
        <el-splitter class="h-full w-full">
            <!-- 左侧：资源类型列表（含所有类型通用） -->
            <el-splitter-panel size="220px" min="180px">
                <el-card class="h-full" body-class="p-2 h-full flex flex-col">
                    <div class="px-2 py-1 text-xs text-(--el-text-color-secondary)">{{ $t('resource.attr.typeList') }}</div>
                    <div class="flex-1 min-h-0 overflow-auto flex flex-col gap-1">
                        <button
                            v-for="t in typeOptions"
                            :key="t.type"
                            type="button"
                            class="resource-attr-type-item"
                            :class="{ 'is-active': t.type === selectedType }"
                            :data-testid="`resource-attr-type-${t.type}`"
                            @click="selectType(t.type)"
                        >
                            <SvgIcon
                                v-if="t.icon"
                                :name="t.icon?.name"
                                :color="t.icon?.color"
                                class="text-sm shrink-0"
                            />
                            <span class="truncate">{{ $t(t.labelKey) }}</span>
                        </button>
                    </div>
                </el-card>
            </el-splitter-panel>

            <!-- 右侧：属性定义表格（统一 DataTable） -->
            <el-splitter-panel>
                <el-card class="h-full" body-class="p-2 h-full flex flex-col">
                    <el-alert
                        v-if="rebuilding"
                        class="mb-2 shrink-0"
                        type="warning"
                        :closable="false"
                        show-icon
                        :title="$t('resource.attr.rebuilding')"
                        :description="$t('resource.attr.rebuildingTip')"
                    />
                    <el-alert
                        v-if="failed"
                        class="mb-2 shrink-0"
                        type="error"
                        :closable="false"
                        show-icon
                        :title="$t('resource.attr.stateFailed')"
                        :description="failedText"
                    />

                    <div class="flex-1 min-h-0">
                        <data-table
                            :data="defs"
                            :columns="columns"
                            :pageable="false"
                            :card="false"
                            :tool-button="false"
                            :search-items="[]"
                        >
                            <template #tableHeader>
                                <div class="flex items-center gap-2">
                                    <el-button
                                        v-auth="'resource:attr:save'"
                                        type="primary"
                                        icon="plus"
                                        :disabled="blocked"
                                        data-testid="resource-attr-create"
                                        @click="openCreate"
                                    >
                                        {{ $t('common.create') }}
                                    </el-button>
                                    <el-button icon="refresh" @click="reload">{{ $t('common.refresh') }}</el-button>
                                </div>
                            </template>

                            <!-- 空态兼做教学：首次进页面对「属性是什么」零认知，给出下一步动作 -->
                            <template #empty>
                                <div class="py-10 text-center">
                                    <div class="text-sm text-(--el-text-color-primary)">{{ $t('common.empty') }}</div>
                                    <div class="mt-1 text-xs text-(--el-text-color-secondary)">{{ $t('resource.attr.emptyGuide') }}</div>
                                </div>
                            </template>

                            <template #dataType="{ data }">{{ dataTypeLabel(data.dataType) }}</template>
                            <template #flags="{ data }">
                                <span v-if="!attrFlags(data).length" class="text-(--app-text-meta)">-</span>
                                <el-tag v-for="f in attrFlags(data)" :key="f" size="small" type="info" class="mr-1">{{ f }}</el-tag>
                            </template>
                        </data-table>
                    </div>
                </el-card>
            </el-splitter-panel>
        </el-splitter>

        <auto-form-drawer
            v-model:visible="edit.visible"
            :title="edit.title"
            :items="items"
            :data="edit.form"
            size="40%"
            :confirm-api="onSave"
            @opened="onFormOpened"
            @submitted="onSaved"
            @cancel="edit.visible = false"
        />
    </div>
</template>

<script lang="ts" setup>
import { computed, onMounted, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import SvgIcon from '@/components/svg-icon/index.vue';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { resourceAttrApi } from '../api';
import { invalidateResourceTypes, useResourceTypes } from '../model/useResourceTypes';
import { ALL_TYPES, buildTypeAxis } from '../model/typeAxis';
import type { AttrDataType, AttrDataTypeCaps, AttrDefSpec, BigIntLike, ResourceAttrDef, ResourceAttrDefSaveReq, ResourceTypeDesc, ResourceTypeState } from '../types';

interface AttrDefForm {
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

const STATE_READY = 1;
const STATE_REBUILDING = 2;
const STATE_FAILED = 3;

const { t } = useI18n();
const { viewableTypes, load } = useResourceTypes();

/**
 * 录入契约（服务端 /resource-attrs/datatypes 下发）：数据类型清单、每个类型能开哪些能力位、
 * attrKey 格式与保留键。界面不再自行维护这些规则，新增数据类型只改后端声明表。
 */
const spec = ref<AttrDefSpec | null>(null);

/** 可录入的数据类型下拉（creatable=false 的类型不出现，如 object） */
const dataTypeOptions = computed(() => (spec.value?.dataTypes ?? []).filter((d) => d.creatable));

/** 取某数据类型的能力声明；未下发时按「全部不允许」处理，避免误放开后端会拒绝的组合 */
const capsOf = (dt: AttrDataType | undefined): AttrDataTypeCaps | undefined =>
    spec.value?.dataTypes.find((d) => d.value === dt);

const canSearchable = (dt?: AttrDataType) => capsOf(dt)?.searchable ?? false;
const canUnique = (dt?: AttrDataType) => capsOf(dt)?.unique ?? false;
const canListVisible = (dt?: AttrDataType) => capsOf(dt)?.listVisible ?? false;
const canDefaultValue = (dt?: AttrDataType) => capsOf(dt)?.defaultValue ?? false;
const needsOptions = (dt?: AttrDataType) => capsOf(dt)?.requiresOptions ?? false;
const canNumericRules = (dt?: AttrDataType) => capsOf(dt)?.rulesNumeric ?? false;
const canStringRules = (dt?: AttrDataType) => capsOf(dt)?.rulesString ?? false;
/** 该类型能否声明校验规则：不支持却填了规则等于「配了永不生效」，故直接不出现该字段 */
const canRules = (dt?: AttrDataType) => canNumericRules(dt) || canStringRules(dt);

const selectedType = ref(0);
const defs = ref<ResourceAttrDef[]>([]);
const states = ref<ResourceTypeState[]>([]);
const loading = ref(false);

// 类型轴条目（与统一列表切换条、资源树筛选 chip 同源）；「全部」是轴上的 0 值，
// 不再伪造一条 ResourceTypeDesc 塞进清单——那需要 as 断言骗过编译器，且带着永远为空的假字段
const typeOptions = computed(() => [
    { type: ALL_TYPES, key: 'all', labelKey: 'resource.attr.allTypes', icon: undefined },
    ...buildTypeAxis(viewableTypes.value),
]);

/** 当前作用域涉及的维护状态（全局定义影响全部类型） */
const scopedStates = computed(() => {
    if (selectedType.value === 0) {
        return states.value;
    }
    return states.value.filter((s) => s.resourceType === selectedType.value);
});
const rebuilding = computed(() => scopedStates.value.some((s) => s.state === STATE_REBUILDING));
const failed = computed(() => scopedStates.value.some((s) => s.state === STATE_FAILED));
const failedText = computed(() => {
    const errors = scopedStates.value
        .filter((s) => s.state === STATE_FAILED && s.lastError)
        .map((s) => s.lastError)
        .filter(Boolean);
    return errors.length ? errors.join('; ') : t('resource.attr.stateFailedTip');
});
const blocked = computed(() => rebuilding.value);

const dataTypeLabel = (dt: string) => t(capsOf(dt)?.labelKey ?? dt);

/** 能力徽章：四个是/否列合并成一列，未开启的不渲染（满屏「否」是噪音），列数 11→8 */
const attrFlags = (row: ResourceAttrDef): string[] => {
    const out: string[] = [];
    if (row.required) {
        out.push(t('resource.attr.required'));
    }
    if (row.uniqueAttr) {
        out.push(t('resource.attr.uniqueAttr'));
    }
    if (row.searchable) {
        out.push(t('resource.attr.searchable'));
    }
    if (row.listVisible) {
        out.push(t('resource.attr.listVisible'));
    }
    return out;
};

/** 列声明：能力标记合并为单列徽章；操作列由 DataTable 行内操作统一渲染 */
const columns = computed<TableColumn[]>(() => [
    TableColumn.new('attrKey', 'resource.attr.attrKey'),
    TableColumn.new('label', 'resource.attr.label'),
    TableColumn.new('dataType', 'resource.attr.dataType')
        .isSlot('dataType')
        .setSlotText<ResourceAttrDef>((row) => dataTypeLabel(row.dataType)),
    TableColumn.new('flags', 'resource.attr.flags')
        .isSlot('flags')
        .setSlotText<ResourceAttrDef>((row) => attrFlags(row).join(' ')),
    TableColumn.new('groupKey', 'resource.attr.groupKey'),
    TableColumn.new('sort', 'resource.attr.sort').alignCenter(),
    TableColumn.new('description', 'resource.attr.description'),
    TableColumn.new('action', 'common.operation')
        .fixedRight()
        .alignCenter()
        .setActions<ResourceAttrDef>([
            {
                key: 'edit',
                label: 'common.edit',
                type: 'primary',
                perm: 'resource:attr:save',
                disabled: () => blocked.value,
                onClick: (row) => openEdit(row),
            },
            {
                key: 'del',
                label: 'common.delete',
                type: 'danger',
                perm: 'resource:attr:del',
                disabled: () => blocked.value,
                onClick: (row) => onDelete(row),
            },
        ]),
]);

const parseOptionLines = (text: string): { value: string; label: string }[] | null => {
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

const optionsToLines = (options: string): string => {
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
const applyConstraints = (form: AttrDefForm) => {
    if (!canSearchable(form.dataType)) {
        form.searchable = false;
    }
    if (!canUnique(form.dataType)) {
        form.uniqueAttr = false;
    }
    if (!canListVisible(form.dataType)) {
        form.listVisible = false;
    }
    if (!canDefaultValue(form.dataType)) {
        form.defaultValue = '';
    }
    // 字段已隐藏的配置一并清空：只隐藏不清理会把上一类型填的 options/rules 原样提交，被后端拒绝
    if (!needsOptions(form.dataType)) {
        form.options = '';
    }
    if (!canRules(form.dataType)) {
        form.rules = '';
    }
    if (form.uniqueAttr) {
        form.searchable = true;
    }
};

const items = defineFormItems<AttrDefForm>([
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
            const pattern = spec.value?.keyPattern;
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
            return key !== spec.value?.reservedKey || 'resource.attr.attrKeyPlaceholder';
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
        options: () => Promise.resolve(dataTypeOptions.value.map((d) => ({ value: d.value, label: d.labelKey }))),
        onChange: (_val, form) => applyConstraints(form),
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

const edit = reactive<{ visible: boolean; title: string; form: Partial<AttrDefForm> }>({
    visible: false,
    title: '',
    form: {},
});

const { onOpened: onFormOpened, requireForm } = useAutoFormModel<AttrDefForm>();

const initialForm = (resourceType: number): AttrDefForm => ({
    resourceType,
    attrKey: '',
    label: '',
    // 默认类型取服务端下发的首个可录入类型：界面不写死具体类型名（契约未到位时留空，由用户选择）
    dataType: dataTypeOptions.value[0]?.value ?? '',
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

const openCreate = () => {
    edit.title = t('resource.attr.createTitle');
    edit.form = initialForm(selectedType.value);
    edit.visible = true;
};

const openEdit = (row: ResourceAttrDef) => {
    edit.title = t('resource.attr.editTitle');
    edit.form = {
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
    };
    edit.visible = true;
};

const onSave = async () => {
    const form = requireForm();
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
        rules: canRules(form.dataType) ? (form.rules ?? '').trim() : '',
        defaultValue: canDefaultValue(form.dataType) ? (form.defaultValue ?? '').trim() : '',
        description: (form.description ?? '').trim(),
    };
    if (needsOptions(form.dataType)) {
        const opts = parseOptionLines(form.options ?? '');
        if (!opts) {
            Msg.error('resource.attr.optionsInvalid');
            throw new Error('invalid options');
        }
        payload.options = JSON.stringify(opts);
    } else {
        payload.options = '';
    }
    await resourceAttrApi.save.request(payload);
    invalidateResourceTypes();
};

const onSaved = () => {
    edit.visible = false;
    void reload();
};

/** 删除中的定义 id：防连点叠加确认框/重复删除 */
const deletingIds = new Set<string>();
const onDelete = async (row: ResourceAttrDef) => {
    const id = String(row.id);
    if (deletingIds.has(id)) {
        return;
    }
    deletingIds.add(id);
    try {
        if (!(await useI18nConfirm('resource.attr.deleteConfirm', { label: row.label }))) {
            return;
        }
        try {
            await resourceAttrApi.del.request({ id: row.id });
            Msg.deleteSuccess();
            invalidateResourceTypes();
            void reload();
        } catch {
            // 失败原因由统一请求层 toast；保留当前列表
        }
    } finally {
        deletingIds.delete(id);
    }
};

const loadStates = async () => {
    try {
        states.value = (await resourceAttrApi.state.request()) ?? [];
    } catch {
        // 状态读取失败不阻塞列表；保存时服务端仍会 fail-closed 校验
    }
};

let defsSeq = 0;

const loadDefs = async () => {
    const seq = ++defsSeq;
    loading.value = true;
    try {
        const list = (await resourceAttrApi.list.request({ type: selectedType.value })) ?? [];
        if (seq === defsSeq) {
            defs.value = list;
        }
    } catch {
        // 失败由统一请求层 toast；保留上次列表避免表格被清空
    } finally {
        if (seq === defsSeq) {
            loading.value = false;
        }
    }
};

const reload = () => {
    void loadStates();
    void loadDefs();
};

/** 录入契约是静态声明，进页面取一次即可（失败时界面按「全不可开」保守处理） */
const loadSpec = async () => {
    try {
        spec.value = await resourceAttrApi.spec.request();
    } catch {
        // 失败原因由统一请求层 toast；保留空契约按保守策略渲染
    }
};

const selectType = (type: number) => {
    if (type === selectedType.value) {
        return;
    }
    selectedType.value = type;
    void loadDefs();
};

onMounted(async () => {
    // 契约先行：数据类型下拉与开关可用性都依赖它
    void loadSpec();
    try {
        await load();
    } catch {
        // 类型清单失败由请求层 toast；仍尝试加载属性列表（后端按类型返回）
    }
    reload();
});
</script>

<style scoped>
.resource-attr-type-item {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  height: 32px;
  padding: 0 10px;
  font-size: var(--font-size-sm, 13px);
  color: var(--el-text-color-regular);
  background: var(--el-fill-color-blank);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  cursor: pointer;
  text-align: left;
  transition:
    background-color 0.15s var(--ease-out-quart),
    color 0.15s var(--ease-out-quart),
    border-color 0.15s var(--ease-out-quart);
}
.resource-attr-type-item:hover {
  color: var(--app-color-primary-readable);
  border-color: var(--el-color-primary-light-5);
}
.resource-attr-type-item.is-active {
  /* 主色激活文字吃可读档（浅蓝底 #409eff 不达 AA），底色/描边仍用原梯度 */
  color: var(--app-color-primary-readable);
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary-light-5);
  font-weight: 600;
}
</style>
