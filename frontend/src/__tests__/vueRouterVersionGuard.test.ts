import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * vue-router 版本与路由视图写法守卫。
 *
 * 背景（实测取证，非推测）：
 * - vue-router 5.5.2 起 `install()` 改为 `if (!app.vapor)` 才全局注册 RouterView/RouterLink。
 *   本应用是 vapor 应用（createVaporApp），因此 5.5.2+ 必须**显式导入** RouterView/RouterLink，
 *   否则小写 `<router-view>` 解析不到组件，整页只剩水印层空白；
 *   而 main.ts 的 `app.config.warnHandler = () => null` 会把 "Failed to resolve component" 吞掉，控制台零提示。
 * - **不能用 vue-router/experimental/vapor 版**：它在路由切换时会重建整棵子树，layout 被反复重新挂载
 *   —— 表现为「切菜单时整页像重新刷新、左上角 logo 图标重新加载、菜单重新渲染」，
 *   并把路由过渡一并打断（实测切路由后 logo/菜单 DOM 节点 100% 被重建，过渡中间插值帧从 68 掉到 0）；
 *   在 vdom SFC 里用它还会因 slot 载荷是 vapor Block（createComponent 的实例）而非 vnode，
 *   导致布局层 `<transition>` 完全不生效（实测 transition 类命中 0）。
 * - 因此 App.vue（vapor 组件）与 parent.vue（vdom SFC）**统一用主入口的 vdom 版**：
 *   它按 matched 链复用组件实例，在 vapor 组件中经 vaporInteropPlugin 正常工作。
 * - 版本下限 5.6.0 取 registry latest，属保守取值而非已证实的稳定性门槛：
 *   早期「5.5.x 过渡不稳」的观察基于不可靠判据（见 tool_experience「浏览器动画实测」），
 *   换用可靠判据复测 5.5.3 与 5.6.0 行为一致。`pnpm-lock.yaml` 未纳入版本管理，
 *   故除了声明版本，还要断言**实际安装版本**也不低于下限。
 */

const ROOT = process.cwd();
const readPkg = () => JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8'));
const read = (path: string) => readFileSync(join(ROOT, path), 'utf8');

/** 去掉注释后再做写法断言，避免把注释里提到「小写 <router-view>」的字面量误判为真实用法 */
const stripComments = (src: string) =>
    src
        .replace(/<!--[\s\S]*?-->/g, '')
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/^\s*\/\/.*$/gm, '');

/** 只取 import 语句的模块来源，避免正文/注释里的字面量干扰判据 */
const importedFrom = (src: string) => [...stripComments(src).matchAll(/from\s*['"]([^'"]+)['"]/g)].map((m) => m[1]);

/** 递归收集 src 下的 SFC（排除 node_modules） */
const listSfc = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        if (entry.isDirectory()) return entry.name === 'node_modules' ? [] : listSfc(full);
        return full.endsWith('.vue') ? [full] : [];
    });

/** 只比较 x.y.z 主版本段，足以判定「是否低于下限」 */
function atLeast(version: string, floor: [number, number, number]): boolean {
    const parsed = version.replace(/^[^0-9]*/, '').split('.').map((n) => parseInt(n, 10) || 0);
    const [a, b, c] = parsed;
    const [x, y, z] = floor;
    if (a !== x) return a > x;
    if (b !== y) return b > y;
    return c >= z;
}

const FLOOR: [number, number, number] = [5, 6, 0];

describe('vue-router 版本与路由视图写法守卫', () => {
    it('vue-router 声明版本不得低于 5.6.0', () => {
        const declared = readPkg().dependencies['vue-router'];
        const lowerBound = declared.replace(/^[^0-9]*/, '');
        expect(atLeast(lowerBound, FLOOR)).toBe(true);
    });

    it('实际安装的 vue-router 也不得低于 5.6.0（防止改了声明却没重装）', () => {
        const installed = JSON.parse(readFileSync(join(ROOT, 'node_modules/vue-router/package.json'), 'utf8')).version;
        expect(atLeast(installed, FLOOR)).toBe(true);
    });

    it('App.vue 必须用主入口的 vdom 版 RouterView（vapor 版会重建整棵子树）', () => {
        const app = stripComments(read('src/App.vue'));
        // vapor 组件里小写标签不会去查全局注册表，会解析不到组件 → 必须显式导入
        expect(importedFrom(app)).toContain('vue-router');
        expect(importedFrom(app)).not.toContain('vue-router/experimental/vapor');
        expect(app).toMatch(/import\s*\{[^}]*\bRouterView\b[^}]*\}\s*from\s*['"]vue-router['"]/);
        expect(app).not.toMatch(/<router-view[\s/>]/);
        expect(app).toMatch(/<RouterView[\s/>]/);
    });

    it('parent.vue 是 vdom SFC，必须用主入口 RouterView（v-slot 作用域插槽需要）', () => {
        const parent = stripComments(read('src/layout/routerView/parent.vue'));
        expect(importedFrom(parent)).toContain('vue-router');
        expect(importedFrom(parent)).not.toContain('vue-router/experimental/vapor');
        expect(parent).toMatch(/import\s*\{[^}]*\bRouterView\b[^}]*\}\s*from\s*['"]vue-router['"]/);
        expect(parent).toMatch(/<RouterView\b[^>]*v-slot\s*=\s*['"]\{\s*Component\s*\}/);
    });

    it('全仓不得使用依赖全局注册的小写路由组件（vapor 应用下 install() 不再注册）', () => {
        const violations: string[] = [];
        for (const file of listSfc(join(ROOT, 'src'))) {
            const src = stripComments(readFileSync(file, 'utf8'));
            if (/<router-view[\s/>]/.test(src)) violations.push(`${file}: 用了全局注册的 <router-view>`);
            if (/<router-link[\s/>]/.test(src)) violations.push(`${file}: 用了全局注册的 <router-link>`);
        }
        expect(violations).toEqual([]);
    });

    it('main.ts 必须仍是 vapor 应用并安装 vaporInteropPlugin（vdom RouterView 的挂载通道）', () => {
        const main = read('src/main.ts');
        expect(main).toMatch(/createVaporApp\s*\(/);
        // vaporInteropPlugin 置位 isInteropEnabled 并注入 app._context.vdom.mount，
        // 缺了它 vapor 组件里的 vdom 子组件（RouterView）无法挂载
        expect(main).toMatch(/use\(\s*vaporInteropPlugin\s*\)/);
    });
});