import { describe, expect, it, vi } from 'vitest';
import { defineResourceConfig, getResourceConfig, getResourceConfigs, getResourceTypes, registerResource } from '../resourceRegistry';

/**
 * 资源注册中心（底座扩展缝）：order 排序规则与重复注册覆盖语义是列表/类型切换条的展示顺序来源，
 * 新增资源类型只需声明 order 即可插队，公共层无需改代码。
 */
describe('资源注册中心', () => {
    it('按 order 升序排列，未声明 order 的保持注册序排在最后', () => {
        registerResource(801, defineResourceConfig({ resourceType: 801, order: 5 }));
        registerResource(802, defineResourceConfig({ resourceType: 802 }));
        registerResource(803, defineResourceConfig({ resourceType: 803, order: 1 }));
        registerResource(804, defineResourceConfig({ resourceType: 804 }));

        expect(getResourceConfigs().map((c) => c.resourceType)).toEqual([803, 801, 802, 804]);
    });

    it('getResourceConfig / getResourceTypes 按归一化键查询（数字与字符串等价）', () => {
        registerResource(811, { resourceType: 811, order: 2 });
        expect(getResourceConfig(811)?.order).toBe(2);
        expect(getResourceConfig('811')?.order).toBe(2);
        expect(getResourceTypes()).toContain('811');
        expect(getResourceConfig(999)).toBeUndefined();
    });

    it('数字键与字符串键视为同一资源（不会因 1 与 "1" 混存成两条）', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerResource(831, { resourceType: 831, order: 1 });
        registerResource('831', { resourceType: 831, order: 7 });
        expect(getResourceConfig(831)?.order).toBe(7);
        expect(getResourceTypes().filter((t) => t === '831')).toHaveLength(1);
        warn.mockRestore();
    });

    it('重复注册同类型：后者覆盖前者（开发期告警由 reportDuplicateRegistration 聚合）', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        registerResource(821, { resourceType: 821, order: 1 });
        registerResource(821, { resourceType: 821, order: 9 });
        expect(getResourceConfig(821)?.order).toBe(9);
        warn.mockRestore();
    });
});
