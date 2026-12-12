<template>
    <div class="layout-logo" v-if="setShowLogo" @click="onThemeConfigChange">
        <img :src="themeConfig.logoIcon" class="layout-logo-medium-img" />
        <span class="logo-title">
            {{ `${themeConfig.globalTitle}` }}
            <sub><span class="logo-version">{{ ` ${themeConfig.version}` }}</span></sub
            >
        </span>
    </div>
    <div class="layout-logo-size" v-else @click="onThemeConfigChange">
        <img :src="themeConfig.logoIcon" class="layout-logo-size-img" />
    </div>
</template>

<script setup lang="ts" name="layoutLogo">
import { computed } from 'vue';
import { storeToRefs } from 'pinia';
import { useThemeConfig } from '@/store/themeConfig';

const { themeConfig } = storeToRefs(useThemeConfig());

// 设置 logo 的显示。classic 经典布局默认显示 logo
const setShowLogo = computed(() => {
    let { isCollapse, layout } = themeConfig.value;
    return !isCollapse || layout === 'classic' || document.body.clientWidth < 1000;
});
// logo 点击实现菜单展开/收起
const onThemeConfigChange = () => {
    if (themeConfig.value.layout === 'transverse') return false;
    themeConfig.value.isCollapse = !themeConfig.value.isCollapse;
};
</script>

<style scoped>
.layout-logo {
  width: 220px;
  height: 50px;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: rgba(0, 21, 41, 0.02) 0px 1px 4px;
  /* 主色作为文字使用：#409eff 在白底只有 2.78:1，走可读档（浅蓝底上 4.72:1） */
  color: var(--app-color-primary-readable);
  font-size: var(--font-size-lg);
  cursor: pointer;
  animation: logoAnimation 0.3s var(--ease-out-quart);
}
.layout-logo:hover span {
  /* hover 不能往浅走（light-2 会把对比度再拉低一档），取更深的激活档 */
  color: var(--app-color-primary-active);
}
.layout-logo-medium-img {
  width: 24px;
  height: 24px;
  margin-right: 8px;
}
.layout-logo .logo-title {
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: calc(100% - 32px);
}

/* 版本号角标：原先是内联 style + 硬编码 goldenrod（白底 2.24:1，且绕开 token 体系） */
.logo-version {
  font-size: var(--font-size-xs);
  color: var(--app-color-warning-readable);
}

.layout-logo-size {
  width: 100%;
  height: 50px;
  display: flex;
  cursor: pointer;
  animation: logoAnimation 0.3s var(--ease-out-quart);
  justify-content: center;
  align-items: center;
}
.layout-logo-size-img {
  width: 24px;
  height: 24px;
}
.layout-logo-size:hover img {
  animation: logoAnimation 0.3s var(--ease-out-quart);
}
</style>
