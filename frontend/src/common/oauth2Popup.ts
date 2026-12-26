/**
 * OAuth2 授权弹窗与主窗口之间的消息协议。
 *
 * 授权流程：页面 window.open 打开后端 /auth/oauth2/{login,bind} → 跳转第三方授权页（如飞书）
 * → 回调落在前端 /oauth2/callback，由 Oauth2Callback.vue 通过 postMessage 把结果回传给 opener。
 */
import { Msg } from '@/hooks/useI18n';

/** 登录回调消息的 action 标识，与后端 oauth2_login.go 写入的 res["action"] 保持一致 */
export const OAUTH2_LOGIN_ACTION = 'oauthLogin';
/** 账号绑定回调消息的 action 标识 */
export const OAUTH2_BIND_ACTION = 'oauthBind';
/**
 * 授权失败消息的 action 标识。
 * 回调页解析 code/state 失败时无法从响应得知本次是登录还是绑定，故登录与绑定共用同一条失败通道；
 * 监听方仍凭 event.source + origin 锁定自己打开的那个弹窗。
 */
export const OAUTH2_POPUP_ERROR_ACTION = 'oauth2PopupError';

export interface OAuth2PopupWindow {
    /** 弹窗是否已被用户关闭 */
    readonly closed: boolean;
}

/** 消息监听目标的最小接口（window 即满足），便于单测注入 */
export interface OAuth2MessageTarget {
    addEventListener(type: 'message', listener: (e: MessageEvent) => void): void;
    removeEventListener(type: 'message', listener: (e: MessageEvent) => void): void;
}

export interface OAuth2ErrorMessage {
    /** 回调失败原因（后端业务文案或网络错误文案），可能为空 */
    message?: string;
}

export interface OAuth2PopupMessageOptions<T, E = OAuth2ErrorMessage> {
    /** window.open 返回的授权弹窗引用，用于甄别消息来源 */
    popup: OAuth2PopupWindow;
    /** 需要处理的消息 action */
    action: string;
    /** 校验通过后的业务回调，只会被调用一次 */
    onMessage: (data: T) => void;
    /** 授权失败消息的 action；不传则只处理成功消息 */
    errorAction?: string;
    /** 收到失败消息后的回调，只会被调用一次 */
    onError?: (data: E) => void;
    /** 消息监听目标，默认 window（单测注入用） */
    target?: OAuth2MessageTarget;
    /** 允许的消息来源 origin，默认当前页面 origin（单测注入用） */
    origin?: string;
    /** 轮询弹窗是否被用户关闭的间隔（ms），默认 1000；传 0 关闭轮询 */
    closedPollInterval?: number;
}

/**
 * 打开 OAuth2 授权弹窗（登录与账号绑定共用尺寸与拦截提示）。
 *
 * 弹窗被浏览器拦截时 window.open 返回 null，不提示会让用户以为按钮失效；提示后返回 null，
 * 调用方直接 return 即可。
 */
export function openOAuth2Popup(url: string): Window | null {
    const width = 700;
    const height = 500;
    const top = (window.screen.height - 30 - height) / 2;
    const left = (window.screen.width - 10 - width) / 2;
    const popup = window.open(url, 'oauth2', `height=${height},width=${width},top=${top},left=${left},location=no`);
    if (!popup) {
        Msg.error('system.oauth.popupBlocked');
    }
    return popup;
}

/**
 * 监听 OAuth2 授权弹窗的结果消息，返回清理函数。
 *
 * 只有「来源是本次打开的弹窗 + 与当前页面同源 + action 属于本条监听（成功或声明的失败）
 * 」同时成立，才移除监听并交给业务回调：授权页（如飞书）自身也会向 opener 发送消息，
 * 若在判定之前就移除监听，真正的回调到达时监听已不存在，主窗口会一直停在登录页。
 */
export function listenOAuth2PopupMessage<T = Record<string, unknown>, E = OAuth2ErrorMessage>(options: OAuth2PopupMessageOptions<T, E>): () => void {
    const { popup, action, onMessage, errorAction, onError } = options;
    const target: OAuth2MessageTarget = options.target ?? window;
    const origin = options.origin ?? location.origin;
    const closedPollInterval = options.closedPollInterval ?? 1000;

    let active = true;
    let pollTimer: ReturnType<typeof setInterval> | undefined;

    const cleanup = () => {
        if (!active) {
            return;
        }
        active = false;
        target.removeEventListener('message', handler);
        if (pollTimer !== undefined) {
            clearInterval(pollTimer);
            pollTimer = undefined;
        }
    };

    function handler(e: MessageEvent) {
        if (!active) {
            return;
        }
        // 任一条件不满足都直接返回，无关消息不能顺带移除监听
        if (e.source !== popup || e.origin !== origin) {
            return;
        }
        const received = (e.data as { action?: string } | null)?.action;
        const isSuccess = received === action;
        // 未声明失败通道时不认失败消息，避免“收到错误却无人提示还丢了监听”
        const isError = Boolean(errorAction && onError) && received === errorAction;
        if (!isSuccess && !isError) {
            return;
        }
        cleanup();
        if (isSuccess) {
            onMessage(e.data as T);
            return;
        }
        onError?.(e.data as E);
    }

    target.addEventListener('message', handler);

    if (closedPollInterval > 0) {
        pollTimer = setInterval(() => {
            if (popup.closed) {
                cleanup();
            }
        }, closedPollInterval);
    }

    return cleanup;
}