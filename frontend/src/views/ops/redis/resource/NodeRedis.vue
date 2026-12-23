<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #prefix="{ data }">
            <ResourceNodePopover
                :icon="ResourceTypeEnum.Redis.extra.icon"
                :color="ResourceTypeEnum.Redis.extra.iconColor"
                :fields="[
                    { label: $t('common.name'), value: data.params.name },
                    { label: $t('common.mode'), value: data.params.mode },
                    { label: $t('common.host'), value: data.params.host },
                    { label: $t('common.remark'), value: data.params.remark },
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
