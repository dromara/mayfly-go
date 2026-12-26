<template>
    <div class="resource-conn-result">
        <el-alert :type="alertType" :closable="false" show-icon class="mb-2">
            <template #title>
                <span class="font-medium">{{ messageText }}</span>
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
                    <span class="break-all">{{ labelText(data) }}</span>
                </template>
                <template #value="{ data }">
                    <span class="break-all">{{ valueText(data) }}</span>
                </template>
                <template #status="{ data }">
                    <el-tag size="small" :type="statusTagType(String(data.status ?? ''))">{{ statusText(data.status) }}</el-tag>
                </template>
            </data-table>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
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

const { t } = useI18n();

/** 后端固定诊断词（英文协议词）→ i18n key；动态错误文本保留原文 */
const FIXED_MESSAGE_KEYS: Record<string, string> = {
    ok: 'resource.diagOk',
    'auth cert is required': 'resource.authCertRequired',
};
const FIXED_STATUS_KEYS: Record<string, string> = {
    ok: 'resource.diagStatus.ok',
    warn: 'resource.diagStatus.warn',
    error: 'resource.diagStatus.error',
};
const FIXED_LABEL_KEYS: Record<string, string> = {
    authCert: 'resource.diagLabel.authCert',
    endpoint: 'resource.diagLabel.endpoint',
    dialect: 'resource.diagLabel.dialect',
    tls: 'resource.diagLabel.tls',
    tlsAvailable: 'resource.diagLabel.tlsAvailable',
    tlsNote: 'resource.diagLabel.tlsNote',
    database: 'resource.diagLabel.database',
    version: 'resource.diagLabel.version',
    protocol: 'resource.diagLabel.protocol',
    auth: 'resource.diagLabel.auth',
    mode: 'resource.diagLabel.mode',
    error: 'resource.diagLabel.error',
};
const FIXED_VALUE_KEYS: Record<string, string> = {
    ok: 'resource.diagValue.ok',
    missing: 'resource.diagValue.missing',
    plaintext: 'resource.diagValue.plaintext',
};

const messageText = computed(() => {
    const message = props.result.message;
    if (!message) {
        return t('resource.connTestDone');
    }
    const key = FIXED_MESSAGE_KEYS[message];
    return key ? t(key) : message;
});

const labelText = (row: ResourceDiagnosticItem) => {
    const token = row.label || row.key;
    if (!token) {
        return '-';
    }
    const key = FIXED_LABEL_KEYS[token];
    return key ? t(key) : token;
};

const valueText = (row: ResourceDiagnosticItem) => {
    const value = row.value;
    if (!value) {
        return '-';
    }
    const key = FIXED_VALUE_KEYS[value];
    return key ? t(key) : value;
};

const statusText = (status?: string) => {
    if (!status) {
        return '-';
    }
    const key = FIXED_STATUS_KEYS[status];
    return key ? t(key) : status;
};

const detailRows = computed(() => toTableRows(props.result.details ?? []));
const detailHeight = computed(() => `${Math.min(280, 88 + detailRows.value.length * 36)}px`);

const columns = [
    TableColumn.new('label', 'resource.diagnosticItem')
        .isSlot('label')
        .setSlotText<ResourceDiagnosticItem>((row) => labelText(row)),
    TableColumn.new('value', 'resource.diagnosticValue')
        .isSlot('value')
        .setSlotText<ResourceDiagnosticItem>((row) => valueText(row)),
    TableColumn.new('status', 'common.status')
        .isSlot('status')
        .setSlotText<ResourceDiagnosticItem>((row) => statusText(row.status)),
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
