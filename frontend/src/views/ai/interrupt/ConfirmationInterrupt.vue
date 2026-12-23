<template>
    <Card class="confirmation-interrupt">
        <!-- 紧凑头部 -->
        <div class="confirmation-interrupt__header">
            <div class="confirmation-interrupt__header-left">
                <Badge variant="secondary" class="confirmation-interrupt__type">{{ t('ai.interrupt.confirmation.title') }}</Badge>
                <span class="confirmation-interrupt__desc">{{ interrupt?.description }}</span>
            </div>
            <!-- 只看是否已决策：readonly 仅仅拿掉写入口，不得改变决策状态的呈现 -->
            <Badge v-if="!decided" variant="secondary" class="confirmation-interrupt__pending">{{ t('ai.interrupt.confirmation.pendingConfirmation') }}</Badge>
            <Badge v-else variant="outline" :class="badge.class">{{ badge.label }}</Badge>
        </div>

        <div class="confirmation-interrupt__body">
            <!-- 确认选项 -->
            <div v-if="options.length > 0" class="confirmation-interrupt__options">
                <div class="confirmation-interrupt__options-label">{{ t('ai.interrupt.confirmation.pleaseSelect') }}</div>
                <el-radio-group v-model="selectedOption" :disabled="readonly || decided">
                    <el-radio v-for="option in options" :key="option.value" :value="option.value" class="confirmation-interrupt__radio">
                        {{ option.label }}
                    </el-radio>
                </el-radio-group>
            </div>
        </div>

        <!-- 操作按钮：只读态或已决策后不再提供写入口 -->
        <div v-if="!readonly && !decided" class="confirmation-interrupt__footer">
            <Button size="xs" :disabled="!selectedOption && options.length > 0" @click="handleAction('confirm')">
                {{ t('ai.interrupt.confirmation.confirm') }}
            </Button>
            <Button size="xs" variant="outline" @click="handleAction('cancel')">{{ t('ai.interrupt.confirmation.cancel') }}</Button>
        </div>
    </Card>
</template>

<script setup lang="ts">
/**
 * 确认类型中断组件
 * 用于需要用户从多个选项中选择的场景
 */
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import type { InterruptComponentProps } from './types';
import { useInterruptBadge } from './helpers';

const props = withDefaults(defineProps<InterruptComponentProps>(), {
    readonly: false,
});

const { t } = useI18n();
const { decided, badge } = useInterruptBadge(() => props.interrupt?.status);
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
    if (props.readonly || decided.value) return;
    props.onAction({
        turnId: props.turnId,
        interruptId: props.interrupt?.actionId || '',
        interruptType: props.interrupt?.type || '',
        action,
        payload: selectedOption.value ? { selected: selectedOption.value } : undefined,
        toolCallId: props.interrupt?.toolCallId,
    });
};
</script>

<style scoped>
.confirmation-interrupt {
    gap: 0;
    padding: 0;
    box-shadow: none;
}

.confirmation-interrupt__type {
    color: var(--el-color-primary);
}

.confirmation-interrupt__pending {
    color: var(--el-color-warning);
}

.confirmation-interrupt__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    border-bottom: 1px solid var(--el-border-color-extra-light);
    background: var(--el-fill-color-light);
}

.confirmation-interrupt__header-left {
    display: flex;
    align-items: center;
    gap: 8px;
}

.confirmation-interrupt__desc {
    font-size: var(--font-size-sm);
    font-weight: 500;
}

.confirmation-interrupt__body {
    padding: 8px 12px;
    flex: 1;
}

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

.confirmation-interrupt__footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 8px 12px;
    border-top: 1px solid var(--el-border-color-extra-light);
}
</style>
