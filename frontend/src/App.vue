<template>
    <el-config-provider
        :size="getGlobalComponentSize"
        :locale="getGlobalI18n"
        :button="{ autoInsertSpace: false, round: false }"
        :dialog="{ alignCenter: true, transition: 'dialog-scale' }"
    >
        <el-watermark
            :zIndex="1"
            :width="210"
            v-if="themeConfig.isWatermark"
            :font="{ color: 'rgba(180, 180, 180, 0.3)' }"
            :content="themeConfig.watermarkText"
            class="h-full!"
        >
            <RouterView />
        </el-watermark>
        <RouterView v-if="!themeConfig.isWatermark" />

        <Setings />

        <!-- 全局系统通知悬浮按钮 -->
        <GlobalNotificationFab />

        <!-- 全局 AI 助手悬浮球（仅系统已配置 AI 模型时渲染） -->
        <AiAssistantFab />
    </el-config-provider>
</template>

<script setup vapor lang="ts" name="app">
import { onMounted, nextTick, watch, computed, defineAsyncComponent } from 'vue';
import { useRoute } from 'vue-router';
// vue-router 5.5.2 起，install() 会在 app.vapor 为真时跳过 RouterView/RouterLink 的全局注册，
// vapor 应用必须显式导入，否则小写 <router-view> 解析不到组件、整页只剩水印层空白。
// 这里用主入口的 vdom 版而非 vue-router/experimental/vapor：后者在路由切换时会重建整棵子树，
// 导致 layout 被反复重新挂载（整页像重新刷新、logo 图标重新加载），并把路由过渡一并打断。
import { RouterView } from 'vue-router';
import { storeToRefs } from 'pinia';
import { useThemeConfig } from '@/store/themeConfig';
import { useIntervalFn } from '@vueuse/core';
import { useI18n } from 'vue-i18n';
import EnumValue from './common/Enum';
import { I18nEnum } from './common/commonEnum';
import { saveThemeConfig } from './common/utils/storage';
import { useEscapeClosesDrawer } from '@/hooks/useEscapeClosesDrawer';
import GlobalNotificationFab from '@/components/system-message/GlobalNotificationFab.vue';

const Setings = defineAsyncComponent(() => import('@/layout/navBars/breadcrumb/setings.vue'));
const AiAssistantFab = defineAsyncComponent(() => import('@/views/ai/AiAssistantFab.vue'));

const route = useRoute();

const themeConfigStores = useThemeConfig();
const { themeConfig } = storeToRefs(themeConfigStores);

// 定义变量内容
const { locale, t } = useI18n();

// 焦点停在 select 上时 Escape 会被 select 掐掉，抽屉因此关不掉（全站共用一条接缝）
useEscapeClosesDrawer();

// 页面加载时
onMounted(() => {
    nextTick(() => {
        // 初始化系统主题
        themeConfigStores.initThemeConfig();
    });
});

// 刷新水印时间。定时器的 pause/resume 必须在下方 immediate watch 之前就绪：
// watch immediate 会同步执行回调，变量声明在后会直接 TDZ 报错（Cannot access 'pause' before initialization）
const { pause, resume } = useIntervalFn(() => {
    if (!themeConfig.value.isWatermark) {
        pause();
    }
    refreshWatermarkTime();
}, 60000);

// 监听 themeConfig isWatermark 配置变化（immediate：缓存里已开启水印时挂载即同步，不等 60s 轮询）
watch(
    () => themeConfig.value.isWatermark,
    (val) => {
        if (val) {
            setTimeout(() => {
                setWatermarkContent();
                refreshWatermarkTime();
                resume();
            }, 500);
        } else {
            pause();
        }
    },
    { immediate: true }
);

watch(
    () => themeConfig.value.globalI18n,
    (val) => {
        locale.value = val;
    }
);

watch(
    themeConfig,
    (val) => {
        saveThemeConfig(val);
    },
    { deep: true }
);

// 获取全局组件大小
const getGlobalComponentSize = computed(() => {
    return themeConfig.value.globalComponentSize;
});

// 获取全局 i18n
const getGlobalI18n = computed(() => {
    return EnumValue.getEnumByValue(I18nEnum, locale.value)?.extra.el;
});

const setWatermarkContent = () => {
    themeConfigStores.setWatermarkUser();
};

/**
 * 刷新水印时间
 */
const refreshWatermarkTime = () => {
    themeConfigStores.setWatermarkNowTime();
};

// 监听路由与语言的变化，设置网站标题
//
// 语言也得进依赖：标题是翻译出来的，只监听 route.path 时切完语言标签标题还停在旧语言，
// 要等下一次跳转才更新
watch(
    [() => route.path, locale],
    ([path, language]) => {
        // 读屏软件靠它选发音规则，写死 zh_CN 会让英文界面下也用中文引擎念
        document.documentElement.lang = language;
        if (path) {
            nextTick(() => {
                document.title = `${t((route.meta.title as string) || '')} - ${themeConfig.value.globalTitle}` || themeConfig.value.globalTitle;
            });
        }
    },
    { immediate: true }
);
</script>
