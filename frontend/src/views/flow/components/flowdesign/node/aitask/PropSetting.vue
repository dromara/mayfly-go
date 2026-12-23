<template>
    <el-tabs v-model="activeTabName">
        <el-tab-pane :name="approvalRecordTabName" v-if="hasApprovalRecord" :label="$t('flow.approvalRecord')">
            <el-table :data="props.node?.properties?.tasks" stripe width="100%">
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
                        {{ scope.row.handler || '' }}
                    </template>
                </el-table-column>

                <el-table-column :label="$t('flow.approveResult')" width="80">
                    <template #default="scope">
                        <EnumTag :enums="ProcinstTaskStatus" :value="scope.row.status" />
                    </template>
                </el-table-column>

                <el-table-column :label="$t('flow.approvalRemark')" min-width="150">
                    <template #default="scope"> {{ scope.row.remark }} </template>
                </el-table-column>
            </el-table>
        </el-tab-pane>

        <el-tab-pane :label="$t('common.basic')" :name="basicTabName">
            <el-form-item prop="auditRule" :label="$t('flow.aiAuditRule')">
                <MonacoEditor
                    class="w-full!"
                    height="240px"
                    v-model="auditRule"
                    language="markdown"
                    :options="{ readOnly: disabled }"
                />
            </el-form-item>
        </el-tab-pane>
    </el-tabs>
</template>
<script lang="ts" setup>
import { notEmpty } from '@/common/assert';
import { formatDate } from '@/common/utils/format';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import { useI18nPleaseInput } from '@/hooks/useI18n';
import { ProcinstTaskStatus } from '@/views/flow/enums';
import type { NodeFormProps } from '@/views/flow/types';
import { computed, ref, watch, type PropType } from 'vue';
import type { FlowNode } from '@/views/flow/types';

const props = defineProps({
    // 节点信息
    node: {
        type: Object as PropType<FlowNode>,
        default: null,
    },
    // 只读模式（查看流程实例时禁止改配置）
    disabled: {
        type: Boolean,
        default: false,
    },
});

const basicTabName = 'basic';
const approvalRecordTabName = 'approvalRecord';

// 页签可自由切换；tab 是否展示只看节点是否存在审批记录，不随当前页签隐藏
const hasApprovalRecord = computed(() => (props.node?.properties?.tasks?.length ?? 0) > 0);
const activeTabName = ref(basicTabName);

watch(
    () => props.node,
    (node) => {
        // 有审批记录时默认落在审批记录页签，方便回看上次处理结果
        activeTabName.value = node?.properties?.tasks?.length ? approvalRecordTabName : basicTabName;
    },
    { immediate: true }
);

const form = defineModel<NodeFormProps>('modelValue', { required: true });

const auditRule = computed<string>({
    get: () => (form.value.auditRule as string) ?? '',
    set: (value) => {
        form.value.auditRule = value;
    },
});

const confirm = () => {
    notEmpty(form.value.auditRule, useI18nPleaseInput('flow.aiAuditRule'));
};

defineExpose({
    confirm,
});
</script>
