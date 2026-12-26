import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { registerChildProvider, resetChildProvidersForTest, type ChildNodeData } from '../childRegistry';
import { loadNodeChildren } from '../childLoader';
import { encodeNodePath } from '../nodePath';
import { registerContributor, resetContributorsForTest } from '../registry';
import { ERROR_KIND, type TreeNode } from '../types';

const PARENT_KIND = 'cl-parent';
const CHILD_KIND = 'cl-child';

const parentNode = (overrides: Partial<TreeNode> = {}): TreeNode => ({
    key: encodeNodePath([{ kind: PARENT_KIND, code: 'root' }]),
    kind: PARENT_KIND,
    label: 'root',
    path: [{ kind: PARENT_KIND, code: 'root' }],
    params: {},
    hasChildren: true,
    ...overrides,
});

const childOf = (code: string, kind = CHILD_KIND, label = code): Omit<ChildNodeData, 'path'> & { path: ChildNodeData['path'] } => ({
    path: [
        { kind: PARENT_KIND, code: 'root' },
        { kind, code },
    ],
    kind,
    label,
});

const resetAll = () => {
    resetContributorsForTest();
    resetChildProvidersForTest();
};

describe('loadNodeChildren 聚合加载', () => {
    beforeEach(() => {
        resetAll();
        vi.spyOn(console, 'error').mockImplementation(() => {});
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        resetAll();
        vi.restoreAllMocks();
    });

    it('无 native、无 provider 时返回空数组', async () => {
        expect(await loadNodeChildren(parentNode())).toEqual([]);
    });

    it('native 子节点按 path 派生 key；无 path 的节点保留原 key', async () => {
        const path = [
            { kind: PARENT_KIND, code: 'root' },
            { kind: CHILD_KIND, code: 'native-a' },
        ];
        registerContributor({
            kind: PARENT_KIND,
            loadChildren: async () => [
                { key: 'stale', kind: CHILD_KIND, label: 'A', path },
                { key: 'keep-me', kind: CHILD_KIND, label: 'K' },
            ],
        });

        const rows = await loadNodeChildren(parentNode());
        expect(rows.map((r) => r.key)).toEqual([encodeNodePath(path), 'keep-me']);
    });

    it('native 与多 provider 并发聚合，结果顺序按 native → (order, id) 且与完成先后无关', async () => {
        registerContributor({
            kind: PARENT_KIND,
            loadChildren: async () => [{ key: 'x', kind: CHILD_KIND, label: 'native', path: [parentNode().path[0], { kind: CHILD_KIND, code: 'native' }] }],
        });
        registerChildProvider({
            id: 'late',
            parentKinds: [PARENT_KIND],
            order: 20,
            childKinds: [CHILD_KIND],
            loadChildren: async () => {
                await new Promise((resolve) => setTimeout(resolve, 20));
                return [childOf('late-row', CHILD_KIND, 'late')];
            },
        });
        registerChildProvider({
            id: 'early',
            parentKinds: [PARENT_KIND],
            order: 10,
            childKinds: [CHILD_KIND],
            loadChildren: async () => {
                await new Promise((resolve) => setTimeout(resolve, 5));
                return [childOf('early-row', CHILD_KIND, 'early')];
            },
        });

        const rows = await loadNodeChildren(parentNode());
        expect(rows.map((r) => r.label)).toEqual(['native', 'early', 'late']);
    });

    it('单源失败只记录日志并追加一条统一重试行，不影响其它源', async () => {
        const failed = new Error('provider boom');
        registerChildProvider({
            id: 'bad',
            parentKinds: [PARENT_KIND],
            order: 10,
            childKinds: [CHILD_KIND],
            loadChildren: async () => {
                throw failed;
            },
        });
        registerChildProvider({
            id: 'good',
            parentKinds: [PARENT_KIND],
            order: 20,
            childKinds: [CHILD_KIND],
            loadChildren: async () => [childOf('ok')],
        });

        const parent = parentNode();
        const rows = await loadNodeChildren(parent);
        expect(rows).toHaveLength(2);
        expect(rows[0].key).toBe(encodeNodePath([parent.path[0], { kind: CHILD_KIND, code: 'ok' }]));
        expect(rows[1]).toEqual({
            key: `${parent.key}__error`,
            kind: ERROR_KIND,
            label: '',
            labelKey: 'common.retry',
            hasChildren: false,
            path: [],
            params: { retryTarget: parent.key },
        });
        expect(console.error).toHaveBeenCalledWith('[tree] child source failed:', parent.key, 'bad', failed);
    });

    it('多个源同时失败时也只追加一条统一重试行', async () => {
        registerContributor({
            kind: PARENT_KIND,
            loadChildren: async () => {
                throw new Error('native fail');
            },
        });
        registerChildProvider({
            id: 'p1',
            parentKinds: [PARENT_KIND],
            order: 1,
            childKinds: [CHILD_KIND],
            loadChildren: async () => {
                throw new Error('p1 fail');
            },
        });

        const rows = await loadNodeChildren(parentNode());
        expect(rows.filter((r) => r.kind === ERROR_KIND)).toHaveLength(1);
        expect(console.error).toHaveBeenCalledTimes(2);
    });

    it('provider 返回非数组时按失败源处理', async () => {
        registerChildProvider({
            id: 'not-array',
            parentKinds: [PARENT_KIND],
            order: 1,
            childKinds: [CHILD_KIND],
            loadChildren: async () => null as unknown as ChildNodeData[],
        });
        const rows = await loadNodeChildren(parentNode());
        expect(rows).toHaveLength(1);
        expect(rows[0].kind).toBe(ERROR_KIND);
        expect(console.error).toHaveBeenCalledWith(expect.stringContaining('child source failed'), expect.any(String), 'not-array', expect.any(Error));
    });

    it('provider 结果 path 校验 fail-closed：缺/空/错长度/错前缀/末段 kind 不匹配均丢弃并记错', async () => {
        const parent = parentNode();
        const valid: ChildNodeData = childOf('valid');
        const rows: ChildNodeData[] = [
            { kind: CHILD_KIND, label: 'missing-path' } as unknown as ChildNodeData,
            { ...childOf('empty'), path: [] },
            { ...childOf('too-deep'), path: [...parent.path, { kind: CHILD_KIND, code: 'too-deep' }, { kind: CHILD_KIND, code: 'extra' }] },
            { ...childOf('wrong-prefix'), path: [{ kind: PARENT_KIND, code: 'other' }, { kind: CHILD_KIND, code: 'wrong-prefix' }] },
            { ...childOf('wrong-kind'), path: [...parent.path, { kind: 'cl-other', code: 'x' }], kind: CHILD_KIND },
            valid,
        ];
        registerChildProvider({
            id: 'strict',
            parentKinds: [PARENT_KIND],
            order: 1,
            childKinds: [CHILD_KIND, 'cl-other'],
            loadChildren: async () => rows,
        });

        const out = await loadNodeChildren(parent);
        expect(out).toHaveLength(1);
        expect(out[0].key).toBe(encodeNodePath(valid.path));
        expect(out[0].label).toBe('valid');
        const messages = (console.error as unknown as ReturnType<typeof vi.fn>).mock.calls.map((c) => String(c[0]));
        expect(messages.some((m) => m.includes('invalid path'))).toBe(true);
        expect(messages.some((m) => m.includes('path prefix mismatch'))).toBe(true);
        expect(messages.some((m) => m.includes('path kind mismatch'))).toBe(true);
    });

    it('provider 产出未在 childKinds 声明的 kind 时 DEV 告警但保留节点', async () => {
        registerChildProvider({
            id: 'loose',
            parentKinds: [PARENT_KIND],
            order: 1,
            childKinds: [CHILD_KIND],
            loadChildren: async () => [childOf('undeclared', 'cl-other-kind')],
        });

        const out = await loadNodeChildren(parentNode());
        expect(out).toHaveLength(1);
        expect(out[0].kind).toBe('cl-other-kind');
        expect(console.warn).toHaveBeenCalledWith(expect.stringContaining('未在 childKinds 声明'));
    });

    it('父节点 path 为空时跳过所有 provider 并 DEV 告警，native 照常执行', async () => {
        const providerLoad = vi.fn(async () => [childOf('never')]);
        registerChildProvider({
            id: 'skip',
            parentKinds: [PARENT_KIND],
            order: 1,
            childKinds: [CHILD_KIND],
            loadChildren: providerLoad,
        });
        registerContributor({
            kind: PARENT_KIND,
            loadChildren: async () => [{ key: 'native-row', kind: CHILD_KIND, label: 'native' }],
        });

        const rows = await loadNodeChildren(parentNode({ path: [] }));
        expect(providerLoad).not.toHaveBeenCalled();
        expect(rows.map((r) => r.key)).toEqual(['native-row']);
        expect(console.warn).toHaveBeenCalledWith(expect.stringContaining('父节点缺少 path，已跳过 child provider'));
    });
});
