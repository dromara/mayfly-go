import { describe, expect, it } from 'vitest';
import { listResourceModulePaths, resourceModulePathOf } from '../resourceModules';

describe('resourceModules 类型 → 模块入口映射', () => {
    it('数值类型、数字字符串与 manifest 稳定 key 都能定位同一模块入口', () => {
        const byValue = resourceModulePathOf(2);
        expect(byValue).toBe('../db/resource/index.ts');
        expect(resourceModulePathOf('2')).toBe(byValue);
        expect(resourceModulePathOf('db')).toBe(byValue);
    });

    it('映射到的模块路径必须真实存在于 glob 扫描清单中（manifest.module 与目录一致）', () => {
        const paths = new Set(listResourceModulePaths());
        expect(paths.has(resourceModulePathOf(2)!)).toBe(true);
        expect(paths.has(resourceModulePathOf('machine')!)).toBe(true);
    });

    it('未知类型返回 undefined 而不抛错', () => {
        expect(resourceModulePathOf(999999)).toBeUndefined();
        expect(resourceModulePathOf('not-a-resource-type')).toBeUndefined();
    });
});
