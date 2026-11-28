import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    token: '',
    createWebSocket: vi.fn(),
}));

vi.mock('@/common/utils/storage', () => ({ getToken: () => mocks.token }));
vi.mock('@/common/request', () => ({ createWebSocket: mocks.createWebSocket }));
vi.mock('element-plus', () => ({ ElNotification: vi.fn() }));
vi.mock('@/common/commonEnum', () => ({ MsgSubtypeEnum: {} }));
vi.mock('@/common/Enum', () => ({ default: { getEnumByValue: () => undefined } }));
vi.mock('@/components/message/message', () => ({ MessageRenderer: {} }));
vi.mock('@/components/system-message/machine', () => ({ initMachineSysMsgs: vi.fn() }));
vi.mock('@/components/system-message/db', () => ({ initDbSysMsgs: vi.fn() }));

class TestWebSocket {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;
}

beforeEach(() => {
    vi.stubGlobal('WebSocket', TestWebSocket);
});

afterEach(() => {
    vi.unstubAllGlobals();
});

function fakeSocket(): WebSocket {
    const socket: WebSocket = Object.create(WebSocket.prototype);
    Object.defineProperties(socket, {
        readyState: { value: WebSocket.CONNECTING, writable: true },
        close: {
            value: vi.fn(() => {
                Object.defineProperty(socket, 'readyState', { value: WebSocket.CLOSED, writable: true });
            }),
            writable: true,
        },
        send: { value: vi.fn(), writable: true },
    });
    return socket;
}

describe('SysSocket 握手代际', () => {
    it('退出登录后重新登录必须发起新握手，不能复用旧 Promise', async () => {
        const pending: ((socket: WebSocket) => void)[] = [];
        mocks.createWebSocket.mockImplementation(() => new Promise<WebSocket>((resolve) => pending.push(resolve)));
        const { default: sysSocket } = await import('../syssocket');

        mocks.token = 'token-a';
        const first = sysSocket.init();
        await vi.waitFor(() => expect(mocks.createWebSocket).toHaveBeenCalledTimes(1));

        sysSocket.destroy();
        mocks.token = 'token-b';
        const second = sysSocket.init();
        await vi.waitFor(() => expect(mocks.createWebSocket).toHaveBeenCalledTimes(2));

        const stale = fakeSocket();
        pending[0](stale);
        await first;
        expect(stale.close).toHaveBeenCalledTimes(1);

        const current = fakeSocket();
        pending[1](current);
        await second;
        expect(sysSocket.socket).toBe(current);
        sysSocket.destroy();
    });
});
