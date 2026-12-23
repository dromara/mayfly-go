<template>
    <div class="terminal-tab-label flex items-center gap-1.5">
        <!-- 连接状态指示器 -->
        <span class="terminal-status-dot" :class="statusClasses"></span>
        <!-- 终端图标 -->
        <SvgIcon v-if="icon" :name="icon.name" :color="icon.color" class="text-xs shrink-0" />
        <!-- 终端名称（从外层 tab.name 获取；缺省用 i18n 的「终端」而不是写死中文） -->
        <span class="max-w-[120px] overflow-hidden text-ellipsis" :title="displayName">{{ displayName }}</span>
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import SvgIcon from '@/components/svg-icon/index.vue';

const props = withDefaults(
    defineProps<{
        tabName?: string; // 从外层 tab.name 传入
        icon?: { name: string; color?: string };
        status?: 'connected' | 'disconnected' | 'connecting' | 'error' | string;
    }>(),
    {
        tabName: '',
        status: 'disconnected',
    }
);

const { t } = useI18n();

const displayName = computed(() => props.tabName || t('machine.terminal'));

// 计算状态样式（语义色走主题 token，亮/暗主题自动适配）
const statusClasses = computed(() => {
    switch (props.status) {
        case 'connected':
            return 'is-connected';
        case 'connecting':
            return 'is-connecting animate-pulse';
        case 'error':
            return 'is-error animate-pulse';
        case 'disconnected':
        default:
            return 'is-disconnected animate-pulse';
    }
});
</script>

<style scoped>
.terminal-status-dot {
    width: 8px;
    height: 8px;
    border-radius: 9999px;
    flex-shrink: 0;
    transition: all 0.3s;
}
.terminal-status-dot.is-connected {
    background-color: var(--el-color-success);
}
.terminal-status-dot.is-connecting {
    background-color: var(--el-color-warning);
}
.terminal-status-dot.is-error,
.terminal-status-dot.is-disconnected {
    background-color: var(--el-color-danger);
}
</style>
