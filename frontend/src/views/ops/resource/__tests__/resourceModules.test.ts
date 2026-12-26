import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
    ensureResourceModulesLoaded,
    listChildProviderPaths,
    listResourceModulePaths,
    resetResourceModulesForTest,
    resourceModulePathOf,
} from '../resourceModules';
import { listChildProviders, resetChildProvidersForTest } from '../tree/childRegistry';
import { resetContributorsForTest } from '../tree/registry';
import { resetResourcesForTest } from '../resourceRegistry';

const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');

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

describe('resourceModules provider 入口（childProviders.ts）', () => {
    const resetAll = () => {
        resetResourceModulesForTest();
        resetChildProvidersForTest();
        resetContributorsForTest();
        resetResourcesForTest();
    };

    afterEach(() => {
        resetAll();
    });

    it('provider 入口 glob 非 eager 且扫描到 db/resource/childProviders.ts', () => {
        const source = read('views/ops/resource/resourceModules.ts');
        expect(source).toMatch(/import\.meta\.glob\(\[['"]\.\.\/\*\*\/resource\/childProviders\.ts['"]\]\)/);
        expect(source, 'provider 入口不得 eager 加载').not.toMatch(/eager:\s*true/);
        expect(listChildProviderPaths()).toContain('../db/resource/childProviders.ts');
    });

    it('ensureResourceModulesLoaded(types) 按需分支加载 provider 入口（仅加载 db 模块也能拿到 db.dbs）', async () => {
        resetAll();
        await ensureResourceModulesLoaded([2]);
        expect(listChildProviders().some((p) => p.id === 'db.dbs')).toBe(true);
    });

    it('ensureResourceModulesLoaded 的 types 分支与无参分支都 await ensureChildProvidersLoaded', () => {
        const source = read('views/ops/resource/resourceModules.ts');
        const body = source.slice(
            source.indexOf('export async function ensureResourceModulesLoaded'),
            source.indexOf('export async function ensureAllResourceModules')
        );
        expect(body.match(/ensureChildProvidersLoaded\(\)/g), '两个分支都必须加载 provider 入口').toHaveLength(2);
        expect(body).toMatch(
            /if \(types\) \{[\s\S]*?await Promise\.all\(\[\.\.\.paths\.map\(loadModuleByPath\), ensureChildProvidersLoaded\(\)\]\);[\s\S]*?\}\s*await Promise\.all\(\[\.\.\.Object\.keys\(moduleLoaders\)\.map\(loadModuleByPath\), ensureChildProvidersLoaded\(\)\]\);/ // 两分支均并发等待
        );
    });

    it('ensureAllResourceModules 在模块与 provider 加载完成后执行自检', () => {
        const source = read('views/ops/resource/resourceModules.ts');
        expect(source).toMatch(
            /export async function ensureAllResourceModules\(\): Promise<void> \{[\s\S]*?await ensureResourceModulesLoaded\(\);[\s\S]*?runResourceStartupSelfChecks\(\);/
        );
    });

    it('resetResourceModulesForTest 同时清空 provider 入口加载缓存', () => {
        const source = read('views/ops/resource/resourceModules.ts');
        const resetBody = source.slice(source.indexOf('export function resetResourceModulesForTest'));
        expect(resetBody).toMatch(/loadedProviderPaths\.clear\(\)/);
        expect(resetBody).toMatch(/providerInflight\.clear\(\)/);
    });
});
