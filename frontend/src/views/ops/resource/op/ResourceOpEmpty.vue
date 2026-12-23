<template>
    <div class="resource-op-empty flex h-full flex-col items-center justify-center gap-2">
        <SvgIcon name="Box" :size="36" class="resource-op-empty__icon" />
        <span class="resource-op-empty__title">{{ $t('components.resourceOpEmpty.title') }}</span>
        <span class="resource-op-empty__desc">{{ $t('components.resourceOpEmpty.desc') }}</span>
        <!--
            常驻动作：选中资源树节点后，不打开任何资源工作区也能直接执行该节点的高频操作。
            动作由各资源模块经 registerNodeAction 声明，本组件不认识任何具体模块与命令；
            没有动作时这里什么都不渲染，不留一句可能与实际不符的承诺。
        -->
        <template v-if="actions.length">
            <span v-if="scopeLabel" class="resource-op-empty__scope">{{ $t('components.resourceOpEmpty.actionScope', { label: scopeLabel }) }}</span>
            <div class="mt-1 flex flex-wrap items-center justify-center gap-2">
                <el-button v-for="action in actions" :key="action.id" type="primary" plain :icon="action.icon" @click="emit('run', action.id)">
                    {{ $t(action.txt) }}
                </el-button>
            </div>
        </template>
    </div>
</template>

<script setup lang="ts">
import SvgIcon from '@/components/svg-icon/index.vue';
import type { TreeCommand } from '../tree';

defineProps<{
    /** 当前选中节点可用的常驻动作（由宿主按节点 kind 解析） */
    actions: TreeCommand[];
    /**
     * 动作作用对象的展示文本（无选中节点传空串，此时不输出作用对象那一行）。
     *
     * 文本由树侧单源生成（useNodeActions 经 nodeDisplayLabel），本组件只展示不推导：
     * 它不认识节点，也就没有「宿主取了裸 label 把 i18n key 印到界面上」这条路。
     */
    scopeLabel: string;
}>();

const emit = defineEmits<{ run: [commandId: string] }>();
</script>

<style scoped>
/* 引导空态：图标是有意义图形（≥3:1）吃 meta 可读档，不用 placeholder 弱灰 */
.resource-op-empty__icon {
    color: var(--app-text-meta);
}
.resource-op-empty__title {
    color: var(--el-text-color-regular);
    font-size: var(--font-size-base);
    font-weight: 500;
}
.resource-op-empty__desc {
    color: var(--app-text-meta);
    font-size: var(--font-size-xs);
}
.resource-op-empty__scope {
    color: var(--app-text-meta);
    font-size: var(--font-size-xs);
}
</style>
