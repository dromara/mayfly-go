import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

/**
 * 搜索区共享层（DataTable + SearchForm）的两条观感/可达性守卫。
 *
 * 存在理由：这两处都在全站列表页的共用组件里，改错了会同时波及所有模块，而纯类型检查与
 * 单测都看不出来：
 * ① 折叠态（多数列表页的默认态）下整个搜索表单被高度裁剪层收起，表单里那个唯一的「重置」
 *    根本点不到；工具条只给了输入与搜索圆钮 —— 用户填了条件就没有一键清空的入口。
 * ② label 冒号由伪元素统一追加是既有决策（模板不硬编码冒号，中英文一致），但它带的左边距
 *    会把冒号推离文字、读成「名称 :」，在字段名后头制造一段无意义的空隙。
 */
const read = (name: string) => readFileSync(resolve(__dirname, '..', name), 'utf8');

const dataTable = read('DataTable.vue');
const searchForm = read('SearchForm/index.vue');

/** 取 CSS 里某个选择器的规则块；匹配不到就抛错，避免「没匹配到 → 断言恒真」 */
function cssBlock(selector: string): string {
    const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const block = searchForm.match(new RegExp(`${escaped}\\s*\\{[\\s\\S]*?\\}`));
    if (!block) {
        throw new Error(`未找到 ${selector} 规则块（改名或删除必须同步本守卫）`);
    }
    return block[0];
}

function dataTableCssBlock(selector: string): string {
    const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const block = dataTable.match(new RegExp(`${escaped}\\s*\\{[\\s\\S]*?\\}`));
    if (!block) {
        throw new Error(`未找到 ${selector} 规则块（改名或删除必须同步本守卫）`);
    }
    return block[0];
}

describe('搜索区的重置可达性', () => {
    /** 取工具条里那个重置按钮的开标签（属性顺序无关：按语义拼断言，不让重排属性变成误报） */
    function toolbarResetTag(): string {
        const tags = dataTable.match(/<el-button[\s\S]*?\/>/g) ?? [];
        const hit = tags.find((tag) => /icon="RefreshLeft"/.test(tag));
        if (!hit) {
            throw new Error('工具条没有 icon="RefreshLeft" 的重置按钮：折叠态下唯一的重置仍藏在被高度裁剪的表单里，点不到');
        }
        return hit;
    }

    it('工具条的重置入口在折叠态可见（展开表单时隐去，避免与表单内重置同屏双份）', () => {
        expect(toolbarResetTag()).toMatch(/!isShowSearch/);
    });

    it('工具条重置必须复用表单同一个 reset 方法（另写一套清空逻辑就是第二真源，会与表单态分叉）', () => {
        expect(toolbarResetTag()).toMatch(/@click="reset"/);
    });

    it('重置入口必须有可读名称（aria-label），不靠图标猜', () => {
        expect(toolbarResetTag()).toMatch(/:aria-label="\$t\('common\.reset'\)"/);
    });

    it('工具条纯图标钮只留 aria-label，不挂 el-tooltip / 原生 title（图标自明，双气泡叠着弹观感更差）', () => {
        const start = dataTable.indexOf('<div class="ml-2">');
        const end = dataTable.indexOf('<!-- v-loading');
        expect(start, '工具条按钮区定位失败，判据已失效').toBeGreaterThan(-1);
        expect(end, '工具条按钮区定位失败，判据已失效').toBeGreaterThan(start);
        const toolbar = dataTable.slice(start, end);
        expect(toolbar, '纯图标钮不再套 el-tooltip（hover 会与原生气泡叠双份）').not.toMatch(/<el-tooltip\b/);
        const buttons = toolbar.match(/<el-button\b(?:[^>"']|"[^"]*"|'[^']*')*>/g) ?? [];
        expect(buttons.length, '没扫到工具条圆形钮，判据已失效').toBe(4);
        for (const btn of buttons) {
            expect(btn, `工具条钮不得再挂原生 title：${btn}`).not.toMatch(/\s:title=/);
            expect(btn, `工具条钮必须保留 aria-label 给读屏：${btn}`).toMatch(/\s:aria-label=/);
        }
        // 简易搜索条的字段触发器同为 hover 文案：只留 aria-label
        const fieldTrigger = dataTable.match(/<span[\s\S]*?class="simple-search-field"[\s\S]*?>/)?.[0] ?? '';
        expect(fieldTrigger, '简易搜索条字段触发器定位失败').toContain('simple-search-field');
        expect(fieldTrigger).not.toMatch(/\s:title=/);
        expect(fieldTrigger).toMatch(/\s:aria-label=/);
    });
});

describe('简易搜索条触发器的 ghost 按钮语汇', () => {
    it('字段选择器是按钮语义：不套输入框边框、无默认底色', () => {
        const block = dataTableCssBlock('.simple-search-field');
        expect(block, 'dropdown 触发器应按按钮而非输入建模，套输入边框会与右侧输入框语义混淆').not.toMatch(/border:\s*1px/);
        expect(block).not.toMatch(/background-color:\s*var/);
    });

    it('宽度贴合内容，不用固定最小宽度在短字段名后拖出空白', () => {
        const block = dataTableCssBlock('.simple-search-field');
        expect(block).not.toMatch(/min-width/);
    });

    it('字重 500 + 紧凑小箭头，文字与箭头紧挨不拆两端', () => {
        const block = dataTableCssBlock('.simple-search-field');
        expect(block).toMatch(/font-weight:\s*500/);
        expect(block).toMatch(/gap:\s*4px/);
        expect(block, 'space-between 会把文字与箭头拆到两端，中间空出一条空白带').not.toMatch(/justify-content:\s*space-between/);
    });

    it('hover/展开只叠浅底，不得把字段名染成主色（蓝色标签会抢过表格里的操作链接）', () => {
        const block = dataTableCssBlock('.simple-search-field.is-open');
        expect(block).toMatch(/background-color:\s*var\(--el-fill-color-light\)/);
        expect(block).not.toMatch(/color:\s*var\(--el-color-primary/);
    });

    it('单项静态 label 是纯标签：无内边距、无 hover 底', () => {
        const block = dataTableCssBlock('.simple-search-field.is-static');
        expect(block).toMatch(/padding:\s*0/);
        const hover = dataTableCssBlock('.simple-search-field.is-static:hover');
        expect(hover).toMatch(/background:\s*none/);
    });

    it('树选择器顶对齐，消除 select 基线对齐多出的约 1.4px 高度', () => {
        const block = dataTableCssBlock('.simple-search-bar :deep(.el-select)');
        expect(block).toMatch(/vertical-align:\s*top/);
    });
});

describe('搜索表单 label 冒号的排版', () => {
    it('冒号仍由伪元素统一追加（模板不硬编码冒号），但不再带左边距', () => {
        // 第四轮起样式收进 scoped + @layer components，选择器带 .search-form 前缀与 :deep 穿透
        const block = cssBlock('.search-form :deep(.el-form-item__label::after)');
        expect(block).toMatch(/content:\s*['"]:['"]/);
        expect(block, '冒号前的额外间距会把它推离文字，读成「名称 :」').not.toMatch(/margin-left|padding-left/);
    });

    it('模板里没有第二处硬编码冒号（否则两个真源，语言切换时不一致）', () => {
        expect(searchForm).not.toMatch(/<span>\s*\{\{[^}]*\}\}\s*[:：]/);
    });
});