<template>
    <div class="resource-attr-manage h-full flex min-h-0">
        <el-splitter class="h-full w-full">
            <!-- 左侧：资源类型筛选列表（含「全部类型」） -->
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
import SvgIcon from '@/components/svg-icon/index.vue';
import { AutoFormDrawer } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { resourceAttrApi } from '../api';
import { invalidateResourceTypes, useResourceTypes } from '../model/useResourceTypes';
import { ALL_TYPES, buildTypeAxis } from '../model/typeAxis';
import { attrFlagsOf, buildAttrColumns } from './attrColumns';
import {
    attrDefToForm,
    buildAttrFormItems,
    buildResourceTypeOptions,
    createAttrCapabilities,
    initialAttrForm,
    toAttrSaveReq,
    type AttrDefForm,
} from './attrForm';
import type { AttrDefSpec, ResourceAttrDef, ResourceTypeState } from '../types';

const STATE_REBUILDING = 2;
const STATE_FAILED = 3;

const { t } = useI18n();
const { viewableTypes, load } = useResourceTypes();

/** 录入契约（服务端 /resource-attrs/datatypes 下发）：数据类型清单、能力位、attrKey 格式与保留键 */
const spec = ref<AttrDefSpec | null>(null);
const caps = createAttrCapabilities(spec);

/** 可录入的数据类型下拉（creatable=false 的类型不出现，如 object） */
const dataTypeOptions = computed(() => (spec.value?.dataTypes ?? []).filter((d) => d.creatable));

const selectedType = ref(ALL_TYPES);
const defs = ref<ResourceAttrDef[]>([]);
const states = ref<ResourceTypeState[]>([]);
const loading = ref(false);

// 类型轴条目（与统一列表切换条、资源树筛选 chip 同源）；「全部类型」是轴上的 0 值，
// 列表显示所有归属的属性定义（含全局定义与各类型专属）
const typeOptions = computed(() => [
    { type: ALL_TYPES, key: 'all', labelKey: 'resource.attr.allTypes', icon: undefined },
    ...buildTypeAxis(viewableTypes.value),
]);

/** 归属类型选项：0=所有类型通用（全局定义），其余为已注册资源类型 */
const resourceTypeOptions = computed(() => buildResourceTypeOptions(viewableTypes.value));

/** 当前作用域涉及的维护状态（全局定义影响全部类型） */
const scopedStates = computed(() => {
    if (selectedType.value === ALL_TYPES) {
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

const dataTypeLabel = (dt: string) => t(caps.capsOf(dt)?.labelKey ?? dt);
const resourceTypeLabel = (type: number) => {
    if (type === ALL_TYPES) {
        return t('resource.attr.globalType');
    }
    const desc = viewableTypes.value.find((d) => d.type === type);
    return desc ? t(desc.label) : String(type);
};
const attrFlags = (row: ResourceAttrDef) => attrFlagsOf(row, t);

const items = buildAttrFormItems({
    caps,
    spec: () => spec.value,
    dataTypeOptions: () => dataTypeOptions.value,
    resourceTypeOptions: () => resourceTypeOptions.value,
    canPickResourceType: () => selectedType.value === ALL_TYPES,
});

const edit = reactive<{ visible: boolean; title: string; form: Partial<AttrDefForm> }>({
    visible: false,
    title: '',
    form: {},
});

const { onOpened: onFormOpened, requireForm } = useAutoFormModel<AttrDefForm>();

const openCreate = () => {
    edit.title = t('resource.attr.createTitle');
    edit.form = initialAttrForm(selectedType.value, dataTypeOptions.value[0]?.value ?? '');
    edit.visible = true;
};

const openEdit = (row: ResourceAttrDef) => {
    edit.title = t('resource.attr.editTitle');
    edit.form = attrDefToForm(row);
    edit.visible = true;
};

const onSave = async () => {
    const form = requireForm();
    const payload = toAttrSaveReq(form, caps);
    if (!payload) {
        Msg.error('resource.attr.optionsInvalid');
        throw new Error('invalid options');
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

const columns = computed(() =>
    buildAttrColumns({
        t,
        dataTypeLabel,
        resourceTypeLabel,
        isBlocked: () => blocked.value,
        onEdit: openEdit,
        onDelete,
    })
);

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
