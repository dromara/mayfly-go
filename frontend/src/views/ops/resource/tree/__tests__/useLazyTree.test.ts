import { beforeEach, describe, expect, it, vi } from 'vitest';

import { registerChildProvider, resetChildProvidersForTest } from '../childRegistry';
import { loadNodeChildren } from '../childLoader';
import { encodeNodePath } from '../nodePath';
import { getContributor, registerContributor, resetContributorsForTest } from '../registry';
import { LOADING_KIND, type TreeNodeData } from '../types';
import { useLazyTree } from '../useLazyTree';

/**
 * 懒加载水合层专测：占位、水合、失败重试、折叠释放、定位展开、根刷新。
 * 全部 mock 数据驱动，无 i18n/API 依赖。
 */

let leafSeq = 0;
const leaf = (parent: string): TreeNodeData => ({ key: `${parent}-leaf-${++leafSeq}`, kind: 'leaf', label: 'leaf' });

const setupContributors = () => {
    registerContributor({ kind: 'leaf' });
};

beforeEach(() => {
    // 注册表是模块级单例：先清空再注册，避免跨用例重复注册触发 [dev-registration] 告警
    resetContributorsForTest();
    resetChildProvidersForTest();
    setupContributors();
});

describe('tree/useLazyTree 懒加载水合层', () => {
    it('根加载：可展开节点挂加载占位，叶子节点无占位', async () => {
        registerContributor({ kind: 'root', hasChildren: true });
        const { data, init } = useLazyTree({
            loadChildren: async () => [],
            loadRoot: async () => [
                { key: 'r1', kind: 'root', label: 'r1' },
                { key: 'l1', kind: 'leaf', label: 'l1' },
            ],
        });
        await init();
        expect(data.value.map((n) => n.key)).toEqual(['r1', 'l1']);
        expect(data.value[0].children?.[0].kind).toBe(LOADING_KIND);
        expect(data.value[1].children).toEqual([]);
    });

    it('预构子树的节点展开能力直接成立（无贡献者的 kind 如标签节点可单击/双击切换展开）', async () => {
        // 故意不为 'tag' 注册贡献者：标签骨架由内存预构，展开能力来自 children 而非贡献者
        const { data, init, expandedKeys, expandNode, collapseNode } = useLazyTree({
            loadChildren: async () => [],
            loadRoot: async () => [{ key: 'tag1', kind: 'tag', label: 'tag', children: [{ key: 'tag1-19', kind: 'group', label: 'g' }] }],
        });
        await init();
        expect(data.value[0].hasChildren).toBe(true);
        expect(data.value[0].loaded).toBe(true);

        // 单击/双击切换走同一条 toggle 链路：expandNode/collapseNode 直接生效
        await expandNode('tag1');
        expect(expandedKeys.value.has('tag1')).toBe(true);
        collapseNode('tag1');
        expect(expandedKeys.value.has('tag1')).toBe(false);
    });

    it('展开水合：占位被真实子节点替换，展开态记录', async () => {
        registerContributor({
            kind: 'root',
            hasChildren: true,
            loadChildren: async () => [leaf('r1')],
        });
        const { data, init, expandNode, expandedKeys, getNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        await init();
        await expandNode('r1');

        expect(expandedKeys.value.has('r1')).toBe(true);
        expect(getNode('r1')!.loaded).toBe(true);
        expect(data.value[0].children?.map((c) => c.kind)).toEqual(['leaf']);
        expect(data.value[0].children?.[0].parentKey).toBe('r1');
    });

    it('水合失败：占位替换为错误行，可再次重试成功', async () => {
        registerContributor({
            kind: 'root',
            hasChildren: true,
        });
        let shouldFail = true;
        const { getNode, init, expandNode } = useLazyTree({
            loadChildren: async () => {
                if (shouldFail) {
                    throw new Error('boom');
                }
                return [leaf('r1')];
            },
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        const error = vi.spyOn(console, 'error').mockImplementation(() => {});

        await init();
        await expandNode('r1');
        const errNode = getNode('r1')!.children?.[0];
        expect(errNode?.kind).toBe('__error__');
        expect(getNode('r1')!.loaded).toBe(false);

        shouldFail = false;
        await expandNode('r1');
        expect(getNode('r1')!.children?.map((c) => c.kind)).toEqual(['leaf']);
        error.mockRestore();
    });

    it('折叠释放：releaseOnCollapse 节点折叠后子树回到占位', async () => {
        registerContributor({
            kind: 'root',
            hasChildren: true,
            releaseOnCollapse: true,
            loadChildren: async () => [leaf('r1')],
        });
        const { getNode, init, expandNode, collapseNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        await init();
        await expandNode('r1');
        expect(getNode('r1')!.loaded).toBe(true);

        collapseNode('r1');
        expect(getNode('r1')!.loaded).toBe(false);
        expect(getNode('r1')!.children?.[0].kind).toBe(LOADING_KIND);

        // 未声明释放的节点折叠后保留已加载子树
        registerContributor({ kind: 'keep', hasChildren: true, loadChildren: async () => [leaf('k1')] });
        const t2 = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'k1', kind: 'keep', label: 'k1' }],
        });
        await t2.init();
        await t2.expandNode('k1');
        t2.collapseNode('k1');
        expect(t2.getNode('k1')!.loaded).toBe(true);
    });

    it('大子树折叠自动释放：超过阈值即使未声明 releaseOnCollapse 也回收，小子树保留', async () => {
        // 大子树（无 releaseOnCollapse 声明）：3 个子节点，阈值设为 3 触发自动释放
        registerContributor({ kind: 'big', hasChildren: true, loadChildren: async () => [leaf('b1'), leaf('b2'), leaf('b3')] });
        // 小子树：2 个子节点低于阈值
        registerContributor({ kind: 'small', hasChildren: true, loadChildren: async () => [leaf('s1'), leaf('s2')] });
        const { getNode, init, expandNode, collapseNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [
                { key: 'b1', kind: 'big', label: 'big' },
                { key: 's1', kind: 'small', label: 'small' },
            ],
            autoReleaseThreshold: 3,
        });
        await init();
        await expandNode('b1');
        await expandNode('s1');

        collapseNode('b1');
        expect(getNode('b1')!.loaded).toBe(false);
        expect(getNode('b1')!.children?.[0].kind).toBe(LOADING_KIND);

        collapseNode('s1');
        // 低于阈值：子树保留，再展开不重新拉取
        expect(getNode('s1')!.loaded).toBe(true);
    });

    it('appendChildren：增量追加到尾部，既有子级不动，新节点入索引且可继续展开', async () => {
        registerContributor({ kind: 'root', hasChildren: true, loadChildren: async () => [leaf('r1')] });
        const { getNode, init, expandNode, appendChildren } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        await init();
        await expandNode('r1');
        const first = getNode('r1')!.children![0].key;

        // 追加一个叶子 + 一个可展开节点：可展开新节点应挂加载占位（未水合）
        appendChildren('r1', [
            { key: 'r1-more', kind: 'leaf', label: 'more' },
            { key: 'r1-branch', kind: 'root', label: 'branch' },
        ]);
        expect(getNode('r1')!.children!.map((c) => c.key)).toEqual([first, 'r1-more', 'r1-branch']);
        expect(getNode('r1-more')).toBeDefined();
        expect(getNode('r1-branch')!.loaded).toBe(false);
        expect(getNode('r1-branch')!.children?.[0].kind).toBe(LOADING_KIND);
        // 追加不影响父节点已水合态
        expect(getNode('r1')!.loaded).toBe(true);
    });

    it('appendChildren replaceKey：先摘除旧占位行再落尾（加载更多翻页），新节点 key 不与被摘除者冲突', async () => {
        registerContributor({
            kind: 'root',
            hasChildren: true,
            loadChildren: async () => [leaf('r1'), { key: 'r1-more', kind: 'leaf', label: 'more' }],
        });
        const { getNode, init, expandNode, appendChildren } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        await init();
        await expandNode('r1');
        const leafKey = getNode('r1')!.children![0].key;

        // 用同 key（r1-more）的新一页替换旧「加载更多」行：replaceKey 先摘旧再追加，避免 key 重复
        appendChildren('r1', [{ key: 'r1-more', kind: 'leaf', label: 'more2' }], { replaceKey: 'r1-more' });
        expect(getNode('r1')!.children!.map((c) => c.key)).toEqual([leafKey, 'r1-more']);
        expect(getNode('r1-more')!.label).toBe('more2');
    });

    it('appendChildren：未水合节点为无操作；replaceKey 且空节点即仅摘除（末页到底移除占位）', async () => {
        registerContributor({
            kind: 'root',
            hasChildren: true,
            loadChildren: async () => [leaf('r1'), { key: 'r1-more', kind: 'leaf', label: 'more' }],
        });
        const { getNode, init, expandNode, appendChildren } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });
        await init();

        // 未展开（loaded=false）时追加无效
        appendChildren('r1', [leaf('r1')]);
        expect(getNode('r1')!.loaded).toBe(false);

        await expandNode('r1');
        // 末页：空节点 + replaceKey → 仅移除「加载更多」占位行
        appendChildren('r1', [], { replaceKey: 'r1-more' });
        expect(getNode('r1')!.children!.map((c) => c.key)).toEqual([getNode('r1')!.children![0].key]);
        expect(getNode('r1-more')).toBeUndefined();
    });

    it('增量索引：多根交叉展开/释放后 getNode 定位互不干扰（索引只维护受影响子树）', async () => {
        registerContributor({
            kind: 'ra',
            hasChildren: true,
            releaseOnCollapse: true,
            loadChildren: async () => [{ key: 'a-child', kind: 'leaf', label: 'ac' }],
        });
        registerContributor({
            kind: 'rb',
            hasChildren: true,
            releaseOnCollapse: true,
            loadChildren: async () => [{ key: 'b-child', kind: 'leaf', label: 'bc' }],
        });
        const { init, expandNode, collapseNode, getNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [
                { key: 'a1', kind: 'ra', label: 'a' },
                { key: 'b1', kind: 'rb', label: 'b' },
            ],
        });
        await init();
        await expandNode('a1');
        await expandNode('b1');

        // 两棵子树均可在索引中定位，父子关系正确
        expect(getNode('a-child')?.parentKey).toBe('a1');
        expect(getNode('b-child')?.parentKey).toBe('b1');

        // 释放 a1 子树：后代索引被摘除、占位行重新入索引，兄弟子树不受影响
        collapseNode('a1');
        expect(getNode('a-child')).toBeUndefined();
        expect(getNode('a1')!.children?.[0].key).toBe('a1__loading');
        // 占位的 parentKey 必填：按类型筛选时占位可见性「跟随父节点」靠它（缺了会被滤掉，
        // 连带 el-tree-v2 把父节点的展开箭头强隐）
        expect(getNode('a1')!.children?.[0].parentKey).toBe('a1');
        expect(getNode('b-child')?.parentKey).toBe('b1');

        // 再展开重新水合，索引恢复
        await expandNode('a1');
        expect(getNode('a-child')?.parentKey).toBe('a1');
        expect(getNode('b-child')).toBeDefined();
    });

    it('迟到响应作废：加载期间折叠释放，迟到的子树不覆盖占位；再展开重新拉取', async () => {
        const pending: Array<(v: TreeNodeData[]) => void> = [];
        registerContributor({
            kind: 'race',
            hasChildren: true,
            releaseOnCollapse: true,
            loadChildren: () => new Promise<TreeNodeData[]>((resolve) => pending.push(resolve)),
        });
        const { getNode, init, expandNode, collapseNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'r1', kind: 'race', label: 'r' }],
        });
        await init();

        // 发起加载（未完成）→ 折叠释放 → 迟到响应
        const expanding = expandNode('r1');
        collapseNode('r1');
        pending[0]([leaf('r1')]);
        await expanding;

        expect(getNode('r1')!.loaded).toBe(false);
        expect(getNode('r1')!.children?.[0].kind).toBe(LOADING_KIND);
        expect(getNode('r1-leaf-1')).toBeUndefined();

        // 再展开：旧请求已作废，重新发起并正常水合
        const second = expandNode('r1');
        pending[1]([leaf('r1')]);
        await second;
        expect(getNode('r1')!.loaded).toBe(true);
        expect(getNode('r1')!.children?.[0].kind).toBe('leaf');
    });

    it('refresh：指定 key 重载子树并保持展开态，根刷新重建整树', async () => {
        let version = 0;
        registerContributor({
            kind: 'root',
            hasChildren: true,
            loadChildren: async () => [{ key: `leaf-v${version}`, kind: 'leaf', label: 'leaf' }],
        });
        const rootLoader = vi.fn(async () => [{ key: `r-v${version}`, kind: 'root', label: 'r' }]);
        const { getNode, init, expandNode, refresh, data } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: rootLoader,
        });
        await init();
        await expandNode('r-v0');

        version = 1;
        await refresh('r-v0');
        expect(getNode('r-v0')!.children?.[0].key).toBe('leaf-v1');
        expect(expandedKeysValue(getNode, 'r-v0')).toBe(true);

        await refresh();
        expect(rootLoader).toHaveBeenCalledTimes(2);
        expect(data.value[0].key).toBe('r-v1');
    });

    // 右击已展开的库节点→刷新：库节点重建后，仍处展开态的 public/表 菜单若不被连带水合，
    // 就永久停在「加载中」且不再发任何请求（TreeV2 只按 expandedKeys 恢复展开，不会自己拉数据）
    it('refresh 祖先必须沿展开态逐层重新水合后代（收起的后代不后台补拉）', async () => {
        let midLoads = 0;
        const deepLoads: string[] = [];
        registerContributor({
            kind: 'top',
            hasChildren: true,
            loadChildren: async () => [{ key: 'mid1', kind: 'mid', label: 'mid' }],
        });
        registerContributor({
            kind: 'mid',
            hasChildren: true,
            loadChildren: async () => {
                midLoads++;
                return [
                    { key: 'deep1', kind: 'deep', label: 'deep1' },
                    { key: 'deep2', kind: 'deep', label: 'deep2' },
                ];
            },
        });
        registerContributor({
            kind: 'deep',
            hasChildren: true,
            loadChildren: async (n) => {
                deepLoads.push(String(n.key));
                return [leaf(String(n.key))];
            },
        });
        const { getNode, init, expandNode, refresh, expandedKeys } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'top1', kind: 'top', label: 'top' }],
        });
        await init();
        await expandNode('top1');
        await expandNode('mid1');
        await expandNode('deep1');
        expect(midLoads).toBe(1);
        expect(deepLoads).toEqual(['deep1']);

        await refresh('top1');

        // 刷新保持视图（后代仍在展开态），就必须一直重拉到最深层真实子节点，
        // 不能只补一层就等用户手动收起再展开
        expect(expandedKeys.value.has('deep1')).toBe(true);
        expect(midLoads).toBe(2);
        expect(getNode('deep1')!.loaded).toBe(true);
        expect(getNode('deep1')!.children?.[0].kind).toBe('leaf');
        // deep2 从未展开：刷新不得把它一并拉下来（一次刷新不该扫平整棵子树）
        expect(deepLoads).toEqual(['deep1', 'deep1']);
        expect(getNode('deep2')!.loaded).toBe(false);
        expect(getNode('deep2')!.children?.[0].kind).toBe(LOADING_KIND);
    });

    it('根刷新不留「展开但未水合」的死占位（整树重建后收起，不后台补拉）', async () => {
        let loads = 0;
        registerContributor({
            kind: 'top',
            hasChildren: true,
            loadChildren: async () => {
                loads++;
                return [leaf('top1')];
            },
        });
        const { getNode, init, expandNode, refresh, expandedKeys } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'top1', kind: 'top', label: 'top' }],
        });
        await init();
        await expandNode('top1');
        expect(loads).toBe(1);

        await refresh();

        // 同名根节点被重建为未水合对象：收起比卡在「加载中」诚实，也避免一次刷新放大成整棵展开树的请求风暴
        expect(expandedKeys.value.has('top1')).toBe(false);
        expect(getNode('top1')!.loaded).toBe(false);
        expect(getNode('top1')!.children?.[0].kind).toBe(LOADING_KIND);
        expect(loads).toBe(1);
    });

    it('收起态节点 refresh 只置占位不水合；随后 expandNode 才真正拉取（搜索后须先刷新再展开方可见结果）', async () => {
        let loadCount = 0;
        registerContributor({
            kind: 'searchable',
            hasChildren: true,
            releaseOnCollapse: true,
            loadChildren: async () => {
                loadCount++;
                return [leaf('rs')];
            },
        });
        const { init, expandNode, collapseNode, refresh, getNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'rs', kind: 'searchable', label: 'rs' }],
        });
        await init();

        // 展开首屏：水合一次
        await expandNode('rs');
        expect(loadCount).toBe(1);
        expect(getNode('rs')!.loaded).toBe(true);

        // 收起（releaseOnCollapse 释放子树，回退占位）
        collapseNode('rs');
        expect(getNode('rs')!.loaded).toBe(false);

        // 收起态 refresh：不应后台触发 loadChildren（loadCount 保持 1），仅置占位
        await refresh('rs');
        expect(loadCount).toBe(1);
        expect(getNode('rs')!.children?.[0].kind).toBe(LOADING_KIND);

        // 再展开才真正拉取（对应 onSearch 里 refresh 之后必须补 expandNode）
        await expandNode('rs');
        expect(loadCount).toBe(2);
        expect(getNode('rs')!.loaded).toBe(true);
    });

    it('折叠父节点同时收起后代展开态（防 TreeV2 setExpandedKeys 经后代链复活祖先）', async () => {
        registerContributor({
            kind: 'chain',
            hasChildren: true,
            loadChildren: async () => [{ key: 'sub1', kind: 'sub', label: 'sub' }],
        });
        registerContributor({ kind: 'sub', hasChildren: true, loadChildren: async () => [leaf('sub1')] });
        const { expandedKeys, init, expandNode, collapseNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'top1', kind: 'chain', label: 'top' }],
        });
        await init();
        await expandNode('top1');
        await expandNode('sub1');
        expect(expandedKeys.value.has('top1')).toBe(true);
        expect(expandedKeys.value.has('sub1')).toBe(true);

        collapseNode('top1');
        // 父与后代展开态全部清除：回传 TreeV2 后不会经 sub1 的祖先链把 top1 重新展开
        expect(expandedKeys.value.has('top1')).toBe(false);
        expect(expandedKeys.value.has('sub1')).toBe(false);
    });

    it('ensureVisible：逐层水合展开祖先路径使目标可见', async () => {
        registerContributor({
            kind: 'top',
            hasChildren: true,
            loadChildren: async () => [{ key: 'mid1', kind: 'mid', label: 'mid' }],
        });
        registerContributor({ kind: 'mid', hasChildren: true, loadChildren: async () => [{ key: 'target', kind: 'leaf', label: 't' }] });

        const { init, expandNode, collapseNode, ensureVisible, getNode } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'top1', kind: 'top', label: 'top' }],
        });
        await init();

        // 深链发现契约：占位之下的未水合 key 不在索引中，返回 false，
        // 由调用方（容器的 pendingLocate 水合后重试）逐层发现
        expect(await ensureVisible('target')).toBe(false);
        await expandNode('top1');
        expect(await ensureVisible('target')).toBe(false);
        await expandNode('mid1');

        // 祖先链已全部入索引：ensureVisible 负责补展开未展开的祖先并确认可见
        expect(await ensureVisible('target')).toBe(true);
        expect(getNode('target')).toBeDefined();
        expect(getNode('mid1')!.loaded).toBe(true);

        // 折叠 mid1（未释放子树）后，ensureVisible 重新展开祖先路径
        collapseNode('mid1');
        expect(await ensureVisible('target')).toBe(true);

        // 不存在的 key 返回 false
        expect(await ensureVisible('nope')).toBe(false);
    });

    // 节点索引是裸 Map（深层响应式无消费者），在树外拿 getNode 回查的调用方只能靠这个版本号感知失效
    it('版本号：结构变更逐次递增，供树外持有节点引用者判定何时回查', async () => {
        registerContributor({ kind: 'root', hasChildren: true });
        const { version, init, setRoot, getNode } = useLazyTree({
            loadChildren: async () => [],
            loadRoot: async () => [{ key: 'r1', kind: 'root', label: 'r1' }],
        });

        const before = version.value;
        await init();
        expect(version.value, '根加载完成应推进版本').toBeGreaterThan(before);

        const afterInit = version.value;
        // 同 key 换成新对象（刷新/重拉就是这种形态）：不推进版本的话，树外旧引用会永远停在游离对象上
        setRoot([{ key: 'r1', kind: 'root', label: 'r1-new' }]);
        expect(version.value, '换根必须推进版本').toBeGreaterThan(afterInit);
        expect(getNode('r1')?.label).toBe('r1-new');
    });

    it('path 派生节点身份：根与子 key 按 path 重写，占位 path=[]，appendChildren 传父 path', async () => {
        const rootPath = [{ kind: 'p-root', code: 'r1' }];
        const childPath = [...rootPath, { kind: 'p-child', code: 'c1' }];
        const appendPath = [...rootPath, { kind: 'p-child', code: 'c2' }];
        registerContributor({
            kind: 'p-root',
            hasChildren: true,
            loadChildren: async () => [{ key: 'raw-child', kind: 'p-child', label: 'c1', path: childPath }],
        });
        registerContributor({ kind: 'p-child' });
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const { data, init, expandNode, getNode, appendChildren } = useLazyTree({
            loadChildren: async (n) => getContributor(n.kind)!.loadChildren!(n),
            loadRoot: async () => [{ key: 'raw-root', kind: 'p-root', label: 'r1', path: rootPath }],
        });
        await init();
        const rootKey = encodeNodePath(rootPath);
        expect(data.value[0].key).toBe(rootKey);
        expect(data.value[0].children?.[0].path).toEqual([]);
        expect(warn).toHaveBeenCalledWith(expect.stringContaining('节点 key 与 path 不一致'));

        await expandNode(rootKey);
        const childKey = encodeNodePath(childPath);
        expect(getNode(childKey)).toMatchObject({ key: childKey, path: childPath, parentKey: rootKey });

        appendChildren(rootKey, [{ key: 'raw-more', kind: 'p-child', label: 'c2', path: appendPath }]);
        expect(getNode(encodeNodePath(appendPath))).toMatchObject({ path: appendPath, parentKey: rootKey });
        warn.mockRestore();
    });

    it('预构子树递归传递 path：子级 key 由 path 派生并带 parentKey', async () => {
        const rootPath = [{ kind: 'frame-root', code: 'f' }];
        const childPath = [...rootPath, { kind: 'frame-child', code: 'c' }];
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const { data, init, getNode } = useLazyTree({
            loadChildren: async () => [],
            loadRoot: async () => [
                {
                    key: 'raw',
                    kind: 'frame-root',
                    label: 'f',
                    path: rootPath,
                    children: [{ key: 'raw-c', kind: 'frame-child', label: 'c', path: childPath }],
                },
            ],
        });
        await init();
        const rootKey = encodeNodePath(rootPath);
        const childKey = encodeNodePath(childPath);
        expect(data.value[0].key).toBe(rootKey);
        expect(getNode(childKey)).toMatchObject({ key: childKey, path: childPath, parentKey: rootKey });
        warn.mockRestore();
    });

    it('ChildProvider 联动 hasChildren：父节点带 path 时无需贡献者声明即可展开并聚合 provider 子级', async () => {
        const rootPath = [{ kind: 'prov-parent', code: 'p1' }];
        const childPath = [...rootPath, { kind: 'prov-child', code: 'c1' }];
        registerContributor({ kind: 'prov-parent' });
        registerContributor({ kind: 'prov-child' });
        registerChildProvider({
            id: 'ut.tree.prov',
            parentKinds: ['prov-parent'],
            order: 10,
            childKinds: ['prov-child'],
            loadChildren: async (n) => [{ path: [...n.path, { kind: 'prov-child', code: 'c1' }], kind: 'prov-child', label: 'c1' }],
        });
        const { init, expandNode, getNode } = useLazyTree({
            loadChildren: (n) => loadNodeChildren(n),
            loadRoot: async () => [
                { key: 'ignored', kind: 'prov-parent', label: 'p', path: rootPath },
                { key: 'plain', kind: 'prov-parent', label: 'noPath' },
            ],
        });
        await init();
        const rootKey = encodeNodePath(rootPath);
        expect(getNode(rootKey)!.hasChildren).toBe(true);
        expect(getNode(rootKey)!.children?.[0].kind).toBe(LOADING_KIND);
        expect(getNode('plain')!.hasChildren).toBe(false);

        await expandNode(rootKey);
        const childKey = encodeNodePath(childPath);
        expect(getNode(rootKey)!.children!.map((c) => c.key)).toEqual([childKey]);
        expect(getNode(childKey)!.parentKey).toBe(rootKey);
    });

    it('同一资源挂多个标签分支：key 带标签作用域互不冲突，展开/水合按分支独立；外部 path key 回查命中副本', async () => {
        registerContributor({ kind: 'tag', hasChildren: true });
        registerContributor({ kind: 'multi-root', hasChildren: true });
        let rootLoadCount = 0;
        const { init, expandNode, getNode, refresh, expandedKeys } = useLazyTree({
            loadRoot: async () => [
                { key: 'tag-a/', kind: 'tag', label: 'a' },
                { key: 'tag-b/', kind: 'tag', label: 'b' },
            ],
            loadChildren: async (node) => {
                if (node.kind === 'tag') {
                    const path = [{ kind: 'multi-root', code: 'r1' }];
                    return [{ key: encodeNodePath(path), kind: 'multi-root', label: 'root', path }];
                }
                if (node.kind === 'multi-root') {
                    rootLoadCount++;
                    const path = [...node.path, { kind: 'leaf', code: 'x' }];
                    return [{ key: encodeNodePath(path), kind: 'leaf', label: `leaf-${rootLoadCount}`, path }];
                }
                return [];
            },
        });
        await init();
        await expandNode('tag-a/');
        await expandNode('tag-b/');

        const aRoot = getNode('tag-a/multi-root:r1');
        const bRoot = getNode('tag-b/multi-root:r1');
        expect(aRoot?.key).toBe('tag-a/multi-root:r1');
        expect(bRoot?.key).toBe('tag-b/multi-root:r1');
        expect(aRoot).not.toBe(bRoot);
        expect(aRoot?.keyScope).toBe('tag-a/');
        expect(bRoot?.keyScope).toBe('tag-b/');

        // 展开 A 分支副本不影响 B 分支副本
        await expandNode('tag-a/multi-root:r1');
        expect(expandedKeys.value.has('tag-a/multi-root:r1')).toBe(true);
        expect(expandedKeys.value.has('tag-b/multi-root:r1')).toBe(false);
        expect(getNode('tag-a/multi-root:r1/leaf:x')?.label).toBe('leaf-1');
        expect(getNode('tag-b/multi-root:r1/leaf:x')).toBeUndefined();
        expect(getNode('tag-b/multi-root:r1')?.loaded).toBe(false);

        // 外部仅持 path 编码 key（无标签作用域）：回查命中副本，刷新同时重载各分支副本
        expect(getNode('multi-root:r1')?.key).toBe('tag-a/multi-root:r1');
        await refresh('multi-root:r1');
        expect(rootLoadCount).toBe(2);
        expect(getNode('tag-a/multi-root:r1/leaf:x')?.label).toBe('leaf-2');
        expect(getNode('tag-b/multi-root:r1')?.loaded).toBe(false);
        expect(getNode('tag-b/multi-root:r1')?.children?.[0]?.kind).toBe(LOADING_KIND);
    });

    /** 展开态以水合层的返回值为准（getNode 仅用于断言便捷性） */
    function expandedKeysValue(getNode: (key: string) => TreeNodeData | undefined, key: string) {
        return (getNode(key) as { loaded?: boolean }).loaded === true;
    }
});
