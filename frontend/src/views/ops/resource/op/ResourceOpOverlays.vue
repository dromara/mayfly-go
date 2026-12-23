<template>
    <!--
        渲染注册表里的非 tab 组件（弹窗/抽屉）：关闭即从注册表移除，避免常驻内存。
        全站唯一宿主挂在 layout/index.vue——注册表是全局的、弹窗内容又 teleport 到 body，
        宿主若交给页面各自挂载，keep-alive 缓存页失活后其 teleport 内容仍留在 body，
        同一条目会被多个宿主各渲染一份（关闭只关最上层，底层露出后再随注册表清空瞬间消失，表现为「闪一下」）。
    -->
    <template v-for="overlay in overlayList" :key="overlay.key">
        <component
            v-if="overlay.visible"
            :is="overlay.component"
            v-bind="overlay.props"
            @update:visible="(val: boolean) => (val ? (overlay.visible = true) : removeResourceOpOverlay(overlay.key))"
        />
    </template>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { allResourceOpOverlays, removeResourceOpOverlay } from './resourceOp';

/**
 * 资源浮层宿主（全局唯一，挂在 layout/index.vue）：把 `showResourceOpOverlay` 注册的组件渲染出来。
 * 调用方只管往全局注册表里登记，不关心浮层在哪里被渲染；页面不得自挂本组件（会产生重复实例）。
 */
const overlayList = computed(() => Array.from(allResourceOpOverlays.values()));
</script>
