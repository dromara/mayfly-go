/**
 * 页面可达性守卫（全量 views）
 *
 * 存在理由：统一资源建模删掉旧列表页时，被这些页面承载的子视图（SQL 执行记录、库表结构对比、
 * mongo 库列表与命令控制台、milvus 权限组…）留在仓库里但失去全部引用点——功能在界面上彻底点不到，
 * 而 type-check / eslint / vite build 与页面自己的守卫测全部放行（孤儿组件不报错，只是没人 import）。
 *
 * 判据：views 目录下每个 .vue 文件必须满足其一
 *   ① 被某个非测试源码文件引用（静态 import / 动态 import() / route.ts 注册）；
 *   ② 列在 EXEMPT 里并写明理由（入口在数据里，例如由后端菜单 meta.routeName 指向的注册键）。
 * EXEMPT 同时校验「条目仍然真实存在」，避免删掉文件后豁免清单变成永久空转。
 */
import { describe, expect, it } from 'vitest';
import * as fs from 'node:fs';
import * as path from 'node:path';

const SRC = path.resolve(__dirname, '..');

/** 豁免清单：文件名 → 为什么允许它没有代码引用点（新增条目必须写清理由） */
const EXEMPT: Record<string, string> = {};

function listFiles(dir: string, into: string[] = []): string[] {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            if (entry.name !== '__tests__' && entry.name !== 'node_modules') {
                listFiles(full, into);
            }
        } else if (/\.(vue|ts|js)$/.test(entry.name)) {
            into.push(full);
        }
    }
    return into;
}

const sources = listFiles(SRC).map((p) => ({ p, lines: fs.readFileSync(p, 'utf-8').split('\n') }));

const pages = listFiles(path.join(SRC, 'views'))
    .filter((p) => p.endsWith('.vue'))
    .map((p) => path.relative(SRC, p).split(path.sep).join('/'));

/** 引用判定：别的文件里存在一行同时含文件名与 import/from 关键字 */
function referencedBy(file: string): string | undefined {
    const base = path.basename(file);
    for (const s of sources) {
        if (s.p === path.join(SRC, file)) {
            continue;
        }
        if (s.lines.some((line) => line.includes(base) && (line.includes('from ') || line.includes('import')))) {
            return s.p;
        }
    }
    return undefined;
}

describe('views 下页面必须有生产引用点', () => {
    it('扫到了页面（防目录结构变化导致断言空转）', () => {
        expect(pages.length).toBeGreaterThan(200);
    });

    it('无孤儿页面：每个 .vue 都被引用或在豁免清单里写明理由', () => {
        const orphans = pages.filter((f) => !EXEMPT[f] && !referencedBy(f));
        expect(
            orphans,
            '以下页面没有任何引用点（功能等于下线，界面上找不到入口）：\n' +
                orphans.join('\n') +
                '\n要么给它挂上入口（route.ts 注册 / 树命令 / 组件引用），要么连同其专属 i18n 一起删掉'
        ).toEqual([]);
    });

    it('豁免清单条目仍然成立（文件存在且确实无引用点）', () => {
        for (const [file, reason] of Object.entries(EXEMPT)) {
            expect(reason, `${file} 的豁免缺少理由`).not.toBe('');
            expect(fs.existsSync(path.join(SRC, file)), `${file} 已不存在，应从豁免清单移除`).toBe(true);
            expect(referencedBy(file), `${file} 现在已有引用点，应从豁免清单移除`).toBeUndefined();
        }
    });
});
