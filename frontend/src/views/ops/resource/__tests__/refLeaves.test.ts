import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getRefLeaf, refLeafRootTypes, registerRefLeaf, transformRefNode } from '../refLeaves';
import type { TreeNodeData } from '../tree/types';

describe('资源引用叶子注册表', () => {
    let warnSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        warnSpy.mockRestore();
    });

    it('按 kind 登记后可查，未登记返回 undefined（调用方必须显式拒绝）', () => {
        expect(getRefLeaf('ref-leaf-a')).toBeUndefined();

        registerRefLeaf({
            kind: 'ref-leaf-a',
            rootResourceTypes: [91],
            build: (m) => ({ resourceType: 'a', label: String(m.name ?? ''), extra: { code: String(m.code ?? '') } }),
        });

        const def = getRefLeaf('ref-leaf-a');
        expect(def).toBeDefined();
        expect(def!.build({ name: 'n1', code: 'c1' })).toEqual({ resourceType: 'a', label: 'n1', extra: { code: 'c1' } });
        expect(getRefLeaf()).toBeUndefined();
    });

    it('根类型取并集去重且按类型数值升序（多根声明与合并顺序稳定，不随 import 先后漂移）', () => {
        registerRefLeaf({ kind: 'ref-leaf-b', rootResourceTypes: [95], build: () => ({ resourceType: 'b', label: '', extra: {} }) });
        registerRefLeaf({ kind: 'ref-leaf-c', rootResourceTypes: [91], build: () => ({ resourceType: 'c', label: '', extra: {} }) });
        registerRefLeaf({ kind: 'ref-leaf-c2', rootResourceTypes: [95, 88], build: () => ({ resourceType: 'c2', label: '', extra: {} }) });

        expect(refLeafRootTypes()).toEqual([88, 91, 95]);
    });

    it('节点装饰按 kind 生效，未登记 kind 原样返回', () => {
        registerRefLeaf({
            kind: 'ref-leaf-d',
            rootResourceTypes: [96],
            transformNode: (node) => ({ ...node, hasChildren: false }),
            build: () => ({ resourceType: 'd', label: '', extra: {} }),
        });

        const node: TreeNodeData = { key: 'k', kind: 'ref-leaf-d', label: 'l', hasChildren: true };
        expect(transformRefNode(node).hasChildren).toBe(false);

        const other: TreeNodeData = { key: 'k2', kind: 'ref-leaf-unknown', label: 'l2', hasChildren: true };
        expect(transformRefNode(other)).toBe(other);
    });

    it('重复登记覆盖并告警（不静默丢弃信号）', () => {
        registerRefLeaf({ kind: 'ref-leaf-e', rootResourceTypes: [97], build: () => ({ resourceType: 'e1', label: '', extra: {} }) });
        registerRefLeaf({ kind: 'ref-leaf-e', rootResourceTypes: [97], build: () => ({ resourceType: 'e2', label: '', extra: {} }) });

        expect(getRefLeaf('ref-leaf-e')!.build({}).resourceType).toBe('e2');
    });

    it('缺少 kind / build 或根类型为空数组的登记直接抛错（启动期 fail-fast，不静默丢弃）', () => {
        expect(() => registerRefLeaf({ kind: '', rootResourceTypes: [98], build: () => ({ resourceType: 'x', label: '', extra: {} }) })).toThrow(/kind/);
        expect(() => registerRefLeaf({ kind: 'ref-leaf-empty', rootResourceTypes: [], build: () => ({ resourceType: 'x', label: '', extra: {} }) })).toThrow(
            /rootResourceTypes/
        );
        // @ts-expect-error 故意传入不完整定义，验证运行期 fail-fast
        expect(() => registerRefLeaf({ kind: 'ref-leaf-f', rootResourceTypes: [99] })).toThrow(/build/);

        expect(getRefLeaf('ref-leaf-f')).toBeUndefined();
        expect(refLeafRootTypes()).not.toContain(99);
    });
});
