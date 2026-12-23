<template>
    <div class="h-full">
        <data-table
            ref="dataTableRef"
            :page-api="cronJobApi.list"
            :search-items="searchItems"
            v-model:query-form="params"
            :show-selection="true"
            v-model:selection-data="state.selectionData"
            :columns="columns"
        >
            <template #tableHeader>
                <el-button v-auth="perms.saveCronJob" type="primary" icon="plus" @click="openFormDialog(false)" plain>{{ $t('common.create') }}</el-button>
                <el-button v-auth="perms.delCronJob" :disabled="selectionData.length < 1" @click="deleteCronJob()" type="danger" icon="delete">
                    {{ $t('common.delete') }}
                </el-button>
            </template>

            <template #running="{ data }">
                <el-tag v-if="data.running" type="success" effect="plain">{{ $t('machine.cronjobRunning') }}</el-tag>
                <el-tag v-else type="danger" effect="plain">{{ $t('machine.cronjobNoRun') }}</el-tag>
            </template>

            <template #codePaths="{ data }">
                <TagCodePath :path="data.tags" />
            </template>

            <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
        </data-table>

        <CronJobEdit v-model:visible="cronJobEdit.visible" v-model:data="cronJobEdit.data" :title="cronJobEdit.title" @submit-success="search" />
        <CronJobExecList v-model:visible="execDialog.visible" :data="execDialog.data" :title="$t('machine.cronjobExecRecord')" />
    </div>
</template>

<script lang="ts" setup>
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import { defineAsyncComponent, reactive, ref, toRefs, useTemplateRef } from 'vue';
import { TagCodePath } from '@/views/ops/component/ui';
import { cronJobApi } from '../api';
import { CronJobSaveExecResTypeEnum, CronJobStatusEnum } from '../enums';
import type { MachineCronJob } from '../types';

const CronJobEdit = defineAsyncComponent(() => import('./CronJobEdit.vue'));
const CronJobExecList = defineAsyncComponent(() => import('./CronJobExecList.vue'));

const perms = {
    saveCronJob: 'machine:cronjob:save',
    delCronJob: 'machine:cronjob:del',
};

const searchItems = [SearchItem.input('name', 'common.name'), SearchItem.select('status', 'common.status').withEnum(CronJobStatusEnum)];

const columns = ref([
    TableColumn.new('key', 'key'),
    TableColumn.new('name', 'common.name'),
    TableColumn.new('cron', 'cron'),
    TableColumn.new('script', 'machine.script').canBeautify(),
    TableColumn.new('status', 'common.status').typeTag(CronJobStatusEnum),
    TableColumn.new('running', 'machine.cronjobRunState').isSlot(),
    TableColumn.new('saveExecResType', 'machine.execResRecordType').typeTag(CronJobSaveExecResTypeEnum),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('codePaths', 'machine.relateMachine').isSlot().setMinWidth('250px'),
    TableColumn.new('action', 'common.operation')
        .setActions<MachineCronJob>([
            {
                key: 'run',
                label: 'machine.cronjobRun',
                type: 'primary',
                perm: perms.saveCronJob,
                disabled: (row) => row.status == CronJobStatusEnum.Disable.value,
                onClick: (row) => runCronJob(row),
            },
            { key: 'edit', label: 'common.edit', type: 'primary', perm: perms.saveCronJob, onClick: (row) => openFormDialog(row) },
            { key: 'execRecord', label: 'machine.cronjobExecRecord', type: 'primary', onClick: (row) => showExec(row) },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
]);

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const state = reactive({
    params: {
        pageNum: 1,
        pageSize: 0,
        name: null,
    },
    selectionData: [] as MachineCronJob[],
    execDialog: {
        visible: false,
        data: null as MachineCronJob | null,
    },
    cronJobEdit: {
        visible: false,
        data: null as MachineCronJob | null,
        title: '',
    },
});

const { selectionData, params, execDialog, cronJobEdit } = toRefs(state);

const openFormDialog = (data: MachineCronJob | false) => {
    let dialogTitle;
    if (data) {
        state.cronJobEdit.data = data;
        dialogTitle = useI18nEditTitle('machine.cronjob');
    } else {
        state.cronJobEdit.data = null;
        dialogTitle = useI18nCreateTitle('machine.cronjob');
    }

    state.cronJobEdit.title = dialogTitle;
    state.cronJobEdit.visible = true;
};

const runCronJob = async (data: MachineCronJob) => {
    try {
        await cronJobApi.run.request({ key: data.key });
        Msg.success('machine.runSuccess');
    } catch {
        // 请求层已提示失败
    }
};

const deleteCronJob = async () => {
    try {
        if (!(await useI18nDeleteConfirm(state.selectionData.map((x: MachineCronJob) => x.name).join('、')))) {
            return;
        }
        await cronJobApi.delete.request({ id: state.selectionData.map((x: MachineCronJob) => x.id).join(',') });
        Msg.deleteSuccess();
        search();
    } catch {
        // 请求层已提示失败，保留当前列表
    }
};

/**
 * 显示计划任务执行记录
 */
const showExec = (data: MachineCronJob) => {
    state.execDialog.data = data;
    state.execDialog.visible = true;
};

const search = () => {
    void dataTableRef.value?.search();
};
</script>
