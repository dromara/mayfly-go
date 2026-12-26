<template>
    <el-table :data="tasks" stripe width="100%">
        <el-table-column :label="$t('common.createTime')" min-width="135">
            <template #default="scope">
                {{ formatDate(scope.row.createTime) }}
            </template>
        </el-table-column>

        <el-table-column :label="$t('common.time')" min-width="135">
            <template #default="scope">
                {{ formatDate(scope.row.endTime) }}
            </template>
        </el-table-column>

        <el-table-column :label="$t('flow.approver')" min-width="100">
            <template #default="scope">
                <AccountInfo :username="scope.row.handler || ''" />
            </template>
        </el-table-column>

        <el-table-column :label="$t('flow.approveResult')" width="80">
            <template #default="scope">
                <EnumTag :enums="ProcinstTaskStatus" :value="scope.row.status" />
            </template>
        </el-table-column>

        <el-table-column :label="$t('flow.approvalRemark')" min-width="150">
            <template #default="scope">
                {{ scope.row.remark }}
            </template>
        </el-table-column>
    </el-table>
</template>
<script lang="ts" setup>
/** 审批类节点属性抽屉的「审批记录」表格（人工任务 / AI 任务共用） */
import { formatDate } from '@/common/utils/format';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { ProcinstTaskStatus } from '@/views/flow/enums';
import AccountInfo from '@/views/system/account/components/AccountInfo.vue';

defineProps<{
    tasks?: any[];
}>();
</script>
