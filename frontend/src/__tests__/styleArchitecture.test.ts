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
const ROOT = process.cwd();
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');
const readRoot = (path: string) => readFileSync(join(ROOT, path), 'utf8');

/**
 * 平台大量部署在内网/离线环境，任何指向公网的资源都是首屏白等到连接超时的来源（入口 CSS 曾
 * `@import` Google Fonts 的 Geist，而该字体系零消费）。下面两个 helper 是「会不会发请求」的判据，
 * 与 docs/frontend/style.md 的内网约束、scripts/check-css-budget.mjs 的产物门禁同一口径。
 */
const refHost = (ref: string) => ref.replace(/^(?:https?:)?\/\//i, '').split(/[/?#]/)[0].toLowerCase();
// XML/SVG 命名空间只是标识符，浏览器不会去取，白名单只放这类常量主机。
const NAMESPACE_HOSTS = /^(?:[\w.-]+\.)?w3\.org|purl\.org|schemas\.[\w.-]+$/;

function externalRefs(content: string) {
    const refs: string[] = [];
    for (const match of content.matchAll(/url\(\s*["']?([^"')]+)/gi)) refs.push(match[1]);
    for (const match of content.matchAll(/@import\s+(?:url\(\s*)?["']([^"']+)["']/gi)) refs.push(match[1]);
    return [...new Set(refs)].filter((ref) => /^(?:https?:)?\/\//i.test(ref) && !NAMESPACE_HOSTS.test(refHost(ref)));
}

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
        // 自闭合 app-config 占位若在 head 前，解析器会把 head 内容（含锚点）吞进 body，dev 下锚点失效
        const appConfigIndex = html.indexOf('<app-config');
        expect(appConfigIndex, 'index.html 必须保留后端注入占位').toBeGreaterThanOrEqual(0);
        expect(appConfigIndex, 'app-config 占位必须在 body 内（head 前会吞掉层序锚点）').toBeGreaterThan(html.indexOf('<body>'));
    });

    it('EP 与主题默认规则同处 components 层，utility 覆盖不再依赖 !', () => {
        const el = read('theme/element-layer.css');
        expect(el).toContain("@import 'element-plus/dist/index.css' layer(components);");
        expect(el).toContain("@import 'element-plus/theme-chalk/dark/css-vars.css' layer(components);");
        // 本文件是全站首个含层 stylesheet：不自带顺序声明时 components 抢首建序，base 反压归零边框/内边距
        const elOrder = el.indexOf('@layer theme, base, components, utilities;');
        expect(elOrder, 'element-layer.css 必须自带完整层序声明').toBeGreaterThanOrEqual(0);
        expect(elOrder, '层序声明必须先于 EP @import').toBeLessThan(el.indexOf('@import'));
        const main = read('main.ts');
        expect(main).toContain("import '@/theme/element-layer.css';");
        expect(main, '裸 EP import 无法声明 layer，必须走 element-layer.css').not.toContain("import 'element-plus/dist/index.css';");
        const theme = read('theme/index.css');
        // 布局与 EP 覆盖规则入层；纯 token 块保持未分层（首屏兜底/玻璃映射不受层序反压）
        expect(theme).toMatch(/@layer components \{\s*html,\s*body,\s*#app \{/);
        expect(theme).toMatch(/^:root \{/m);
        expect(theme).toMatch(/^body\.glass-mode \{\n\s+--bg-main-color:/m);
        expect(read('theme/common/ops-toolbar.css')).toMatch(/^@layer components \{/);
    });

    it('ER 图配色与呼吸曲线走单源 token，不再散落字面量', () => {
        expect(stripComments(read('views/ops/db/table-editor/ErDiagram.vue'))).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
        expect(read('theme/index.css')).toContain('--ease-pulse:');
        for (const file of sourceFiles(SRC)) {
            expect(stripComments(readFileSync(file, 'utf8')), `${file} 残留 ease-in-out 字面量`).not.toContain('ease-in-out');
        }
    });

    it('theme 过渡不用 all 与裸 ease：收窄到实际变化属性，缓动走单源 token', () => {
        const theme = stripComments(read('theme/index.css'));
        expect(theme, 'transition:all 会连带布局属性产生意外动画').not.toMatch(/transition:\s*all\b/);
        // 菜单 hover 有 translateX(2px) 滑入：过渡列表漏 transform 会让滑入变瞬跳（观感回归）
        expect(theme, '菜单过渡列表须含 transform，否则 hover 滑入瞬跳').toMatch(
            /\.el-menu-item,\s*\.el-sub-menu__title \{[^}]*transform 0\.2s var\(--ease-out-quart\)/
        );
        expect(theme, '裸 ease 关键字绕过缓动单源').not.toMatch(/\d(?:m?s)\s+ease\b/);
    });

    it('首页悬浮资源卡 chrome 单源在 Base.vue components 层，所有卡片不得重复类串', () => {
        const base = read('views/home/resources/Base.vue');
        expect(base).toMatch(/@layer components \{[\s\S]*\.resource-item-card/);
        // 卡片清单按目录取（通用默认项在 Base，类型专属增强卡同目录共存）：手写名单会在增删卡片时静默失真
        const cards = readdirSync(join(SRC, 'views/home/resources'))
            .filter((name) => name.endsWith('.vue'))
            .map((name) => name.replace(/\.vue$/, ''));
        expect(cards.length, '未扫到任何首页卡片，扫描目录或后缀可能已失配（判据空转）').toBeGreaterThan(0);
        for (const name of cards) {
            const src = read(`views/home/resources/${name}.vue`);
            expect(src, `${name} 不得内联 chrome 类串`).not.toContain('hover:shadow-[0_2px_8px');
            if (!src.includes('class="resource-item-card"')) {
                // 不自定义悬浮项的增强卡（如 Database 只换图标）委托 Base 默认渲染，chrome 单源仍只在 Base；
                // 若绕开单源类又自带 #item 模板，说明又造了一份卡片 chrome
                expect(src, `${name} 未消费单源类时必须委托 Base 默认渲染`).toMatch(/<Base\b/);
                expect(src, `${name} 不得绕过单源类自定义 #item`).not.toContain('<template #item');
            }
        }
    });

    it('不得残留零编译的死类与零消费字体 token（cn-* 前缀类在本项目无 prefix 配置，从未编译出规则）', () => {
        for (const file of sourceFiles(SRC)) {
            const src = readFileSync(file, 'utf8');
            for (const dead of ['cn-font-heading', 'cn-menu-translucent', 'cn-rtl-flip']) {
                expect(src, `${file} 残留死类 ${dead}`).not.toContain(dead);
            }
        }
        expect(read('theme/tailwind.css'), '--font-heading 零消费').not.toContain('--font-heading');
    });

    it('数据网格文字不得消费 info-light-3（压白底 2.1:1 / 暗底 2.9:1 不达 AA）；类型下标钉 8px + info-light-3 浅灰观感例外', () => {
        // 类型下标钉 8px + info-light-3 浅灰观感例外：勿按对比度计算值加深/放大
        expect(read('views/ops/db/data-grid/DbTableDataHeader.vue'), '类型下标须保持 8px 上标（勿自行放大）').toContain('text-[8px]!');
        const data = stripComments(read('views/ops/db/data-grid/DbTableData.vue'));
        expect(data, '类型下标须保持 info-light-3 浅灰字色（勿自行加深）').toContain(
            '.db-table-data .column-type {\n  color: var(--el-color-info-light-3);',
        );
        expect(data.match(/info-light-3/g) ?? [], 'info-light-3 仅允许 .column-type 观感例外一处').toHaveLength(1);
        // NULL 占位符钉 info-light-5 浅灰：占位须与真实值一眼可辨，同色会被误读成 "NULL" 字符串数据；
        // 网格与行详情两处同口径
        expect(data, '网格 NULL 占位须保持 info-light-5 浅灰（勿改回 meta/常规字色）').toContain('class="text-(--el-color-info-light-5)"');
        expect(
            stripComments(read('views/ops/db/data-grid/DbTableRowDetail.vue')),
            '行详情 NULL 占位须保持 info-light-5 浅灰（勿改回 meta/常规字色）',
        ).toContain('.row-detail__null {\n  color: var(--el-color-info-light-5);\n}');
        for (const f of ['views/ops/db/data-grid/DbTableDataHeader.vue', 'views/ops/db/data-grid/DbTableDataOp.vue']) {
            expect(stripComments(read(f)), `${f} 残留 info-light-3 文字色`).not.toContain('info-light-3');
        }
        const fi = stripComments(read('components/file/FileInfo.vue'));
        expect(fi, 'FileInfo 不得硬编码灰字').not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
        expect(fi, '文件大小后缀属 meta 文字，须走 xs 档（12px，不低于可读下限）').toContain('font-size: var(--font-size-xs)');
        // 列备注是表头的辅助行，钉 2xs（10px）微型档：xs 与数据行同为 12px，用户观感反馈「跟列名抢层次」
        const header = stripComments(read('views/ops/db/data-grid/DbTableDataHeader.vue'));
        expect(header, '列备注须走 text-2xs 微型档（勿自行提回 xs）').toContain('header-column-comment text-2xs el-text is-truncated');
        expect(data, '列备注行盒须锚 14px，否则表头会把备注下半截切掉').toMatch(/\.header-column-comment \{[^}]*line-height: 14px;/);
        // 两行表头的行间距：列名行沿用单行的 30px 会让两行之间空 9px、备注顶死在表头底边
        expect(header, '两行表头须按 showColumnComment 挂 header-stacked 收行高').toContain(`'header-stacked': showColumnComment`);
        expect(data, '两行表头的列名行须收到 22px').toMatch(/\.header-stacked \.header-column-title \{[^}]*height: 22px;/);
        expect(data, '两行表头总高须收到 44px（单行表头保持 30px）').toContain('showColumnComment ? 44 : 30');
    });

    it('内网可部署：样式源码不得引用任何外部资源（Geist 曾以 @import 阻塞首屏且零消费）', () => {
        for (const file of sourceFiles(SRC)) {
            const refs = externalRefs(stripComments(readFileSync(file, 'utf8')));
            expect(refs, `${file} 引用外部资源: ${refs.join(', ')}`).toEqual([]);
        }
    });

    it('内网可部署：@font-face 只能指向仓库内字体或 data URI，字体需求走 assets/font 自托管', () => {
        for (const file of sourceFiles(SRC)) {
            for (const block of stripComments(readFileSync(file, 'utf8')).matchAll(/@font-face\s*\{[^}]*\}/g)) {
                for (const url of block[0].matchAll(/url\(\s*["']?([^"')]+)/gi)) {
                    expect(url[1], `${file} 的 @font-face 指向 ${url[1]}`).not.toMatch(/^(?:https?:)?\/\//i);
                }
            }
        }
    });

    it('内网可部署：index.html 的 link/script 必须同源，字体与图标一律本地打包', () => {
        const html = readRoot('index.html').replace(/<!--[\s\S]*?-->/g, '');
        const refs = [...html.matchAll(/<(?:link|script)\b[^>]*?\b(?:href|src)=["']([^"']+)["']/gi)]
            .map((match) => match[1])
            .filter((ref) => /^(?:https?:)?\/\//i.test(ref) && !NAMESPACE_HOSTS.test(refHost(ref)));
        expect(refs, `index.html 外链: ${refs.join(', ')}`).toEqual([]);
    });

    it('内网可部署：不得引入运行时需联网拉取的字体系依赖', () => {
        const deps = Object.keys(JSON.parse(readRoot('package.json')).dependencies ?? {});
        const offenders = deps.filter((name) => /fontsource|typeface|^geist$|@next\/font/i.test(name));
        expect(offenders, `存在外部字体系依赖: ${offenders.join(', ')}`).toEqual([]);
    });

    it('虚拟表格空态走 #empty 覆盖层插槽：行内 el-empty 会被固定行高裁切到不可见', () => {
        const vt = stripComments(read('components/virtual-table/VirtualTable.vue'));
        expect(vt, '空态覆盖层缺失').toContain('virtual-table__empty');
        // 两条分支各自闭合：有列时注入占位行 + 自有覆盖层（两处同源）；零列时不注入，而是把 #empty 透传给
        // 引擎自带的定位块——不透传就会漏给组件库默认空态（160px 大图 + 组件库文案，不受宿主 emptyText 控制）；
        // 零列时表头高度还得归 0，否则顶部多出一条不含任何内容的空行带
        expect(vt, '空态判据须与占位行同源').toContain('props.data.length === 0 && props.columns.length > 0');
        expect(vt, '#empty 必须透传给引擎（零列分支的唯一空态出口）').toContain('#empty');
        expect(vt, '零列时表头高度须归 0').toContain('props.columns.length ? (props.headerHeight ?? 30) : 0');
        expect(vt, '空态不得拦截表格交互').toContain('pointer-events: none');
        for (const f of ['views/ops/db/data-grid/DbTableData.vue', 'views/ops/es/component/EsIndexData.vue']) {
            const src = stripComments(read(f));
            expect(src, `${f} 须提供 #empty 插槽`).toContain('<template #empty>');
            expect(src, `${f} 占位行不得内联空态`).toMatch(/__vt_empty_spacer__" class="table-data-cell"><\/div>/);
        }
    });

    it('字号 utility 只能别名到 --font-size-* 像素档：根字号 14px 会把 rem 型 utility 整体缩水 12.5%', () => {
        const theme = read('theme/tailwind.css');
        const tokens = read('theme/index.css');
        // 真机实测：未锚定前 text-xs 渲染 10.5px、text-sm 渲染 12.25px（数据列与说明文字低于可读下限）
        for (const tier of ['2xs', 'xs', 'sm', 'base', 'lg', 'xl', 'dense', '2xl', '3xl', '4xl']) {
            expect(theme, `text-${tier} 必须别名到像素档真源，不得在 tailwind.css 另写一份像素值`).toMatch(
                new RegExp(`--text-${tier}:\\s*var\\(--font-size-${tier}\\)\\s*;`)
            );
        }
        expect(tokens).toMatch(/--font-size-xs:\s*12px\s*;/);
        expect(tokens).toMatch(/--font-size-sm:\s*13px\s*;/);
        // 行高同批锚定，否则 rem 行高会被同一根字号再缩一次
        expect(theme).toMatch(/--text-xs--line-height:\s*16px\s*;/);
        expect(theme).toMatch(/--text-sm--line-height:\s*20px\s*;/);
    });

    it('本轮布局与间距原语优先使用 Tailwind 原子类', () => {
        const contracts: Array<[string, string[]]> = [
            ['views/ops/machine/SshTerminalPage.vue', ['terminal-wrapper h-full min-h-0']],
            ['views/ops/machine/RdpTerminalPage.vue', ['terminal-wrapper h-full min-h-0']],
            ['components/auto-form/AutoFormDrawer.vue', ['auto-form-drawer__form w-full', 'flex justify-end gap-[10px]']],
            ['components/monaco/MonacoEditorDialog.vue', ['text-xs font-semibold', 'flex justify-end gap-[10px] py-[10px]']],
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
            'components/monaco/MonacoEditorDialog.vue',
            'views/agentops/RunDetailDrawer.vue',
            'views/ops/docker/container/ContainerLog.vue',
        ]) {
            const source = stripComments(read(file));
            const bodyClass = source.match(/(?:body-class|:body-class)=([\s\S]*?)>/)?.[1] || '';
            expect(bodyClass, `${file} 的 fill body 必须使用 important utility`).toContain('overflow-hidden!');
            expect(bodyClass, `${file} 不能保留失效的普通 overflow-hidden`).not.toMatch(/overflow-hidden["']/);
        }
    });

    // 填满型抽屉（fillBody）不能两轴都裁：fill 项有下限高度，字段多或视口矮时内容必然顶出箱体，
    // 两轴 hidden 会把下沿剪掉且滑不出来；但横向仍必须裁（栅格负边距会顶出横向滚动条）
    it('填满型抽屉横向裁掉、纵向可滚', () => {
        const source = stripComments(read('components/auto-form/AutoFormDrawer.vue'));
        const bodyClass = source.match(/:body-class=([\s\S]*?)>/)?.[1] || '';
        expect(bodyClass).toContain('overflow-x-hidden!');
        expect(bodyClass).toContain('overflow-y-auto!');
        // 只声明一个轴会留着 EP body 默认的另一个轴（未分层规则比普通 utility 优先）
        expect(bodyClass).not.toMatch(/overflow-hidden["' ]/);
    });

    it('语义 z-index 令牌必须同时有声明与消费者，避免再造死 token', () => {
        const tokens = read('theme/index.css');
        const consumers = files.map((file) => readFileSync(file, 'utf8')).join('\n');
        for (const token of ['--z-float', '--z-fullscreen', '--z-floating-panel', '--z-window', '--z-modal-backdrop', '--z-toast', '--z-tooltip', '--z-progress', '--z-loading']) {
            expect(tokens, `${token} 未声明`).toContain(`${token}:`);
        }
        for (const token of ['--z-float', '--z-fullscreen', '--z-floating-panel', '--z-window', '--z-modal-backdrop', '--z-toast', '--z-tooltip', '--z-progress', '--z-loading']) {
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

describe('第三轮治理守卫：作用域 / 单源 / 字号 token / 弹层覆盖', () => {
    it('非 scoped 样式块内禁止 :deep()：非 scoped 块不做 :deep 转换，整条规则会被浏览器丢弃', () => {
        for (const file of sourceFiles(SRC, /\.vue$/)) {
            const src = readFileSync(file, 'utf8');
            const blocks = src.match(/<style(?![^>]*scoped)[^>]*>[\s\S]*?<\/style>/g) || [];
            for (const block of blocks) {
                expect(stripComments(block), `${file} 非 scoped 块内出现 :deep()`).not.toContain(':deep(');
            }
        }
    });

    it('字号走 --font-size-* token：裸 font-size 像素/pt/rem 与任意值字号类零残留（8px 上标观感例外除外）', () => {
        for (const file of sourceFiles(SRC)) {
            let src = stripComments(readFileSync(file, 'utf8'));
            if (file.endsWith('DbTableDataHeader.vue')) {
                expect(src, '8px 上标观感例外写法丢失').toContain('text-[8px]!');
                src = src.split('text-[8px]!').join('');
            }
            expect(src, `${file} 残留裸 font-size 像素值`).not.toMatch(/(?<!-)font-size:\s*\d+(\.\d+)?(px|pt|rem)/);
            expect(src, `${file} 残留任意值字号类`).not.toMatch(/text-\[\d+(\.\d+)?(px|pt|rem)\]/);
        }
        // 微型标注档（观感例外）单源：token 定义 + 别名 + 消费点双向钉死，防丢失或上提 xs
        expect(read('theme/index.css')).toContain('--font-size-2xs: 10px;');
        expect(read('theme/tailwind.css')).toContain('--text-2xs: var(--font-size-2xs);');
        expect(read('views/ops/resource/tree/TreeNodeRow.vue').match(/text-2xs text-gray-400/g)).toHaveLength(2);
        expect(read('views/ops/resource/tree/TreeFindBar.vue').match(/font-size: var\(--font-size-2xs\)/g)).toHaveLength(2);
        expect(read('views/ops/resource/op/TreeTypeFilter.vue')).toContain('text-2xs ml-0.5');
        // 上传通知卡片的辅助指标同属微型标注：xs 档与文件名同为正文档，三项并排会被挤成「总大/小」断字换行
        const fileUploadNotice = read('components/system-message/machine/MachineFileUploadProgress.vue');
        expect(fileUploadNotice, '上传通知辅助指标须留 2xs 微型档（勿上提 xs）').toContain('gap-x-3 gap-y-1 text-2xs');
        expect(fileUploadNotice.match(/shrink-0 whitespace-nowrap/g) ?? [], '三项辅助指标须整组禁断字换行').toHaveLength(3);
        expect(fileUploadNotice, '辅助指标数值不得用 semibold 抢正文层次').not.toContain('font-mono font-semibold');
        const folderUploadNotice = read('components/system-message/machine/MachineFolderUploadProgress.vue');
        expect(folderUploadNotice.match(/text-2xs whitespace-nowrap/g) ?? [], '文件列表的体积/速率/百分比须留 2xs 微型档').toHaveLength(3);
        expect(read('theme/index.css')).toContain('--font-size-xs: 12px;');
        expect(read('theme/index.css')).toContain('--font-size-dense: 20px;');
        expect(read('theme/tailwind.css')).toContain('--text-xs: var(--font-size-xs);');
    });

    it('右下角两颗悬浮球同径 40px，通知面板锚点随球高保持 10px 间隙', () => {
        const notif = stripComments(read('components/system-message/GlobalNotificationFab.vue'));
        const ai = stripComments(read('views/ai/AiAssistantFab.vue'));
        // 两颗球常驻右下角同一区域，直径不一致会被看成漏改；图标统一 14px（全站标准档）
        expect(notif, '通知悬浮球须与 AI 助手球同径').toContain('w-[40px] h-[40px]');
        expect(notif, '通知球图标走 SvgIcon 固定尺寸，不再叠无效 text-xl').not.toMatch(/w-\[40px\] h-\[40px\][^"]*text-xl/);
        expect(ai, 'AI 助手球须与通知悬浮球同径').toMatch(/width: 40px;\s*height: 40px;/);
        expect(ai, '两颗球图标统一 14px').toContain('SparklesIcon class="size-4"');
        // 面板底边 = 球顶 + 10px：球径变了必须同步改，否则面板会压到球上
        expect(notif, '面板与球的 10px 间隙须随球径同步').toContain('absolute bottom-[50px]');
    });

    it('组件容器语汇单源在 theme/common/component-container.css，消费者不得再复制布局规则', () => {
        const single = read('theme/common/component-container.css');
        expect(single).toMatch(/@layer components \{[\s\S]*\.component-container \{/);
        for (const f of [
            'views/ops/milvus/components/Users',
            'views/ops/milvus/components/Roles',
            'views/ops/milvus/components/Databases',
            'views/ops/milvus/components/PrivilegeGroups',
            'views/ops/milvus/components/ResourceGroups',
            'views/ops/milvus/components/Partitions',
            'views/ops/milvus/components/Collections',
            'views/ops/docker/container/ContainerList',
            'views/ops/docker/image/ImageList',
            'views/ai/integration/PluginManagement',
        ]) {
            const src = stripComments(read(`${f}.vue`));
            expect(src, `${f} 不得再定义 .component-container 自身的布局规则`).not.toMatch(/\.component-container\s*\{/);
            expect(src, `${f} 须消费单源类`).toContain('component-container');
        }
    });

    it('菜单色走 --app-menu-* token（明暗成对），不得再出现硬编码菜单色', () => {
        const theme = stripComments(read('theme/index.css'));
        for (const token of ['--app-menu-text', '--app-menu-surface', '--app-menu-hover-bg']) {
            const hits = theme.match(new RegExp(`${token}:`, 'g')) || [];
            expect(hits.length, `${token} 必须在亮色与暗色各声明一次`).toBe(2);
        }
        expect(theme, '菜单文字色不得再硬编码').not.toMatch(/color:\s*#(5a5a5a|b2b2b2)\b/);
        expect(theme, '菜单表面/悬浮底色不得再硬编码').not.toMatch(/background(-color)?:\s*#(fafafa|1f1f1f|2c2c2c)\b/);
    });

    it('不得再出现未限定前缀的全局 .el-dialog__body 覆盖（曾泄漏成全站弹窗内边距）', () => {
        for (const file of sourceFiles(SRC)) {
            const src = stripComments(readFileSync(file, 'utf8'));
            const hits = src.match(/^[^\n{]*\.el-dialog__body\s*\{/gm) || [];
            for (const hit of hits) {
                expect(hit, `${file} 出现未限定前缀的 .el-dialog__body 覆盖`).toMatch(/\.[a-z][\w-]*\s+\.el-dialog__body/);
            }
        }
    });

    it('全局（非 scoped）样式块不得用裸 .el-* 单类起手：跨组件泄漏面必须带自有类前缀', () => {
        const offenders: string[] = [];
        for (const file of sourceFiles(SRC, /\.vue$/)) {
            const src = readFileSync(file, 'utf8');
            for (const block of src.match(/<style(?![^>]*scoped)[^>]*>[\s\S]*?<\/style>/g) || []) {
                for (const m of stripComments(block).matchAll(/([^{}@]+)\{([^{}]*)\}/g)) {
                    for (const raw of m[1].split(',')) {
                        // 首段是「单个 .el-* 类」= 全站泄漏面；复合类（.el-row.tag-path-line）与自有类前缀都算已限定
                        const head = raw
                            .replace(/::?[a-z-]+(\([^)]*\))?/g, '')
                            .split(/[\s>+~]+/)
                            .map((x) => x.trim())
                            .filter(Boolean)[0];
                        if (head && /^\.el-[\w-]+$/.test(head)) offenders.push(`${file} :: ${raw.trim()}`);
                    }
                }
            }
        }
        expect(offenders, `以下全局选择器缺少自有类前缀，会泄漏到其它页面: ${offenders.join(', ')}`).toEqual([]);
    });

    it('z-index 只认 --z-* 语义标尺，不得再写三位以上裸数字（局部小值 0/1/-1 属层叠局部，允许）', () => {
        const offenders: string[] = [];
        for (const file of sourceFiles(SRC, /\.(vue|css|ts|tsx)$/)) {
            const src = stripComments(readFileSync(file, 'utf8'));
            for (const m of src.matchAll(/z-?[Ii]ndex[:=]\s*["']?(-?\d{3,})/g)) {
                offenders.push(`${file} :: z-index ${m[1]}`);
            }
        }
        expect(offenders, `z-index 魔法值须收进 theme 的 --z-* 语义标尺: ${offenders.join(', ')}`).toEqual([]);
    });
});

describe('分页架构守卫：全局统一分页组件是唯一来源', () => {
    it('views 与 data-table 不得手写 el-pagination：布局/sizes/默认每页条数必须走 components/pagination', () => {
        const files = [...sourceFiles(join(SRC, 'views'), /\.vue$/), ...sourceFiles(join(SRC, 'components/data-table'), /\.vue$/)];
        const offenders = files.filter((file) => /<el-pagination\b/.test(stripComments(readFileSync(file, 'utf8'))));
        expect(
            offenders,
            `以下文件直接使用 el-pagination，请改用 components/pagination/index.vue（统一分页唯一来源）: ${offenders.join(', ')}`,
        ).toEqual([]);
    });

    it('统一分页组件必须带 sizes 布局并吃全局默认每页条数', () => {
        const src = read('components/pagination/index.vue');
        // 曾因漏掉 sizes 导致同一系统内「每页条数可调」只在部分页面成立
        expect(src).toContain('prev, pager, next, total, sizes');
        expect(read('components/pagination/size.ts')).toContain('defaultListPageSize');
    });
});

describe('工具链校准守卫：IntelliSense 根字号与测试全局注册', () => {
    it('tailwindCSS.rootFontSize 与 --font-size-base 同源，否则 canonical 建议按 16px 误报', () => {
        // 根字号 14px 下 rem 档运行时 ×0.875（gap-2=7px）；IntelliSense 默认 16px 会把
        // gap-[8px] 等精确任意值误报为可 canonical 化，校准键必须跟随主题真源
        const base = read('theme/index.css').match(/--font-size-base:\s*(\d+)px/)?.[1];
        expect(base, 'theme/index.css 应声明 --font-size-base').toBeTruthy();
        // 工作区根 settings.json 带 // 注释（JSONC），先剥整行注释再解析
        const settings = JSON.parse(readRoot('../.vscode/settings.json').replace(/^\s*\/\/.*$/gm, ''));
        expect(String(settings['tailwindCSS.rootFontSize'])).toBe(base);
    });

    it('vitest 全局注册镜像不得静默摘除（未解析组件/指令警告会回潮）', () => {
        expect(readRoot('vitest.config.ts')).toContain("setupFiles: ['./src/__tests__/setupGlobals.ts']");
    });
});