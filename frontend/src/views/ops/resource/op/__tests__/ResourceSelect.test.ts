import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus, { ElTreeSelect } from 'element-plus';
import {
    TAG_NODE_KIND,
    encodeNodePath,
    registerChildProvider,
    registerContributor,
    type TreeNodeData,
} from '@/views/ops/resource';
import { resetChildProvidersForTest } from '../../tree/childRegistry';
import { resetContributorsForTest } from '../../tree/registry';
import { MachineKind } from '@/views/ops/machine/resource/machineNodeModel';
import ResourceSelect from '../ResourceSelect.vue';
import type { RevealTreeNode } from '../revealNode';

const mocks = vi.hoisted(() => ({ ensure: vi.fn(), loadTags: vi.fn() }));

vi.mock('../../resourceModules', () => ({ ensureResourceModulesLoaded: mocks.ensure }));
vi.mock('../../tagResources', async (importOriginal) => {
    const actual = await importOriginal<typeof import('../../tagResources')>();
    return { ...actual, loadResourceTags: mocks.loadTags };
});

type LoadFn = (node: { level: number; data: Record<string, unknown> }, resolve: (nodes: unknown[]) => void) => Promise<void>;

const mountSelect = (resourceType: number | string = 2, props: Record<string, unknown> = {}) =>
    mount(ResourceSelect, {
        props: { resourceType, ...props },
        global: { plugins: [ElementPlus] },
    });

const getLoadNode = (wrapper: ReturnType<typeof mountSelect>) => wrapper.findComponent(ElTreeSelect).props('load') as LoadFn;

const resolveNodes = async (wrapper: ReturnType<typeof mountSelect>, node: { level: number; data: Record<string, unknown> }) => {
    const resolve = vi.fn();
    await getLoadNode(wrapper)(node, resolve);
    return (resolve.mock.calls[0]?.[0] ?? []) as (TreeNodeData & { isLeaf?: boolean })[];
};

const resetRegistry = () => {
    resetContributorsForTest();
    resetChildProvidersForTest();
};

describe('ResourceSelect 资源模块按需加载', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        resetRegistry();
        mocks.ensure.mockResolvedValue(undefined);
        mocks.loadTags.mockResolvedValue([{ key: 'default/', kind: 'tag', label: '默认', params: { resourceTypes: [2] } }]);
    });

    afterEach(() => {
        resetRegistry();
    });

    it('根节点加载前先确保对应资源类型模块已注册', async () => {
        const wrapper = mountSelect();
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);

        expect(mocks.ensure).toHaveBeenCalledWith([2]);
        expect(mocks.ensure.mock.invocationCallOrder[0]).toBeLessThan(mocks.loadTags.mock.invocationCallOrder[0]);
        expect(mocks.loadTags).toHaveBeenCalledWith([2]);
        expect(resolve).toHaveBeenCalledWith([expect.objectContaining({ key: 'default/' })]);
        wrapper.unmount();
    });

    it('字符串类型键原样透传，由模块加载器按 manifest.key 解析', async () => {
        const wrapper = mountSelect('db');
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);

        expect(mocks.ensure).toHaveBeenCalledWith(['db']);
        expect(mocks.loadTags).toHaveBeenCalledWith(['db']);
        wrapper.unmount();
    });

    it('模块加载失败不影响骨架展示，并记录可观测错误', async () => {
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
        mocks.ensure.mockRejectedValue(new Error('chunk load failed'));
        const wrapper = mountSelect();
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);
        await flushPromises();

        expect(mocks.loadTags).toHaveBeenCalledWith([2]);
        expect(resolve).toHaveBeenCalledWith([expect.objectContaining({ key: 'default/' })]);
        expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('资源模块加载失败'), 2, expect.any(Error));
        errorSpy.mockRestore();
        wrapper.unmount();
    });
});

describe('ResourceSelect 与主树同源：ChildProvider 聚合、path 派生 key、isLeaf 判定', () => {
    const ROOT_KIND = 'rs-ut-root';
    const CHILD_KIND = 'rs-ut-child';
    const GRAND_KIND = 'rs-ut-grand';
    const ROOT_PATH = [{ kind: ROOT_KIND, code: 'r1' }];

    const rootData = () => ({ key: encodeNodePath(ROOT_PATH), kind: ROOT_KIND, label: 'Root', path: ROOT_PATH, params: {} });

    beforeEach(() => {
        vi.clearAllMocks();
        resetRegistry();
        mocks.ensure.mockResolvedValue(undefined);
        mocks.loadTags.mockResolvedValue([]);
    });

    afterEach(() => {
        resetRegistry();
        vi.restoreAllMocks();
    });

    it('provider 子节点经 loadNodeChildren 可见，key 由 path 派生，外部 nodeKey（path 编码）可回填', async () => {
        registerContributor({ kind: ROOT_KIND, hasChildren: true });
        registerContributor({ kind: CHILD_KIND, selectable: true });
        registerChildProvider({
            id: 'rs.ut.p',
            parentKinds: [ROOT_KIND],
            order: 10,
            childKinds: [CHILD_KIND],
            loadChildren: async (node) => [
                {
                    path: [...node.path, { kind: CHILD_KIND, code: 'child-a' }],
                    kind: CHILD_KIND,
                    label: 'Child A',
                    params: { code: 'child-a' },
                },
            ],
        });
        const expectedPath = [...ROOT_PATH, { kind: CHILD_KIND, code: 'child-a' }];
        const expectedKey = encodeNodePath(expectedPath);
        const wrapper = mountSelect(2, { modelValue: expectedKey });

        const nodes = await resolveNodes(wrapper, { level: 1, data: rootData() });

        expect(nodes).toHaveLength(1);
        expect(nodes[0]).toMatchObject({
            key: expectedKey,
            path: expectedPath,
            kind: CHILD_KIND,
            label: 'Child A',
            isLeaf: true,
            params: { code: 'child-a' },
        });
        expect(wrapper.findComponent(ElTreeSelect).props('modelValue')).toBe(expectedKey);
        wrapper.unmount();
    });

    it('标签分支内的子节点 key 带标签作用域：同一资源挂多个标签时各分支 key 唯一，后代延续同一作用域', async () => {
        registerContributor({
            kind: TAG_NODE_KIND,
            hasChildren: true,
            loadChildren: async () => [{ key: encodeNodePath(ROOT_PATH), kind: ROOT_KIND, label: 'Root', path: ROOT_PATH }],
        });
        registerContributor({
            kind: ROOT_KIND,
            hasChildren: true,
            loadChildren: async (node) => {
                const path = [...node.path, { kind: CHILD_KIND, code: 'child-a' }];
                return [{ key: encodeNodePath(path), kind: CHILD_KIND, label: 'Child', path }];
            },
        });
        registerContributor({ kind: CHILD_KIND });
        const wrapper = mountSelect(2);

        const tagA = { key: 'tag-a/', kind: TAG_NODE_KIND, label: 'A', params: {} };
        const tagB = { key: 'tag-b/', kind: TAG_NODE_KIND, label: 'B', params: {} };
        const aNodes = await resolveNodes(wrapper, { level: 1, data: tagA });
        const bNodes = await resolveNodes(wrapper, { level: 1, data: tagB });

        expect(aNodes[0]).toMatchObject({ key: 'tag-a/rs-ut-root:r1', keyScope: 'tag-a/', path: ROOT_PATH });
        expect(bNodes[0]).toMatchObject({ key: 'tag-b/rs-ut-root:r1', keyScope: 'tag-b/', path: ROOT_PATH });
        expect(aNodes[0].key).not.toBe(bNodes[0].key);

        const childNodes = await resolveNodes(wrapper, { level: 2, data: aNodes[0] as unknown as Record<string, unknown> });
        expect(childNodes[0]).toMatchObject({
            key: 'tag-a/rs-ut-root:r1/rs-ut-child:child-a',
            keyScope: 'tag-a/',
            isLeaf: true,
        });
        wrapper.unmount();
    });

    it('isLeaf 由 resolveNodeHasChildren 判定：子节点自身挂 provider 时标记为可展开', async () => {
        registerContributor({ kind: CHILD_KIND, hasChildren: false });
        registerContributor({ kind: GRAND_KIND });
        registerChildProvider({
            id: 'rs.ut.root-p',
            parentKinds: [ROOT_KIND],
            order: 10,
            childKinds: [CHILD_KIND],
            loadChildren: async (node) => [
                { path: [...node.path, { kind: CHILD_KIND, code: 'child-a' }], kind: CHILD_KIND, label: 'Child A' },
            ],
        });
        registerChildProvider({
            id: 'rs.ut.child-p',
            parentKinds: [CHILD_KIND],
            order: 10,
            childKinds: [GRAND_KIND],
            loadChildren: async () => [],
        });
        const wrapper = mountSelect(2);

        const nodes = await resolveNodes(wrapper, { level: 1, data: rootData() });

        expect(nodes[0].isLeaf).toBe(false);
        wrapper.unmount();
    });

    it('selectable 守卫：命中 provider 子节点的 selectable 声明才外抛 change', async () => {
        const NO_SELECT_KIND = 'rs-ut-noselect';
        registerContributor({ kind: CHILD_KIND, selectable: true });
        registerContributor({ kind: NO_SELECT_KIND });
        registerChildProvider({
            id: 'rs.ut.root-p',
            parentKinds: [ROOT_KIND],
            order: 10,
            childKinds: [CHILD_KIND, NO_SELECT_KIND],
            loadChildren: async (node) => [
                { path: [...node.path, { kind: CHILD_KIND, code: 'child-a' }], kind: CHILD_KIND, label: 'Child A' },
                { path: [...node.path, { kind: NO_SELECT_KIND, code: 'child-b' }], kind: NO_SELECT_KIND, label: 'Child B' },
            ],
        });
        const getNode = vi.fn();
        const TreeSelectStub = defineComponent({
            name: 'ElTreeSelectStub',
            props: { modelValue: { type: [String, Number], default: undefined }, load: { type: Function, default: undefined } },
            emits: ['change'],
            setup(_props, { expose }) {
                expose({ getNode, filter: vi.fn(), blur: vi.fn() });
                return () => h('div');
            },
        });
        const wrapper = mount(ResourceSelect, {
            props: { resourceType: 2 },
            global: { plugins: [ElementPlus], stubs: { ElTreeSelect: TreeSelectStub } },
        });
        const stub = wrapper.findComponent(TreeSelectStub);
        const resolve = vi.fn();
        await (stub.props('load') as LoadFn)({ level: 1, data: rootData() }, resolve);
        const [child, noSelect] = resolve.mock.calls[0][0] as TreeNodeData[];

        getNode.mockReturnValue({ data: noSelect });
        stub.vm.$emit('change', noSelect.key);
        expect(wrapper.emitted('change')).toBeUndefined();

        getNode.mockReturnValue({ data: child });
        stub.vm.$emit('change', child.key);
        expect(wrapper.emitted('change')?.[0]?.[0]).toEqual(child);
        wrapper.unmount();
    });

    it('props.load 优先于贡献者与 provider，结果仍过归一；leafKinds 强制叶子、transformNode 可改叶', async () => {
        const nativeLoad = vi.fn(async () => []);
        const providerLoad = vi.fn(async () => []);
        const customLoad = vi.fn(async () => [
            {
                key: encodeNodePath([...ROOT_PATH, { kind: CHILD_KIND, code: 'custom' }]),
                kind: CHILD_KIND,
                label: 'Custom',
                path: [...ROOT_PATH, { kind: CHILD_KIND, code: 'custom' }],
                params: { code: 'custom' },
            },
        ]);
        registerContributor({ kind: ROOT_KIND, loadChildren: nativeLoad });
        registerContributor({ kind: CHILD_KIND });
        registerChildProvider({ id: 'rs.ut.p', parentKinds: [ROOT_KIND], order: 1, childKinds: [CHILD_KIND], loadChildren: providerLoad });
        const wrapper = mountSelect(2, {
            load: customLoad,
            leafKinds: [CHILD_KIND],
            transformNode: (n: TreeNodeData) => ({ ...n, badge: 'T' }),
        });

        const nodes = await resolveNodes(wrapper, { level: 1, data: rootData() });

        expect(customLoad).toHaveBeenCalled();
        expect(nativeLoad).not.toHaveBeenCalled();
        expect(providerLoad).not.toHaveBeenCalled();
        expect(nodes[0].key).toBe(encodeNodePath([...ROOT_PATH, { kind: CHILD_KIND, code: 'custom' }]));
        expect(nodes[0].badge).toBe('T');
        expect(nodes[0].isLeaf).toBe(true);
        wrapper.unmount();
    });

    it('transformNode 显式返回 isLeaf=false 时不被默认判叶覆盖', async () => {
        registerContributor({ kind: ROOT_KIND, loadChildren: async () => [] });
        registerChildProvider({
            id: 'rs.ut.p',
            parentKinds: [ROOT_KIND],
            order: 1,
            childKinds: [CHILD_KIND],
            loadChildren: async (node) => [
                { path: [...node.path, { kind: CHILD_KIND, code: 'keep-open' }], kind: CHILD_KIND, label: 'Keep' },
            ],
        });
        const wrapper = mountSelect(2, {
            transformNode: (n: TreeNodeData) => ({ ...n, isLeaf: false }) as TreeNodeData,
        });

        const nodes = await resolveNodes(wrapper, { level: 1, data: rootData() });

        expect(nodes[0].isLeaf).toBe(false);
        wrapper.unmount();
    });

    it('跨域 provider 夹具：子域 provider 挂到 MachineKind，无需改父模块即可在选择器加载并选中', async () => {
        const SCRIPT_CFG_KIND = 'machine-script-config';
        registerContributor({ kind: MachineKind, hasChildren: true });
        registerContributor({ kind: SCRIPT_CFG_KIND, selectable: true });
        registerChildProvider({
            id: 'machine.scripts',
            parentKinds: [MachineKind],
            order: 20,
            childKinds: [SCRIPT_CFG_KIND],
            loadChildren: async (node) => [
                {
                    path: [...node.path, { kind: SCRIPT_CFG_KIND, code: 'self' }],
                    kind: SCRIPT_CFG_KIND,
                    label: 'Script Config',
                    params: { code: 'self' },
                },
            ],
        });
        const machinePath = [{ kind: MachineKind, code: 'machine_1' }];
        const machineNode = {
            key: encodeNodePath(machinePath),
            kind: MachineKind,
            label: 'M1',
            path: machinePath,
            params: {},
        };
        const getNode = vi.fn();
        const TreeSelectStub = defineComponent({
            name: 'ElTreeSelectStub',
            props: { modelValue: { type: [String, Number], default: undefined }, load: { type: Function, default: undefined } },
            emits: ['change'],
            setup(_props, { expose }) {
                expose({ getNode, filter: vi.fn(), blur: vi.fn() });
                return () => h('div');
            },
        });
        const wrapper = mount(ResourceSelect, {
            props: { resourceType: 1 },
            global: { plugins: [ElementPlus], stubs: { ElTreeSelect: TreeSelectStub } },
        });
        const stub = wrapper.findComponent(TreeSelectStub);
        const resolve = vi.fn();
        await (stub.props('load') as LoadFn)({ level: 1, data: machineNode }, resolve);
        const [child] = resolve.mock.calls[0][0] as TreeNodeData[];

        const expectedPath = [...machinePath, { kind: SCRIPT_CFG_KIND, code: 'self' }];
        expect(child).toMatchObject({
            key: encodeNodePath(expectedPath),
            path: expectedPath,
            kind: SCRIPT_CFG_KIND,
            label: 'Script Config',
            isLeaf: true,
            params: { code: 'self' },
        });

        getNode.mockReturnValue({ data: child });
        stub.vm.$emit('change', child.key);
        expect(wrapper.emitted('change')?.[0]?.[0]).toEqual(child);
        wrapper.unmount();
    });

    type FakeSelectNode = RevealTreeNode & { data: TreeNodeData };
    const makeFakeSelectNode = (key: string, parent: RevealTreeNode | null, isLeaf = false): FakeSelectNode => {
        const node: FakeSelectNode = {
            key,
            data: { key, kind: 'rs-ut-node', label: key, params: {} },
            isLeaf,
            expanded: false,
            loaded: true,
            childNodes: [],
            parent,
            expand: () => {
                if (!node.isLeaf) {
                    node.expanded = true;
                }
            },
        };
        return node;
    };

    const buildFakeTree = () => {
        const root = makeFakeSelectNode('root', null);
        const tag = makeFakeSelectNode('default/', root);
        const inst = makeFakeSelectNode('db-inst:i1', tag);
        const targetKey = 'db-inst:i1/db-dbs:c1/db:root';
        const target = makeFakeSelectNode(targetKey, inst, true);
        root.childNodes = [tag];
        tag.childNodes = [inst];
        inst.childNodes = [target];
        return { root, tag, inst, target, targetKey };
    };

    const mountSelectWithFakeTree = (root: FakeSelectNode, modelValue?: string) => {
        const find = (node: FakeSelectNode, key: string): FakeSelectNode | undefined => {
            if (String(node.key) === key) {
                return node;
            }
            for (const child of node.childNodes) {
                const hit = find(child as FakeSelectNode, key);
                if (hit) {
                    return hit;
                }
            }
            return undefined;
        };
        const getNode = vi.fn((key: string | number) => root.childNodes.map((child) => find(child as FakeSelectNode, String(key))).find((hit) => !!hit));
        const setCurrentKey = vi.fn();
        const TreeSelectStub = defineComponent({
            name: 'ElTreeSelectStub',
            props: { modelValue: { type: [String, Number], default: undefined }, load: { type: Function, default: undefined } },
            emits: ['change', 'visible-change'],
            setup(_props, { expose }) {
                expose({ getNode, filter: vi.fn(), blur: vi.fn(), setCurrentKey, treeRef: { store: { root } } });
                return () => h('div');
            },
        });
        const wrapper = mount(ResourceSelect, {
            props: { resourceType: 2, modelValue },
            global: { plugins: [ElementPlus], stubs: { ElTreeSelect: TreeSelectStub } },
        });
        return { wrapper, stub: wrapper.findComponent(TreeSelectStub), setCurrentKey };
    };

    it('打开下拉（visible-change）时自动展开到已选节点并高亮当前节点', async () => {
        const { root, tag, inst, targetKey } = buildFakeTree();
        const { wrapper, stub, setCurrentKey } = mountSelectWithFakeTree(root, targetKey);

        stub.vm.$emit('visible-change', true);
        await flushPromises();

        expect(tag.expanded).toBe(true);
        expect(inst.expanded).toBe(true);
        expect(setCurrentKey).toHaveBeenCalledWith(targetKey);
        wrapper.unmount();
    });

    it('未选中值打开下拉时仅展开顶层标签，不设置高亮', async () => {
        const { root, tag } = buildFakeTree();
        const { wrapper, stub, setCurrentKey } = mountSelectWithFakeTree(root);

        stub.vm.$emit('visible-change', true);
        await flushPromises();

        expect(tag.expanded).toBe(true);
        expect(setCurrentKey).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it('目标节点不存在时不高亮、不展开标签', async () => {
        const { root, tag } = buildFakeTree();
        const { wrapper, stub, setCurrentKey } = mountSelectWithFakeTree(root, 'db-inst:missing/db-dbs:c1/db:root');

        stub.vm.$emit('visible-change', true);
        await flushPromises();

        expect(tag.expanded).toBe(false);
        expect(setCurrentKey).not.toHaveBeenCalled();
        wrapper.unmount();
    });
});
