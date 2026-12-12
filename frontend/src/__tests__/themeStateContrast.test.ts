import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 状态色可读性修复必须「主题成对、作用域明确」。
 *
 * 亮色下 EP 拿语义色中阶做文字（徽标 2.52:1、行内链接 2.78:1），压暗即可；
 * 但同一批压暗值不分主题盖上去，暗色下会从 6.93:1 掉到 3.38:1；
 * 而盖到 dark 变体（EP 给实心底的是白字）又变成深字压同色实底，只剩 2.05:1。
 * 两类都是「只在一套主题/一个变体下成立」的覆盖，故按作用域各守一条。
 */
describe('主题作用域与动效降级', () => {
    const css = readFileSync(join(process.cwd(), 'src/theme/index.css'), 'utf8');

    it('压暗的标签文字色限定主题作用域，且亮色分支排除 dark 变体', () => {
        const ruleCss = css.replace(/\/\*[\s\S]*?\*\//g, '');
        const rules = [...ruleCss.matchAll(/([^{}]+)\{[^{}]*--el-tag-text-color:[^{}]*\}/g)];
        expect(rules.length, '至少应有标签文字色覆盖').toBeGreaterThan(0);
        for (const match of rules) {
            const selector = match[1].trim();
            expect(selector, '标签文字色未限定主题作用域，会把一套主题的值带到另一套').toMatch(/^(?:html:not\(\.dark\)|html\.dark)/);
            // 实底 dark 变体允许在亮色主题下用深字压深底；普通浅色标签必须排除 dark 变体
            if (selector.startsWith('html:not(.dark)') && !selector.includes('.el-tag--dark')) {
                expect(selector, `「${selector}」未排除 dark 标签，白字会被压成深字压深底`).toContain(':not(.el-tag--dark)');
            }
        }

        const links = [...ruleCss.matchAll(/([^{}]+)\{[^{}]*--el-button-text-color:\s*var\(--app-color-primary-strong\)[^{}]*\}/g)];
        expect(links.length).toBeGreaterThan(0);
        for (const match of links) expect(match[1].trim(), '链接按钮文字色必须留在亮色作用域').toMatch(/^html:not\(\.dark\)/);
    });

    it('可读语义色阶明暗成对，且状态线索处不再用中阶语义色或单侧色条', () => {
        for (const name of ['success', 'warning', 'danger']) {
            const token = `--app-color-${name}-readable`;
            // 只给一档，另一套主题就会「深字压深底 / 浅字压浅底」，因此两档都必须存在
            expect(css, `${token} 缺少亮色取值`).toMatch(new RegExp(`:root\\s*\\{[^}]*${token}:\\s*#[0-9a-f]{6}`, 's'));
            expect(css, `${token} 缺少暗色取值`).toMatch(new RegExp(`html\\.dark\\s*\\{[^}]*${token}:\\s*#[0-9a-f]{6}`, 's'));
        }

        const history = readFileSync(join(process.cwd(), 'src/views/flow/components/ProcdefPolicyHistory.vue'), 'utf8');
        // 增删改三行是给人读的文字，EP 中阶语义色在白底只有 2.2~2.9:1
        expect(history).toContain('var(--app-color-success-readable)');
        expect(history).not.toMatch(/color:\s*var\(--el-color-(success|danger|warning)\)/);

        // 概览页 mttr/today 两张统计卡曾漏改：主色中阶 28px 大字压白底仅 2.72:1，连大字 3:1 都不达
        const overview = readFileSync(join(process.cwd(), 'src/views/ops/alert/overview/AlertOverview.vue'), 'utf8');
        expect(overview).toContain('.stat-card.mttr .stat-value {\n  color: var(--app-color-primary-readable);');
        expect(overview).not.toMatch(/\.stat-card\.(mttr|today) \.stat-value \{\s*color: var\(--el-color-(primary|info)\)/);
        // 概览页文字色（统计数/排名徽章/失败计数）不得用 EP 中阶语义色；图表条形 background 填充属数据语义，不在此列
        expect(overview).not.toMatch(/[^-]color:\s*var\(--el-color-(success|warning|danger|primary)\)/);
        expect(overview).toContain('.alert-overview .text-success {\n  color: var(--app-color-success-readable) !important;');
        expect(overview).toContain('.alert-overview .text-danger {\n  color: var(--app-color-danger-readable) !important;');
        // 图形元素（趋势条/legend 点/优先级条）需 ≥3:1，中阶 EP 色压白底仅 2.2~2.8:1；时间轴标签走 xs 档（12px）+ meta 定档
        expect(overview).not.toMatch(/background(-color)?:\s*var\(--el-color-(success|danger|primary)\)/);
        expect(overview).toContain('.alert-overview .trend-chart .trend-label {\n  font-size: var(--font-size-xs);\n  color: var(--app-text-meta);');

        for (const file of [
            'src/views/ops/db/table-editor/ValidationResult.vue',
            'src/views/ops/milvus/components/SystemInfo.vue',
            'src/views/ops/label/components/LabelSelect.vue',
        ]) {
            const text = readFileSync(join(process.cwd(), file), 'utf8');
            // 单侧色条是项目 UI 规范点名的反面样式，且只给一侧上颜色在暗色下更像残缺
            expect(text, `${file} 又用回了单侧色条`).not.toMatch(/border-left:\s*\d+px\s+solid/);
        }

        // dark 变体是实心底 + 白字：只能压底色（改文字色会得到深字压深底，实测 2.05:1）。
        // 逐块断言而不是「全文有一处即可」：亮暗两块退回任一块都不该溜过去
        const solidSuccess = [...css.matchAll(/\.el-tag--dark\.el-tag--success\s*\{([^}]*)\}/g)];
        expect(solidSuccess.length, '亮色与暗色两块实底 success 标签规则都得在').toBeGreaterThanOrEqual(2);
        for (const block of solidSuccess) {
            expect(block[1], '实底 success 标签未压深底色').toContain('--el-tag-bg-color: var(--app-color-success-readable)');
        }
    });

    it('弹窗动画不整体过渡 all，且提供 reduced-motion 降级', () => {
        // 不得再用 `transition: all`（会把布局属性一起动画），只允许 opacity/transform 参与
        expect(css).not.toMatch(/\.dialog-scale[^{]*\{[^}]*transition:[^;]*\ball\b/);
        expect(css).toMatch(/opacity 0\.2s var\(--ease-out-quart\),\s*\n?\s*transform 0\.24s var\(--ease-out-quart\)/);
        // 弹跳/过冲曲线违反统一缓动语言（指数 ease-out），不得复活
        expect(css).not.toMatch(/cubic-bezier\(0\.175,\s*0\.885,\s*0\.32,\s*1\.275\)/);
        expect(css).toMatch(/prefers-reduced-motion/);
    });
});
