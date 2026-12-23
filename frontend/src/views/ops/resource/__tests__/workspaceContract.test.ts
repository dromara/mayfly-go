import { beforeAll, describe, expect, it } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { getContributor } from '../tree/registry';

/**
 * 工作区跳转的接入契约（面向「以后新增资源」的防漂移守卫）。
 *
 * 约束不靠人工维护的文件清单，而是从源码里扫出来再验证，新增模块自动被覆盖：
 * 1. 模块用 `path: [{ kind: X, code }]` 声明子层下钻 → X 对应的贡献者必须声明 `locateCode`，
 *    否则外部跳转只能停在上一层（静默失败，只在 DEV 告警，最容易漏）；
 * 2. codePath 一律由 `buildCodePath` 生成，禁止再手写 `${type}|${code}` 模板串
 *    （段顺序与尾部分隔符写错表现为「跳过去没定位」，难归因）；
 * 3. 浮层宿主全站唯一（挂 layout 根），页面不得自挂：注册表是全局的、弹窗又 teleport 到 body，
 *    keep-alive 缓存页的宿主失活后其弹窗仍留在 body，双宿主会为同一条目渲染两份。
 */
const SRC = join(process.cwd(), 'src');
const OPS = join(SRC, 'views/ops');

function isDir(p: string): boolean {
    try {
        return statSync(p).isDirectory();
    } catch {
        return false;
    }
}

function tsFiles(dir: string, names: string[]): string[] {
    if (!isDir(dir)) return [];
    return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
        const full = join(dir, e.name);
        if (e.isDirectory()) return tsFiles(full, names);
        return names.includes(e.name) ? [full] : [];
    });
}

/** 各模块 resource 目录下的声明文件（kind 常量常与贡献者同目录） */
const moduleFiles = tsFiles(OPS, ['index.ts', 'helpers.ts'])
    .filter((f) => f.includes('/resource/'))
    .map((f) => ({ rel: f.slice(SRC.length + 1), dir: join(f, '..'), source: readFileSync(f, 'utf-8') }));

/** 只看 `path: [ ... ]` 字面量里引用的 kind 常量（贡献者自身声明的 kind 不算跳转目标） */
const childRefs = moduleFiles.flatMap((f) => {
    const blocks = [...f.source.matchAll(/path:\s*\[([\s\S]{0,200}?)\]/g)].map((m) => m[1]);
    const idents = [...new Set(blocks.flatMap((b) => [...b.matchAll(/kind:\s*([A-Z][A-Za-z0-9]*Kind)\b/g)].map((m) => m[1])))];
    // 同模块目录内的文件一起用来解析常量值（kind 常量可能定义在 helpers.ts）
    const siblings = moduleFiles.filter((x) => x.dir === f.dir);
    return idents.map((ident) => ({ rel: f.rel, ident, siblings }));
});

/** 把常量名解析成字符串值（`export const RedisDbKind = 'redis-db'`） */
function resolveKindValue(siblings: { source: string }[], ident: string): string | undefined {
    for (const f of siblings) {
        const m = f.source.match(new RegExp(`const ${ident}\\s*=\\s*'([^']+)'`));
        if (m) return m[1];
    }
    return undefined;
}

beforeAll(async () => {
    // 加载各模块 resource 入口，触发 registerContributor（按需加载策略下显式全量加载）
    const { ensureAllResourceModules } = await import('../resource');
    await ensureAllResourceModules();
});

describe('工作区跳转接入契约', () => {
    it('能扫到子层下钻声明（扫不到说明判据失效，必须变红而不是安静通过）', () => {
        expect(moduleFiles.length, '没扫到模块声明文件').toBeGreaterThan(4);
        expect(childRefs.length, '一个 path.kind 都没扫到，说明扫描已失效').toBeGreaterThan(0);
    });

    it.each(childRefs.map((r) => [r.rel, r.ident, r.siblings]))('%s 声明的 %s 必须在贡献者里带 locateCode', (_rel, ident, siblings) => {
        const value = resolveKindValue(siblings, ident);
        expect(value, `常量 ${ident} 在模块内找不到定义，无法校验`).toBeTruthy();
        const contributor = getContributor(value!);
        expect(contributor, `kind「${value}」未注册贡献者`).toBeTruthy();
        expect(typeof contributor!.locateCode, `${ident}（${value}）缺 locateCode：外部跳转无法下钻到该层`).toBe('function');
    });

    it('模块不得手写 codePath 模板串，必须走 buildCodePath', () => {
        const offenders = moduleFiles.filter((f) => /\$\{[^}]+\}\|\$\{/.test(f.source)).map((f) => f.rel);
        expect(offenders, `这些文件手写了 codePath 段拼装: ${offenders.join(', ')}`).toEqual([]);
    });

    it('浮层宿主全站只挂一处（layout 根）：页面不得自挂，keep-alive 双宿主会渲染两份弹窗', () => {
        // 模板 HTML 注释里出现标签名不算挂载（说明性注释会引用组件名，不能当判据）
        const stripHtmlComments = (source: string) => source.replace(/<!--[\s\S]*?-->/g, '');
        const hostTag = /<\s*(ResourceOpOverlays|resource-op-overlays)\b/g;

        const layout = stripHtmlComments(readFileSync(join(SRC, 'layout/index.vue'), 'utf-8'));
        const layoutHosts = layout.match(hostTag) ?? [];
        expect(layoutHosts.length, 'layout 根必须挂且只挂一处浮层宿主，否则全站浮层动作点了没反应').toBe(1);

        const vueFiles = (function walk(dir: string): string[] {
            if (!isDir(dir)) return [];
            return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
                const full = join(dir, e.name);
                if (e.isDirectory()) return walk(full);
                return e.name.endsWith('.vue') ? [full] : [];
            });
        })(join(SRC, 'views'));
        expect(vueFiles.length, '没扫到页面文件，判据已失效').toBeGreaterThan(0);
        const pageHosts = vueFiles.filter((f) => new RegExp(hostTag.source).test(stripHtmlComments(readFileSync(f, 'utf-8'))));
        expect(
            pageHosts.map((f) => f.slice(SRC.length + 1)),
            `页面不得自挂浮层宿主（挂 layout 根即可；keep-alive 双宿主会重复渲染同一浮层）: ${pageHosts.join(', ')}`
        ).toEqual([]);
    });
});
