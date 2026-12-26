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

/**
 * 凭证节点的地址后缀：用户名取凭证 username（不回退内部编码），缺主机或用户名时整段省略。
 * 模板里直接插可选字段会把 "undefined@host" 印到界面上（与 machine 的 NodeMachineAc 同口径收口）。
 */
const acAddr = (data: { params?: unknown }): string => {
    const p = (data.params ?? {}) as { selectAuthCert?: { username?: string }; host?: string };
    const user = p.selectAuthCert?.username;
    if (!user || !p.host) {
        return '';
    }
    return ` ${user}@${p.host}`;
};

defineProps<{
    data: TreeNode;
    showActions?: boolean;
}>();
</script>
