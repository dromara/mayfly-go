<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #prefix="{ data }">
            <ResourceNodePopover
                :icon="ResourceTypeEnum.Mongo.extra.icon"
                :color="ResourceTypeEnum.Mongo.extra.iconColor"
                :fields="[
                    { label: $t('common.name'), value: data.params.name },
                    // mongo 的连接串存在统一资源模型的 host 列（VO 无 uri 字段）
                    { label: $t('common.url'), value: data.params.host || '-' },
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
