import { ref, type Ref } from 'vue';
import type { TableDefinition } from '../../types/schema';
import { computeHoverCardStyle, MAX_VISIBLE_ROWS } from '../services/erDiagramLayout';

/** ER 图卡片悬浮浮层：延迟显示/隐藏与定位，鼠标可在卡片与浮层之间穿过 */
export function useErDiagramHover(canvasRef: Ref<HTMLElement | undefined>, isPanning: () => boolean) {
    // ---------------------------- 悬浮浮层：只补折叠掉的字段 ----------------------------

    interface HoverCard {
        name: string;
        /** 表备注（卡片上会被截断，这里完整显示） */
        comment?: string;
        /** 卡片里没有显示的那部分字段 */
        hiddenColumns: TableDefinition['columns'];
        moreCount: number;
        style: Record<string, string>;
    }

    const hoverCard = ref<HoverCard | null>(null);

    // 卡片与浮层之间有几像素间隙：鼠标穿过去时卡片先触发 leave，若立刻隐藏就永远移不进去。
    // 所以显示/隐藏都加延迟，鼠标进入浮层时撤销隐藏。
    const HOVER_SHOW_DELAY = 150;
    const HOVER_HIDE_DELAY = 260;
    let showTimer: ReturnType<typeof setTimeout> | null = null;
    let hideTimer: ReturnType<typeof setTimeout> | null = null;

    function clearTimers() {
        if (showTimer) {
            clearTimeout(showTimer);
            showTimer = null;
        }
        if (hideTimer) {
            clearTimeout(hideTimer);
            hideTimer = null;
        }
    }

    /** 鼠标离开卡片/浮层：延迟关闭，给「从卡片移到浮层」留出时间 */
    function scheduleHide() {
        clearHideTimer();
        hideTimer = setTimeout(() => {
            hoverCard.value = null;
            hideTimer = null;
        }, HOVER_HIDE_DELAY);
    }

    function clearHideTimer() {
        if (hideTimer) {
            clearTimeout(hideTimer);
            hideTimer = null;
        }
    }

    /** 鼠标进入浮层：撤销即将发生的关闭 */
    function cancelHide() {
        clearHideTimer();
    }

    function onCardEnter(event: PointerEvent, table: TableDefinition) {
        // 拖拽过程中不弹浮层，否则一路拖着卡片会糊满屏
        if (isPanning()) {
            return;
        }
        clearTimers();
        const hiddenCount = table.columns.length - MAX_VISIBLE_ROWS;
        // 没有折叠字段时卡片已经显示全了，再弹一层重复内容没有意义
        if (hiddenCount <= 0) {
            hoverCard.value = null;
            return;
        }
        const canvas = canvasRef.value;
        const target = event.currentTarget as SVGGElement | null;
        if (!canvas || !target) {
            return;
        }
        showTimer = setTimeout(() => {
            showTimer = null;
            // 延迟期间卡片可能已被重排/弹窗关闭：节点脱离文档就不再弹浮层
            if (!target.isConnected) return;
            const cardRect = target.getBoundingClientRect();
            const canvasRect = canvas.getBoundingClientRect();
            hoverCard.value = {
                name: table.name,
                comment: table.comment,
                hiddenColumns: table.columns.slice(MAX_VISIBLE_ROWS),
                moreCount: hiddenCount,
                style: computeHoverCardStyle(cardRect, canvasRect),
            };
        }, HOVER_SHOW_DELAY);
    }
    return { hoverCard, clearTimers, scheduleHide, cancelHide, onCardEnter };
}
