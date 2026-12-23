import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';

/**
 * 统一资源页「无具体类型分支」与「注册完整性」防回退。
 *
 * 统一资源管理页与编辑抽屉由服务端类型元数据 + 声明式配置驱动：一旦出现
 * `type === 1` / `resourceType === 2` 这类具体类型分支，新增资源类型就得改公共页面，
 * 开闭性即退化。类型差异只允许出现在各模块自己的 `resource/index.ts` 声明
 * （liveColumns / rowActions / toolbarActions）里。
 *
 * 扫描面按目录枚举（不是手写文件清单）：新增装配文件自动进入守卫，不会因为漏登记而空跑；
 * 同时断言扫到的文件数，避免正则失配或目录改名让判据静默变成永真。
 */

const SRC_ROOT = path.resolve(import.meta.dirname, '../../../..');
const RESOURCE_DIR = path.join(SRC_ROOT, 'views/ops/resource');

/** 装配面目录：整棵子树都必须由元数据驱动 */
const ASSEMBLY_DIRS = ['manage', 'model', 'op', 'edit'];

/** 目录外的补充装配文件 */
const EXTRA_ASSEMBLY_FILES = ['resourceModules.ts'];

const read = (abs: string) =>
    fs
        .readFileSync(abs, 'utf-8')
        // 剥注释：解释「为什么不能这么写」的注释里常会原样引用被禁写法
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/(^|[^:])\/\/.*$/gm, '$1');

function listAssemblyFiles(dir: string, into: string[] = []): string[] {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        if (entry.name === '__tests__') {
            continue;
        }
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            listAssemblyFiles(full, into);
        } else if (/\.(ts|vue)$/.test(entry.name)) {
            into.push(full);
        }
    }
    return into;
}

const assemblyFiles = [
    ...ASSEMBLY_DIRS.flatMap((dir) => listAssemblyFiles(path.join(RESOURCE_DIR, dir))),
    ...EXTRA_ASSEMBLY_FILES.map((file) => path.join(RESOURCE_DIR, file)),
];

const FORBIDDEN: { name: string; re: RegExp }[] = [
    // 与 undefined/null 的比较是入参容错，不算类型分支；其余形态（数字字面量、带引号键、枚举成员）都是分支
    { name: 'resourceType === <具体类型>', re: /resourceType\s*===\s*(?!undefined\b|null\b)(['"\w.]+)/ },
    { name: 'type === <数字字面量>', re: /[^.\w]type\s*===\s*\d/ },
    { name: 'switch/case 具体类型数值', re: /case\s+[1-9]\s*:/ },
];

describe('统一资源页无具体类型分支', () => {
    it('扫到了装配文件（防目录改名或判据失配导致断言空转）', () => {
        expect(assemblyFiles.length).toBeGreaterThan(30);
    });

    for (const abs of assemblyFiles) {
        const rel = path.relative(SRC_ROOT, abs).split(path.sep).join('/');
        it(`${rel} 不含具体类型分支`, () => {
            const src = read(abs);
            for (const rule of FORBIDDEN) {
                const hit = src.match(rule.re);
                expect(hit, `${rel} 命中禁用写法「${rule.name}」: ${hit?.[0]}`).toBeNull();
            }
        });
    }
});

describe('资源模块注册完整性', () => {
    // 期望清单取自中心元数据（登记了前端模块目录的类型）：新增资源类型只加 manifest 一行，
    // 本用例自动覆盖，不需要在这里补数字
    const moduleTypes = RESOURCE_TYPE_META.filter((meta) => meta.module).map((meta) => meta.value);

    it('元数据里有登记前端模块的类型', () => {
        expect(moduleTypes.length).toBeGreaterThan(0);
    });

    it('登记了前端模块的资源类型均已通过 resource/index.ts 注册声明', async () => {
        const { ensureAllResourceModules } = await import('../resource');
        await ensureAllResourceModules();
        const { getResourceConfigs, getResourceTypes } = await import('../resourceRegistry');
        const types = getResourceTypes().map((t) => Number(t));
        for (const expected of moduleTypes) {
            expect(types, `缺少资源类型 ${expected} 的注册声明`).toContain(expected);
        }
        // 注册表按模块目录收集，不应出现 manifest 之外的类型键
        for (const rc of getResourceConfigs()) {
            expect(moduleTypes, `资源类型 ${String(rc.resourceType)} 未在 manifest 登记模块目录`).toContain(Number(rc.resourceType));
        }
    });
});
