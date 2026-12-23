<template>
    <el-dialog v-model="visible" :title="dialogTitle" width="min(1080px, 92vw)" destroy-on-close :close-on-click-modal="false">
        <div class="ops-dialog-table">
            <data-table v-loading="loading" scrollbar-always-on :data="filteredServices" :columns="columns" :pageable="false" :card="false" size="small">
                <template #tableHeader>
                    <div class="flex flex-wrap items-center gap-2">
                        <el-input
                            v-model="keyword"
                            class="w-full! sm:w-[220px]!"
                            size="small"
                            :placeholder="$t('machine.serviceSearchPlaceholder')"
                            clearable
                        />
                        <el-button size="small" text icon="refresh" :loading="loading" @click="load">{{ $t('common.refresh') }}</el-button>
                    </div>
                </template>
                <template #active="{ data }">
                    <el-tag :type="serviceActiveType(data.active)" size="small" effect="plain">{{ data.active || '-' }}</el-tag>
                </template>
                <template #unitFileState="{ data }">
                    <el-tag :type="serviceUnitFileType(data.unitFileState)" size="small" effect="plain">{{ data.unitFileState || '-' }}</el-tag>
                </template>
                <template #empty>
                    <el-empty :image-size="64" :description="keyword ? $t('machine.serviceNoMatch') : $t('machine.serviceEmpty')">
                        <el-button v-if="keyword" size="small" @click="keyword = ''">{{ $t('common.clear') }}</el-button>
                    </el-empty>
                </template>
            </data-table>
        </div>
    </el-dialog>
</template>

<script lang="ts" setup>
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { serviceApi } from './api';
import type { MachineServiceInfo } from './types';

const { t } = useI18n();
const visible = defineModel<boolean>('visible', { default: false });
const machineCode = defineModel<string>('machineCode', { default: '' });
const machineName = defineModel<string>('machineName', { default: '' });

const keyword = ref('');
const services = ref<MachineServiceInfo[]>([]);
const loading = ref(false);
const actionPending = ref('');
const dialogTitle = computed(() => (machineName.value ? `${machineName.value} · ${t('machine.serviceManage')}` : t('machine.serviceManage')));
let loadGeneration = 0;
const filteredServices = computed(() => {
    const text = keyword.value.trim().toLowerCase();
    if (!text) return services.value;
    return services.value.filter((service) => `${service.name} ${service.description}`.toLowerCase().includes(text));
});

const serviceActiveType = (active: string) => (active === 'active' ? 'success' : active === 'failed' ? 'danger' : active === 'inactive' ? 'info' : 'warning');
const serviceUnitFileType = (state: string) => (state === 'enabled' ? 'success' : state === 'disabled' ? 'info' : 'warning');

const load = async () => {
    const targetMachineCode = machineCode.value;
    if (!targetMachineCode) return;
    const generation = ++loadGeneration;
    loading.value = true;
    try {
        const result = await serviceApi.list.request({ machineCode: targetMachineCode });
        if (generation === loadGeneration && visible.value && machineCode.value === targetMachineCode) {
            services.value = result || [];
        }
    } catch {
        // 命令被策略拦下（如「该命令已被禁用」）或机器不可达时：失败文案已由请求层提示，
        // 这里必须接住——否则 rejection 无人处理冒成 pageerror，且面板会停在空表无提示
        if (generation === loadGeneration) services.value = [];
    } finally {
        if (generation === loadGeneration) loading.value = false;
    }
};

const runAction = async (service: MachineServiceInfo, action: string) => {
    const targetMachineCode = machineCode.value;
    const generation = loadGeneration;
    if (!targetMachineCode || loading.value) return;
    if (
        action !== 'status' &&
        !(await useI18nConfirm('machine.serviceActionConfirm', {
            service: service.name,
            action: t(`machine.service${action[0].toUpperCase()}${action.slice(1)}`),
        }))
    ) {
        return;
    }
    if (!visible.value || machineCode.value !== targetMachineCode || generation !== loadGeneration) return;
    const pendingKey = `${service.name}:${action}`;
    if (actionPending.value) return;
    actionPending.value = pendingKey;
    try {
        await serviceApi.action.request({ machineCode: targetMachineCode, serviceName: service.name, action });
        if (machineCode.value !== targetMachineCode) return;
        Msg.success('machine.serviceActionSuccess');
        await load();
    } catch {
        // 动作失败（被拦/权限不足）只由请求层弹一次提示，此处不重新抛出
    } finally {
        if (actionPending.value === pendingKey) actionPending.value = '';
    }
};

const columns: TableColumn[] = [
    new TableColumn('name', 'machine.serviceName').setFlexible(),
    new TableColumn('active', 'machine.serviceState').isSlot('active'),
    new TableColumn('sub', 'machine.serviceSubState'),
    new TableColumn('unitFileState', 'machine.serviceAutoStart'),
    new TableColumn('description', 'machine.serviceDescription').setFlexible(),
    new TableColumn('action', 'common.operation').setActions<MachineServiceInfo>([
        {
            key: 'status',
            label: 'machine.serviceStatus',
            type: 'info',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:status`,
            onClick: (row) => runAction(row, 'status'),
        },
        {
            key: 'start',
            label: 'machine.serviceStart',
            type: 'success',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:start`,
            onClick: (row) => runAction(row, 'start'),
        },
        {
            key: 'stop',
            label: 'machine.serviceStop',
            type: 'danger',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:stop`,
            onClick: (row) => runAction(row, 'stop'),
        },
        {
            key: 'restart',
            label: 'machine.serviceRestart',
            type: 'warning',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:restart`,
            onClick: (row) => runAction(row, 'restart'),
        },
        {
            key: 'enable',
            label: 'machine.serviceEnable',
            type: 'success',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:enable`,
            onClick: (row) => runAction(row, 'enable'),
        },
        {
            key: 'disable',
            label: 'machine.serviceDisable',
            type: 'danger',
            perm: 'machine:service:manage',
            disabled: () => loading.value || !!actionPending.value,
            loading: (row) => actionPending.value === `${row.name}:disable`,
            onClick: (row) => runAction(row, 'disable'),
        },
    ]),
];

watch(
    [visible, machineCode],
    ([isVisible]) => {
        loadGeneration++;
        services.value = [];
        loading.value = false;
        if (isVisible && machineCode.value) load();
    },
    { flush: 'sync', immediate: true }
);
</script>
