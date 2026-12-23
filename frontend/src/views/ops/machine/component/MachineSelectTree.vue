<template>
    <ResourceSelect v-bind="$attrs" v-model="selectNode" @change="changeNode" :resource-type="ResourceTypeEnum.Machine.value">
        <template #iconPrefix>
            <SvgIcon name="Monitor" :size="16" />
            <TagCodePath v-if="authCertName" :code="authCertName" />
        </template>
    </ResourceSelect>
</template>

<script setup lang="ts">
import { ResourceTypeEnum } from '@/common/commonEnum';
import { TagCodePath } from '@/views/ops/component/ui';
import type { MachineNodeParams } from '@/views/ops/machine/resource';
import type { TreeNodeData } from '@/views/ops/resource';
import { ResourceSelect } from '@/views/ops/resource/ui';
import { watch } from 'vue';

const authCertName = defineModel<string>('authCertName');
const machineCode = defineModel<string>('machineCode');
const machineName = defineModel<string>('machineName');
const machineIp = defineModel<string>('machineIp');
const machinePort = defineModel<number>('machinePort');
const username = defineModel<string>('username');
const tagPath = defineModel<string>('tagPath');

const emits = defineEmits(['selectMachine']);

const selectNode = defineModel<string>('modelValue', {
    default: '',
});

// 监听内部字段变化，自动更新 selectNode
watch(
    [authCertName, tagPath, machineName, username],
    () => {
        selectNode.value = machineName.value || '';
    },
    { immediate: true }
);

const changeNode = (node: TreeNodeData) => {
    // 有凭证粒度才进入此回调（标签/机器节点的点击守卫已收口到 ResourceSelect：贡献者 selectable 单源判定）
    const params = node.params as MachineNodeParams;

    const selectAuthCert = params.selectAuthCert;
    authCertName.value = selectAuthCert?.name || '';
    machineCode.value = params.code;
    machineName.value = params.name;
    machineIp.value = params.host;
    machinePort.value = params.port;
    username.value = selectAuthCert?.username || params.username;
    tagPath.value = params.tagPath || '';

    emits('selectMachine', params);
};
</script>
