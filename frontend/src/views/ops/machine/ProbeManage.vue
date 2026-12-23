<template>
    <el-dialog v-model="visible" :title="dialogTitle" width="min(1120px, 92vw)" destroy-on-close :close-on-click-modal="false">
        <div class="ops-dialog-table">
            <data-table
                ref="dataTableRef"
                :page-api="probeApi.list"
                :before-query-fn="beforeQuery"
                :search-items="searchItems"
                :columns="columns"
                :card="false"
                scrollbar-always-on
                size="small"
            >
                <template #tableHeader>
                    <div class="flex flex-wrap items-center gap-2">
                        <el-button v-auth="'machine:probe:save'" type="primary" size="small" icon="plus" @click="openEdit()">{{
                            $t('machine.probeCreate')
                        }}</el-button>
                        <el-button size="small" text icon="refresh" :loading="refreshing" @click="refresh">{{ $t('common.refresh') }}</el-button>
                    </div>
                </template>
                <template #type="{ data }">
                    {{ typeLabel(data.type) }}
                </template>
                <template #target="{ data }">
                    <span class="font-mono">{{ data.target }}{{ data.type !== MachineProbeTypeEnum.Http.value && data.port ? `:${data.port}` : '' }}</span>
                </template>
                <template #status="{ data }">
                    <el-tag :type="statusTag(data.status)" size="small" effect="plain">{{ $t(statusLabel(data.status)) }}</el-tag>
                </template>
                <template #enabled="{ data }">
                    <el-tag :type="data.enabled === 1 ? 'success' : 'info'" size="small" effect="plain">{{
                        $t(data.enabled === 1 ? 'common.enable' : 'common.disable')
                    }}</el-tag>
                </template>
                <template #lastCheckTime="{ data }">
                    {{ data.lastCheckTime ? formatDate(data.lastCheckTime) : '-' }}
                </template>
                <template #lastLatencyMs="{ data }">
                    {{ data.lastCheckTime && data.lastLatencyMs >= 0 ? `${data.lastLatencyMs} ms` : '-' }}
                </template>
                <template #empty>
                    <el-empty :image-size="64" :description="$t('machine.probeEmpty')">
                        <el-button v-auth="'machine:probe:save'" type="primary" size="small" icon="plus" @click="openEdit()">{{
                            $t('machine.probeCreate')
                        }}</el-button>
                    </el-empty>
                </template>
            </data-table>
        </div>

        <auto-form-drawer
            v-model:visible="editVisible"
            :title="editTitle"
            :items="items"
            :data="editForm"
            size="min(560px, 92vw)"
            append-to-body
            :confirm-api="submit"
            @submitted="refresh"
        >
            <template #notifyTmplCode="{ form }">
                <MsgTmplSelect v-model="form.notifyTmplCode" value-field="code" clearable />
            </template>
        </auto-form-drawer>

        <el-dialog v-model="historyVisible" :title="$t('machine.probeHistory')" width="min(900px, 92vw)" destroy-on-close append-to-body>
            <div class="ops-dialog-table">
                <data-table
                    ref="historyTableRef"
                    :page-api="probeApi.checks"
                    :before-query-fn="beforeHistoryQuery"
                    :columns="historyColumns"
                    :card="false"
                    scrollbar-always-on
                    size="small"
                >
                    <template #checkTime="{ data }">
                        {{ data.checkTime ? formatDate(data.checkTime) : '-' }}
                    </template>
                    <template #success="{ data }">
                        <el-tag :type="data.success ? 'success' : 'danger'" size="small" effect="plain">{{
                            $t(data.success ? 'machine.probeStatusUp' : 'machine.probeStatusDown')
                        }}</el-tag>
                    </template>
                </data-table>
            </div>
        </el-dialog>
    </el-dialog>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { EnumValue, enumLabel, enumTagType } from '@/common/Enum';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import DataTable from '@/components/data-table/DataTable.vue';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import MsgTmplSelect from '@/views/msg/components/MsgTmplSelect.vue';
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { probeApi } from './api';
import { getProbeDefaultPort, MachineProbeStatusEnum, MachineProbeTypeEnum } from './enums';
import type { MachineProbe, MachineProbeForm, MachineProbeType } from './types';

const { t } = useI18n();
const visible = defineModel<boolean>('visible', { default: false });
const machineCode = defineModel<string>('machineCode', { default: '' });
const machineName = defineModel<string>('machineName', { default: '' });
const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');
const historyTableRef = useTemplateRef<InstanceType<typeof DataTable>>('historyTableRef');

const probeTypes = ref<MachineProbeType[]>([]);
const editVisible = ref(false);
const editForm = ref<Partial<MachineProbeForm>>({});
const historyVisible = ref(false);
const historyProbeId = ref(0);
const refreshing = ref(false);
const runningProbeIds = ref(new Set<number>());
const searchItems = [SearchItem.input('name', 'common.name').withPlaceholder('machine.probeSearchPlaceholder')];
const dialogTitle = computed(() => (machineName.value ? `${machineName.value} · ${t('machine.probeManage')}` : t('machine.probeManage')));

const items = defineFormItems<MachineProbeForm>([
    { prop: 'name', label: 'common.name', required: true },
    {
        prop: 'type',
        label: 'machine.probeType',
        type: 'select',
        required: true,
        defaultValue: MachineProbeTypeEnum.Tcp.value,
        options: async () => (await probeApi.types.request())?.map((row) => ({ label: t(row.labelKey), value: row.value })) || [],
        onChange: (value, form) => {
            form.port = getProbeDefaultPort(value);
        },
    },
    { prop: 'target', label: 'machine.probeTarget', required: true, tooltip: 'machine.probeTargetTips', span: 16 },
    {
        prop: 'port',
        label: 'machine.probePort',
        type: 'number',
        min: 1,
        max: 65535,
        tooltip: 'machine.probePortTips',
        when: (form) => Number(form.type) !== MachineProbeTypeEnum.Http.value,
    },
    { prop: 'intervalSeconds', label: 'machine.probeInterval', type: 'number', min: 10, max: 86400, defaultValue: 60 },
    { prop: 'timeoutSeconds', label: 'machine.probeTimeout', type: 'number', min: 1, max: 30, defaultValue: 5 },
    { prop: 'enabled', label: 'common.status', type: 'switch', defaultValue: 1, props: { activeValue: 1, inactiveValue: -1 } },
    { prop: 'notifyTmplCode', label: 'machine.probeNotifyTmpl', type: 'select', tooltip: 'machine.probeNotifyTmplTips', span: 24 },
]);

const columns = [
    TableColumn.new('name', 'common.name').setFlexible(),
    TableColumn.new('type', 'machine.probeType').isSlot('type'),
    TableColumn.new('target', 'machine.probeTarget').isSlot('target').setFlexible(),
    TableColumn.new('status', 'common.status').isSlot('status'),
    TableColumn.new('lastLatencyMs', 'machine.probeLatency').isSlot('lastLatencyMs'),
    TableColumn.new('lastCheckTime', 'machine.probeLastCheck').isSlot('lastCheckTime'),
    TableColumn.new('enabled', 'common.enabled').isSlot('enabled'),
    TableColumn.new('action', 'common.operation')
        .alignCenter()
        .setActions<MachineProbe>([
            {
                key: 'run',
                label: 'machine.probeRunNow',
                type: 'primary',
                perm: 'machine:probe:run',
                loading: (row) => runningProbeIds.value.has(row.id),
                onClick: (row) => runNow(row),
            },
            { key: 'history', label: 'machine.probeHistory', type: 'info', perm: 'machine:probe', onClick: (row) => openHistory(row) },
            { key: 'edit', label: 'common.edit', perm: 'machine:probe:save', onClick: (row) => openEdit(row) },
            { key: 'delete', label: 'common.delete', type: 'danger', perm: 'machine:probe:del', onClick: (row) => remove(row) },
        ]),
];

const historyColumns = [
    TableColumn.new('checkTime', 'machine.probeLastCheck').isSlot('checkTime'),
    TableColumn.new('success', 'common.status').isSlot('success'),
    TableColumn.new('latencyMs', 'machine.probeLatency'),
    TableColumn.new('error', 'machine.probeError').setFlexible(),
];

const editTitle = computed(() => (editForm.value.id ? useI18nEditTitle('machine.probe') : useI18nCreateTitle('machine.probe')));
const typeLabel = (type: number) =>
    t(probeTypes.value.find((item) => item.value === type)?.labelKey || EnumValue.getLabelByValue(MachineProbeTypeEnum, type) || 'machine.probeTypeUnknown');
const statusLabel = (status: number) => enumLabel(MachineProbeStatusEnum, status, t);
const statusTag = (status: number) => enumTagType(MachineProbeStatusEnum, status);

const beforeQuery = (query: Record<string, unknown>) => ({ ...query, machineCode: machineCode.value });
const beforeHistoryQuery = (query: Record<string, unknown>) => ({ ...query, id: historyProbeId.value });
const refresh = async () => {
    if (!dataTableRef.value || refreshing.value) return;
    refreshing.value = true;
    try {
        await dataTableRef.value.search();
    } finally {
        refreshing.value = false;
    }
};

const openEdit = (probe?: MachineProbe) => {
    editForm.value = probe
        ? {
              id: probe.id,
              machineCode: machineCode.value,
              name: probe.name,
              type: probe.type,
              target: probe.target,
              port: probe.port,
              intervalSeconds: probe.intervalSeconds,
              timeoutSeconds: probe.timeoutSeconds,
              enabled: probe.enabled,
              notifyTmplCode: probe.notifyTmplCode,
          }
        : { machineCode: machineCode.value, type: MachineProbeTypeEnum.Tcp.value, port: 22, intervalSeconds: 60, timeoutSeconds: 5, enabled: 1 };
    editVisible.value = true;
};

const submit = async (form: Partial<MachineProbeForm>) => {
    const payload: MachineProbeForm = {
        ...form,
        machineCode: machineCode.value,
        name: form.name ?? '',
        type: form.type ?? MachineProbeTypeEnum.Tcp.value,
        target: form.target ?? '',
    };
    if (payload.type === MachineProbeTypeEnum.Http.value) {
        payload.port = undefined;
    }
    await probeApi.save.request(payload);
};

const runNow = async (probe: MachineProbe) => {
    if (runningProbeIds.value.has(probe.id)) return;
    runningProbeIds.value.add(probe.id);
    try {
        const check = await probeApi.run.request({ id: probe.id });
        Msg.success(check.success ? 'machine.probeRunSuccess' : 'machine.probeRunFailed');
        await refresh();
    } catch {
        // 失败已由统一请求层提示
    } finally {
        runningProbeIds.value.delete(probe.id);
    }
};

const openHistory = (probe: MachineProbe) => {
    historyProbeId.value = probe.id;
    historyVisible.value = true;
    nextTick(() => {
        void historyTableRef.value?.search();
    });
};

const remove = async (probe: MachineProbe) => {
    if (!(await useI18nDeleteConfirm(probe.name))) return;
    try {
        await probeApi.delete.request({ ids: String(probe.id) });
        Msg.deleteSuccess();
        await refresh();
    } catch {
        // 失败已由统一请求层提示
    }
};

watch(
    [visible, machineCode],
    ([isVisible]) => {
        if (isVisible) {
            nextTick(() => {
                void refresh();
            });
        }
    },
    { flush: 'sync', immediate: true }
);

onMounted(async () => {
    try {
        probeTypes.value = (await probeApi.types.request()) || [];
    } catch {
        // 失败已由统一请求层提示；类型列回退到枚举文案
    }
});
</script>
