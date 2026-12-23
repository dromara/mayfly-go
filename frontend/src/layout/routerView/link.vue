<template>
    <div class="card flex flex-col h-full p-4 layout-link-container">
        <div class="flex-1 overflow-auto layout-padding-view">
            <div class="flex flex-col items-center justify-center h-full layout-link-warp">
                <i class="relative text-8xl text-primary layout-link-icon iconfont icon-xingqiu">
                    <span
                        class="absolute top-0 left-[50px] w-4 h-24 bg-gradient-to-b from-white/5 via-white/20 to-white/5 transform -rotate-12 animate-pulse"
                    ></span>
                </i>
                <div class="mt-4 text-sm text-muted-foreground layout-link-msg">{{ $t('layout.link.opened', { title: $t(state.title) }) }}</div>
                <el-button class="mt-8" size="default" @click="onGotoFullPage">
                    <i class="iconfont icon-lianjie"></i>
                    <span>{{ $t('layout.link.go') }}</span>
                </el-button>
            </div>
        </div>
    </div>
</template>

<script setup lang="ts" name="layoutLinkView">
import { reactive, watch } from 'vue';
import { useRoute } from 'vue-router';

// 定义变量内容
const route = useRoute();
const state = reactive({
    title: '',
    link: '',
});

// 立即前往
const onGotoFullPage = () => {
    window.open(state.link, '_blank', 'noopener,noreferrer');
};

// 监听路由的变化，设置内容
watch(
    () => route.path,
    () => {
        state.title = <string>route.meta.title;
        state.link = <string>route.meta.link;
    },
    {
        immediate: true,
    }
);
</script>

<style scoped>
.layout-link-container .layout-link-warp {
  margin: auto;
}
.layout-link-container .layout-link-warp .layout-link-msg {
  font-size: var(--font-size-xs);
  color: var(--next-bg-topBarColor);
  opacity: 0.7;
  margin-top: 15px;
}
</style>
