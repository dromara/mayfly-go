<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #prefix="{ data }">
            <ResourceNodePopover
                :icon="ResourceTypeEnum.Milvus.extra.icon"
                :color="ResourceTypeEnum.Milvus.extra.iconColor"
                :fields="[
                    { label: $t('common.name'), value: data.params.name || '-' },
                    { label: $t('common.host'), value: data.params.host || '-' },
                    { label: $t('common.remark'), value: data.params.remark || '-' },
                ]"
            />
        </template>
    </TreeNodeRow>
</template>

<script lang="ts" setup>
import { ResourceTypeEnum } from '@/common/commonEnum';
import { ResourceNodePopover, TreeNodeRow } from '@/views/ops/resource/ui';
import type { TreeNode } from '@/views/ops/resource';

defineProps<{
    data: TreeNode;
    showActions?: boolean;
}>();
</script>
