<template>
    <div class="resource-change-tab flex-1 min-h-0 flex flex-col">
        <data-table
            ref="dataTableRef"
            :page-api="resourceApi.changes"
            :columns="columns"
            v-model:query-form="query"
            :card="false"
            :tool-button="false"
            :search-items="[]"
            size="small"
            border
        >
            <template #empty>
                <div class="py-10 text-center">
                    <div class="text-sm text-(--el-text-color-primary)">{{ $t('common.empty') }}</div>
                    <div class="mt-1 text-xs text-(--el-text-color-secondary)">{{ $t('resource.changesEmpty') }}</div>
                </div>
            </template>
            <template #action="{ data }">
                <el-tag size="small" :type="actionTagType(data.action)">{{ actionLabel(data.action) }}</el-tag>
            </template>
            <template #diff="{ data }">
                <!-- 人话行而非裸 JSON：审计表是给运维读的，每行「字段：旧 → 新」；
                     敏感键只显「已变更」；等宽字体显式声明（pre 默认 mono 会被全局字体栈覆盖） -->
                <pre class="diff-lines font-mono text-xs whitespace-pre-wrap break-all m-0">{{ formatDiff(data.diff) }}</pre>
            </template>
        </data-table>
    </div>
</template>

<script lang="ts" setup>
import { reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { resourceApi } from '../api';
import { formatDiffText } from './diffText';
import type { ResourceChangeVO } from '../types';

/** 变更记录页签：展示资源的创建/修改/删除 diff（敏感值仅记录 changed） */
const props = defineProps<{ code: string }>();

const { t } = useI18n();

const dataTableRef = ref<InstanceType<typeof DataTable>>();
const query = reactive<Record<string, any>>({ code: props.code });

const ACTION_LABEL_KEYS: Record<string, string> = {
    create: 'resource.actionCreate',
    update: 'resource.actionUpdate',
    delete: 'resource.actionDelete',
    status: 'resource.actionStatus',
};

const actionLabel = (action: string) => {
    const key = ACTION_LABEL_KEYS[action];
    return key ? t(key) : action;
};

const actionTagType = (action: string): 'success' | 'danger' | 'warning' | 'primary' => {
    if (action === 'create') {
        return 'success';
    }
    if (action === 'delete') {
        return 'danger';
    }
    if (action === 'status') {
        return 'warning';
    }
    return 'primary';
};

// diff 文案渲染在 diffText.ts 纯函数（可单测），这里只做模板接线
const formatDiff = (diff: string) => formatDiffText(diff, t);

const columns = [
    TableColumn.new('action', 'resource.changeAction')
        .isSlot('action')
        .setSlotText<ResourceChangeVO>((row) => actionLabel(row.action)),
    TableColumn.new('diff', 'resource.changeDiff')
        .isSlot('diff')
        .setSlotText<ResourceChangeVO>((row) => formatDiff(row.diff))
        .setMinWidth(260),
    TableColumn.new('creator', 'common.creator'),
    TableColumn.new('createTime', 'common.createTime').isTime(),
];

watch(
    () => props.code,
    async (val) => {
        query.code = val;
        query.pageNum = 1;
        await dataTableRef.value?.search();
    }
);
</script>
