<template>
    <el-tabs v-model="activeTabName"> </el-tabs>
</template>
<script lang="ts" setup>
import { ref } from 'vue';

// 开始/结束/串行节点的属性面板均为空面板，共享此实现避免三份重复
const activeTabName = ref('basic');

const form = defineModel<any>('modelValue', { required: true });
</script>
