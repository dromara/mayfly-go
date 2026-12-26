<template>
    <InterruptCard
        :interrupt="props.interrupt"
        :type-label="t('ai.interrupt.confirmation.title')"
        :description="interrupt?.description"
        :pending-label="t('ai.interrupt.confirmation.pendingConfirmation')"
        accent="primary"
    >
        <!-- 确认选项 -->
        <div v-if="options.length > 0" class="confirmation-interrupt__options">
            <div class="confirmation-interrupt__options-label">{{ t('ai.interrupt.confirmation.pleaseSelect') }}</div>
            <el-radio-group v-model="selectedOption" :disabled="readonly || decided">
                <el-radio v-for="option in options" :key="option.value" :value="option.value" class="confirmation-interrupt__radio">
                    {{ option.label }}
                </el-radio>
            </el-radio-group>
        </div>

        <!-- 操作按钮：只读态或已决策后不再提供写入口 -->
        <template v-if="!readonly && !decided" #footer>
            <Button size="xs" :disabled="!selectedOption && options.length > 0" @click="handleAction('confirm')">
                {{ t('ai.interrupt.confirmation.confirm') }}
            </Button>
            <Button size="xs" variant="outline" @click="handleAction('cancel')">{{ t('ai.interrupt.confirmation.cancel') }}</Button>
        </template>
    </InterruptCard>
</template>

<script setup lang="ts">
/**
 * 确认类型中断组件
 * 用于需要用户从多个选项中选择的场景
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Button } from '@/components/ui/button';
import type { InterruptComponentProps } from './types';
import InterruptCard from './InterruptCard.vue';
import { dispatchInterruptAction, useInterruptBadge } from './helpers';

const props = withDefaults(defineProps<InterruptComponentProps>(), {
    readonly: false,
});

const { t } = useI18n();
const { decided } = useInterruptBadge(() => props.interrupt?.status);
const selectedOption = ref<string>();

/** 从 metadata 中提取选项列表（逐项做边界校验，排除非数组/脏数据，避免渲染出无效选项） */
const options = computed(() => {
    const opts: unknown = props.interrupt?.metadata?.options;
    if (!Array.isArray(opts)) return [];
    return (opts as unknown[]).filter((o): o is { value: string; label: string } => {
        if (!o || typeof o !== 'object') return false;
        const rec = o as Record<string, unknown>;
        return typeof rec.value === 'string' && typeof rec.label === 'string';
    });
});

// 新的一条中断（actionId 变化）重置已选项，避免沿用上一条的选中值
watch(
    () => props.interrupt?.actionId,
    () => {
        selectedOption.value = undefined;
    }
);

const handleAction = (action: string) => {
    dispatchInterruptAction(props, decided.value, action, selectedOption.value ? { selected: selectedOption.value } : undefined);
};
</script>

<style scoped>
.confirmation-interrupt__options {
    background: var(--el-color-primary-light-9);
    border-radius: 6px;
    padding: 8px;
    border: 1px solid var(--el-color-primary-light-7);
}

.confirmation-interrupt__options-label {
    font-size: var(--font-size-xs);
    font-weight: 500;
    color: var(--el-color-primary);
    margin-bottom: 4px;
}

.confirmation-interrupt__radio {
    display: block;
    margin-bottom: 4px;
    font-size: var(--font-size-xs);
}
</style>
