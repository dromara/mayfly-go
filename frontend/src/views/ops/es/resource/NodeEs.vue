<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #prefix="{ data }">
            <ResourceNodePopover
                icon="icon es/es-color"
                :fields="[
                    { label: $t('common.name'), value: data.params.name },
                    { label: $t('common.version'), value: data.params.version },
                    { label: $t('common.uri'), value: data.params.host ? `${data.params.host}:${data.params.port ?? ''}` : '-' },
                ]"
            />
        </template>
    </TreeNodeRow>
</template>

<script lang="ts" setup>
import { ResourceNodePopover, TreeNodeRow } from '@/views/ops/resource/ui';
import type { TreeNode } from '@/views/ops/resource';

defineProps<{
    data: TreeNode;
    showActions?: boolean;
}>();
</script>
