/**
 * useChatCallbacks - 流式事件回调分发到 Store
 * buildCallbacks 模式
 */
import { unref, type MaybeRef } from 'vue';
import { useI18n } from 'vue-i18n';
import type { InterruptEvent, ItemDelta, TurnItem } from '../protocol/types';
import { TURN_NOTICE_TEXT_KEY } from '../registries/noticeKinds';
import { useChatStore } from '../stores/chatStore';
import { writeInterrupted, writeTurnNotice } from './eventWriter';
import { TurnStatus } from '../registries/statuses';

export function useChatCallbacks(convId: MaybeRef<number>) {
    const store = useChatStore();
    const { t } = useI18n();

    /**
     * turnId → conversationId 路由表。
     *
     * 回调闭包里的 convId 是「当前查看的会话」；用户切会话后，连接上仍可能先收到切换前
     * 那一轮的尾事件（服务端订阅切换存在在途窗口），按当前查看会话落盘会把 A 会话的
     * item 写进 B 会话。turn_started / turn_attached 都携带 conversationId，在这里登记
     * 后 turn 内事件一律按 turnId 回查归属；查不到才回退活动会话。
     */
    const turnConvIds = new Map<string, number>();
    /** 当前活动会话：无 turnId 的 error/end 以及未登记 turn 的回退归属 */
    let activeConvId = unref(convId);
    /** 最近一次 turn_completed 的归属会话：end 紧随其后，避免误伤切换后新会话的活跃 turn */
    let lastCompletedConvId: number | null = null;

    const convOfTurn = (turnId: string): number => turnConvIds.get(turnId) ?? activeConvId ?? unref(convId);

    /** i18n key（如 ai.chat.connectionDisconnected）翻译，原文错误截断后透传 */
    const resolveErrorText = (error: string): string => {
        if (/^[a-z][a-zA-Z0-9]*(\.[a-zA-Z0-9]+)+$/.test(error)) return t(error);
        return error.length > 300 ? `${error.slice(0, 300)}…` : error;
    };

    return {
        /** 当前活动会话 id（供编排层在发送/attach 前显式绑定归属） */
        activeConvId: () => activeConvId,
        /** 登记某次发送/attach 的归属会话：随后的无 turnId 事件（错误/结束）落到该会话 */
        setActiveConversation(cid: number) {
            activeConvId = cid;
        },
        convOfTurn,

        onTurnStart(turnId: string, conversationId?: number) {
            const cid = conversationId ?? activeConvId ?? unref(convId);
            activeConvId = cid;
            turnConvIds.set(turnId, cid);
            lastCompletedConvId = null;
            const slice = store.getOrCreateSlice(cid);
            slice.activeTurnId = turnId;
            // 运行中指示器：turn 开始，会话进入执行中
            store.markConvRunning(cid);
            return cid;
        },

        onItemStarted(item: TurnItem, turnId: string) {
            store.onItemStarted(convOfTurn(turnId), item, turnId);
        },

        onItemUpdated(itemId: string, delta: ItemDelta, turnId: string) {
            store.onItemUpdated(convOfTurn(turnId), itemId, delta, turnId);
        },

        onItemCompleted(item: TurnItem, turnId: string) {
            store.onItemCompleted(convOfTurn(turnId), item, turnId);
        },

        onInterrupted(interrupt: InterruptEvent, turnId: string) {
            // 委托 eventWriter：登记 pendingInterrupts + parts 双写 interrupted
            writeInterrupted(convOfTurn(turnId), interrupt, turnId);
        },

        // usage（token 用量）由 StreamCallbacks 透传，当前 UI 无展示需求，
        // 未来需要时在此声明参数即可，协议层无需变动
        onTurnCompleted(turnId: string, status?: string) {
            const cid = convOfTurn(turnId);
            store.finalizeTurn(cid, turnId);
            // turn 终态清理 activeTurnId：finalizeTurn 刻意保留该字段（供队列确认信号等读），
            // 但若终态后不清理，syncRunningConvs 会把已完成会话重新标成运行中、
            // onSocketOpen 也会对已结束 turn 误 attach；这里在事件侧做终态校正
            const slice = store.getSlice(cid);
            if (slice?.activeTurnId === turnId) slice.activeTurnId = null;
            // 运行中指示器：turn 终态，会话退出执行中
            store.markConvIdle(cid);
            lastCompletedConvId = cid;
            turnConvIds.delete(turnId);
            // 显式停止：写入“已停止”提示（由服务端 stop 协议驱动的终态，唯一真正的停止路径）。
            // TurnStatus.Cancelled（用户取消参数补全/拒绝审批）刻意不落这里：收尾文案已由服务端
            // 以 i18n 气泡形式落库，再叠一条会把「我拒了这条命令」显示成「我中断了整轮生成」
            if (status === TurnStatus.Stopped) {
                // 文案键取自 registries/noticeKinds（与历史重建路径同一张登记表）：两边各写一遍字面量
                // 会在下次改文案时只改一处，同一个「停止」在刷新前后长出不同说法。
                // 键随 part 携带，渲染期现取才能随切语言重译
                writeTurnNotice(cid, turnId, 'stopped', t(TURN_NOTICE_TEXT_KEY.stopped), TURN_NOTICE_TEXT_KEY.stopped);
            }
            return cid;
        },

        /** attach 成功：回放完毕，续上流式输出（恢复 activeTurnId 与 assistant 消息流式态） */
        onTurnAttached(turnId: string, conversationId?: number) {
            const cid = conversationId ?? activeConvId ?? unref(convId);
            activeConvId = cid;
            turnConvIds.set(turnId, cid);
            lastCompletedConvId = null;
            store.getOrCreateSlice(cid).activeTurnId = turnId;
            // 确保 turn 存在 assistant message（复用历史消息或新建，承接续流内容）
            store.ensureTurnAssistantMessage(cid, turnId).streaming = true;
            store.markConvRunning(cid);
            return cid;
        },

        /** attach 目标无运行中 turn：校正指示器（历史已由 loadMessages 加载） */
        onTurnNotRunning(conversationId?: number) {
            const cid = conversationId ?? activeConvId ?? unref(convId);
            activeConvId = cid;
            lastCompletedConvId = null;
            const slice = store.getSlice(cid);
            if (slice) slice.activeTurnId = null;
            store.markConvIdle(cid);
            return cid;
        },

        onError(error: string, source?: string) {
            console.error(`[ChatStream Error] (${source || 'unknown'}):`, error);
            // 错误可见化：写入当前 turn 的 assistant 消息（此前仅 console，用户看到的是"静默结束"）
            const cid = activeConvId ?? unref(convId);
            const slice = store.getSlice(cid);
            writeTurnNotice(cid, slice?.activeTurnId, 'error', resolveErrorText(error));
            return cid;
        },

        onEnd() {
            // 正常收尾：turn_completed 已清理 activeTurnId，end 仅做幂等复位；
            // 异常断连耗尽：没有 turn_completed，由 end 兜底终态化当前 turn 并释放运行中指示器
            const justCompleted = lastCompletedConvId !== null;
            const cid = lastCompletedConvId ?? activeConvId ?? unref(convId);
            lastCompletedConvId = null;
            const slice = store.getSlice(cid);
            if (!justCompleted && slice?.activeTurnId) {
                const tid = slice.activeTurnId;
                store.finalizeTurn(cid, tid);
                slice.activeTurnId = null;
            }
            store.markConvIdle(cid);
            return cid;
        },

        onConversationCreated(conversationId: number) {
            store.selectedConvId = conversationId;
        },
    };
}
