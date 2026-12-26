import { afterEach, describe, expect, it, vi } from 'vitest';
import { effectScope } from 'vue';
import { flushPromises } from '@vue/test-utils';
import type { RevealTreeNode } from '../revealNode';
import { waitFor } from '../waitFor';
import {
    centerTreeNode,
    findTreeNodeEl,
    isTreeNodeInView,
    useResourceSelectReveal,
    type SelectTreeInnerApi,
    type SelectTreeRevealApi,
} from '../useResourceSelectReveal';

const fakeRect = (top: number, height: number): DOMRect => ({
    x: 0,
    y: top,
    top,
    left: 0,
    width: 200,
    height,
    right: 200,
    bottom: top + height,
    toJSON: () => ({}),
});

/** 构造一条 el-tree 节点行：nodeEl（[data-key]，含展开子树） > rowEl（.el-tree-node__content） */
const buildDom = (key: string) => {
    document.body.textContent = '';
    const treeEl = document.createElement('div');
    const scroller = document.createElement('div');
    scroller.className = 'el-scrollbar__wrap';
    const nodeEl = document.createElement('div');
    nodeEl.className = 'el-tree-node';
    nodeEl.setAttribute('data-key', key);
    const rowEl = document.createElement('div');
    rowEl.className = 'el-tree-node__content';
    nodeEl.appendChild(rowEl);
    const childrenEl = document.createElement('div');
    childrenEl.className = 'el-tree-node__children';
    nodeEl.appendChild(childrenEl);
    scroller.appendChild(nodeEl);
    treeEl.appendChild(scroller);
    document.body.appendChild(treeEl);
    vi.spyOn(scroller, 'getBoundingClientRect').mockReturnValue(fakeRect(0, 200));
    Object.defineProperty(scroller, 'clientHeight', { configurable: true, value: 200 });
    scroller.scrollTop = 0;
    // 整节点容器含展开子树（高 228），行内容高 28：滚动与可见性判定应以行为准
    vi.spyOn(nodeEl, 'getBoundingClientRect').mockReturnValue(fakeRect(600, 228));
    vi.spyOn(rowEl, 'getBoundingClientRect').mockReturnValue(fakeRect(600, 28));
    return { treeEl, scroller, nodeEl, rowEl };
};

const makeLoadedNode = (key: string, parent: RevealTreeNode | null, isLeaf = false): RevealTreeNode => {
    const node: RevealTreeNode = {
        key,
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

const buildLoadedTree = (targetKey: string) => {
    const root = makeLoadedNode('root', null);
    const tag = makeLoadedNode('default/', root);
    const inst = makeLoadedNode('db-inst:i1', tag);
    const target = makeLoadedNode(targetKey, inst, true);
    root.childNodes = [tag];
    tag.childNodes = [inst];
    inst.childNodes = [target];
    const getNode = (key: string | number) => [tag, inst, target].find((node) => String(node.key) === String(key));
    return { root, tag, inst, target, getNode };
};

describe('资源选择器下拉滚动定位工具', () => {
    afterEach(() => {
        vi.restoreAllMocks();
        document.body.textContent = '';
    });

    it('findTreeNodeEl 仅在给定的本实例树容器内按 data-key 查找', () => {
        const { treeEl, nodeEl } = buildDom('k1');
        expect(findTreeNodeEl(treeEl, 'k1')).toBe(nodeEl);
        expect(findTreeNodeEl(treeEl, 'missing')).toBeUndefined();
        expect(findTreeNodeEl(undefined, 'k1')).toBeUndefined();
    });

    it('centerTreeNode 以行内容而非整节点容器计算居中', () => {
        const { scroller, nodeEl } = buildDom('k1');

        centerTreeNode(nodeEl);

        // scrollTop = 0 + (600 - 0) - (200 - 28) / 2 = 514
        expect(scroller.scrollTop).toBe(514);
    });

    it('isTreeNodeInView 以行内容判定是否完整落在可视区内', () => {
        const { nodeEl, rowEl } = buildDom('k1');
        expect(isTreeNodeInView(nodeEl)).toBe(false);

        vi.spyOn(rowEl, 'getBoundingClientRect').mockReturnValue(fakeRect(50, 28));
        expect(isTreeNodeInView(nodeEl)).toBe(true);

        vi.spyOn(rowEl, 'getBoundingClientRect').mockReturnValue(fakeRect(180, 28));
        expect(isTreeNodeInView(nodeEl)).toBe(false);
    });

    it('节点缺少行内容元素时不做几何计算也不抛错', () => {
        const { nodeEl } = buildDom('k1');
        nodeEl.querySelector('.el-tree-node__content')?.remove();

        expect(isTreeNodeInView(nodeEl)).toBe(false);
        expect(() => centerTreeNode(nodeEl)).not.toThrow();
    });
});

describe('useResourceSelectReveal 打开下拉定位', () => {
    const TARGET_KEY = 'db-inst:i1/db-dbs:c1/db:root';

    afterEach(() => {
        vi.restoreAllMocks();
        document.body.textContent = '';
    });

    it('打开下拉时展开到已选节点、高亮并滚动居中', async () => {
        const { root, tag, inst, getNode } = buildLoadedTree(TARGET_KEY);
        const { treeEl, scroller } = buildDom(TARGET_KEY);
        const setCurrentKey = vi.fn();
        const handle: SelectTreeRevealApi = {
            getNode,
            setCurrentKey,
            treeRef: { store: { root }, $el: treeEl },
        };
        const scope = effectScope();
        const { onVisibleChange } = scope.run(() => useResourceSelectReveal(() => handle, () => TARGET_KEY))!;

        onVisibleChange(true);
        await flushPromises();

        expect(tag.expanded).toBe(true);
        expect(inst.expanded).toBe(true);
        expect(setCurrentKey).toHaveBeenCalledWith(TARGET_KEY);
        expect(scroller.scrollTop).toBe(514);
        scope.stop();
    });

    it('树容器在定位开始后才挂载：每轮重新读取本实例树并居中', async () => {
        const { root, getNode } = buildLoadedTree(TARGET_KEY);
        const setCurrentKey = vi.fn();
        const inner: SelectTreeInnerApi = { store: { root } };
        const handle: SelectTreeRevealApi = { getNode, setCurrentKey, treeRef: inner };
        const scope = effectScope();
        const { onVisibleChange } = scope.run(() => useResourceSelectReveal(() => handle, () => TARGET_KEY))!;

        onVisibleChange(true);
        await flushPromises();
        expect(setCurrentKey).toHaveBeenCalledWith(TARGET_KEY);

        const { treeEl, scroller } = buildDom(TARGET_KEY);
        inner.$el = treeEl;
        await waitFor(() => scroller.scrollTop === 514, { timeout: 500, interval: 5 });

        expect(scroller.scrollTop).toBe(514);
        scope.stop();
    });

    it('目标节点不存在时不高亮也不滚动', async () => {
        const { root, tag, getNode } = buildLoadedTree(TARGET_KEY);
        const { treeEl, scroller } = buildDom('other-key');
        const setCurrentKey = vi.fn();
        const handle: SelectTreeRevealApi = {
            getNode,
            setCurrentKey,
            treeRef: { store: { root }, $el: treeEl },
        };
        const scope = effectScope();
        const { onVisibleChange } = scope.run(() =>
            useResourceSelectReveal(
                () => handle,
                () => 'db-inst:missing/db-dbs:c1/db:root'
            )
        )!;

        onVisibleChange(true);
        await flushPromises();

        expect(tag.expanded).toBe(false);
        expect(setCurrentKey).not.toHaveBeenCalled();
        expect(scroller.scrollTop).toBe(0);
        scope.stop();
    });

    it('面板关闭中止在途定位：懒加载随后完成也不再高亮', async () => {
        const root = makeLoadedNode('root', null);
        const tag: RevealTreeNode = {
            key: 'default/',
            isLeaf: false,
            expanded: false,
            loaded: false,
            childNodes: [],
            parent: root,
            expand: () => {
                tag.expanded = true;
                setTimeout(() => {
                    tag.childNodes = [makeLoadedNode('db-inst:i1', tag)];
                    tag.loaded = true;
                }, 30);
            },
        };
        root.childNodes = [tag];
        const setCurrentKey = vi.fn();
        const handle: SelectTreeRevealApi = {
            getNode: () => undefined,
            setCurrentKey,
            treeRef: { store: { root } },
        };
        const scope = effectScope();
        const { onVisibleChange } = scope.run(() => useResourceSelectReveal(() => handle, () => 'db-inst:i1'))!;

        onVisibleChange(true);
        onVisibleChange(false);
        await new Promise((resolve) => setTimeout(resolve, 80));

        expect(setCurrentKey).not.toHaveBeenCalled();
        scope.stop();
    });
});
