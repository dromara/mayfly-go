import { getToken } from '@/common/utils/storage';

import { createWebSocket } from './request';
import { ElNotification } from 'element-plus';
import { MsgSubtypeEnum } from './commonEnum';
import EnumValue, { type EnumValueBase } from './Enum';
import { h } from 'vue';
import { MessageRenderer } from '@/components/message/message';
import { initMachineSysMsgs } from '@/components/system-message/machine';
import { initDbSysMsgs } from '@/components/system-message/db';

/**
 * 应用层心跳间隔（毫秒）：用于探测「readyState 仍为 OPEN、链路实际已失效」的假连接
 */
const HEARTBEAT_INTERVAL_MS = 20_000;

/**
 * 心跳超时（毫秒）：连续这么久没有任何 pong 才判定链路已死。
 *
 * 必须明显大于心跳间隔：浏览器会把后台标签页的定时器节流到约 1 分钟一次，
 * 阈值贴着间隔会把健康链路误判成假连接，表现为后台反复断链重连。
 */
const HEARTBEAT_TIMEOUT_MS = 90_000;

/**
 * 初始化全局系统消息
 */
export function initSysMsgs() {
    initMachineSysMsgs();
    initDbSysMsgs();
}

class SysSocket {
    /**
     * socket连接
     */
    socket: WebSocket | null = null;

    /**
     * key -> 消息类别，value -> 消息对应的处理器函数
     */
    categoryHandlers: Map<string, (message: Record<string, unknown>) => void> = new Map();

    /**
     * 重连定时器
     */
    reconnectTimer: number | null = null;

    /**
     * 当前重连次数（只用于指数退避，达到上限后仍继续低频重试）
     */
    reconnectCount: number = 0;

    /**
     * 基础重连延迟（毫秒）
     */
    baseReconnectDelay: number = 3000;

    /**
     * 最大重连延迟（毫秒）
     */
    maxReconnectDelay: number = 30000;

    /**
     * 是否手动关闭
     */
    isManualClose: boolean = false;

    private connectPromise: Promise<void> | null = null;
    private connectionGeneration = 0;
    private heartbeatTimer: number | null = null;
    private lastPongAt = 0;
    private recoveryListenersBound = false;

    private readonly handleOnline = () => {
        void this.init();
    };

    private readonly handleVisibilityChange = () => {
        if (document.hidden) {
            return;
        }
        // 后台期间跳过了假连接判定，回到前台先补判一次，再交由 init 决定是否重连
        this.closeIfStale();
        void this.init();
    };

    /**
     * 初始化全局系统消息websocket
     */
    async init() {
        const token = getToken();
        if (!token) {
            return null;
        }

        this.isManualClose = false;
        this.bindRecoveryListeners();

        const socket = this.socket;
        if (socket?.readyState === WebSocket.OPEN) {
            return;
        }
        if (socket && socket.readyState !== WebSocket.CLOSED) {
            socket.close();
        }
        this.socket = null;

        // 上传、网络恢复、页面重新可见都会主动触发恢复，不等待下一次路由跳转。
        this.clearReconnectTimer();
        if (this.connectPromise) {
            // 复用别处发起的握手时必须自己接住失败：调用点多为 void init()，
            // 直接返回共享 promise 会变成未捕获的 rejection
            return this.connectPromise.catch((e) => {
                console.error('open system ws error', e);
                this.scheduleReconnect();
            });
        }

        try {
            await this.connect();
        } catch (e) {
            console.error('open system ws error', e);
            this.scheduleReconnect();
        }
    }

    /**
     * 建立 WebSocket 连接；握手与重连均单飞，避免并发 init 创建多条连接。
     */
    private async connect(): Promise<void> {
        if (this.connectPromise) {
            return this.connectPromise;
        }

        const promise = this.openConnection();
        this.connectPromise = promise;
        try {
            await promise;
        } finally {
            if (this.connectPromise === promise) {
                this.connectPromise = null;
            }
        }
    }

    private async openConnection(): Promise<void> {
        const generation = ++this.connectionGeneration;
        const socket = await createWebSocket('/sysmsg');
        if (generation !== this.connectionGeneration || this.isManualClose) {
            socket.close();
            return;
        }

        this.socket = socket;
        this.handleOpen(socket);

        socket.onmessage = async (event: { data: string }) => {
            let message: Record<string, unknown>;
            try {
                const parsed: unknown = JSON.parse(event.data);
                if (!parsed || typeof parsed !== 'object') {
                    return;
                }
                message = parsed as Record<string, unknown>;
            } catch (e) {
                console.error('解析ws消息失败', e);
                return;
            }

            if (message.type === 'pong') {
                this.lastPongAt = Date.now();
                return;
            }

            // 存在消息类别对应的处理器，则进行处理，否则进行默认通知处理
            const handler = this.categoryHandlers.get(message.category as string);
            if (handler) {
                handler(message);
                return;
            }

            const msgSubtype = EnumValue.getEnumByValue(MsgSubtypeEnum, message.subtype as EnumValueBase);
            if (!msgSubtype) {
                return;
            }

            let title = '';
            try {
                const { i18n } = await import('@/i18n');
                title = i18n.global.t(msgSubtype.label);
            } catch (e) {
                // i18n 尚未就绪时保留空标题，业务消息仍正常展示。
            }

            ElNotification({
                duration: 0,
                title,
                message: h(MessageRenderer, { content: typeof message.msg === 'string' ? message.msg : '' }),
                type: msgSubtype.extra.notifyType || 'info',
            });
        };

        socket.onerror = () => {
            socket.close();
        };

        socket.onclose = () => {
            if (this.socket !== socket) {
                return;
            }
            this.socket = null;
            this.stopHeartbeat();
            if (!this.isManualClose) {
                this.scheduleReconnect();
            }
        };
    }

    private handleOpen(socket: WebSocket) {
        if (this.socket !== socket) {
            return;
        }
        this.resetReconnect();
        this.lastPongAt = Date.now();
        this.startHeartbeat(socket);
    }

    /**
     * 应用层心跳用于发现“readyState 仍是 OPEN、但链路已经失效”的假连接。
     * 服务端 /sysmsg 收到 ping 后经单写队列回 pong，避免与业务消息并发写 WebSocket。
     */
    private startHeartbeat(socket: WebSocket) {
        this.stopHeartbeat();
        this.heartbeatTimer = window.setInterval(() => {
            if (this.socket !== socket || socket.readyState !== WebSocket.OPEN) {
                return;
            }
            // 后台标签页的定时器被节流，时间差不代表链路状态：只发 ping，不断链
            if (!document.hidden && Date.now() - this.lastPongAt > HEARTBEAT_TIMEOUT_MS) {
                socket.close();
                return;
            }
            try {
                socket.send(JSON.stringify({ type: 'ping' }));
            } catch {
                socket.close();
            }
        }, HEARTBEAT_INTERVAL_MS);
    }

    /**
     * 超过超时阈值仍未收到 pong 时判定为假连接并断开（断开后由 onclose 安排重连）
     */
    private closeIfStale() {
        const socket = this.socket;
        if (!socket || socket.readyState !== WebSocket.OPEN) {
            return;
        }
        if (Date.now() - this.lastPongAt > HEARTBEAT_TIMEOUT_MS) {
            socket.close();
        }
    }

    private stopHeartbeat() {
        if (this.heartbeatTimer !== null) {
            clearInterval(this.heartbeatTimer);
            this.heartbeatTimer = null;
        }
    }

    private bindRecoveryListeners() {
        if (this.recoveryListenersBound) {
            return;
        }
        window.addEventListener('online', this.handleOnline);
        document.addEventListener('visibilitychange', this.handleVisibilityChange);
        this.recoveryListenersBound = true;
    }

    private unbindRecoveryListeners() {
        if (!this.recoveryListenersBound) {
            return;
        }
        window.removeEventListener('online', this.handleOnline);
        document.removeEventListener('visibilitychange', this.handleVisibilityChange);
        this.recoveryListenersBound = false;
    }

    /**
     * 指数退避重试。达到历史“最大次数”后不再永久放弃，而是继续按最大间隔恢复。
     */
    private scheduleReconnect() {
        if (this.isManualClose || this.reconnectTimer !== null || !getToken()) {
            return;
        }

        this.reconnectCount++;
        const delay = Math.min(this.baseReconnectDelay * Math.pow(2, this.reconnectCount - 1), this.maxReconnectDelay);

        this.reconnectTimer = window.setTimeout(() => {
            this.reconnectTimer = null;
            if (this.isManualClose || !getToken()) {
                return;
            }
            this.connect().catch((e) => {
                console.error('reconnect system ws error', e);
                this.scheduleReconnect();
            });
        }, delay);
    }

    private clearReconnectTimer() {
        if (this.reconnectTimer !== null) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }
    }

    private resetReconnect() {
        this.clearReconnectTimer();
        this.reconnectCount = 0;
    }

    destroy() {
        this.isManualClose = true;
        this.connectionGeneration++;
        // 握手 Promise 属于旧代际；保留它会让重新登录复用已失效的握手且不再发起新连接。
        this.connectPromise = null;
        this.resetReconnect();
        this.stopHeartbeat();
        this.unbindRecoveryListeners();

        const socket = this.socket;
        this.socket = null;
        if (socket) {
            socket.onclose = null;
            socket.close();
        }
        // 分类处理器属于应用级单例，不随退出登录清空；重新登录后无需重复注册。
    }

    /**
     * 注册消息处理函数
     *
     * @param category 消息类别
     * @param handlerFunc 消息处理函数
     */
    async registerMsgHandler(category: string, handlerFunc: (message: Record<string, unknown>) => void) {
        if (this.categoryHandlers.has(category)) {
            return;
        }
        if (typeof handlerFunc != 'function') {
            throw new Error('message handler需为函数');
        }
        this.categoryHandlers.set(category, handlerFunc);
    }
}

// 全局系统消息websocket;
const sysSocket = new SysSocket();

export default sysSocket;
