import { describe, expect, it } from 'vitest';
import { filterEnabledResources } from '../index';
import type { SysResource } from '../../types';

const node = (over: Partial<SysResource>): SysResource =>
    ({
        id: 1,
        pid: 0,
        ui_path: '',
        type: 1,
        status: 1,
        code: '',
        name: '',
        weight: 0,
        meta: null,
        children: null,
        ...over,
    }) as SysResource;

describe('filterEnabledResources', () => {
    it('只保留启用节点，停用节点剔除', () => {
        const tree = [
            node({ id: 1, code: '/sys', children: [node({ id: 2, code: 'roles', pid: 1 })] }),
            node({ id: 3, code: 'db-mask', meta: '{"routeName":"DbMaskRuleList"}' }),
            node({ id: 4, code: 'access-policies', meta: '{"routeName":"AccessPolicyList"}' }),
            node({ id: 5, code: 'old-disabled', status: -1 }),
            node({ id: 6, code: 'config:base', meta: 'null' }),
        ];
        const out = filterEnabledResources(tree);
        expect(out.map((n) => n.code)).toEqual(['/sys', 'db-mask', 'access-policies', 'config:base']);
        expect(out[0].children?.map((n) => n.code)).toEqual(['roles']);
    });

    it('子节点里的停用节点同样被剔除，且父节点保留；子节点全被剔除时不留空 children', () => {
        const out = filterEnabledResources([
            node({
                id: 36,
                code: '/dbms',
                children: [node({ id: 1775967930, code: 'db-mask' }), node({ id: 150, code: 'sync', status: -1 })],
            }),
            node({
                id: 93,
                code: '/tag',
                children: [node({ id: 1789210000, code: 'access-policies', status: -1 })],
            }),
        ]);
        expect(out).toHaveLength(2);
        expect(out[0].children?.map((n) => n.code)).toEqual(['db-mask']);
        expect(out[1].children).toBeUndefined();
    });

    it('不改动原节点（返回浅拷贝）', () => {
        const leaf = node({ id: 7, code: 'roles', meta: '{bad-json' });
        const out = filterEnabledResources([leaf]);
        expect(out.map((n) => n.code)).toEqual(['roles']);
        expect(out[0]).not.toBe(leaf);
    });

    it('空输入返回空数组', () => {
        expect(filterEnabledResources(null)).toEqual([]);
        expect(filterEnabledResources(undefined)).toEqual([]);
    });
});
