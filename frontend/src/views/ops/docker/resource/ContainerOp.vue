<template>
    <div class="card h-full flex flex-col">
        <el-tabs v-model="activeName" class="container-op-tabs">
            <el-tab-pane :label="$t('docker.container')" :name="containerTab">
                <ContainerList :code="containerCode" />
            </el-tab-pane>

            <el-tab-pane :label="$t('docker.image')" :name="imageTab">
                <ImageList v-if="activeName == imageTab" :code="containerCode" />
            </el-tab-pane>
        </el-tabs>
    </div>
</template>
<script lang="ts" setup>
import type { ContainerOpTabApi } from './index';
import { defineAsyncComponent, ref } from 'vue';

const ContainerList = defineAsyncComponent(() => import('../container/ContainerList.vue'));
const ImageList = defineAsyncComponent(() => import('../image/ImageList.vue'));

const props = defineProps<{
    containerCode?: string;
    tabKey?: string;
}>();

const containerTab = 'containerTab';
const imageTab = 'imageTab';

const containerCode = ref<string>(props.containerCode || '');
const activeName = ref(containerTab);

defineExpose({
    init: function (code: string) {
        containerCode.value = code;
    },
} satisfies ContainerOpTabApi);
</script>

<style scoped>
.container-op-tabs {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.container-op-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
  overflow: visible;
}
.container-op-tabs :deep(.el-tab-pane) {
  height: 100%;
}
</style>
