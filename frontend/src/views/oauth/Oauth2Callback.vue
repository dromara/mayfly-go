<template>
    <div></div>
</template>

<script lang="ts" setup>
import openApi from '@/common/openApi';
import { OAUTH2_POPUP_ERROR_ACTION } from '@/common/oauth2Popup';
import { Msg } from '@/hooks/useI18n';
import type { LoginResult } from '@/views/system/types';
import { onBeforeUnmount, onMounted, toRaw } from 'vue';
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

/** postMessage 可能因跨域 opener 抛 SecurityError，失败不能影响主流程 */
const postToOpener = (payload: unknown) => {
    try {
        window.opener?.postMessage(payload, window.location.origin);
    } catch {
        // opener 不可达时忽略
    }
};

let closeTimer: ReturnType<typeof setTimeout> | undefined;

onBeforeUnmount(() => {
    if (closeTimer) {
        clearTimeout(closeTimer);
        closeTimer = undefined;
    }
});

onMounted(async () => {
    try {
        // 归一化成普通字符串字典：不直接改只读的 route.query，且用 URLSearchParams 正确解码与处理值中的 =
        const queryParam: Record<string, string> = {};
        Object.entries(route.query).forEach(([key, value]) => {
            const v = Array.isArray(value) ? value[0] : value;
            if (v !== undefined && v !== null) {
                queryParam[key] = String(v);
            }
        });
        // 使用hash路由，回调code可能会被设置到search
        // 如 localhost:8888/?code=xxxx/oauth2/callback，导致route.query获取不到值
        if (location.search) {
            new URLSearchParams(location.search).forEach((value, key) => {
                queryParam[key] = value;
            });
        }

        const res: LoginResult = await openApi.oauth2Callback({
            code: String(queryParam.code ?? ''),
            state: String(queryParam.state ?? ''),
        });
        Msg.success('system.oauth.authSuccess');
        postToOpener(toRaw(res));
        window.close();
    } catch (e: unknown) {
        const message = resolveErrorMessage(e);
        console.error('oauth2 callback handle error: ', e);
        // 失败必须回传主窗口：否则弹窗自动关闭后，用户只看到主窗口停在登录页，
        // 与“监听未生效”无法区分（业务侧只会看到审计里的回调成功/失败）。
        postToOpener({ action: OAUTH2_POPUP_ERROR_ACTION, message });
        Msg.error(message || 'system.oauth.authFailed');
        closeTimer = setTimeout(() => {
            closeTimer = undefined;
            window.close();
        }, 5000);
    }
});
</script>
