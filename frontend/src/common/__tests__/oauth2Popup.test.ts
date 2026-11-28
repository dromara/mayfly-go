import { afterEach, describe, expect, it, vi } from 'vitest';
import { listenOAuth2PopupMessage, OAUTH2_BIND_ACTION, OAUTH2_LOGIN_ACTION, OAUTH2_POPUP_ERROR_ACTION } from '../oauth2Popup';

const ORIGIN = 'http://mayfly.local:8888';

/** 最小消息目标：记录监听器并提供分发，便于断言「无关消息之后监听是否还在」 */
class FakeMessageTarget {
    private listeners = new Set<(e: MessageEvent) => void>();

    addEventListener(type: string, listener: any) {
        if (type === 'message') {
            this.listeners.add(listener);
        }
    }

    removeEventListener(type: string, listener: any) {
        if (type === 'message') {
            this.listeners.delete(listener);
        }
    }

    dispatch(e: { source?: unknown; origin?: string; data?: unknown }) {
        [...this.listeners].forEach((listener) => listener(e as MessageEvent));
    }

    get listenerCount() {
        return this.listeners.size;
    }
}

function listenLogin(target: FakeMessageTarget, popup: { closed: boolean }, onMessage: (data: any) => void, closedPollInterval = 0) {
    return listenOAuth2PopupMessage({
        popup,
        action: OAUTH2_LOGIN_ACTION,
        onMessage,
        target,
        origin: ORIGIN,
        closedPollInterval,
    });
}

function listenLoginWithError(target: FakeMessageTarget, popup: { closed: boolean }, onMessage: (data: any) => void, onError: (data: any) => void) {
    return listenOAuth2PopupMessage({
        popup,
        action: OAUTH2_LOGIN_ACTION,
        onMessage,
        errorAction: OAUTH2_POPUP_ERROR_ACTION,
        onError,
        target,
        origin: ORIGIN,
        closedPollInterval: 0,
    });
}

afterEach(() => {
    vi.useRealTimers();
});

describe('listenOAuth2PopupMessage', () => {
    it('本弹窗的同源登录回调只处理一次并移除监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        const loginRes = { action: OAUTH2_LOGIN_ACTION, token: 't-1' };
        target.dispatch({ source: popup, origin: ORIGIN, data: loginRes });
        target.dispatch({ source: popup, origin: ORIGIN, data: loginRes });

        expect(onMessage).toHaveBeenCalledTimes(1);
        expect(onMessage).toHaveBeenCalledWith(loginRes);
        expect(target.listenerCount).toBe(0);
    });

    it('其他窗口的登录消息不移除监听，真正的回调仍能被处理', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const otherWindow = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        // 先到的无关消息：来源不是本次打开的弹窗
        target.dispatch({ source: otherWindow, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'fake' } });
        expect(onMessage).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
        expect(onMessage).toHaveBeenCalledWith({ action: OAUTH2_LOGIN_ACTION, token: 'real' });
    });

    it('授权页自身（同弹窗但异源）的登录载荷被忽略且不移除监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        // 弹窗里加载的第三方授权页同样能拿到 opener，不能凭弹窗身份放行
        target.dispatch({ source: popup, origin: 'https://open.feishu.cn', data: { action: OAUTH2_LOGIN_ACTION, token: 'injected' } });
        expect(onMessage).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
    });

    it('action 不匹配的同源消息（含绑定回调）保留监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: 'oauthReady' } });
        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_BIND_ACTION, bind: true } });
        expect(onMessage).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
    });

    it('data 为 null 的消息不抛错且不移除监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        expect(() => target.dispatch({ source: popup, origin: ORIGIN, data: null })).not.toThrow();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
    });

    it('用户关闭弹窗后自动收尾，不再残留监听与轮询', () => {
        vi.useFakeTimers();
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage, 1000);

        vi.advanceTimersByTime(3000);
        expect(target.listenerCount).toBe(1);

        popup.closed = true;
        vi.advanceTimersByTime(1000);
        expect(target.listenerCount).toBe(0);
        expect(vi.getTimerCount()).toBe(0);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'late' } });
        expect(onMessage).not.toHaveBeenCalled();
    });

    it('返回的清理函数可重复调用且立即生效', () => {
        vi.useFakeTimers();
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        const cleanup = listenLogin(target, popup, onMessage, 1000);

        cleanup();
        cleanup();
        expect(target.listenerCount).toBe(0);
        expect(vi.getTimerCount()).toBe(0);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'late' } });
        expect(onMessage).not.toHaveBeenCalled();
    });

    it('声明的失败消息只处理一次并移除监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        const onError = vi.fn();
        listenLoginWithError(target, popup, onMessage, onError);

        const errorData = { action: OAUTH2_POPUP_ERROR_ACTION, message: 'state已过期, 请重新登录' };
        target.dispatch({ source: popup, origin: ORIGIN, data: errorData });
        target.dispatch({ source: popup, origin: ORIGIN, data: errorData });

        expect(onError).toHaveBeenCalledTimes(1);
        expect(onError).toHaveBeenCalledWith(errorData);
        expect(onMessage).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(0);
    });

    it('异源的失败消息被忽略且不移除监听，成功回调仍能到达', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        const onError = vi.fn();
        listenLoginWithError(target, popup, onMessage, onError);

        target.dispatch({ source: popup, origin: 'https://open.feishu.cn', data: { action: OAUTH2_POPUP_ERROR_ACTION, message: 'forged' } });
        expect(onError).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
    });

    it('未声明失败通道时失败消息被忽略且保留监听', () => {
        const target = new FakeMessageTarget();
        const popup = { closed: false };
        const onMessage = vi.fn();
        listenLogin(target, popup, onMessage);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_POPUP_ERROR_ACTION, message: 'state已过期' } });
        expect(onMessage).not.toHaveBeenCalled();
        expect(target.listenerCount).toBe(1);

        target.dispatch({ source: popup, origin: ORIGIN, data: { action: OAUTH2_LOGIN_ACTION, token: 'real' } });
        expect(onMessage).toHaveBeenCalledTimes(1);
    });
});