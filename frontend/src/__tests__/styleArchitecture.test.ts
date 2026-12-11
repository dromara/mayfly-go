import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { useThemeConfig } from '@/store/themeConfig';

/**
 * 样式架构不变量：这些检查不是审美偏好，而是防止「代码全绿、页面却因层级/初始化/语法退化」的门禁。
 * happy-dom 不执行真实 CSS layout，所以这里只守可静态判定的契约；最终视觉仍由浏览器 computed style 验收。
 */

vi.mock('@/common/utils/storage', () => ({
    getThemeConfig: vi.fn(() => null),
    removeLocal: vi.fn(),
}));

vi.mock('@/common/sysconfig', () => ({
    getServerConf: vi.fn(async () => ({})),
    getSysStyleConfig: vi.fn(async () => ({})),
}));

const SRC = join(process.cwd(), 'src');
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

function sourceFiles(dir: string, pattern = /\.(vue|css|scss)$/): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        if (entry.isDirectory()) return sourceFiles(full, pattern);
        return pattern.test(entry.name) ? [full] : [];
    });
}

/** 去掉注释后再做架构断言，避免把「注释里提到 @extend」误判成真实使用 */
const stripComments = (css: string) => css.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');

describe('主题初始化契约', () => {
    beforeEach(() => {
        setActivePinia(createPinia());
        document.documentElement.removeAttribute('style');
        document.documentElement.classList.remove('dark');
        document.body.className = '';
    });

    it('无缓存首屏保留 CSS 默认壳层，不把亮色值固化到 inline', () => {
        const store = useThemeConfig();
        store.initThemeConfig();

        expect(document.documentElement.style.getPropertyValue('--el-color-primary')).toBe('#409eff');
        for (const key of ['menuBar', 'menuBarColor', 'topBar', 'columnsMenuBar', 'topBarColor', 'columnsMenuBarColor']) {
            expect(document.documentElement.style.getPropertyValue(`--bg-${key}`), `${key} 默认值不应阻断 html.dark`).toBe('');
        }
    });

    it('暗色默认壳层不写 inline，用户定制色仍跨明暗保留', () => {
        const store = useThemeConfig();
        store.switchDark(true);
        document.documentElement.classList.add('dark');

        for (const key of ['menuBar', 'menuBarColor', 'topBar', 'columnsMenuBar', 'topBarColor', 'columnsMenuBarColor']) {
            expect(document.documentElement.style.getPropertyValue(`--bg-${key}`), `${key} 暗色默认值应来自 CSS`).toBe('');
        }

        store.themeConfig.menuBar = '#123456';
        store.applyCustomThemeVars();
        expect(document.documentElement.style.getPropertyValue('--bg-menuBar')).toBe('#123456');
        store.switchDark(false);
        expect(document.documentElement.style.getPropertyValue('--bg-menuBar')).toBe('#123456');
    });

    it('静态 CSS 与 store 的背景键集合一致，首屏 JS 执行前已有兜底', () => {
        const storeSource = read('store/themeConfig.ts');
        const match = storeSource.match(/THEME_BG_KEYS\s*=\s*\[([^\]]+)\]/);
        expect(match, 'THEME_BG_KEYS 声明缺失').not.toBeNull();
        const keys = [...match![1].matchAll(/'([^']+)'/g)].map((m) => m[1]);
        const appCss = read('theme/index.css');
        const rootBlock = appCss.match(/:root\s*\{([^}]*)\}/s)?.[1] || '';
        const defaults = storeSource.match(/DEFAULT_THEME_BG[^=]*=\s*\{([^}]*)\}/s)?.[1] || '';

        expect(keys.length).toBeGreaterThan(0);
        for (const key of keys) {
            expect(rootBlock, `静态 :root 缺少 --bg-${key}`).toContain(`--bg-${key}:`);
        }
        for (const value of defaults.matchAll(/(\w+):\s*'(#[^']+)'/g)) {
            expect(rootBlock.toLowerCase(), `${value[1]} 的 JS / CSS 默认值必须一致`).toContain(`--bg-${value[1].toLowerCase()}: ${value[2].toLowerCase()}`);
        }
    });
});

describe('样式源码不变量', () => {
    const files = sourceFiles(SRC);

    it('组件默认样式进入 components 层，页面 utility 才能覆盖', () => {
        expect(read('theme/index.css')).toMatch(/@layer\s+components\s*\{\s*\.card\s*\{/);
        expect(read('components/tabs/Tabs.vue')).toMatch(/@layer\s+components\s*\{\s*\.mf-tabs__content\s*\{/);
        const appCss = read('theme/index.css');
        const orderIndex = appCss.indexOf('@layer theme, base, components, utilities;');
        const firstBlockIndex = appCss.indexOf('@layer components');
        expect(orderIndex, '完整 layer 顺序必须存在').toBeGreaterThanOrEqual(0);
        expect(orderIndex, '完整 layer 顺序必须在首个分层规则之前').toBeLessThan(firstBlockIndex);
        expect(read('theme/tailwind.css')).toContain('@layer theme, base, components, utilities;');
        const html = readFileSync(join(process.cwd(), 'index.html'), 'utf8');
        const htmlOrderIndex = html.indexOf('@layer theme, base, components, utilities;');
        const firstLinkIndex = html.indexOf('<link');
        expect(htmlOrderIndex, 'HTML 必须提供全局 layer 锚点').toBeGreaterThanOrEqual(0);
        expect(firstLinkIndex, 'HTML 应包含 favicon 或注入的 stylesheet 链接').toBeGreaterThanOrEqual(0);
        expect(htmlOrderIndex, 'HTML layer 锚点必须早于所有注入链接').toBeLessThan(firstLinkIndex);
    });

    it('辅助字号必须锚定 px：根字号 14px 会把 rem 型 utility 整体缩水 12.5%', () => {
        const theme = read('theme/tailwind.css');
        // 真机实测：未锚定前 text-xs 渲染 10.5px、text-sm 渲染 12.25px（数据列与说明文字低于可读下限）
        expect(theme).toMatch(/--text-xs:\s*12px\s*;/);
        expect(theme).toMatch(/--text-sm:\s*14px\s*;/);
        // 行高同批锚定，否则 rem 行高会被同一根字号再缩一次
        expect(theme).toMatch(/--text-xs--line-height:\s*16px\s*;/);
        expect(theme).toMatch(/--text-sm--line-height:\s*20px\s*;/);
    });

    it('本轮布局与间距原语优先使用 Tailwind 原子类', () => {
        const contracts: Array<[string, string[]]> = [
            ['views/ops/machine/SshTerminalPage.vue', ['terminal-wrapper h-full min-h-0']],
            ['views/ops/machine/RdpTerminalPage.vue', ['terminal-wrapper h-full min-h-0']],
            ['components/auto-form/AutoFormDrawer.vue', ['auto-form-drawer__form w-full', 'flex justify-end gap-[10px]']],
            ['components/monaco/MonacoEditorDialog.vue', ['text-[9pt] font-semibold', 'flex justify-end gap-[10px] py-[10px]']],
            ['components/terminal/TerminalDialog.vue', ['terminal-title-wrapper flex justify-between text-[16px]', 'absolute bottom-4 right-4 z-10 flex flex-wrap-reverse justify-end']],
            ['views/agentops/RunDetailDrawer.vue', ['agentops-run-detail__transcript flex h-full min-h-0 flex-col', 'agentops-run-md block max-h-[320px] overflow-auto']],
            ['views/ops/es/component/EsDashboard.vue', ['es-dashboard-tabs h-full flex flex-col', 'es-dashboard-pane h-full min-h-0 overflow-auto']],
            ['views/ops/mq/kafka/resource/KafkaOp.vue', ['class="h-full flex flex-col"']],
            ['views/ai/integration/SkillEditor.vue', ['resource-panel flex h-full min-h-0 gap-[12px]', 'editor-side flex min-w-0 flex-1 flex-col']],
            ['views/ops/milvus/components/CollectionsCreate.vue', ['schema-container flex h-full min-h-0 gap-[10px]']],
            ['views/ops/component/TagTreeCheck.vue', ["'flex h-full min-h-0 flex-col': props.fill", 'bg-transparent!']],
            ['components/tabs/Tabs.vue', ['mf-tabs flex min-h-0 flex-col', 'mf-tabs__empty flex flex-1 items-center justify-center min-h-0']],
            ['layout/navBars/breadcrumb/userNews.vue', ['user-news__header flex items-center justify-between gap-[12px]', 'user-news__item flex cursor-default items-start']],
        ];
        for (const [file, classes] of contracts) {
            const source = stripComments(read(file));
            for (const className of classes) expect(source, `${file} 缺少原子类契约 ${className}`).toContain(className);
        }
        expect(stripComments(read('views/ops/machine/SshTerminalPage.vue'))).not.toMatch(/\.terminal-wrapper\s*\{/);
        expect(stripComments(read('layout/navBars/breadcrumb/userNews.vue'))).not.toMatch(/\.user-news__header\s*\{/);
    });

    it('EP CSS 有 bundle budget 门禁，规模未超限前不盲目按需化', () => {
        const pkg = JSON.parse(readFileSync(join(process.cwd(), 'package.json'), 'utf8'));
        expect(pkg.scripts['check:css-budget']).toBe('node scripts/check-css-budget.mjs');
        const budget = readFileSync(join(process.cwd(), 'scripts/check-css-budget.mjs'), 'utf8');
        expect(budget).toContain('mainGzip: 90_000');
        expect(budget).toContain('totalGzip: 220_000');
        expect(pkg.scripts.build).toContain('node scripts/check-css-budget.mjs');
        expect(budget).toContain("join(DIST, 'index.html')");
        expect(budget).toContain('entryFiles');
        expect(budget).toContain('layerAnchorIndex');
    });

    it('响应式断点只有共享源与容器查询，不再散落魔法像素', () => {
        const breakpoints = read('theme/index.css');
        expect(breakpoints).toContain('共享断点值：640 / 768 / 1024 / 1280 / 1536');
        for (const value of ['640px', '768px', '1024px', '1280px']) {
            expect(breakpoints).toContain(`max-width: ${value}`);
        }
        const offenders = files.filter((file) => file !== join(SRC, 'theme/index.css') && /@media[^{]*(?:max-width|min-width)\s*:\s*\d+px/.test(stripComments(readFileSync(file, 'utf8'))));
        expect(offenders, `仍有裸像素 @media: ${offenders.join(', ')}`).toEqual([]);
        const themeWidths = [...breakpoints.matchAll(/@media[^{]*(?:max-width|min-width)\s*:\s*(\d+)px/g)].map((m) => Number(m[1]));
        expect(themeWidths.length).toBeGreaterThan(0);
        expect(themeWidths.every((value) => [640, 768, 1024, 1280, 1536].includes(value)), `theme 媒体查询出现非法断点: ${themeWidths.join(',')}`).toBe(true);
        expect(read('views/home/Home.vue')).toContain('container-type: inline-size');
        expect(read('views/personal/index.vue')).toContain('container-type: inline-size');
        for (const file of ['views/home/Home.vue', 'views/home/components/HomeHero.vue', 'views/home/components/RecentOpsPanel.vue', 'views/home/components/QuickActions.vue', 'views/personal/index.vue']) {
            expect(read(file), `${file} 应使用容器查询`).toContain('@container');
        }
    });

    it('玻璃材质是 CSS token 单源，store 只写磨砂状态', () => {
        const store = read('store/themeConfig.ts');
        const tokens = read('theme/index.css');
        const mode = tokens;
        expect(store).not.toContain('GLASS_TEXT_KEYS');
        expect(store).not.toContain("set('--el-bg-color'");
        expect(store).not.toContain("set('--bg-menuBar'");
        expect(store).toContain("--glass-frost-alpha");
        expect(tokens).toContain('--glass-el-bg:');
        expect(tokens).toContain('--glass-el-bg-overlay:');
        expect(tokens).toContain('--glass-frost-rgb:');
        expect(mode).toContain('body.glass-mode');
        expect(mode).toContain('html:not(.dark) body.glass-mode');
    });

    it('glass 主题不反向耦合业务 feature，业务适配由 feature 自己的样式加载', () => {
        const glass = read('theme/index.css');
        for (const selector of ['trigger-menu', 'terminal-panes', 'terminal-container', 'monaco-editor', 'ai-assistant', 'chat-panel', 'conv-sidebar']) {
            expect(glass, `glass 主题仍包含业务选择器 ${selector}`).not.toContain(selector);
        }
        expect(read('views/ai/input/triggers/TriggerMenu.vue')).toContain("import './glass.css'");
        expect(read('components/terminal/TerminalPanes.vue')).toContain("import './glass.css'");
        expect(read('components/monaco/MonacoEditor.vue')).toContain("import './glass.css'");
        expect(read('views/ai/components/AiAssistantBody.vue')).toContain("import './glass.css'");
    });

    it('菜单激活色消费运行时 primary，不再硬编码默认蓝', () => {
        const elementCss = read('theme/index.css');
        expect(elementCss).not.toMatch(/color:\s*#409eff\b/i);
        expect(elementCss).toContain('color: var(--el-color-primary)');
    });

    it('primary 按钮、焦点、菜单与标签都消费运行时派生 token', () => {
        const css = read('theme/index.css');
        expect(css).toContain('--app-color-primary-strong:');
        expect(css).toContain('--el-button-bg-color: var(--app-color-primary-strong)');
        expect(css).toContain('--el-input-focus-border-color: var(--app-color-primary-strong)');
        expect(css).toContain('--el-tag-text-color: var(--app-color-primary-strong)');
        expect(css).not.toMatch(/#(?:2f6fbd|2b68ad|1f5ea8|f0f8ff)\b/i);
    });

    it('暗色默认背景变量不得用 important 阻断 store 的运行时配置', () => {
        const css = read('theme/index.css');
        const darkBlock = css.match(/html\.dark\s*\{([^}]*--bg-menuBar:[^}]*)\}/s)?.[1] || '';
        expect(darkBlock).toContain('--bg-menuBar:');
        expect(darkBlock).not.toMatch(/--bg-[\w-]+:[^;]*!important/);
    });

    it('全局禁止局部容器用 calc(100vh - Npx)，全屏 loading 除外', () => {
        const offenders = files.filter((file) => /calc\(\s*100(?:vh|dvh)\s*-/.test(stripComments(readFileSync(file, 'utf8'))));
        expect(offenders, `仍有视口魔法高度: ${offenders.join(', ')}`).toEqual([]);
    });

    it('图标选择器样式只有独立入口一个真源', () => {
        expect(read('theme/index.css')).not.toContain('.icon-selector-popper');
        expect(read('theme/iconSelector.css')).toContain('.icon-selector-popper');
    });

    it('全仓不再使用 @extend（注释除外）', () => {
        const offenders = files.filter((file) => /@extend\s+\./.test(stripComments(readFileSync(file, 'utf8'))));
        expect(offenders, `仍有 @extend: ${offenders.join(', ')}`).toEqual([]);
    });

    it('全仓无 SCSS 文件与 Sass 依赖，样式只走原生 CSS', () => {
        const scssFiles = files.filter((file) => file.endsWith('.scss'));
        expect(scssFiles, `仍有 SCSS 文件: ${scssFiles.join(', ')}`).toEqual([]);
        const pkg = JSON.parse(readFileSync(join(process.cwd(), 'package.json'), 'utf8'));
        expect(pkg.dependencies?.sass).toBeUndefined();
        expect(pkg.devDependencies?.sass).toBeUndefined();
    });

    it('纯 CSS style 块禁止 // 行注释（会让 dev style 模块 500、路由白屏）', () => {
        const offenders: string[] = [];
        for (const file of files.filter((f) => f.endsWith('.vue'))) {
            const source = readFileSync(file, 'utf8');
            for (const m of source.matchAll(/<style\b([^>]*)>([\s\S]*?)<\/style>/g)) {
                if (/\blang\s*=\s*["'](?:scss|sass|less)["']/.test(m[1])) continue;
                if (/^\s*\/\//m.test(m[2])) offenders.push(file);
            }
        }
        expect(offenders, `纯 CSS 里有 // 注释: ${offenders.join(', ')}`).toEqual([]);
    });

    it('全屏终端路由不重复计算视口，普通路由与 drawer 也不再用魔法高度', () => {
        for (const file of ['views/ops/machine/SshTerminalPage.vue', 'views/ops/machine/RdpTerminalPage.vue']) {
            const css = stripComments(read(file));
            expect(css, `${file} 不应出现 100vh`).not.toContain('100vh');
            expect(css, `${file} 应消费父级高度`).toContain('terminal-wrapper h-full min-h-0');
        }
        expect(stripComments(read('views/ops/docker/container/ContainerLog.vue'))).not.toContain('calc(100vh - 200px)');
        expect(stripComments(read('views/agentops/RunDetailDrawer.vue'))).not.toContain('calc(100vh - 210px)');
        for (const file of ['views/ai/integration/SkillEditor.vue', 'views/ops/milvus/components/CollectionsCreate.vue', 'views/ops/tag/TeamList.vue']) {
            const source = stripComments(read(file));
            expect(source, `${file} 不应再用 calc(100vh - Npx)`).not.toMatch(/calc\(\s*100vh\s*-/);
            expect(source, `${file} 应声明 fillBody 契约`).toContain('fill-body');
        }
        expect(read('components/auto-form/AutoFormDrawer.vue')).toContain('auto-form-drawer--fill-body');
    });

    it('填满型弹层必须压过 EP 未分层 body 的 overflow:auto', () => {
        for (const file of [
            'components/auto-form/AutoFormDrawer.vue',
            'components/monaco/MonacoEditorDialog.vue',
            'components/terminal/TerminalDialog.vue',
            'views/agentops/RunDetailDrawer.vue',
            'views/ops/docker/container/ContainerLog.vue',
        ]) {
            const source = stripComments(read(file));
            const bodyClass = source.match(/(?:body-class|:body-class)=([\s\S]*?)>/)?.[1] || '';
            expect(bodyClass, `${file} 的 fill body 必须使用 important utility`).toContain('overflow-hidden!');
            expect(bodyClass, `${file} 不能保留失效的普通 overflow-hidden`).not.toMatch(/overflow-hidden["']/);
        }
    });

    it('语义 z-index 令牌必须同时有声明与消费者，避免再造死 token', () => {
        const tokens = read('theme/index.css');
        const consumers = files.map((file) => readFileSync(file, 'utf8')).join('\n');
        for (const token of ['--z-float', '--z-fullscreen', '--z-floating-panel', '--z-window', '--z-modal-backdrop', '--z-toast', '--z-tooltip']) {
            expect(tokens, `${token} 未声明`).toContain(`${token}:`);
        }
        for (const token of ['--z-float', '--z-fullscreen', '--z-floating-panel', '--z-window', '--z-modal-backdrop', '--z-toast', '--z-tooltip']) {
            expect(consumers, `${token} 没有消费者`).toContain(`var(${token})`);
        }
    });

    it('inline-block 撑满写法必须顶部对齐，否则树展开/折叠会抖动', () => {
        // inline-block 元素进入父容器的行内格式化上下文后，默认 baseline 对齐把「自身最后一行的基线」
        // 当成顶部定位依据；树展开/折叠会改变最后一行，基线随之跳变，整棵树就在容器里上下抖一下
        // （实测折叠 +2px / 展开 0px）。因此凡是 inline-block + min-w-full 的撑满写法，必须显式 align-top。
        const offenders = files
            .filter((file) => file.endsWith('.vue'))
            .filter((file) => {
                const source = stripComments(readFileSync(file, 'utf8'));
                return [...source.matchAll(/class="([^"]*)"/g)].some(
                    (m) => m[1].includes('inline-block') && m[1].includes('min-w-full') && !m[1].includes('align-top')
                );
            });
        expect(offenders, `inline-block 撑满但未顶部对齐: ${offenders.join(', ')}`).toEqual([]);
    });
});

describe('可读色阶与元信息档', () => {
    const theme = stripComments(read('theme/index.css'));
    const files = sourceFiles(SRC);

    /** 按选择器收集块体（matchAll 而非 indexOf：同名选择器在亮/暗两段都会出现，取首个会误判） */
    const declares = (token: string, selector: string) =>
        [...theme.matchAll(new RegExp(`${selector.replace('.', '\\.')}\\s*\\{([\\s\\S]*?)\\n\\}`, 'g'))].some((m) => m[1].includes(`${token}:`));

    it('每个可读档 token 必须明暗成对定义，否则另一套主题沿用不适配的取值', () => {
        for (const token of ['--app-text-meta', '--app-color-primary-readable', '--app-color-success-readable', '--app-color-warning-readable', '--app-color-danger-readable']) {
            expect(declares(token, ':root'), `${token} 缺亮色档`).toBe(true);
            expect(declares(token, 'html.dark'), `${token} 缺暗色档`).toBe(true);
        }
    });

    it('shadcn 的 muted 文字真源指向可读档（EP secondary 在浅底只 3.08:1，全站 46 处 text-muted-foreground 跟着不达 AA）', () => {
        const tailwind = stripComments(read('theme/tailwind.css'));
        expect(tailwind).toMatch(/--muted-foreground:\s*var\(--app-text-meta\)/);
        expect(tailwind).toMatch(/--color-muted-foreground:\s*var\(--muted-foreground\)/);
    });

    it('语义色的可读文字档必须真的被消费，否则只是死 token', () => {
        const tailwind = stripComments(read('theme/tailwind.css'));
        for (const pair of [
            ['--color-success-readable', '--app-color-success-readable'],
            ['--color-warning-readable', '--app-color-warning-readable'],
            ['--color-destructive-readable', '--app-color-danger-readable'],
            ['--color-primary-readable', '--app-color-primary-readable'],
        ]) {
            expect(tailwind, `Tailwind 缺少 ${pair[0]} 档位`).toContain(`${pair[0]}: var(${pair[1]})`);
        }
        // 消费品包括 .ts 注册表（徽章类名表就在 statuses.ts），只扫 .vue/.css 会误判成死 token
        const aiSources = sourceFiles(join(SRC, 'views/ai'), /\.(vue|ts|css)$/)
            .map((file) => readFileSync(file, 'utf8'))
            .join('\n');
        for (const utility of ['text-success-readable', 'text-warning-readable', 'text-destructive-readable', 'text-primary-readable']) {
            expect(aiSources, `${utility} 没有消费者`).toContain(utility);
        }
    });

    it('主色当文字用的表面不再直接取 --el-color-primary（白底 2.78:1）', () => {
        const offenders = [
            'components/markdown/MarkdownView.vue',
            'layout/logo/index.vue',
            'layout/navBars/tagsView/tagsView.vue',
            'views/ai/input/chipTypes.ts',
        ].filter((path) => {
            const source = stripComments(read(path)).replace(/<!--[\s\S]*?-->/g, '');
            // 只判「文字色」本身：background-color / border-color 取主色是合法的实底与描边
            return /(?:^|[\s{;])color:\s*var\(--el-color-primary[,)]/.test(source) || source.includes("text: 'var(--el-color-primary)'");
        });
        expect(offenders, `以下文件仍把主色直接当文字色: ${offenders.join(', ')}`).toEqual([]);
    });
});