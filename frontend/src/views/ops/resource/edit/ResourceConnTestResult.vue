<template>
    <div class="resource-conn-result">
        <el-alert :type="alertType" :closable="false" show-icon class="mb-2">
            <template #title>
                <span class="font-medium">{{ result.message || $t('resource.connTestDone') }}</span>
            </template>
            <template #default>
                <span class="text-xs">{{ $t('resource.connDuration') }}: {{ result.durationMs }} ms</span>
            </template>
        </el-alert>
        <div v-if="detailRows.length" :style="{ height: detailHeight }">
            <data-table
                :data="detailRows"
                :columns="columns"
                :pageable="false"
                :card="false"
                :tool-button="false"
                :search-items="[]"
                size="small"
                border
            >
                <template #label="{ data }">
                    <span class="break-all">{{ data.label || data.key }}</span>
                </template>
                <template #value="{ data }">
                    <span class="break-all">{{ data.value || '-' }}</span>
                </template>
                <template #status="{ data }">
                    <el-tag size="small" :type="statusTagType(String(data.status ?? ''))">{{ data.status || '-' }}</el-tag>
                </template>
            </data-table>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn, toTableRows } from '@/components/data-table';
import type { ResourceConnTestResult, ResourceDiagnosticItem } from '../types';

/**
 * 通用连接测试结果展示（耗时 / 消息 / 结构化诊断项）
 *
 * 各资源类型特有的诊断信息（db TLS 状态、redis 集群状态等）统一由后端以 Details 下发，
 * 本组件不含任何类型分支；诊断表统一走 DataTable 静态列表（不分页、裸容器）。
 */
const props = defineProps<{
    result: ResourceConnTestResult;
}>();

const detailRows = computed(() => toTableRows(props.result.details ?? []));
const detailHeight = computed(() => `${Math.min(280, 88 + detailRows.value.length * 36)}px`);

const columns = [
    TableColumn.new('label', 'resource.diagnosticItem')
        .isSlot('label')
        .setSlotText<ResourceDiagnosticItem>((row) => row.label || row.key),
    TableColumn.new('value', 'resource.diagnosticValue')
        .isSlot('value')
        .setSlotText<ResourceDiagnosticItem>((row) => row.value || '-'),
    TableColumn.new('status', 'common.status')
        .isSlot('status')
        .setSlotText<ResourceDiagnosticItem>((row) => row.status || '-'),
];

const alertType = computed<'success' | 'warning' | 'error'>(() => {
    const details = props.result.details ?? [];
    if (details.some((d) => d.status === 'error')) {
        return 'error';
    }
    if (details.some((d) => d.status === 'warn')) {
        return 'warning';
    }
    return 'success';
});

const statusTagType = (status: string): 'success' | 'warning' | 'danger' | 'info' => {
    if (status === 'ok') {
        return 'success';
    }
    if (status === 'warn') {
        return 'warning';
    }
    if (status === 'error') {
        return 'danger';
    }
    return 'info';
};
</script>
