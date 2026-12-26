import { describe, expect, it, vi } from 'vitest';
import { encodeNodePath } from '../nodePath';
import { createPagedChildrenKit, type PagedChildrenSpec } from '../pagedChildren';
import type { TreeApi, TreeCommandCtx, TreeNode, TreeNodeData } from '../types';

interface Row {
    id: string;
}

const KINDS = { search: 'pg-search', results: 'pg-results', more: 'pg-more', empty: 'pg-empty' } as const;
const MENU_KIND = 'pg-menu';
const LEAF_KIND = 'pg-leaf';
const MENU_PATH = [{ kind: MENU_KIND, code: 'm1' }];
const RESULTS_PATH = [...MENU_PATH, { kind: KINDS.results, code: 'results' }];

const menuNode = (): TreeNode => ({
    key: encodeNodePath(MENU_PATH),
    kind: MENU_KIND,
    label: 'menu',
    path: MENU_PATH,
    params: { tagPath: 't/' },
    hasChildren: true,
});

const resultsNode = (params: Record<string, unknown> = { tableFilter: '' }, loadSeq = 0): TreeNode => ({
    key: encodeNodePath(RESULTS_PATH),
    kind: KINDS.results,
    label: 'results',
    path: RESULTS_PATH,
    params,
    hasChildren: true,
    loadSeq,
});

const makeMore = (results: TreeNode, like: string, loaded: number): TreeNodeData => {
    const path = [...results.path, { kind: KINDS.more, code: 'more' }];
    return { key: encodeNodePath(path), kind: KINDS.more, label: 'more', path, params: { like, loaded } };
};

const makeEmpty = (results: TreeNode): TreeNodeData => {
    const path = [...results.path, { kind: KINDS.empty, code: 'empty' }];
    return { key: encodeNodePath(path), kind: KINDS.empty, label: 'empty', path };
};

/** 模拟水合层挂到结果容器下的加载更多节点（parentKey 指向结果容器） */
const makeMoreNode = (results: TreeNode, like: string, loaded: number): TreeNode => {
    const base = makeMore(results, like, loaded);
    return {
        key: base.key,
        kind: base.kind,
        label: base.label,
        path: base.path ?? [],
        params: base.params ?? {},
        hasChildren: false,
        parentKey: results.key,
    };
};

const makeKit = (overrides: Partial<PagedChildrenSpec<Row>> = {}) =>
    createPagedChildrenKit<Row>({
        kinds: KINDS,
        pageSize: 2,
        searchThreshold: 3,
        probe: async () => [],
        leafNodes: (menu, rows) =>
            rows.map((r) => ({
                key: 'placeholder',
                kind: LEAF_KIND,
                label: r.id,
                path: [...menu.path, { kind: LEAF_KIND, code: r.id }],
            })),
        compositeNodes: (menu) => {
            const searchPath = [...menu.path, { kind: KINDS.search, code: 'search' }];
            return {
                search: { key: encodeNodePath(searchPath), kind: KINDS.search, label: 'search', path: searchPath, params: { tagPath: menu.params.tagPath } },
                results: {
                    key: encodeNodePath(RESULTS_PATH),
                    kind: KINDS.results,
                    label: 'results',
                    path: RESULTS_PATH,
                    params: { tagPath: menu.params.tagPath, tableFilter: '' },
                },
            };
        },
        fetchPage: async () => [],
        resultLeafNodes: (results, rows) =>
            rows.map((r) => ({
                key: 'placeholder',
                kind: LEAF_KIND,
                label: r.id,
                path: [...results.path, { kind: LEAF_KIND, code: r.id }],
            })),
        moreNode: makeMore,
        readMore: (more) => ({ like: String(more.params.like ?? ''), loaded: Number(more.params.loaded ?? 0) }),
        emptyNode: makeEmpty,
        ...overrides,
    });

interface CtxFixture {
    ctx: TreeCommandCtx;
    appendChildren: ReturnType<typeof vi.fn>;
    getNode: ReturnType<typeof vi.fn>;
    tree: TreeApi;
}

const makeCtx = (node: TreeNode, results: TreeNode | undefined): CtxFixture => {
    const appendChildren = vi.fn();
    const getNode = vi.fn((key: string) => (results && key === results.key ? results : undefined));
    const tree: TreeApi = {
        locate: async () => {},
        refresh: () => {},
        expandNode: async () => {},
        getNode,
        version: 0,
        appendChildren,
    };
    return { ctx: { node, tree }, appendChildren, getNode, tree };
};

const childKeys = (rows: TreeNodeData[]) => rows.map((r) => r.key);

describe('pagedChildren 菜单与首屏', () => {
    it('probe 结果 <= 阈值时直接渲染叶子，key 由 path 派生（忽略模块占位 key）', async () => {
        const probe = vi.fn(async () => [{ id: 'a' }, { id: 'b' }]);
        const kit = makeKit({ probe });
        const rows = await kit.loadMenuChildren(menuNode());
        expect(probe).toHaveBeenCalledOnce();
        expect(childKeys(rows)).toEqual([
            encodeNodePath([...MENU_PATH, { kind: LEAF_KIND, code: 'a' }]),
            encodeNodePath([...MENU_PATH, { kind: LEAF_KIND, code: 'b' }]),
        ]);
    });

    it('probe 结果 > 阈值时返回并列的搜索框/结果容器节点', async () => {
        const kit = makeKit({ probe: async () => [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'd' }] });
        const rows = await kit.loadMenuChildren(menuNode());
        expect(rows).toHaveLength(2);
        expect(rows[0].kind).toBe(KINDS.search);
        expect(rows[0].path).toEqual([...MENU_PATH, { kind: KINDS.search, code: 'search' }]);
        expect(rows[1].kind).toBe(KINDS.results);
        expect(rows[1].path).toEqual(RESULTS_PATH);
    });

    it('loadResults 首屏按 tableFilter 取页；满页附加加载更多（loaded=已加载数）', async () => {
        const fetchPage = vi.fn(async () => [{ id: 'a' }, { id: 'b' }]);
        const kit = makeKit({ fetchPage });
        const results = resultsNode({ tableFilter: 'tbl' });

        const rows = await kit.loadResults(results);
        expect(fetchPage).toHaveBeenCalledWith(results, 'tbl', 0);
        expect(childKeys(rows)).toEqual([
            encodeNodePath([...RESULTS_PATH, { kind: LEAF_KIND, code: 'a' }]),
            encodeNodePath([...RESULTS_PATH, { kind: LEAF_KIND, code: 'b' }]),
            encodeNodePath([...RESULTS_PATH, { kind: KINDS.more, code: 'more' }]),
        ]);
        expect(rows[2].params).toEqual({ like: 'tbl', loaded: 2 });
    });

    it('loadResults 不满页时不附加加载更多；搜索态零命中返回空提示、非搜索态返回空数组', async () => {
        const partial = makeKit({ fetchPage: async () => [{ id: 'only' }] });
        expect(childKeys(await partial.loadResults(resultsNode()))).toEqual([encodeNodePath([...RESULTS_PATH, { kind: LEAF_KIND, code: 'only' }])]);

        const emptyKit = makeKit({ fetchPage: async () => [] });
        const searched = await emptyKit.loadResults(resultsNode({ tableFilter: 'nothing' }));
        expect(searched).toHaveLength(1);
        expect(searched[0].path).toEqual([...RESULTS_PATH, { kind: KINDS.empty, code: 'empty' }]);
        expect(searched[0].key).toBe(encodeNodePath([...RESULTS_PATH, { kind: KINDS.empty, code: 'empty' }]));

        expect(await emptyKit.loadResults(resultsNode({ tableFilter: '' }))).toEqual([]);
    });
});

describe('pagedChildren 加载更多', () => {
    it('用 ctx.node.parentKey 定位结果容器，按 loaded 偏移取下一页并 appendChildren(replaceKey)', async () => {
        const results = resultsNode({ tableFilter: 'x' });
        const more = makeMoreNode(results, 'x', 2);
        const fetchPage = vi.fn(async () => [{ id: 'c' }, { id: 'd' }]);
        const kit = makeKit({ fetchPage });
        const { ctx, appendChildren, getNode } = makeCtx(more, results);

        await kit.loadMore(ctx);

        expect(getNode).toHaveBeenCalledWith(results.key);
        expect(fetchPage).toHaveBeenCalledWith(results, 'x', 2);
        expect(appendChildren).toHaveBeenCalledTimes(1);
        const [key, rows, options] = appendChildren.mock.calls[0];
        expect(key).toBe(results.key);
        expect(childKeys(rows)).toEqual([
            encodeNodePath([...RESULTS_PATH, { kind: LEAF_KIND, code: 'c' }]),
            encodeNodePath([...RESULTS_PATH, { kind: LEAF_KIND, code: 'd' }]),
            encodeNodePath([...RESULTS_PATH, { kind: KINDS.more, code: 'more' }]),
        ]);
        expect(rows[2].params).toEqual({ like: 'x', loaded: 4 });
        expect(options).toEqual({ replaceKey: more.key });
    });

    it('续载尾页空结果只摘除加载更多占位（不追加空提示）', async () => {
        const results = resultsNode({ tableFilter: 'x' });
        const more = makeMoreNode(results, 'x', 2);
        const fetchPage = vi.fn(async () => []);
        const kit = makeKit({ fetchPage });
        const { ctx, appendChildren } = makeCtx(more, results);

        await kit.loadMore(ctx);

        expect(appendChildren).toHaveBeenCalledWith(results.key, [], { replaceKey: more.key });
    });

    it('缺少 parentKey 或结果容器不存在时直接返回，不发起取页', async () => {
        const fetchPage = vi.fn(async () => []);
        const kit = makeKit({ fetchPage });
        const results = resultsNode();
        const noParent = { ...makeMoreNode(results, '', 2), parentKey: undefined };
        const { ctx, appendChildren, getNode } = makeCtx(noParent, results);
        await kit.loadMore(ctx);
        expect(getNode).not.toHaveBeenCalled();
        expect(fetchPage).not.toHaveBeenCalled();
        expect(appendChildren).not.toHaveBeenCalled();

        const withParent = { ...makeMoreNode(results, '', 2), parentKey: 'missing:parent' };
        const missing = makeCtx(withParent, undefined);
        await kit.loadMore(missing.ctx);
        expect(missing.getNode).toHaveBeenCalledWith('missing:parent');
        expect(fetchPage).not.toHaveBeenCalled();
        expect(missing.appendChildren).not.toHaveBeenCalled();
    });

    it('同页并发受 in-flight 锁保护只取一次；不同 loaded 页互不阻塞', async () => {
        const results = resultsNode();
        let resolvePage: (rows: Row[]) => void = () => {};
        const fetchPage = vi.fn(
            () =>
                new Promise<Row[]>((resolve) => {
                    resolvePage = resolve;
                })
        );
        const kit = makeKit({ fetchPage });
        const more = makeMoreNode(results, '', 2);
        const sameCtx = makeCtx(more, results);
        const a = kit.loadMore(sameCtx.ctx);
        const b = kit.loadMore(sameCtx.ctx);
        expect(fetchPage).toHaveBeenCalledTimes(1);
        resolvePage([]);
        await Promise.all([a, b]);
        expect(sameCtx.appendChildren).toHaveBeenCalledTimes(1);

        const nextCtx = makeCtx(makeMoreNode(results, '', 4), results);
        let resolveSecond: (rows: Row[]) => void = () => {};
        fetchPage.mockImplementationOnce(
            () =>
                new Promise<Row[]>((resolve) => {
                    resolveSecond = resolve;
                })
        );
        const c = kit.loadMore(nextCtx.ctx);
        expect(fetchPage).toHaveBeenCalledTimes(2);
        resolveSecond([]);
        await c;
        expect(nextCtx.appendChildren).toHaveBeenCalledTimes(1);
    });

    it('返回时结果容器 loadSeq 已变化则丢弃旧页结果', async () => {
        const results = resultsNode({ tableFilter: 'x' }, 0);
        const more = makeMoreNode(results, 'x', 2);
        let resolvePage: (rows: Row[]) => void = () => {};
        const fetchPage = vi.fn(
            () =>
                new Promise<Row[]>((resolve) => {
                    resolvePage = resolve;
                })
        );
        const kit = makeKit({ fetchPage });
        const { ctx, appendChildren } = makeCtx(more, results);

        const task = kit.loadMore(ctx);
        results.loadSeq = 1;
        resolvePage([{ id: 'stale' }]);
        await task;

        expect(appendChildren).not.toHaveBeenCalled();
    });
});
