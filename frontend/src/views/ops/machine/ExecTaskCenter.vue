<template>
    <el-dialog v-model="visible" :title="dialogTitle" width="min(1200px, 92vw)" destroy-on-close :close-on-click-modal="false">
        <div class="ops-dialog-table">
            <data-table
                ref="dataTableRef"
                :page-api="execTaskApi.list"
                :before-query-fn="beforeQuery"
                :search-items="searchItems"
                :columns="columns"
                :card="false"
                scrollbar-always-on
                size="small"
            >
                <template #tableHeader>
                    <div class="flex flex-wrap items-center gap-2">
                        <el-button v-auth="'machine:task:run'" type="primary" size="small" icon="plus" @click="openCreate">{{
                            $t('machine.taskCreate')
                        }}</el-button>
                        <el-button size="small" text icon="refresh" :loading="refreshing" @click="refresh">{{ $t('common.refresh') }}</el-button>
                    </div>
                </template>
                <template #status="{ data }">
                    <el-tag :type="statusTag(data.status)" size="small" effect="plain">{{ $t(statusLabel(data.status)) }}</el-tag>
                </template>
                <template #attempt="{ data }"> {{ data.attempt }}/{{ data.retryTimes + 1 }} </template>
                <template #startTime="{ data }">
                    {{ data.startTime ? formatDate(data.startTime) : '-' }}
                </template>
                <template #endTime="{ data }">
                    {{ data.endTime ? formatDate(data.endTime) : '-' }}
                </template>
                <template #empty>
                    <el-empty :image-size="64" :description="$t('machine.taskEmpty')">
                        <el-button v-auth="'machine:task:run'" type="primary" size="small" icon="plus" @click="openCreate">{{
                            $t('machine.taskCreate')
                        }}</el-button>
                    </el-empty>
                </template>
            </data-table>
        </div>

        <auto-form-drawer
            v-model:visible="editVisible"
            :title="$t('machine.taskCreate')"
            :items="items"
            :data="editForm"
            size="min(640px, 92vw)"
            append-to-body
            :confirm-api="submit"
            @submitted="refresh"
        >
            <template #cmd="{ form }">
                <monaco-editor v-model="form.cmd" language="shell" height="240px" />
            </template>
        </auto-form-drawer>

        <el-dialog v-model="detailVisible" :title="detail?.name || $t('machine.taskDetail')" width="min(960px, 92vw)" destroy-on-close append-to-body>
            <el-scrollbar always-on max-height="72vh">
                <el-descriptions v-if="detail" :column="2" border size="small">
                    <el-descriptions-item :label="$t('common.status')">
                        <el-tag :type="statusTag(detail.status)" size="small" effect="plain">{{ $t(statusLabel(detail.status)) }}</el-tag>
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.taskAttempt')">{{ detail.attempt }}/{{ detail.retryTimes + 1 }}</el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.taskStartTime')">{{
                        detail.startTime ? formatDate(detail.startTime) : '-'
                    }}</el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.taskEndTime')">{{ detail.endTime ? formatDate(detail.endTime) : '-' }}</el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.taskCommand')" :span="2">
                        <pre class="task-command">{{ detail.cmd }}</pre>
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.taskResult')" :span="2">
                        <pre class="task-output">{{ detail.result || '-' }}</pre>
                    </el-descriptions-item>
                    <el-descriptions-item v-if="detail.error" :label="$t('machine.taskError')" :span="2">
                        <pre class="task-output task-error">{{ detail.error }}</pre>
                    </el-descriptions-item>
                </el-descriptions>
            </el-scrollbar>
        </el-dialog>
    </el-dialog>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { enumLabel, enumTagType } from '@/common/Enum';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import DataTable from '@/components/data-table/DataTable.vue';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import { Msg, useI18nConfirm, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { execTaskApi } from './api';
import { MachineExecTaskStatusEnum } from './enums';
import type { MachineExecTask, MachineExecTaskForm } from './types';

const { t } = useI18n();

const visible = defineModel<boolean>('visible', { default: false });
const machineCode = defineModel<string>('machineCode', { default: '' });
const authCertCode = defineModel<string>('authCertCode', { default: '' });
const machineName = defineModel<string>('machineName', { default: '' });
const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const editVisible = ref(false);
const editForm = ref<Partial<MachineExecTaskForm>>({});
const detailVisible = ref(false);
const detail = ref<MachineExecTask | null>(null);
const refreshing = ref(false);
const pendingTaskIds = ref(new Set<number>());
const searchItems = [SearchItem.input('name', 'common.name').withPlaceholder('machine.taskSearchPlaceholder')];
const dialogTitle = computed(() => (machineName.value ? `${machineName.value} · ${t('machine.taskCenter')}` : t('machine.taskCenter')));
let refreshTimer: ReturnType<typeof setInterval> | null = null;

const items = defineFormItems<MachineExecTaskForm>([
    { prop: 'name', label: 'common.name', required: true },
    { prop: 'cmd', label: 'machine.taskCommand', slot: 'cmd', required: true, span: 24 },
    { prop: 'timeoutSeconds', label: 'machine.taskTimeout', type: 'number', min: 1, max: 600, defaultValue: 60 },
    { prop: 'retryTimes', label: 'machine.taskRetryTimes', type: 'number', min: 0, max: 5, defaultValue: 0 },
]);

const columns = [
    TableColumn.new('name', 'common.name').setFlexible(),
    TableColumn.new('status', 'common.status').isSlot('status'),
    TableColumn.new('attempt', 'machine.taskAttempt').isSlot('attempt'),
    TableColumn.new('startTime', 'machine.taskStartTime').isSlot('startTime'),
    TableColumn.new('endTime', 'machine.taskEndTime').isSlot('endTime'),
    TableColumn.new('error', 'machine.taskError').setFlexible(),
    TableColumn.new('action', 'common.operation')
        .alignCenter()
        .setActions<MachineExecTask>([
            { key: 'detail', label: 'common.detail', type: 'primary', onClick: (row) => openDetail(row) },
            {
                key: 'cancel',
                label: 'machine.taskCancel',
                type: 'danger',
                perm: 'machine:task:run',
                show: (row) => row.status === MachineExecTaskStatusEnum.Pending.value || row.status === MachineExecTaskStatusEnum.Running.value,
                loading: (row) => pendingTaskIds.value.has(row.id),
                onClick: (row) => cancel(row),
            },
            {
                key: 'retry',
                label: 'machine.taskRetry',
                type: 'warning',
                perm: 'machine:task:run',
                show: (row) => row.status !== MachineExecTaskStatusEnum.Pending.value && row.status !== MachineExecTaskStatusEnum.Running.value,
                loading: (row) => pendingTaskIds.value.has(row.id),
                onClick: (row) => retry(row),
            },
            {
                key: 'delete',
                label: 'common.delete',
                type: 'danger',
                perm: 'machine:task:del',
                show: (row) => row.status !== MachineExecTaskStatusEnum.Pending.value && row.status !== MachineExecTaskStatusEnum.Running.value,
                loading: (row) => pendingTaskIds.value.has(row.id),
                onClick: (row) => remove(row),
            },
        ]),
];

const statusLabel = (status: number) => enumLabel(MachineExecTaskStatusEnum, status, t);
const statusTag = (status: number) => enumTagType(MachineExecTaskStatusEnum, status);
const beforeQuery = (query: Record<string, unknown>) => ({ ...query, machineCode: machineCode.value });
const refresh = async () => {
    if (!dataTableRef.value || refreshing.value) return;
    refreshing.value = true;
    try {
        await dataTableRef.value.search();
    } finally {
        refreshing.value = false;
    }
};
const silentRefresh = () => {
    void dataTableRef.value?.search();
};

const withTaskPending = async (taskId: number, action: () => Promise<void>) => {
    if (pendingTaskIds.value.has(taskId)) return;
    pendingTaskIds.value.add(taskId);
    try {
        await action();
    } catch {
        // 失败已由统一请求层提示，行内按钮恢复可点以便重试
    } finally {
        pendingTaskIds.value.delete(taskId);
    }
};

const openCreate = () => {
    editForm.value = { machineCode: machineCode.value, authCertCode: authCertCode.value, timeoutSeconds: 60, retryTimes: 0 };
    editVisible.value = true;
};

const submit = async (form: Partial<MachineExecTaskForm>) => {
    const payload: MachineExecTaskForm = {
        ...form,
        machineCode: machineCode.value,
        authCertCode: authCertCode.value,
        name: form.name ?? '',
        cmd: form.cmd ?? '',
    };
    await execTaskApi.create.request(payload);
};

const openDetail = async (task: MachineExecTask) => {
    try {
        detail.value = await execTaskApi.detail.request({ id: task.id });
        detailVisible.value = true;
    } catch {
        // 失败已由统一请求层提示，保持当前列表
    }
};

const cancel = async (task: MachineExecTask) => {
    if (!(await useI18nConfirm('machine.taskCancelConfirm', { name: task.name }))) return;
    await withTaskPending(task.id, async () => {
        await execTaskApi.cancel.request({ id: task.id });
        Msg.success('machine.taskCancelRequested');
        await refresh();
    });
};

const retry = async (task: MachineExecTask) => {
    if (!(await useI18nConfirm('machine.taskRetryConfirm', { name: task.name }))) return;
    await withTaskPending(task.id, async () => {
        await execTaskApi.retry.request({ id: task.id });
        Msg.success('machine.taskRetryRequested');
        await refresh();
    });
};

const remove = async (task: MachineExecTask) => {
    if (!(await useI18nDeleteConfirm(task.name))) return;
    await withTaskPending(task.id, async () => {
        await execTaskApi.delete.request({ id: task.id });
        Msg.deleteSuccess();
        await refresh();
    });
};

watch(
    visible,
    (isVisible) => {
        if (refreshTimer) clearInterval(refreshTimer);
        refreshTimer = null;
        if (!isVisible) return;
        nextTick(() => {
            void refresh();
        });
        refreshTimer = setInterval(silentRefresh, 3000);
    },
    { immediate: true }
);
onBeforeUnmount(() => {
    if (refreshTimer) clearInterval(refreshTimer);
});
</script>

<style scoped>
.task-command,
.task-output {
    margin: 0;
    max-height: 260px;
    overflow: auto;
    white-space: pre-wrap;
    word-break: break-word;
    font-family: JetBrainsMono, monaco, Consolas, monospace;
    font-size: var(--font-size-xs);
}
.task-error {
    color: var(--el-color-danger);
}
</style>
