<template>
    <div></div>
</template>

<script lang="ts" setup>
import openApi from '@/common/openApi';
import { OAUTH2_POPUP_ERROR_ACTION } from '@/common/oauth2Popup';
import { Msg } from '@/hooks/useI18n';
import type { LoginResult } from '@/views/system/types';
import { onMounted, toRaw } from 'vue';
import { useRoute } from 'vue-router';

const route = useRoute();

/** 按请求层拒绝物契约取文案：业务失败与网络错误都是 Error 实例，文案在 message 上 */
const resolveErrorMessage = (e: unknown): string => {
    if (e instanceof Error) {
        return e.message;
    }
    if (e && typeof e === 'object') {
        const msg = (e as { msg?: unknown }).msg;
        if (typeof msg === 'string') {
            return msg;
        }
    }
    return typeof e === 'string' ? e : '';
};

onMounted(async () => {
    try {
        const queryParam = route.query;
        // 使用hash路由，回调code可能会被设置到search
        // 如 localhost:8888/?code=xxxx/oauth2/callback，导致route.query获取不到值
        if (location.search) {
            const searchParams = location.search.split('?')[1];
            if (searchParams) {
                for (let searchParam of searchParams.split('&')) {
                    const searchParamSplit = searchParam.split('=');
                    queryParam[searchParamSplit[0]] = searchParamSplit[1];
                }
            }
        }

        const res: LoginResult = await openApi.oauth2Callback({
            code: String(queryParam.code ?? ''),
            state: String(queryParam.state ?? ''),
        });
        Msg.success('system.oauth.authSuccess');
        top?.opener.postMessage(toRaw(res), '*');
        window.close();
    } catch (e: unknown) {
        const message = resolveErrorMessage(e);
        console.error('oauth2 callback handle error: ', e);
        // 失败必须回传主窗口：否则弹窗自动关闭后，用户只看到主窗口停在登录页，
        // 与“监听未生效”无法区分（业务侧只会看到审计里的回调成功/失败）。
        top?.opener?.postMessage({ action: OAUTH2_POPUP_ERROR_ACTION, message }, '*');
        Msg.error(message || 'system.oauth.authFailed');
        setTimeout(() => {
            window.close();
        }, 5000);
    }
});
</script>
<style>

</style>
