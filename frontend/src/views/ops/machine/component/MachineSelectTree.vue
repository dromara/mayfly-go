<template>
    <ResourceSelect
        v-bind="$attrs"
        :model-value="selectNodeKey"
        :cache-data="cacheData"
        @update:model-value="onModelValueUpdate"
        @change="changeNode"
        :resource-type="ResourceTypeEnum.Machine.value"
    >
        <template #iconPrefix>
            <SvgIcon name="Monitor" :size="16" />
            <TagCodePath v-if="authCertCode" :code="authCertCode" />
        </template>
    </ResourceSelect>
</template>

<script setup lang="ts">
import { ResourceTypeEnum } from '@/common/commonEnum';
import { TagCodePath } from '@/views/ops/component/ui';
import {
    machineAuthCertNodeKey,
    machineNodeKey,
    type MachineNodeParams,
} from '@/views/ops/machine/resource/machineNodeModel';
import type { TreeNodeData } from '@/views/ops/resource';
import { ResourceSelect } from '@/views/ops/resource/ui';
import { computed } from 'vue';

const authCertCode = defineModel<string>('authCertCode');
const machineCode = defineModel<string>('machineCode');
const machineName = defineModel<string>('machineName');
const machineIp = defineModel<string>('machineIp');
const machinePort = defineModel<number>('machinePort');
const username = defineModel<string>('username');
const tagPath = defineModel<string>('tagPath');

const emits = defineEmits(['selectMachine']);

// 选择态由业务字段派生真实节点 key（path 编码），不再把显示名 machineName 当作 v-model 节点 key；
// 节点可能尚未懒加载，用 cacheData 提供显示文本
const selectNodeKey = computed(() => {
    const m = machineCode.value;
    if (!m) {
        return '';
    }
    const ac = authCertCode.value;
    return ac ? machineAuthCertNodeKey(m, ac) : machineNodeKey(m);
});

const cacheData = computed(() => (selectNodeKey.value && machineName.value ? [{ key: selectNodeKey.value, label: machineName.value }] : []));

/** 清空选择：同步清空所有机器相关字段 */
const clearSelection = () => {
    authCertCode.value = '';
    machineCode.value = '';
    machineName.value = '';
    machineIp.value = '';
    machinePort.value = 0;
    username.value = '';
    tagPath.value = '';
};

const onModelValueUpdate = (val: string | number | undefined) => {
    if (val === undefined || val === '') {
        clearSelection();
    }
};

const changeNode = (node: TreeNodeData) => {
    // 有凭证粒度才进入此回调（标签/机器节点的点击守卫已收口到 ResourceSelect：贡献者 selectable 单源判定）
    const params = node.params as MachineNodeParams;

    const selectAuthCert = params.selectAuthCert;
    authCertCode.value = selectAuthCert?.code || '';
    machineCode.value = params.code;
    machineName.value = params.name;
    machineIp.value = params.host;
    machinePort.value = params.port;
    username.value = selectAuthCert?.username || params.username;
    tagPath.value = params.tagPath || '';

    emits('selectMachine', params);
};
</script>
