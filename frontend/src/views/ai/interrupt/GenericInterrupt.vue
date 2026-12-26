<template>
    <InterruptCard
        :interrupt="props.interrupt"
        :type-label="interrupt?.type || t('ai.interrupt.generic.interrupt')"
        :description="interrupt?.description || t('ai.interrupt.generic.operationInterrupted')"
        :pending-label="t('ai.interrupt.generic.pending')"
    >
        <!-- 操作按钮：只读态或已决策后不再提供写入口 -->
        <template v-if="!readonly && !decided" #footer>
            <Button size="xs" variant="outline" @click="handleAction('approve')">{{ t('ai.interrupt.generic.confirm') }}</Button>
            <RejectReasonPopover :label="t('ai.interrupt.generic.reject')" @confirm="(reason: string) => handleAction('reject', { reason })" />
        </template>
    </InterruptCard>
</template>

<script setup lang="ts">
/**
 * 通用中断组件
 * 用于未注册特定类型的中断场景，作为降级方案
 */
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
