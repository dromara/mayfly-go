<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #suffix="{ data: d }">
            <span v-if="d.params?.username">{{ ` ${d.params.username}` }}</span>
        </template>
    </TreeNodeRow>
</template>

<script lang="ts" setup>
import { TreeNodeRow } from '@/views/ops/resource/ui';
import type { TreeNode } from '@/views/ops/resource';

defineProps<{
    data: TreeNode;
    showActions?: boolean;
}>();
</script>
