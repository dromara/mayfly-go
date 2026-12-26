import { describe, expect, it } from 'vitest';
import { revealSelectedNode, type RevealTreeAccess, type RevealTreeNode } from '../revealNode';

interface FakeNodeSpec {
    key: string;
    /** 叶子节点（懒加载树下未标注叶子的节点展开加载后才知道是否为空） */
    leaf?: boolean;
    /** 懒加载子级：展开时创建，缺省为空（展开后成为叶子） */
    children?: FakeNodeSpec[];
    /** 加载延迟毫秒（模拟懒加载异步） */
    delay?: number;
    /** 加载永不完成（超时用） */
    hang?: boolean;
}

const createLazyNode = (spec: FakeNodeSpec, parent?: RevealTreeNode): RevealTreeNode => {
    const load = (onLoaded?: () => void) => {
        const finish = () => {
            node.childNodes = (spec.children ?? []).map((child) => createLazyNode(child, node));
            node.loaded = true;
            node.isLeaf = node.childNodes.length === 0;
            onLoaded?.();
        };
        if (spec.delay) {
            setTimeout(finish, spec.delay);
        } else {
            finish();
        }
    };
    const node: RevealTreeNode = {
        key: spec.key,
        isLeaf: spec.leaf ?? false,
        expanded: false,
        loaded: false,
        childNodes: [],
        parent: parent ?? null,
        loadData: (callback) => {
            if (node.loaded || node.isLeaf) {
                callback?.();
                return;
            }
            if (spec.hang) {
                return;
            }
            load(() => callback?.());
        },
        expand: () => {
            if (node.isLeaf) {
                return;
            }
            node.expanded = true;
            if (node.loaded || spec.hang) {
                return;
            }
            load();
        },
    };
    return node;
};

const createTree = (tags: FakeNodeSpec[]) => {
    const root: RevealTreeNode = {
        key: 'root',
        isLeaf: false,
        expanded: true,
        loaded: true,
        childNodes: [],
        parent: null,
        expand: () => {},
    };
    root.childNodes = tags.map((tag) => createLazyNode(tag, root));
    const getNode = (key: string): RevealTreeNode | undefined => {
        let found: RevealTreeNode | undefined;
        const walk = (node: RevealTreeNode) => {
            if (found) {
                return;
            }
            if (String(node.key) === key) {
                found = node;
                return;
            }
            node.childNodes.forEach(walk);
        };
        root.childNodes.forEach(walk);
        return found;
    };
    const access: RevealTreeAccess = { root, getNode };
    return { root, getNode, access };
};

const DB_PATH = 'db-inst:i1/db-dbs:c1/db:root';
const DBS_PATH = 'db-inst:i1/db-dbs:c1';

const dbTags = (delay?: number): FakeNodeSpec[] => [
    {
        key: 'default/',
        delay,
        children: [
            {
                key: 'db-inst:i1',
                delay,
                children: [
                    {
                        key: DBS_PATH,
                        delay,
                        children: [{ key: DB_PATH, leaf: true }],
                    },
                ],
            },
        ],
    },
    {
        key: 'alpha/',
        delay,
        children: [
            {
                key: 'db-inst:other',
                delay,
                children: [{ key: 'db-inst:other/db-dbs:x/db:other', leaf: true }],
            },
        ],
    },
];

describe('revealSelectedNode 打开下拉自动展开定位', () => {
    it('目标未加载时按 key 前缀逐层展开，命中节点后不再展开后续标签', async () => {
        const { root, getNode, access } = createTree(dbTags());

        const hit = await revealSelectedNode(() => access, DB_PATH);

        expect(hit?.key).toBe(DB_PATH);
        // 祖先链全部展开
        expect(root.childNodes.find((node) => node.key === 'default/')?.expanded).toBe(true);
        expect(getNode('db-inst:i1')?.expanded).toBe(true);
        expect(getNode(DBS_PATH)?.expanded).toBe(true);
        // 仅展开到命中路径即止，后续标签不触发加载
        expect(root.childNodes.find((node) => node.key === 'alpha/')?.expanded).toBe(false);
        expect(root.childNodes.find((node) => node.key === 'alpha/')?.loaded).toBe(false);
        expect(getNode('db-inst:i1/db-dbs:c1/db:root')).toBe(hit);
    });

    it('目标已加载但祖先被折叠时重新展开祖先链', async () => {
        const { getNode, access } = createTree(dbTags());
        await revealSelectedNode(() => access, DB_PATH);
        const tag = getNode('default/')!;
        const inst = getNode('db-inst:i1')!;
        tag.expanded = false;
        inst.expanded = false;

        const hit = await revealSelectedNode(() => access, DB_PATH);

        expect(hit?.key).toBe(DB_PATH);
        expect(tag.expanded).toBe(true);
        expect(inst.expanded).toBe(true);
    });

    it('未选中目标时默认展开顶层标签，首屏直接看到一级资源', async () => {
        const { root, access } = createTree(dbTags());

        const hit = await revealSelectedNode(() => access, '');

        expect(hit).toBeUndefined();
        expect(root.childNodes.every((node) => node.expanded && node.loaded)).toBe(true);
    });

    it('目标不存在时返回 undefined，探测只静默加载不展开任何标签', async () => {
        const { root, getNode, access } = createTree(dbTags());

        const hit = await revealSelectedNode(() => access, 'db-inst:missing/db-dbs:c/db:x');

        expect(hit).toBeUndefined();
        expect(root.childNodes.every((node) => node.loaded)).toBe(true);
        expect(root.childNodes.every((node) => !node.expanded)).toBe(true);
        expect(getNode('db-inst:i1')?.expanded).toBe(false);
    });

    it('等待懒加载异步完成后再命中目标并返回', async () => {
        const { getNode, access } = createTree(dbTags(5));

        const hit = await revealSelectedNode(() => access, DB_PATH, { timeout: 1000 });

        expect(hit?.key).toBe(DB_PATH);
        expect(getNode(DBS_PATH)?.expanded).toBe(true);
    });

    it('树实例与根标签异步就绪：轮询等待后定位成功', async () => {
        const { access } = createTree([]);
        const tags = dbTags();
        let ready = false;
        setTimeout(() => {
            access.root.childNodes = tags.map((tag) => createLazyNode(tag, access.root));
            ready = true;
        }, 20);

        const hit = await revealSelectedNode(() => (ready ? access : undefined), DB_PATH, { timeout: 500 });

        expect(hit?.key).toBe(DB_PATH);
    });

    it('目标在第二个标签下：探测第一个标签后继续下钻命中第二个标签', async () => {
        const [defaultTag] = dbTags();
        const { getNode, access } = createTree([
            {
                key: 'alpha/',
                children: [{ key: 'db-inst:other', children: [{ key: 'db-inst:other/db-dbs:x/db:other', leaf: true }] }],
            },
            defaultTag,
        ]);

        const hit = await revealSelectedNode(() => access, DB_PATH);

        expect(hit?.key).toBe(DB_PATH);
        // 探测过的无关标签只静默加载不展开，命中标签及其祖先链才展开
        expect(getNode('alpha/')?.loaded).toBe(true);
        expect(getNode('alpha/')?.expanded).toBe(false);
        expect(getNode('default/')?.expanded).toBe(true);
        expect(getNode('db-inst:other')?.expanded).toBe(false);
    });

    it('目标在后续标签下时：前面的无关标签只静默加载不展开，仅命中标签祖先链展开', async () => {
        const { root, getNode, access } = createTree([
            { key: 'profile/', children: [{ key: 'db-inst:u1', children: [{ key: 'db-inst:u1/db-dbs:x/db:u', leaf: true }] }] },
            { key: 'dev/', children: [{ key: 'db-inst:d1', children: [{ key: 'db-inst:d1/db-dbs:x/db:d', leaf: true }] }] },
            dbTags()[0],
        ]);

        const hit = await revealSelectedNode(() => access, DB_PATH);

        expect(hit?.key).toBe(DB_PATH);
        expect(root.childNodes.map((node) => node.expanded)).toEqual([false, false, true]);
        expect(root.childNodes.map((node) => node.loaded)).toEqual([true, true, true]);
        expect(getNode('db-inst:i1')?.expanded).toBe(true);
        expect(getNode(DBS_PATH)?.expanded).toBe(true);
        expect(getNode('db-inst:u1')?.expanded).toBe(false);
        expect(getNode('db-inst:d1')?.expanded).toBe(false);
    });

    it('懒加载永不完成时按超时退出，不挂起调用方', async () => {
        const { access } = createTree([{ key: 'default/', hang: true, children: [] }]);

        const hit = await revealSelectedNode(() => access, DB_PATH, { timeout: 60 });

        expect(hit).toBeUndefined();
    });

    it('中止信号让在途等待提前退出', async () => {
        const { access } = createTree([{ key: 'default/', hang: true, children: [] }]);
        const controller = new AbortController();
        const startedAt = Date.now();
        const pending = revealSelectedNode(() => access, DB_PATH, { timeout: 5000, signal: controller.signal });
        setTimeout(() => controller.abort(), 30);

        const hit = await pending;

        expect(hit).toBeUndefined();
        expect(Date.now() - startedAt).toBeLessThan(1000);
    });

    it('已中止的信号不启动定位也不展开任何节点', async () => {
        const { root, access } = createTree(dbTags());
        const controller = new AbortController();
        controller.abort();

        const hit = await revealSelectedNode(() => access, DB_PATH, { signal: controller.signal });

        expect(hit).toBeUndefined();
        expect(root.childNodes.every((node) => !node.expanded)).toBe(true);
    });

    it('中止后不再探测后续标签或下钻', async () => {
        const { getNode, access } = createTree([{ key: 'alpha/', hang: true, children: [] }, dbTags()[0]]);
        const controller = new AbortController();
        const pending = revealSelectedNode(() => access, DB_PATH, { timeout: 2000, signal: controller.signal });
        setTimeout(() => controller.abort(), 30);

        const hit = await pending;

        expect(hit).toBeUndefined();
        expect(getNode('alpha/')?.expanded).toBe(false);
        expect(getNode('default/')?.expanded).toBe(false);
        expect(getNode('default/')?.loaded).toBe(false);
    });

    it('超时是总预算：多个挂起标签共享同一截止时间', async () => {
        const hungTags = ['t1/', 't2/', 't3/', 't4/'].map((key) => ({ key, hang: true, children: [] }));
        const { getNode, access } = createTree(hungTags);
        const startedAt = Date.now();

        const hit = await revealSelectedNode(() => access, 'db-inst:missing', { timeout: 120 });

        expect(hit).toBeUndefined();
        // 无总预算时为 4 × 120ms，总预算下应在首轮耗尽
        expect(Date.now() - startedAt).toBeLessThan(300);
        expect(getNode('t2/')?.expanded).toBe(false);
    });

    const scopedDbTags = (): FakeNodeSpec[] => [
        {
            key: 'alpha/',
            children: [{ key: 'alpha/db-inst:other', leaf: true }],
        },
        {
            key: 'default/',
            children: [
                {
                    key: 'default/db-inst:i1',
                    children: [
                        {
                            key: 'default/db-inst:i1/db-dbs:c1',
                            children: [{ key: 'default/db-inst:i1/db-dbs:c1/db:root', leaf: true }],
                        },
                    ],
                },
            ],
        },
    ];

    it('scoped key（标签前缀 + path 编码）直接沿所属标签分支下钻，不探测无关标签', async () => {
        const { getNode, access } = createTree(scopedDbTags());
        const scopedKey = 'default/db-inst:i1/db-dbs:c1/db:root';

        const hit = await revealSelectedNode(() => access, scopedKey);

        expect(hit?.key).toBe(scopedKey);
        expect(getNode('default/')?.expanded).toBe(true);
        expect(getNode('default/db-inst:i1')?.expanded).toBe(true);
        // 无作用域前缀的无关标签不触发加载
        expect(getNode('alpha/')?.loaded).toBe(false);
    });

    it('兼容外部无作用域 path key：按标签分支子节点 key 后缀匹配并返回带作用域的命中节点', async () => {
        const { getNode, access } = createTree(scopedDbTags());

        const hit = await revealSelectedNode(() => access, DB_PATH);

        expect(hit?.key).toBe(`default/${DB_PATH}`);
        // 探测首个不匹配标签只静默加载不展开；命中标签展开到目标
        expect(getNode('alpha/')?.loaded).toBe(true);
        expect(getNode('alpha/')?.expanded).toBe(false);
        expect(getNode('default/')?.expanded).toBe(true);
        expect(getNode('default/db-inst:i1')?.expanded).toBe(true);
    });
});
