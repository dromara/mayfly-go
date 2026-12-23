<template>
    <machine-select-tree v-model:machine-code="machineCode" />
</template>

<script lang="ts" setup>
import MachineSelectTree from '@/views/ops/machine/component/MachineSelectTree.vue';

/**
 * 试算面板的「目标机器」控件：机器选择树选中后取机器 code（命令黑名单按该机器
 * 的标签定位），空值收敛为空串；回显文本由选择树内部未绑定的 machine-name
 * 本地态自维护，不参与试算求值
 */
const machineCode = defineModel<string, 'id', string | undefined, string | undefined>('id', {
    get: (value) => value ?? '',
    set: (value) => value ?? '',
});
</script>
