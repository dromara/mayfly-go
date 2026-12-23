<template>
    <div v-if="globalNotificationState.activeCount > 0" class="fixed z-[var(--z-fullscreen)]" :style="{ bottom: position.bottom + 'px', right: position.right + 'px' }">
        <el-badge :value="globalNotificationState.activeCount" :max="99" class="cursor-move" @mousedown="startDrag">
            <!-- 40px 与 AI 助手球同尺寸：两颗球常驻右下角同一区域，直径不一致会看着像漏改 -->
            <el-button
                circle
                type="primary"
                class="w-[40px] h-[40px] shadow-lg transition-all duration-300"
                :class="{ 'hover:scale-110 hover:shadow-xl': !isDragging }"
                @click="toggleNotificationPanel"
            >
                <SvgIcon name="Bell" :size="14" />
            </el-button>
        </el-badge>

        <!-- 展开的通知面板 -->
        <Transition name="slide-fade">
            <div
                v-if="isPanelVisible"
                class="absolute bottom-[50px] right-0 w-[420px] max-h-[500px] bg-[var(--el-bg-color)] rounded-lg shadow-2xl overflow-hidden z-[var(--z-floating-panel)]"
            >
                <div class="flex justify-between items-center p-3 bg-[var(--el-fill-color-light)] border-b border-[var(--el-border-color-lighter)]">
                    <h3 class="m-0 text-base font-semibold text-[var(--el-text-color-primary)]">{{ $t('components.sysmsg.notifications.title') }}</h3>
                    <el-button size="small" text @click="isPanelVisible = false">
                        <SvgIcon name="Close" />
                    </el-button>
                </div>

                <el-scrollbar max-height="400px">
                    <div class="p-4">
                        <!-- 直接展示所有通知 -->
                        <div class="flex flex-col gap-2">
                            <div
                                v-for="task in allTasks"
                                :key="task.id"
                                class="min-w-0 overflow-hidden p-2 bg-[var(--el-fill-color-light)] rounded border border-[var(--el-border-color-lighter)]"
                            >
                                <!-- 显示通知标题 -->
                                <div class="mb-2 text-sm font-medium text-[var(--el-text-color-regular)]">{{ translateTitle(task.options.title) }}</div>
                                <!-- 直接渲染原有组件 -->
                                <component :is="task.component" v-bind="task.componentProps" />
                            </div>
                        </div>

                        <el-empty v-if="globalNotificationState.activeCount === 0" :description="$t('common.empty')" :image-size="80" />
                    </div>
                </el-scrollbar>
            </div>
        </Transition>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useDraggableFab } from '@/hooks/useDraggableFab';
import { activeNotifications, globalNotificationState } from './global-notification-manager';

const { t } = useI18n();

const isPanelVisible = ref(false);

// 拖拽与位置持久化收敛到通用 composable（与 AI 助手悬浮球共享同一实现）
const { position, isDragging, hasMoved, startDrag } = useDraggableFab({
    storageKey: 'global-notification-fab-position',
    defaultPosition: { bottom: 20, right: 20 },
});

// 所有任务列表
const allTasks = computed(() => {
    return Array.from(activeNotifications.values());
});

// 翻译title（支持i18n key和直接文本）
const translateTitle = (title: string): string => {
    // 如果包含点号，说明是i18n key，需要翻译
    if (title.includes('.')) {
        return t(title);
    }
    // 否则直接返回原文本
    return title;
};

const toggleNotificationPanel = () => {
    // 如果发生了拖拽移动，不触发点击事件
    if (hasMoved.value) {
        hasMoved.value = false;
        return;
    }
    isPanelVisible.value = !isPanelVisible.value;
};
</script>

<style scoped>
.slide-fade-enter-active {
    transition:
        opacity 0.25s var(--ease-out-quart),
        transform 0.25s var(--ease-out-quart);
}

.slide-fade-leave-active {
    transition:
        opacity 0.2s var(--ease-out-quart),
        transform 0.2s var(--ease-out-quart);
}

.slide-fade-enter-from,
.slide-fade-leave-to {
    transform: translateY(10px);
    opacity: 0;
}
</style>
