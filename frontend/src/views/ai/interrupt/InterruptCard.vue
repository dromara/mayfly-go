<template>
    <Card class="interrupt-card" :class="{ 'interrupt-card--dense': dense }">
        <!-- 紧凑头部：状态呈现只看 interrupt.status 是否已决策，readonly 仅拿掉写入口 -->
        <div class="interrupt-card__header">
            <div class="interrupt-card__header-left">
                <Badge variant="secondary" class="interrupt-card__type" :class="`interrupt-card__type--${accent}`">{{ typeLabel }}</Badge>
                <span class="interrupt-card__desc">{{ description }}</span>
            </div>
            <Badge v-if="!decided" variant="secondary" class="interrupt-card__pending">{{ pendingLabel }}</Badge>
            <Badge v-else variant="outline" :class="badge.class">{{ badge.label }}</Badge>
        </div>

        <div v-if="$slots.default" class="interrupt-card__body">
            <slot></slot>
        </div>

        <div v-if="$slots.footer" class="interrupt-card__footer">
            <slot name="footer"></slot>
        </div>
    </Card>
</template>

<script setup lang="ts">
/**
 * 中断卡片公共骨架：头部（类型徽章 + 描述 + 决策状态）+ 内容区 + 操作区。
 *
 * 四类中断卡片（审批 / 确认 / 参数补全 / 通用）只提供各自的文案与内容，状态判定与
 * 骨架样式单一出处——「只看 status 判已决策，readonly 仅隐藏写入口」的规则在这里钉死，
 * 不再由每个卡片各抄一份。
 */
import { Badge } from '@/components/ui/badge';
import { Card } from '@/components/ui/card';
import type { InterruptEvent } from '../protocol/types';
import { useInterruptBadge } from './helpers';

const props = withDefaults(
    defineProps<{
        interrupt: InterruptEvent;
        /** 类型徽章文案 */
        typeLabel: string;
        /** 头部描述（缺省文案由调用方决定） */
        description?: string;
        /** 未决策时的待处理徽章文案 */
        pendingLabel: string;
        /** 类型徽章强调色 */
        accent?: 'warning' | 'primary' | 'default';
        /** 紧凑内边距（参数补全卡片内容较多时使用） */
        dense?: boolean;
    }>(),
    { accent: 'default', dense: false }
);

const { decided, badge } = useInterruptBadge(() => props.interrupt?.status);
</script>

<style scoped>
.interrupt-card {
    gap: 0;
    padding: 0;
    box-shadow: none;
}

.interrupt-card__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    border-bottom: 1px solid var(--el-border-color-extra-light);
    background: var(--el-fill-color-light);
}

.interrupt-card__header-left {
    display: flex;
    align-items: center;
    gap: 8px;
}

.interrupt-card__desc {
    font-size: var(--font-size-sm);
    font-weight: 500;
}

.interrupt-card__type--warning {
    color: var(--el-color-warning);
}

.interrupt-card__type--primary {
    color: var(--el-color-primary);
}

.interrupt-card__pending {
    color: var(--el-color-warning);
}

.interrupt-card__body {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: 8px;
    padding: 8px 12px;
}

.interrupt-card__footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 8px 12px;
    border-top: 1px solid var(--el-border-color-extra-light);
}

.interrupt-card--dense .interrupt-card__header {
    padding: 6px 10px;
}

.interrupt-card--dense .interrupt-card__header-left {
    gap: 6px;
}

.interrupt-card--dense .interrupt-card__body {
    gap: 6px;
    padding: 6px 10px;
}

.interrupt-card--dense .interrupt-card__footer {
    gap: 6px;
    padding: 6px 10px;
}
</style>
