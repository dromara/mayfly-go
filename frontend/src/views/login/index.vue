<template>
    <div class="flex min-h-full items-center justify-center bg-[var(--bg-main-color)] p-4">
        <div
            class="login-card relative my-8 flex w-full max-w-md flex-col overflow-hidden rounded-2xl border border-[var(--el-border-color-light)] bg-[var(--el-bg-color)] shadow-[var(--el-box-shadow-light)]"
        >
            <!-- Logo and Title Section -->
            <div class="px-8 pt-10 pb-6 text-center">
                <div class="flex items-center justify-center gap-3">
                    <img :src="themeConfig.logoIcon" class="h-14 w-14" />
                    <div class="text-left">
                        <h1 class="text-2xl font-bold text-[var(--el-text-color-primary)]">
                            {{ themeConfig.globalViceTitle }}
                        </h1>
                        <p v-if="themeConfig.appSlogan" class="mt-1 text-sm text-muted-foreground">{{ $t(themeConfig.appSlogan) }}</p>
                    </div>
                </div>
            </div>

            <!-- Language Switch -->
            <div class="absolute top-4 right-4 z-20">
                <el-dropdown
                    :show-timeout="70"
                    :hide-timeout="50"
                    trigger="click"
                    @command="
                        (lang: string) => {
                            themeConfig.globalI18n = lang;
                            themeConfig.i18nSelected = true;
                        }
                    "
                >
                    <div
                        class="cursor-pointer rounded-full p-2 transition-colors duration-200 hover:bg-[var(--el-fill-color-light)]"
                    >
                        <SvgIcon
                            :size="18"
                            :name="EnumValue.getEnumByValue(I18nEnum, themeConfig.globalI18n)?.extra.icon"
                            :title="$t('layout.user.langSwitch')"
                            class="text-muted-foreground transition-colors duration-200 hover:text-[var(--el-color-primary)]"
                        />
                    </div>
                    <template #dropdown>
                        <el-dropdown-menu>
                            <el-dropdown-item
                                v-for="item in I18nEnum"
                                :key="item.value"
                                :command="item.value"
                                :disabled="themeConfig.globalI18n === item.value"
                                class="flex items-center"
                            >
                                <span class="mr-2">{{ item.extra.flag }}</span>
                                {{ item.label }}
                            </el-dropdown-item>
                        </el-dropdown-menu>
                    </template>
                </el-dropdown>
            </div>

            <!-- Login Form Section -->
            <div class="grow px-8 pb-8">
                <Account ref="loginForm" />

                <!-- Third Party Login Divider -->
                <div class="mt-8 flex items-center" v-if="state.oauth2LoginConfig.enable">
                    <div class="flex-1 border-t border-[var(--el-border-color-light)]"></div>
                    <span class="bg-[var(--el-bg-color)] px-4 text-sm text-muted-foreground">{{ $t('login.thirdPartyLogin') }}</span>
                    <div class="flex-1 border-t border-[var(--el-border-color-light)]"></div>
                </div>

                <!-- OAuth2 Login Button -->
                <div class="mt-6 text-center" v-if="state.oauth2LoginConfig.enable">
                    <el-tooltip :content="state.oauth2LoginConfig.name" placement="bottom">
                        <el-button circle type="primary" @click="oauth2Login" size="large">
                            <SvgIcon name="link" :size="20" />
                        </el-button>
                    </el-tooltip>
                </div>
            </div>

            <!-- Footer -->
            <div class="pb-6 text-center text-xs text-muted-foreground">
                © {{ new Date().getFullYear() }} {{ themeConfig.globalViceTitle }}. {{ $t('login.rightsReserved') }}
            </div>
        </div>
    </div>
</template>

<script setup lang="ts" name="loginIndex">
import { ref, defineAsyncComponent, onBeforeUnmount, onMounted, reactive } from 'vue';
import { useThemeConfig } from '@/store/themeConfig';
import openApi from '@/common/openApi';
import config from '@/common/config';
import { listenOAuth2PopupMessage, OAUTH2_LOGIN_ACTION, OAUTH2_POPUP_ERROR_ACTION } from '@/common/oauth2Popup';
import { storeToRefs } from 'pinia';
import { useI18n } from 'vue-i18n';
import EnumValue from '@/common/Enum';
import { I18nEnum } from '@/common/commonEnum';
import { NextLoading } from '@/common/utils/loading';
import { Msg } from '@/hooks/useI18n';
import type { LoginResult } from '@/views/system/types';

// 引入组件
const Account = defineAsyncComponent(() => import('./component/AccountLogin.vue'));

const loginForm = ref<{ loginResDeal: (data: LoginResult) => void } | null>(null);
// OAuth2 弹窗消息监听的清理函数
let oauth2Cleanup: (() => void) | undefined;

// 定义变量内容
const storesThemeConfig = useThemeConfig();
const { themeConfig } = storeToRefs(storesThemeConfig);
const { locale } = useI18n();

const state = reactive({
    oauth2LoginConfig: {
        name: 'OAuth2 Login',
        enable: false,
    },
});

onMounted(async () => {
    try {
        if (themeConfig.value.isDark) {
            document.documentElement.classList.add('dark');
        } else {
            document.documentElement.classList.remove('dark');
        }
        NextLoading.start();
        storesThemeConfig.setWatermarkUser(true);
        locale.value = themeConfig.value.globalI18n;
        try {
            state.oauth2LoginConfig = (await openApi.oauth2LoginConfig()) ?? state.oauth2LoginConfig;
        } catch (error) {
            // 失败提示已由请求层统一 toast；保留默认禁用态，不影响账号密码登录
            console.error('load oauth2 login config failed:', error);
        }
    } finally {
        NextLoading.done();
    }
});

const oauth2Login = () => {
    const width = 700;
    const height = 500;
    const iTop = (window.screen.height - 30 - height) / 2; //获得窗口的垂直位置;
    const iLeft = (window.screen.width - 10 - width) / 2; //获得窗口的水平位置;
    // 小窗口打开oauth2鉴权
    const oauthWindow = window.open(config.baseApiUrl + '/auth/oauth2/login', 'oauth2', `height=${height},width=${width},top=${iTop},left=${iLeft},location=no`);
    if (!oauthWindow) {
        // 弹窗被拦截时 window.open 返回 null，不提示会让用户以为按钮失效
        Msg.error('system.oauth.popupBlocked');
        return;
    }
    // 重复点击时只保留本次弹窗的监听，避免同一回调被处理多次
    oauth2Cleanup?.();
    oauth2Cleanup = listenOAuth2PopupMessage<LoginResult>({
        popup: oauthWindow,
        action: OAUTH2_LOGIN_ACTION,
        errorAction: OAUTH2_POPUP_ERROR_ACTION,
        onMessage: (loginRes) => {
            loginForm.value?.loginResDeal(loginRes);
        },
        onError: (error) => {
            Msg.error(error.message || 'system.oauth.authFailed');
        },
    });
};

// 离开登录页时收尾，避免监听与轮询常驻
onBeforeUnmount(() => oauth2Cleanup?.());
</script>

<style scoped>
/* 输入框与按钮的尺寸/圆角统一走本页控件语汇；颜色一律消费主题 token，明暗自动切换 */
.login-card :deep(.el-input__wrapper) {
    border-radius: 10px;
    /* 压过 Element Plus 未分层的 .el-input__wrapper box-shadow（描边即其 box-shadow 实现） */
    box-shadow: 0 0 0 1px var(--el-border-color) inset !important;
    transition: box-shadow 0.2s var(--ease-out-quart);
    height: 42px;
}

.login-card :deep(.el-input__wrapper.is-focus) {
    box-shadow: 0 0 0 1px var(--el-color-primary) inset !important;
}

.login-card :deep(.el-button--primary) {
    border-radius: 10px;
    height: 42px;
    font-weight: 500;
    letter-spacing: 1px;
    font-size: var(--font-size-lg);
    transition:
        background-color 0.2s var(--ease-out-quart),
        border-color 0.2s var(--ease-out-quart),
        box-shadow 0.2s var(--ease-out-quart);
}

@media (prefers-reduced-motion: reduce) {
    .login-card :deep(.el-input__wrapper),
    .login-card :deep(.el-button--primary) {
        transition: none;
    }
}
</style>