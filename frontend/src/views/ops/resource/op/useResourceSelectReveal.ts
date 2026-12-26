import { getCurrentScope, nextTick, onScopeDispose } from 'vue';
import { revealSelectedNode, type RevealTreeNode } from './revealNode';
import { waitFor } from './waitFor';

/**
 * 资源选择器下拉的「打开即定位」交互：展开到当前选中节点、高亮并滚动到可见。
 *
 * 展开算法与本文件解耦在 revealNode（只认懒加载节点结构）；本模块负责 el-tree-select
 * 宿主契约、下拉 DOM 滚动居中与竞态取消（每次开关面板替换 AbortController，在途定位立即失效）。
 */

/** el-tree-select 内部 ElTree 的最小契约（定位展开与滚动定位用到的成员） */
export interface SelectTreeInnerApi {
    store?: { root?: RevealTreeNode };
    $el?: HTMLElement;
}

/** 定位交互所需的最小 el-tree-select 契约 */
export interface SelectTreeRevealApi {
    getNode: (key: string | number) => RevealTreeNode | null | undefined;
    setCurrentKey?: (key: string | number | null, shouldAutoExpandParent?: boolean) => void;
    treeRef?: SelectTreeInnerApi;
}

/** ResourceSelect 模板引用的完整 el-tree-select 契约（额外含过滤与失焦） */
export interface SelectTreeHandle<TNode extends RevealTreeNode = RevealTreeNode> extends SelectTreeRevealApi {
    filter: (val: string) => void;
    blur: () => void;
    getNode: (key: string | number) => TNode | null | undefined;
}

/** el-select 下拉的滚动容器（Element Plus 内部结构） */
const SCROLL_WRAP_SELECTOR = '.el-scrollbar__wrap';
const TREE_ROW_CLASS = 'el-tree-node__content';
/** 展开后等待目标行挂载到 DOM 的超时 */
const DOM_REVEAL_TIMEOUT_MS = 1000;
/** 折叠过渡动画结束后的校准延迟 */
const COLLAPSE_TRANSITION_SETTLE_MS = 300;
const POLL_INTERVAL_MS = 16;

/** [data-key] 是含展开子树的整节点容器；滚动与可见性判定以行内容（.el-tree-node__content）为准 */
const treeNodeRow = (nodeEl: HTMLElement): HTMLElement | undefined => {
    for (const child of Array.from(nodeEl.children)) {
        if (child instanceof HTMLElement && child.classList.contains(TREE_ROW_CLASS)) {
            return child;
        }
    }
    return undefined;
};

/** 在本实例的树容器里按 data-key 找目标节点元素（不跨实例全局查找，避免命中其他选择器 popper 的同名 key） */
export const findTreeNodeEl = (treeEl: HTMLElement | undefined, key: string): HTMLElement | undefined => {
    if (!treeEl) {
        return undefined;
    }
    return [...treeEl.querySelectorAll<HTMLElement>('[data-key]')].find((el) => el.getAttribute('data-key') === key);
};

/** 在下拉滚动容器内居中目标行；无滚动容器时退化为让该行就近可见 */
export const centerTreeNode = (nodeEl: HTMLElement) => {
    const rowEl = treeNodeRow(nodeEl);
    if (!rowEl || rowEl.getBoundingClientRect().height <= 0) {
        return;
    }
    const scroller = rowEl.closest<HTMLElement>(SCROLL_WRAP_SELECTOR);
    if (!scroller) {
        if (typeof rowEl.scrollIntoView === 'function') {
            rowEl.scrollIntoView({ block: 'nearest' });
        }
        return;
    }
    const scrollerRect = scroller.getBoundingClientRect();
    const rowRect = rowEl.getBoundingClientRect();
    const centerOffset = (scroller.clientHeight - rowRect.height) / 2;
    scroller.scrollTop = Math.max(0, scroller.scrollTop + rowRect.top - scrollerRect.top - centerOffset);
};

/** 目标行是否完整落在下拉滚动容器的可视区内 */
export const isTreeNodeInView = (nodeEl: HTMLElement) => {
    const rowEl = treeNodeRow(nodeEl);
    if (!rowEl) {
        return false;
    }
    const scroller = rowEl.closest<HTMLElement>(SCROLL_WRAP_SELECTOR);
    if (!scroller) {
        return true;
    }
    const scrollerRect = scroller.getBoundingClientRect();
    const rowRect = rowEl.getBoundingClientRect();
    return rowRect.top >= scrollerRect.top && rowRect.bottom <= scrollerRect.bottom;
};

export function useResourceSelectReveal(
    getTree: () => SelectTreeRevealApi | null | undefined,
    getTargetKey: () => string | number | undefined
) {
    let controller: AbortController | undefined;
    let settleTimer: ReturnType<typeof setTimeout> | undefined;

    const clearSettleTimer = () => {
        if (settleTimer !== undefined) {
            clearTimeout(settleTimer);
            settleTimer = undefined;
        }
    };

    const cancelReveal = () => {
        controller?.abort();
        controller = undefined;
        clearSettleTimer();
    };

    /** 本实例树容器里已渲染出高度的目标节点元素（树容器异步就绪，每轮重新读取） */
    const readyTreeNodeEl = (key: string): HTMLElement | undefined => {
        const nodeEl = findTreeNodeEl(getTree()?.treeRef?.$el, key);
        const rowEl = nodeEl ? treeNodeRow(nodeEl) : undefined;
        return rowEl && rowEl.getBoundingClientRect().height > 0 ? nodeEl : undefined;
    };

    /** 等目标行挂载（折叠过渡期间子级异步渲染）后居中；过渡结束若行跑出视口再校准一次 */
    const revealIntoView = async (key: string, signal: AbortSignal) => {
        const found = await waitFor(() => readyTreeNodeEl(key) !== undefined, {
            timeout: DOM_REVEAL_TIMEOUT_MS,
            interval: POLL_INTERVAL_MS,
            signal,
        });
        if (!found || signal.aborted) {
            return;
        }
        const nodeEl = readyTreeNodeEl(key);
        if (nodeEl) {
            centerTreeNode(nodeEl);
        }
        settleTimer = setTimeout(() => {
            settleTimer = undefined;
            if (signal.aborted) {
                return;
            }
            const latest = findTreeNodeEl(getTree()?.treeRef?.$el, key);
            if (latest && !isTreeNodeInView(latest)) {
                centerTreeNode(latest);
            }
        }, COLLAPSE_TRANSITION_SETTLE_MS);
    };

    const revealCurrentSelection = async (signal: AbortSignal) => {
        const rawTarget = getTargetKey();
        const targetKey = rawTarget === undefined || rawTarget === null ? '' : String(rawTarget).trim();
        const hit = await revealSelectedNode(
            () => {
                const select = getTree();
                const root = select?.treeRef?.store?.root;
                return select && root ? { root, getNode: (key) => select.getNode(key) ?? undefined } : undefined;
            },
            targetKey,
            { signal }
        );
        if (signal.aborted || !hit || !targetKey) {
            return;
        }
        // 目标可能是外部回填的无作用域 path key，定位命中的树内节点可能带标签作用域前缀：高亮/滚动以实际命中的节点 key 为准
        const highlightKey = String(hit.key ?? targetKey);
        getTree()?.setCurrentKey?.(highlightKey);
        await nextTick();
        if (!signal.aborted) {
            await revealIntoView(highlightKey, signal);
        }
    };

    /** 面板开关事件：打开时定位，关闭使在途定位失效 */
    const onVisibleChange = (visible: boolean) => {
        cancelReveal();
        if (!visible) {
            return;
        }
        const next = new AbortController();
        controller = next;
        void revealCurrentSelection(next.signal);
    };

    if (getCurrentScope()) {
        onScopeDispose(cancelReveal);
    }

    return { onVisibleChange };
}
