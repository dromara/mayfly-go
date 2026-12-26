<template>
    <el-tabs v-model="activeTabName">
        <el-tab-pane :name="approvalRecordTabName" v-if="hasApprovalRecord" :label="$t('flow.approvalRecord')">
            <ApprovalRecordTable :tasks="props.node?.properties?.tasks" />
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
import { notBlank } from '@/common/assert';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import { useI18nPleaseInput } from '@/hooks/useI18n';
import type { FlowNode, NodeFormProps } from '@/views/flow/types';
import { computed, type PropType } from 'vue';
import ApprovalRecordTable from '../shared/ApprovalRecordTable.vue';
import { useApprovalRecordTab } from '../shared/useApprovalRecordTab';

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

const { basicTabName, approvalRecordTabName, hasApprovalRecord, activeTabName } = useApprovalRecordTab(() => props.node);

const form = defineModel<NodeFormProps>('modelValue', { required: true });

const auditRule = computed<string>({
    get: () => (form.value.auditRule as string) ?? '',
    set: (value) => {
        form.value.auditRule = value;
    },
});

const confirm = () => {
    notBlank(form.value.auditRule, useI18nPleaseInput('flow.aiAuditRule'));
};

defineExpose({
    confirm,
});
</script>
