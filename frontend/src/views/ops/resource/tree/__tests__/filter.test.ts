import { describe, expect, it, vi } from 'vitest';

// 只 mock 一小份词典：本文件要钉的是「匹配用翻译后的文本」这条规则，
// 依赖真实字典会把「词条被改写」这种无关变更也变成红灯
vi.mock('@/i18n', () => ({
    i18n: { global: { t: (key: string) => ({ 'db.table': '表', 'db.view': '视图' })[key] ?? key } },
}));

import { collectMatchKeys, collectVisibleRowKeys, isNodeVisible, labelHitSegments, nextMatchIndex, nodeDisplayLabel, nodeMatchesQuery, withPlaceholderFollow } from '../filter';
import { ERROR_KIND, LOADING_KIND, type TreeNode } from '../types';

/**
 * 资源树搜索契约单测：谓词（谁留下）、片段（哪几个字命中）、计数（哪些命中真的可见）三件套。
 *
 * 三者必须出自同一次匹配实现，因此也在同一份用例里互相印证：
 * 界面上标了色的字，就是让这行没被过滤掉的字；计数报几个，Enter 就能跳几个。
 */

/** 真实资源节点（label 为原始名称，i18n 取不到 key 时原样返回） */
const resourceNode = (key: string, label: string, children: TreeNode[] = []): TreeNode => ({
    key,
    kind: 'table',
    label,
    params: {},
    hasChildren: children.length > 0,
    path: [],
    children,
});

describe('resource/tree/filter nodeMatchesQuery', () => {
    it('空查询放行所有节点（含伪节点，交由引擎不过滤）', () => {
        expect(nodeMatchesQuery('', { kind: LOADING_KIND, label: '', labelKey: 'common.processing' })).toBe(true);
        expect(nodeMatchesQuery('', { kind: 'db', label: 'mysql' })).toBe(true);
    });

    it('占位/错误伪节点永不命中，即使查询词是其 i18n key 的子序列', () => {
        // 'org' ⊆ 'common.processing'、'com' ⊆ 'common.retry'：修复前会被误命中并撑开父链
        expect(nodeMatchesQuery('org', { kind: LOADING_KIND, label: '', labelKey: 'common.processing' })).toBe(false);
        expect(nodeMatchesQuery('com', { kind: ERROR_KIND, label: '', labelKey: 'common.retry' })).toBe(false);
    });

    it('真实节点按前缀子序列匹配（排除只针对伪 kind，不误伤真实命中）', () => {
        // 'org' ⊆ 't_flow_rule_segment'（o→r→g 依序出现）
        expect(nodeMatchesQuery('org', { kind: 'table', label: 't_flow_rule_segment' })).toBe(true);
        expect(nodeMatchesQuery('zzz', { kind: 'table', label: 't_flow_rule_segment' })).toBe(false);
        // 未水合的真实节点若 label 不含查询词，本就不命中，与占位排除无关
        expect(nodeMatchesQuery('org', { kind: 'db', label: 'local_pgsql' })).toBe(false);
    });

    it('固定文案节点显式声明 labelKey 翻译；label 原文不靠点号猜 i18n key', () => {
        // 'db.table' 在界面上是「表」：搜中文要能命中，而 key 里的字母不该反过来命中
        expect(nodeDisplayLabel({ label: '', labelKey: 'db.table' })).toBe('表');
        expect(nodeMatchesQuery('表', { kind: 'db-table-menu', label: '', labelKey: 'db.table' })).toBe(true);
        expect(nodeMatchesQuery('tab', { kind: 'db-table-menu', label: '', labelKey: 'db.table' })).toBe(false);
        // 资源名可能天然带点（schema.table）：按原文展示与匹配，不误当 i18n key 查询
        expect(nodeDisplayLabel({ label: 'public.orders' })).toBe('public.orders');
        expect(nodeMatchesQuery('orders', { kind: 'db-table', label: 'public.orders' })).toBe(true);
    });

    it('贡献者声明 displayLabel 时，行渲染/过滤/高亮/计数跟着它走同一个值', () => {
        // 这是开闭口：新增资产渲染另一套文本时只需声明字段，不必去改核心谓词或加 kind 分支
        const node = { kind: 'table', label: 't_user', displayLabel: '用户表' };
        expect(nodeDisplayLabel(node)).toBe('用户表');
        expect(nodeMatchesQuery('用户', node)).toBe(true);
        expect(nodeMatchesQuery('t_user', node)).toBe(false);
        expect(labelHitSegments('用户', nodeDisplayLabel(node))).toEqual([{ text: '用户', hit: true }, { text: '表', hit: false }]);
    });

    it('大小写不敏感（表名/实例名多为小写，用户输入大写不该零命中）', () => {
        expect(nodeMatchesQuery('LOCAL', { kind: 'db', label: 'local_pgsql' })).toBe(true);
        expect(nodeMatchesQuery('Local', { kind: 'db', label: 'local_pgsql' })).toBe(true);
        expect(nodeMatchesQuery('pgsql', { kind: 'db', label: 'local_pgsql' })).toBe(true);
    });
});

describe('resource/tree/filter labelHitSegments', () => {
    it('按命中下标切段，相邻命中字符合并进同一段', () => {
        // 'uname' ⊆ 'username'：u@0，name@4..7
        expect(labelHitSegments('uname', 'username')).toEqual([
            { text: 'u', hit: true },
            { text: 'ser', hit: false },
            { text: 'name', hit: true },
        ]);
    });

    it('片段拼回原文，大小写按原文呈现（不改写用户看到的字）', () => {
        const segments = labelHitSegments('US', 'username') ?? [];
        expect(segments.map((s) => s.text).join('')).toBe('username');
        expect(segments[0]).toEqual({ text: 'us', hit: true });
    });

    it('无查询词或未命中返回 null（调用方回落纯文本，不产生多余节点）', () => {
        expect(labelHitSegments('', 'username')).toBeNull();
        expect(labelHitSegments('zzz', 'username')).toBeNull();
    });
});

describe('resource/tree/filter isNodeVisible（引擎谓词与计数/行序共用的组合判定）', () => {
    const loading: TreeNode = { key: 'l', kind: LOADING_KIND, label: '', labelKey: 'common.processing', params: {}, hasChildren: false, path: [] };
    const onlyTables = (node: { kind?: unknown }) => node.kind === 'table';

    it('文本命中与视图级判定 AND 组合', () => {
        expect(isNodeVisible('t_order', resourceNode('t', 't_order'), onlyTables)).toBe(true);
        expect(isNodeVisible('t_order', resourceNode('t', 't_order'), () => false)).toBe(false);
        // 仅视图级判定时：伪节点不再内置放行，完全由谓词自己定（类型筛选里是「跟随父节点」）
        expect(isNodeVisible('', loading, onlyTables)).toBe(false);
        expect(isNodeVisible('', loading, (node) => node.kind === LOADING_KIND)).toBe(true);
    });

    it('文本查询时占位行仍被排除（不会被搜到），哪怕视图谓词放行它', () => {
        expect(isNodeVisible('org', loading, () => true)).toBe(false);
        expect(isNodeVisible('t_order', resourceNode('t', 't_order'), onlyTables)).toBe(true);
    });
});

describe('resource/tree/filter withPlaceholderFollow（懒加载占位/重试行跟随父节点）', () => {
    const loading = (key: string, parentKey: string): TreeNode => ({
        key,
        kind: LOADING_KIND,
        label: '',
        labelKey: 'common.processing',
        params: {},
        hasChildren: false,
        parentKey,
        path: [],
    });
    const errorRow = (key: string, parentKey: string): TreeNode => ({
        key,
        kind: ERROR_KIND,
        label: '',
        labelKey: 'common.retry',
        params: {},
        hasChildren: false,
        parentKey,
        path: [],
    });
    const onlyTables = (node: { kind?: unknown }) => node.kind === 'table';
    const tag = resourceNode('t/', 'tag');
    const db = { kind: 'db', label: 'mysql' };
    const lookup = (key: string) => (key === 't/' ? tag : key === 'db1' ? db : undefined);

    it('无宿主谓词时返回 undefined（等价不过滤）', () => {
        expect(withPlaceholderFollow(undefined, lookup)).toBeUndefined();
    });

    it('普通节点原样交宿主谓词判定', () => {
        const filter = withPlaceholderFollow(onlyTables, lookup)!;
        expect(filter(tag)).toBe(true);
        expect(filter(db)).toBe(false);
    });

    // 真机抓到：选类型筛选（无搜索词）后未展开标签的箭头集体消失（is-hidden）——
    // 占位子节点被滤掉使 el-tree-v2 把父节点判为「子节点全隐藏」；占位必须跟随父节点
    it('占位/重试行跟随父节点：父通过则放行（保住未展开节点的箭头），父不通过则隐藏（不带出无关子树）', () => {
        const filter = withPlaceholderFollow(onlyTables, lookup)!;
        expect(filter(loading('t/__loading', 't/'))).toBe(true);
        expect(filter(errorRow('t/__error', 't/'))).toBe(true);
        expect(filter(loading('db1__loading', 'db1'))).toBe(false);
        expect(filter(errorRow('db1__error', 'db1'))).toBe(false);
    });

    it('父链缺失或成环时不放行，也不会死循环', () => {
        const filter = withPlaceholderFollow(onlyTables, lookup)!;
        expect(filter(loading('x/__loading', 'missing'))).toBe(false);
        // 异常数据：占位指向自身成环 → 到上溯步数护栏后判不通过
        const cyclic = loading('loop/__loading', 'loop/__loading');
        expect(withPlaceholderFollow(onlyTables, (k) => (k === 'loop/__loading' ? cyclic : undefined))!(cyclic)).toBe(false);
    });
});

describe('resource/tree/filter collectMatchKeys', () => {
    it('空查询不收集', () => {
        expect(collectMatchKeys('', [resourceNode('a', 'ab')], new Set())).toEqual([]);
    });

    it('按文档序返回命中 key，父先于子', () => {
        const tree = [resourceNode('root', 'order', [resourceNode('root.a', 't_order'), resourceNode('root.b', 'order_id')])];
        expect(collectMatchKeys('order', tree, new Set(['root']))).toEqual(['root', 'root.a', 'root.b']);
    });

    it('收起分支的命中不计入：不在引擎 flattenTree 里的节点，跳到时 indexOf 为 -1 会静默跳空', () => {
        // 计数口径必须跟「真能跳到的集合」一致，否则「N 个命中」与 Enter 可跳个数对不上
        const collapsed = resourceNode('ac', 'ac', [resourceNode('ac.x', 'abx')]);
        const tree = [resourceNode('a', 'root', [resourceNode('ab', 'ab'), collapsed, resourceNode('bb', 'bb')])];
        // 'ac' 收起 → 其命中子级 'ac.x' 看不到也跳不到，不计
        expect(collectMatchKeys('ab', tree, new Set(['a']))).toEqual(['ab']);
        // 展开后它才真的在可见行里
        expect(collectMatchKeys('ab', tree, new Set(['a', 'ac']))).toEqual(['ab', 'ac.x']);
    });

    it('伪节点永不计入命中', () => {
        const loading: TreeNode = { key: 'l', kind: LOADING_KIND, label: '', labelKey: 'common.processing', params: {}, hasChildren: false, path: [] };
        const tree = [resourceNode('a', 'a', [loading])];
        expect(collectMatchKeys('org', tree, new Set(['a']))).toEqual([]);
    });

    it('视图级判定（extra）与文本命中 AND 组合：计数不会把被筛掉的类型算进去', () => {
        const tree = [resourceNode('m1', 'machine-a'), resourceNode('d1', 'machine-b')];
        const onlyMachines = (node: { kind?: unknown }) => node.kind === 'table';
        expect(collectMatchKeys('machine', tree, new Set(), onlyMachines)).toEqual(['m1', 'd1']);
        // 换成只看另一种类型：同一文本命中的行全部不算可跳转命中
        expect(collectMatchKeys('machine', tree, new Set(), (node) => node.kind === 'other')).toEqual([]);
    });
});

describe('resource/tree/filter collectVisibleRowKeys', () => {
    const loading: TreeNode = { key: 'a__loading', kind: LOADING_KIND, label: '', labelKey: 'common.processing', params: {}, hasChildren: false, path: [] };
    const introMenu = (children: TreeNode[]): TreeNode => ({ ...resourceNode('m', '', children), labelKey: 'db.table' });

    it('无过滤：展开链上每一行都算，含懒加载占位行（漏了它行序就会整体上移一行）', () => {
        const tree = [resourceNode('a', 'alpha', [resourceNode('a.b', 'beta'), loading])];
        expect(collectVisibleRowKeys('', tree, new Set(['a']))).toEqual(['a', 'a.b', 'a__loading']);
    });

    it('无过滤但父未展开：不收集其子级', () => {
        const tree = [resourceNode('a', 'alpha', [resourceNode('a.b', 'beta')])];
        expect(collectVisibleRowKeys('', tree, new Set())).toEqual(['a']);
    });

    it('有过滤：只保留命中节点及其祖先链，未命中兄弟与命中节点的未命中子级都不算行', () => {
        const menu = introMenu([resourceNode('m.hit', 't_alert'), resourceNode('m.miss', 'other')]);
        const tree = [resourceNode('root', 'root', [menu, resourceNode('x', 'zzz')])];
        expect(collectVisibleRowKeys('alert', tree, new Set(['root', 'm']))).toEqual(['root', 'm', 'm.hit']);
    });

    it('有过滤且祖先未展开：命中后代的祖先仍占一行，但不下钻其子级（doFilter 不依赖展开态）', () => {
        const menu = introMenu([resourceNode('m.hit', 't_alert')]);
        const tree = [resourceNode('root', 'root', [menu])];
        // 全收起：root 与 menu 自身都不命中，但后代命中 → 引擎 flatten 只渲染折叠的 root 一行
        expect(collectVisibleRowKeys('alert', tree, new Set())).toEqual(['root']);
        // root 展开而 menu 收起：menu 自身不命中仍占一行（引擎 hiddenKeys 不收录有命中后代的祖先），子级不展开
        expect(collectVisibleRowKeys('alert', tree, new Set(['root']))).toEqual(['root', 'm']);
    });

    it('文本查询时占位/错误行不混入行序（引擎谓词也不让它们命中）', () => {
        const tree = [resourceNode('a', 'alpha', [loading, resourceNode('a.b', 't_alert')])];
        expect(collectVisibleRowKeys('alert', tree, new Set(['a']))).toEqual(['a', 'a.b']);
    });

    // 仅视图级筛选时：占位行是否算行完全跟谓词走（类型筛选谓词里实现为「跟随父节点」），与引擎同口径
    it('仅视图级筛选时占位行是否算行由视图谓词决定', () => {
        const tree = [resourceNode('a', 'alpha', [loading])];
        // 父匹配且谓词对占位放行（即类型筛选跟随父的语义）→ 占位行算行
        expect(collectVisibleRowKeys('', tree, new Set(['a']), (node) => node.kind === 'table' || node.kind === LOADING_KIND)).toEqual([
            'a',
            'a__loading',
        ]);
        // 谓词对占位不放行 → 占位行不算
        expect(collectVisibleRowKeys('', tree, new Set(['a']), (node) => node.kind === 'table')).toEqual(['a']);
    });

    it('视图级判定同样作用于行序：被筛掉的类型既不占行也不能被跳到', () => {
        const tree = [resourceNode('m', 't_alert'), resourceNode('d', 't_alert_db')];
        const rows = (extra?: (node: { kind?: unknown }) => boolean) => collectVisibleRowKeys('t_alert', tree, new Set(), extra);
        expect(rows()).toEqual(['m', 'd']);
        expect(rows((node) => node.kind !== 'table')).toEqual([]);
    });
});

describe('resource/tree/filter nextMatchIndex', () => {
    it('无命中回 -1（无可跳转）', () => {
        expect(nextMatchIndex(-1, 0, 1)).toBe(-1);
        expect(nextMatchIndex(2, 0, -1)).toBe(-1);
    });

    it('首次向前从第 1 个开始，向后绕到最后一个', () => {
        expect(nextMatchIndex(-1, 5, 1)).toBe(0);
        expect(nextMatchIndex(-1, 5, -1)).toBe(4);
    });

    it('中段双向环绕', () => {
        expect(nextMatchIndex(4, 5, 1)).toBe(0);
        expect(nextMatchIndex(0, 5, -1)).toBe(4);
        expect(nextMatchIndex(2, 5, 1)).toBe(3);
    });

    it('命中集收缩后旧位序先钳回末尾再走（不会越界取到 undefined）', () => {
        // 只剩 3 个命中时位序 9 已越界：向前应从头循环，而不是跳到不存在的第 10 个
        expect(nextMatchIndex(9, 3, 1)).toBe(0);
        expect(nextMatchIndex(9, 3, -1)).toBe(1);
    });
});
