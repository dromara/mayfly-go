<template>
    <InterruptCard
        :interrupt="props.interrupt"
        :type-label="t('ai.interrupt.approval.title')"
        :description="interrupt?.description"
        :pending-label="t('ai.interrupt.approval.pendingApproval')"
        accent="warning"
    >
        <!-- 工具名 -->
        <div v-if="interrupt?.toolName" class="approval-interrupt__tool-name">
            <span>{{ t('ai.interrupt.approval.toolName') }}:</span>
            <span class="approval-interrupt__tool-value">{{ interrupt.toolName }}</span>
        </div>

        <!-- 元数据中的参数 -->
        <div v-if="interrupt?.metadata?.arguments" class="approval-interrupt__params">
            <div class="approval-interrupt__params-label">{{ t('ai.interrupt.approval.executionParams') }}</div>
            <div class="approval-interrupt__params-content">
                <pre class="approval-interrupt__pre">{{ formatJson(interrupt.metadata.arguments) }}</pre>
            </div>
        </div>

        <!-- 操作按钮：只读态或已决策后不再提供写入口 -->
        <template v-if="!readonly && !decided" #footer>
            <Button size="xs" variant="outline" @click="handleAction('approve')">{{ t('ai.interrupt.approval.approve') }}</Button>
            <RejectReasonPopover :label="t('ai.interrupt.approval.reject')" @confirm="(reason: string) => handleAction('reject', { reason })" />
        </template>
    </InterruptCard>
</template>

<script setup lang="ts">
/**
 * 审批类型中断组件
 * 用于需要用户确认的高危操作场景
 */
import { formatJson } from '@/common/utils/format';
import { useI18n } from 'vue-i18n';
import { Button } from '@/components/ui/button';
import type { InterruptComponentProps } from './types';
import InterruptCard from './InterruptCard.vue';
import RejectReasonPopover from './RejectReasonPopover.vue';
import { dispatchInterruptAction, useInterruptBadge } from './helpers';

const props = withDefaults(defineProps<InterruptComponentProps>(), {
    readonly: false,
});

const { t } = useI18n();
const { decided } = useInterruptBadge(() => props.interrupt?.status);

const handleAction = (action: string, payload?: Record<string, unknown>) => {
    dispatchInterruptAction(props, decided.value, action, payload);
};
</script>

<style scoped>
.approval-interrupt__tool-name {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
}

.approval-interrupt__tool-value {
    font-family: monospace;
    color: var(--el-color-primary);
    margin-left: 4px;
}

.approval-interrupt__params-label {
    font-size: var(--font-size-xs);
    color: var(--app-text-meta);
    margin-bottom: 4px;
}

.approval-interrupt__params-content {
    max-height: 100px;
    overflow-y: auto;
}

.approval-interrupt__pre {
    margin: 0;
    padding: 6px;
    background: var(--el-bg-color);
    border-radius: 4px;
    border: 1px solid var(--el-border-color-light);
    font-size: var(--font-size-xs);
    line-height: 1.5;
    overflow-x: auto;
    white-space: pre-wrap;
    word-break: break-all;
}
</style>
