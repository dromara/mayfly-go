<template>
    <div class="h-full card p-2!">
        <el-tabs v-model="activeTabName" @tab-change="onTaskTabChange" class="h-full">
            <el-tab-pane :label="$t('flow.todoTask')" :name="todoTabName" class="h-full">
                <div class="h-full">
                    <data-table
                        ref="todoDataTableRef"
                        :page-api="procinstTaskApi.tasks"
                        :search-items="todoSearchItems"
                        v-model:query-form="todoQuery"
                        :columns="todoColumns"
                    >
                    </data-table>
                </div>
            </el-tab-pane>

            <el-tab-pane :label="$t('flow.doneTask')" :name="doneTabName" class="h-full">
                <div class="h-full">
                    <data-table
                        ref="doneDataTableRef"
                        :page-api="procinstTaskApi.tasks"
                        :search-items="searchItems"
                        v-model:query-form="query"
                        :columns="columns"
                    >
                    </data-table>
                </div>
            </el-tab-pane>
        </el-tabs>

        <ProcinstDetail
            v-model:visible="procinstDetail.visible"
            :title="procinstDetail.title"
            :procinst-id="procinstDetail.procinstId"
            :inst-task-id="procinstDetail.instTaskId"
            @val-change="onValChange()"
            @cancel="procinstDetail.procinstId = 0"
        />
    </div>
</template>

<script lang="ts" setup>
import { ref, toRefs, reactive, useTemplateRef } from 'vue';
import { procinstTaskApi } from './api';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import ProcinstDetail from './ProcinstDetail.vue';
import { FlowBizType, ProcinstStatus, ProcinstTaskStatus } from './enums';
import type { ProcinstTask } from './types';
import { formatTime } from '@/common/utils/format';
import { useI18nDetailTitle } from '@/hooks/useI18n';
import { useI18n } from 'vue-i18n';

const { t } = useI18n();

const todoSearchItems = [SearchItem.input('bizKey', 'flow.bizKey'), SearchItem.select('bizType', 'flow.bizType').withEnum(FlowBizType)];

/** 待办与已办共用的基础列（流程实例 + 当前任务信息）；每次新建实例，避免列宽状态跨表共享 */
const createTaskBaseColumns = () => [
    TableColumn.new('procinst.bizType', 'flow.bizType').typeTag(FlowBizType),
    TableColumn.new('procinst.remark', 'common.remark'),
    TableColumn.new('procinst.creator', 'flow.initiator'),
    TableColumn.new('procinst.status', 'flow.procinstStatus').typeTag(ProcinstStatus),
    TableColumn.new('status', 'flow.taskStatus').typeTag(ProcinstTaskStatus),
    TableColumn.new('procinst.bizKey', 'flow.bizKey'),
    TableColumn.new('procinst.procdefName', 'flow.procdefName'),
    TableColumn.new('procinst.createTime', 'flow.startingTime').isTime(),
    TableColumn.new('nodeName', 'flow.taskName'),
    TableColumn.new('createTime', 'flow.taskBeginTime').isTime(),
];

const todoColumns = [
    ...createTaskBaseColumns(),
    TableColumn.new('action', 'common.operation')
        .setActions<ProcinstTask>([
            { key: 'detail', label: 'common.detail', type: 'primary', onClick: (row) => onShowProcinst(row, false) },
            {
                key: 'audit',
                label: 'flow.audit',
                type: 'primary',
                show: (row) => row.status == ProcinstTaskStatus.Process.value,
                onClick: (row) => onShowProcinst(row, true),
            },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
];

const searchItems = [
    SearchItem.select('status', 'common.status').withEnum(ProcinstTaskStatus),
    SearchItem.input('bizKey', 'flow.bizKey'),
    SearchItem.select('bizType', 'flow.bizType').withEnum(FlowBizType),
];

const columns = [
    ...createTaskBaseColumns(),
    TableColumn.new('endTime', 'flow.endTime').isTime(),
    TableColumn.new('duration', 'flow.duration').setFormatFunc((data: ProcinstTask) => {
        if (!data.duration) {
            return '';
        }
        return formatTime(data.duration);
    }),
    TableColumn.new('remark', 'flow.approvalRemark'),
    TableColumn.new('action', 'common.operation')
        .setActions<ProcinstTask>([{ key: 'detail', label: 'common.detail', type: 'primary', onClick: (row) => onShowProcinst(row, false) }])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
];

const todoTabName = 'todo';
const doneTabName = 'done';

const activeTabName = ref(todoTabName);

const todoDataTableRef = useTemplateRef<{ search: () => void }>('todoDataTableRef');
const doneDataTableRef = useTemplateRef<{ search: () => void }>('doneDataTableRef');

const state = reactive({
    /**
     * 查询条件
     */
    query: {
        status: null,
        bizType: '',
        pageNum: 1,
        pageSize: 0,
    },
    todoQuery: {
        status: ProcinstTaskStatus.Process.value,
        bizType: '',
        pageNum: 1,
        pageSize: 0,
    },
    procinstDetail: {
        title: '',
        visible: false,
        procinstId: 0,
        instTaskId: 0,
    },
});

const { query, todoQuery, procinstDetail } = toRefs(state);

const todoSearch = async () => {
    todoDataTableRef.value?.search();
};

const onTaskTabChange = (activeName: string) => {
    if (activeName === todoTabName) {
        todoDataTableRef.value?.search();
    } else {
        doneDataTableRef.value?.search();
    }
};

const onShowProcinst = (data: ProcinstTask, audit: boolean) => {
    state.procinstDetail.procinstId = data.procinstId;
    if (!audit) {
        state.procinstDetail.instTaskId = 0;
        state.procinstDetail.title = useI18nDetailTitle('flow.proc');
    } else {
        state.procinstDetail.instTaskId = data.id;
        state.procinstDetail.title = t('flow.flowAudit');
    }
    state.procinstDetail.visible = true;
};

const onValChange = () => {
    state.procinstDetail.visible = false;
    // 审批/详情抽屉可能在待办或已办页签打开，刷新当前页签避免看到旧数据
    onTaskTabChange(activeTabName.value);
};
</script>
