import type { ChildNodeData } from './childRegistry';
import { encodeNodePath } from './nodePath';
import type { NodeKind, TreeCommandCtx, TreeNode, TreeNodeData } from './types';

/**
 * 高基数子层通用工厂：搜索框 / 结果容器 / 加载更多 / 空提示伪节点的编排状态机。
 *
 * 节点构造与 params 投影仍归模块（保证类型化字段、显式字段、不把父 params 全量复制进工厂）；
 * 工厂只负责阈值切换、首屏取页、续载并发保护与 appendChildren(replaceKey) 编排。
 */

export interface PagedChildrenKinds {
    search: NodeKind;
    results: NodeKind;
    more: NodeKind;
    empty: NodeKind;
}

export interface PagedChildrenSpec<T> {
    kinds: PagedChildrenKinds;
    pageSize: number;
    /** 探测结果 ≤ 阈值直接渲染叶子；否则返回 [search, results] 两节点 */
    searchThreshold: number;
    /** 菜单节点探测：limit = searchThreshold + 1 */
    probe: (menu: TreeNode) => Promise<T[]>;
    /** 少量：直接渲染完整叶子（须带 path） */
    leafNodes: (menu: TreeNode, rows: T[]) => ChildNodeData[];
    /** 超阈值：构造并列的搜索框/结果容器节点（params 显式字段，禁全量 spread；结果容器 params 含过滤初始值） */
    compositeNodes: (menu: TreeNode) => { search: TreeNodeData; results: TreeNodeData };
    /** 读结果容器上的过滤词（缺省读 params.tableFilter） */
    readFilter?: (results: TreeNode) => string;
    /** 结果容器首屏/续载取页（服务端 like + offset/limit） */
    fetchPage: (results: TreeNode, like: string, offset: number) => Promise<T[]>;
    /** 行 → 叶子节点（须带 path：基于 results.path 追加子段） */
    resultLeafNodes: (results: TreeNode, rows: T[]) => ChildNodeData[];
    /** 满页时的「加载更多」伪节点（path 基于 results.path 追加 more 段；params 带 like/loaded） */
    moreNode: (results: TreeNode, like: string, loaded: number) => TreeNodeData;
    /** 读加载更多节点上的 like/loaded（模块自身类型化访问器） */
    readMore: (more: TreeNode) => { like: string; loaded: number };
    /** 首屏搜索零命中提示（path 基于 results.path 追加 empty 段） */
    emptyNode: (results: TreeNode) => TreeNodeData;
}

export interface PagedChildrenKit<T> {
    /** 菜单展开入口：probe 后按阈值返回 leafNodes 或 compositeNodes */
    loadMenuChildren(menu: TreeNode): Promise<TreeNodeData[]>;
    /** 结果容器 loadChildren：首屏取页 + 满页附加 more + 首屏零命中附加 empty */
    loadResults(results: TreeNode): Promise<TreeNodeData[]>;
    /** 「加载更多」命令 handler：取下一页 → appendChildren(parentKey, nodes, { replaceKey })；尾页无数据只摘占位 */
    loadMore(ctx: TreeCommandCtx): Promise<void>;
}

const withPathKey = (node: ChildNodeData): TreeNodeData => ({ ...node, key: encodeNodePath(node.path) });

export function createPagedChildrenKit<T>(spec: PagedChildrenSpec<T>): PagedChildrenKit<T> {
    const { pageSize, searchThreshold } = spec;
    const readFilter = spec.readFilter ?? ((results: TreeNode) => (typeof results.params.tableFilter === 'string' ? results.params.tableFilter : ''));
    /**
     * in-flight 锁：键含 loaded，同页（快速连点）互斥去重、异页（刷新后新续载）互不阻塞；
     * 数据正确性仍由 loadSeq 比对兑底。
     */
    const loadingMore = new Set<string>();

    const loadMenuChildren = async (menu: TreeNode): Promise<TreeNodeData[]> => {
        const rows = await spec.probe(menu);
        if (rows.length <= searchThreshold) {
            return spec.leafNodes(menu, rows).map(withPathKey);
        }
        const { search, results } = spec.compositeNodes(menu);
        return [search, results];
    };

    const buildPage = async (results: TreeNode, like: string, offset: number): Promise<TreeNodeData[]> => {
        const rows = await spec.fetchPage(results, like, offset);
        if (!rows.length) {
            // 续载到底（offset>0 的空页）：不追加任何节点，仅由调用方 replaceKey 摘掉「加载更多」占位；
            // 只有首屏零命中且处于搜索态才给空提示，避免在已展示命中结果尾部误插自相矛盾的提示行
            if (offset > 0) {
                return [];
            }
            return like ? [spec.emptyNode(results)] : [];
        }
        const nodes = spec.resultLeafNodes(results, rows).map(withPathKey);
        if (rows.length >= pageSize) {
            nodes.push(spec.moreNode(results, like, offset + rows.length));
        }
        return nodes;
    };

    const loadResults = async (results: TreeNode): Promise<TreeNodeData[]> => buildPage(results, readFilter(results), 0);

    const loadMore = async (ctx: TreeCommandCtx): Promise<void> => {
        const resultsKey = ctx.node.parentKey;
        if (!resultsKey) {
            return;
        }
        const resultsNode = ctx.tree.getNode(resultsKey);
        if (!resultsNode) {
            return;
        }
        const { like, loaded } = spec.readMore(ctx.node);
        const lockKey = `${resultsKey}:${loaded}`;
        if (loadingMore.has(lockKey)) {
            return;
        }
        const seq = resultsNode.loadSeq ?? 0;
        loadingMore.add(lockKey);
        try {
            const nodes = await buildPage(resultsNode, like, loaded);
            if ((ctx.tree.getNode(resultsKey)?.loadSeq ?? 0) !== seq) {
                return;
            }
            ctx.tree.appendChildren(resultsKey, nodes, { replaceKey: ctx.node.key });
        } finally {
            loadingMore.delete(lockKey);
        }
    };

    return { loadMenuChildren, loadResults, loadMore };
}
