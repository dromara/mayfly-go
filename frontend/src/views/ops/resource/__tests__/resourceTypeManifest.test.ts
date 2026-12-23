import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';
import { ResourceTypeEnum, TagResourceTypeEnum } from '@/common/commonEnum';

/**
 * 资源类型中心元数据（manifest）接入契约守卫。
 *
 * 真源：server/internal/pkg/consts/resource_type_manifest.go → contractgen 生成
 * frontend/src/common/resourceTypes.generated.ts。前端枚举、菜单权限 i18n、资源模块入口
 * 都从这份清单派生或按它校验：新增类型漏了任一步（i18n、菜单权限、模块入口、契约生成）
 * 都会在这里变红，把「多点同步」变成可检查步骤。
 */

function findRepoRoot(start: string): string {
    let dir = start;
    for (let i = 0; i < 10; i++) {
        if (fs.existsSync(path.join(dir, 'server')) && fs.existsSync(path.join(dir, 'frontend'))) {
            return dir;
        }
        dir = path.dirname(dir);
    }
    throw new Error(`repo root not found from ${start}`);
}

const REPO_ROOT = findRepoRoot(import.meta.dirname);
const SRC_ROOT = path.join(REPO_ROOT, 'frontend', 'src');

const zhModules = import.meta.glob<{ default: Record<string, any> }>('@/i18n/zh-cn/*.ts', { eager: true });
const enModules = import.meta.glob<{ default: Record<string, any> }>('@/i18n/en/*.ts', { eager: true });

function loadDict(modules: Record<string, { default: Record<string, any> }>): Record<string, any> {
    const merged: Record<string, any> = {};
    for (const mod of Object.values(modules)) {
        Object.assign(merged, mod.default ?? {});
    }
    return merged;
}

function hasKeyPath(dict: Record<string, any>, key: string): boolean {
    let cur: any = dict;
    for (const part of key.split('.')) {
        if (cur == null || typeof cur !== 'object' || !(part in cur)) {
            return false;
        }
        cur = cur[part];
    }
    return cur !== undefined && cur !== null;
}

const zh = loadDict(zhModules);
const en = loadDict(enModules);
const subjectMetas = RESOURCE_TYPE_META.filter((m) => m.subject);

describe('资源类型中心元数据与前端枚举一致', () => {
    it('manifest 非空且资源主体清单完整', () => {
        expect(RESOURCE_TYPE_META.length).toBeGreaterThanOrEqual(10);
        expect(subjectMetas.length).toBeGreaterThanOrEqual(8);
        for (const meta of subjectMetas) {
            expect(meta.key, `类型 ${meta.value} 缺 key`).not.toBe('');
            expect(meta.module, `类型 ${meta.value} 缺前端模块目录`).not.toBe('');
            expect(meta.permSave).toBe(`resource:${meta.key}:save`);
            expect(meta.permDelete).toBe(`resource:${meta.key}:del`);
        }
    });

    it('ResourceTypeEnum 由生成清单派生（数值/文案键/图标/配色/标签色逐项一致）', () => {
        const commonEnum = fs.readFileSync(path.join(SRC_ROOT, 'common/commonEnum.ts'), 'utf-8');
        expect(commonEnum, 'commonEnum 应从生成清单派生，不得手写资源类型枚举').toMatch(/from '\.\/resourceTypes\.generated'/);
        expect(commonEnum).not.toMatch(/EnumValue\.of\(1, 'tag\.machine'\)/);

        for (const meta of RESOURCE_TYPE_META.filter((m) => m.enumName)) {
            const entry = (ResourceTypeEnum as Record<string, any>)[meta.enumName];
            expect(entry, `ResourceTypeEnum 缺少 ${meta.enumName}`).toBeDefined();
            expect(entry.value, `${meta.enumName}.value`).toBe(meta.value);
            expect(entry.label, `${meta.enumName}.label`).toBe(meta.labelKey);
            expect(entry.extra?.icon, `${meta.enumName}.icon`).toBe(meta.icon);
            expect(entry.extra?.iconColor ?? '', `${meta.enumName}.iconColor`).toBe(meta.iconColor);
            expect(entry.tag?.type ?? '', `${meta.enumName}.tagType`).toBe(meta.tagType);
        }
    });

    it('TagResourceTypeEnum 覆盖全部中心元数据类型（含库名节点 22）', () => {
        const values = Object.values(TagResourceTypeEnum).map((e: any) => e.value);
        for (const meta of RESOURCE_TYPE_META) {
            expect(values, `TagResourceTypeEnum 缺少类型 ${meta.value}(${meta.labelKey})`).toContain(meta.value);
        }
        const dbName = RESOURCE_TYPE_META.find((m) => m.value === 22)!;
        const tagDb = TagResourceTypeEnum.Db;
        expect(tagDb.value).toBe(22);
        expect(tagDb.label).toBe(dbName.labelKey);
        expect(tagDb.extra?.icon).toBe(dbName.icon);
    });
});

describe('资源类型接入清单：i18n / 菜单权限 / 模块入口', () => {
    it('类型显示名 i18n key 在 zh-cn 与 en 字典中均存在', () => {
        const missing: string[] = [];
        for (const meta of RESOURCE_TYPE_META) {
            for (const [lang, dict] of [
                ['zh-cn', zh],
                ['en', en],
            ] as const) {
                if (!hasKeyPath(dict, meta.labelKey)) {
                    missing.push(`${lang}:${meta.labelKey}`);
                }
            }
        }
        expect(missing, `资源类型显示名缺字典: ${missing.join(', ')}`).toEqual([]);
    });

    it('资源主体权限按钮的菜单 i18n key（menu.resource.<key>.save/del）中英成对', () => {
        const missing: string[] = [];
        for (const meta of subjectMetas) {
            for (const action of ['save', 'del']) {
                const key = `menu.resource.${meta.key}.${action}`;
                for (const [lang, dict] of [
                    ['zh-cn', zh],
                    ['en', en],
                ] as const) {
                    if (!hasKeyPath(dict, key)) {
                        missing.push(`${lang}:${key}`);
                    }
                }
            }
        }
        expect(missing, `资源类型权限菜单缺字典: ${missing.join(', ')}`).toEqual([]);
    });

    it('每个资源主体都有前端模块入口，且声明的 resourceType 与 manifest 一致', () => {
        const problems: string[] = [];
        for (const meta of subjectMetas) {
            const file = path.join(SRC_ROOT, 'views/ops', meta.module, 'resource/index.ts');
            if (!fs.existsSync(file)) {
                problems.push(`缺模块入口: views/ops/${meta.module}/resource/index.ts`);
                continue;
            }
            const source = fs.readFileSync(file, 'utf-8');
            if (!source.includes('defineResourceConfig(')) {
                problems.push(`${meta.module}/resource/index.ts 未使用 defineResourceConfig`);
            }
            const declared = source.match(/resourceType:\s*([A-Za-z0-9_.]+)/);
            if (!declared) {
                problems.push(`${meta.module}/resource/index.ts 未声明 resourceType`);
                continue;
            }
            const expr = declared[1];
            const expectedExpr = `ResourceTypeEnum.${meta.enumName}.value`;
            if (expr !== expectedExpr && expr !== String(meta.value)) {
                problems.push(`${meta.module}/resource/index.ts resourceType=${expr}，期望 ${expectedExpr}`);
            }
        }
        expect(problems, problems.join('; ')).toEqual([]);
    });

    it('加载全部模块后，注册表与 manifest 主体清单完全一致（不多不少）', async () => {
        const { ensureAllResourceModules } = await import('../resource');
        await ensureAllResourceModules();
        const { getResourceTypes } = await import('../resourceRegistry');
        const registered = getResourceTypes()
            .map((t) => Number(t))
            .sort((a, b) => a - b);
        const expected = subjectMetas.map((m) => m.value).sort((a, b) => a - b);
        expect(registered).toEqual(expected);
    });
});
