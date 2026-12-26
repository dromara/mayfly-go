<template>
    <div>
        <el-dialog
            :title="title"
            v-model="dialogVisible"
            @open="search"
            @closed="initData"
            :close-on-click-modal="false"
            :show-close="true"
            :destroy-on-close="true"
            width="65%"
            body-class="cronjob-exec-dialog-body h-[65vh]"
        >
            <data-table
                ref="dataTableRef"
                :page-api="cronJobApi.execList"
                :lazy="true"
                :search-items="searchItems"
                v-model:query-form="params"
                :columns="columns"
                :card="false"
            >
                <template #machineSelect>
                    <el-select v-model="params.machineCode" clearable filterable :placeholder="$t('machine.machineName')">
                        <el-option v-for="m in machines" :key="m.code" :label="m.name || '-'" :value="m.code" />
                    </el-select>
                </template>
                <template #machineCode="{ data }">
                    <MachineDetail :code="data.machineCode">{{ machineName(data.machineCode) }}</MachineDetail>
                </template>
            </data-table>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { reactive, ref, toRefs, useTemplateRef } from 'vue';
import { ResourceTypeEnum } from '@/common/commonEnum';
import { cronJobApi } from '../api';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { CronJobExecStatusEnum } from '../enums';
import { SearchItem } from '@/components/data-table/SearchForm';
import MachineDetail from '../component/MachineDetail.vue';
import { listResourcesByTag, type ResourceVO } from '@/views/ops/resource';
import type { MachineCronJob } from '../types';

const props = defineProps({
    data: {
        type: Object as () => MachineCronJob | null,
    },
    title: {
        type: String,
    },
});

const machines = ref<ResourceVO[]>([]);

const loadMachines = async () => {
    try {
        machines.value = await listResourcesByTag(ResourceTypeEnum.Machine.value, '');
    } catch {
        // 失败由统一请求层提示，保留已有机器选项
    }
};

const machineName = (code: string) => machines.value.find((m) => m.code === code)?.name || '-';

const searchItems = [SearchItem.slot('machineCode', 'machine.machineName', 'machineSelect'), SearchItem.select('status', 'common.status').withEnum(CronJobExecStatusEnum)];

const columns = [
    TableColumn.new('machineCode', 'machine.machineName').isSlot(),
    TableColumn.new('status', 'common.status').typeTag(CronJobExecStatusEnum).setMinWidth(70),
    TableColumn.new('res', 'machine.cronjobExecResult').setMinWidth(250).canBeautify(),
    TableColumn.new('execTime', 'machine.cronjobExecTime').isTime().setMinWidth(150),
];

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const state = reactive({
    params: {
        pageNum: 1,
        pageSize: 8,
        cronJobId: 0,
        status: null as number | null,
        machineCode: '',
    },
});

const { params } = toRefs(state);

const dialogVisible = defineModel<boolean>('visible');

const search = () => {
    state.params.cronJobId = props.data?.id || 0;
    void loadMachines();
    void dataTableRef.value?.search();
};

const initData = () => {
    state.params.pageNum = 1;
    state.params.machineCode = '';
    state.params.status = null;
};
</script>

<style>
/* 只作用于本弹窗：用 body-class 前缀类限定，避免再次泄漏成全站 dialog 覆盖 */
.cronjob-exec-dialog-body {
    padding: 2px;
}
</style>
