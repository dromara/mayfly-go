<template>
    <TreeNodeRow :data="data" :show-actions="showActions">
        <template #suffix="{ data }">
            <span>{{ acAddr(data) }}</span>
        </template>
    </TreeNodeRow>
</template>

<script lang="ts" setup>
import { TreeNodeRow } from '@/views/ops/resource/ui';
import type { TreeNode } from '@/views/ops/resource';
import type { MachineNodeParams } from './index';

/** 将树节点 params 还原为机器节点参数 */
const acParams = (data: { params?: unknown }): MachineNodeParams => (data.params ?? {}) as MachineNodeParams;

/**
 * 凭证节点的地址后缀：机器地址字段是 `host`（MachineNodeParams 没有 ip），
 * 端口可空时整段省略——模板里直接插 `unknown` 字段会把 "undefined" 印到界面上。
 */
const acAddr = (data: { params?: unknown }): string => {
    const p = acParams(data);
    const user = p.selectAuthCert?.username;
    if (!user || !p.host) {
        return '';
    }
    return ` ${user}@${p.host}${p.port ? `:${p.port}` : ''}`;
};

defineProps<{
    data: TreeNode;
    showActions?: boolean;
}>();
</script>
