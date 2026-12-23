<template>
    <div class="flex min-w-0 items-center gap-1 overflow-hidden">
        <!-- 通知卡片路径行：宽度受容器约束，放不下时逐段收起（auto-fold），外层裁切兜底；
             任何通知都不允许把 420px 悬浮面板撑出横向滚动条 -->
        <div class="min-w-0 flex-1">
            <TagCodePath auto-fold :code="code" />
        </div>
        <!-- 后缀（如 / 库名 . 表名）限额截断，给路径留出至少一半宽度，避免长库名把路径挤没 -->
        <span v-if="$slots.default" class="min-w-0 max-w-[50%] truncate" :title="suffixTitle"><slot /></span>
    </div>
</template>

<script lang="ts" setup>
import { TagCodePath } from '@/views/ops/component/ui';

defineProps<{
    /** 资源 / 授权凭证编码：由 TagCodePath 反查标签路径并展示各段 name */
    code: string;
    /** 后缀被截断时的完整悬浮提示 */
    suffixTitle?: string;
}>();
</script>
