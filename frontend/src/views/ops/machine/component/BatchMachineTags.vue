<template>
    <!-- 已选机器：批量执行/分发弹窗共用的头部摘要 -->
    <div class="mb-2">
        <div class="mb-1 text-xs text-muted-foreground">{{ $t('machine.batchSelectedMachines') }}({{ machines.length }})</div>
        <el-tag v-for="m in machines" :key="m.code" class="ml-0.5" size="small">{{ m.name }}</el-tag>
    </div>
</template>
<script lang="ts" setup>
import type { BatchTargetMachine } from '../types';

defineProps<{
    machines: BatchTargetMachine[];
}>();
</script>
