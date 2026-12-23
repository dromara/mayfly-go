import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fieldFilterOptions } from '../../model/schema';
import type { ResourceSchemaField } from '../../types';

/**
 * 自定义属性筛选条的取值契约。
 *
 * 起因（真机抓到）：枚举属性 `owner_team` 的筛选值是裸输入框，用户必须知道内部值 `ops`
 * 而不是显示名「运维」才能筛；而编辑表单里同一属性是下拉。两处形态分叉的根因是筛选条
 * 没有复用 schema 的选项声明。这里把「有 options 就是下拉」钉死。
 */
const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');
// 列/搜索项声明已抽到 composable：源码守卫按「页面 + composable」整体扫描
const list = `${read('views/ops/resource/manage/ResourceListPage.vue')}\n${read('views/ops/resource/manage/useResourceListColumns.ts')}`;
const t = (k: string) => `T:${k}`;

describe('属性筛选条取值', () => {
    it('fieldFilterOptions：有选项返回「值 + 显示名」，无选项返回空数组', () => {
        const enumField = { options: [{ value: 'dev', label: '研发' }, { value: 'ops', label: '运维' }] } as ResourceSchemaField;
        expect(fieldFilterOptions(enumField, t)).toEqual([
            { value: 'dev', label: 'T:研发' },
            { value: 'ops', label: 'T:运维' },
        ]);
        expect(fieldFilterOptions({ } as ResourceSchemaField, t)).toEqual([]);
        expect(fieldFilterOptions(undefined, t)).toEqual([]);
    });

    // 显示名口径必须与列表单元格（formatFieldValue）一致：逐项 raw 优先，其次字段级 rawLabel
    it('raw 选项不翻译；字段级 rawLabel 时全部不翻译', () => {
        const withRaw = { options: [{ value: 'a', label: 'common.yes', raw: true }, { value: 'b', label: 'db.x' }] } as ResourceSchemaField;
        expect(fieldFilterOptions(withRaw, t).map((o) => o.label)).toEqual(['common.yes', 'T:db.x']);
        const rawField = { rawLabel: true, options: [{ value: 'a', label: 'k1' }] } as ResourceSchemaField;
        expect(fieldFilterOptions(rawField, t)).toEqual([{ value: 'a', label: 'k1' }]);
    });

    it('筛选条：有候选显下拉、无候选显输入框，且两者都常驻只切显示（同源 attrFilterOptions）', () => {
        const slot = list.match(/<template #attrFilter>[\s\S]*?<\/template>/)?.[0] ?? '';
        expect(slot, '筛选条插槽没扫到，判据已失效').not.toBe('');
        expect(slot).toMatch(/<el-select[\s\S]{0,200}v-show="attrFilterOptions\.length"/);
        expect(slot).toMatch(/<el-input[\s\S]{0,200}v-show="!attrFilterOptions\.length"/);
        // 不得用 v-if 替换：切属性字段时值控件会被销毁重建，实测就是「搜索项闪一下」
        expect(slot, '值控件不得用 v-if/v-else 整体替换').not.toMatch(/v-if="attrFilterOptions\.length"/);
        expect(slot).not.toMatch(/<el-input[\s\S]{0,80}v-else/);
        expect(list).toMatch(/const attrFilterOptions = computed\(\(\) => \{[\s\S]*?fieldFilterOptions\(field\?\.field, t\)/);
    });

    // 撤销筛选必须立刻反映到列表：否则条件已清空而视图还停在上一轮结果，看起来像还在生效
    it('清空属性字段时同时清值并立即重查', () => {
        const fn = list.match(/const onAttrKeyChange = \(\) => \{[\s\S]*?\n\};/)?.[0] ?? '';
        expect(fn, '没扫到 onAttrKeyChange，判据已失效').not.toBe('');
        expect(fn).toMatch(/if \(query\.attrKey\) \{[\s\S]{0,120}return;/);
        expect(fn).toMatch(/query\.attrValue = '';/);
        expect(fn).toMatch(/onSearch\(\);/);
    });

    // 类型是视图轴：入口只能在切换条一处，回到搜索下拉就成了「两处都能选、状态还不同步」
    it('类型不再作为搜索项（避免与切换条双真源，也不残留旧选项死代码）', () => {
        expect(list).not.toMatch(/SearchItem\.select\(\s*'type'/);
        expect(list).toMatch(/<TypeTabs/);
        expect(list, '删类型下拉后残留的 typeOptions 应清掉').not.toMatch(/typeOptions/);
    });

    // 属性筛选是「字段 + 值」成对控件：只占 1 列时两个下拉被压到各 ~90px，中文属性名显示成「归…」
    it('属性筛选占 2 列、搜索区列数足够且两控件平分列宽', () => {
        expect(list).toMatch(/SearchItem\.slot\('attrFilter', 'resource\.attrFilterKey', 'attrFilter'\)\.withSpan\(2\)/);
                // 关键字 1 + 子类型 1 + 属性筛选 2 + 搜索按钮 1 = 5 列：列再多「搜索/重置」那一格放不下（按钮组 ~180px），列少了宽屏输入框被拉到几百 px
        const col = list.match(/const searchCol = (\{[^}]+\});/)?.[1] ?? '';
        expect(col, '没扫到 searchCol 声明，判据已失效').not.toBe('');
        expect(col).toMatch(/lg:\s*5/);
        // 轨道随视口等分，必须同时限定表单与控件宽度，否则宽屏输入框会被拉到几百 px
        expect(list).toMatch(/\.search-form \.el-form \{[\s\S]{0,60}max-width: 1680px/);
        expect(list).toMatch(/\.el-form-item__content > \.el-select \{[\s\S]{0,60}max-width: 260px/);
        const tag = list.match(/<data-table[\s\S]*?>/)?.[0] ?? '';
        expect(tag).toMatch(/:search-col="searchCol"/);
        // 两控件不写死窄宽（w-36! 会被 flex 压扁）
        const slot = list.match(/<template #attrFilter>[\s\S]*?<\/template>/)?.[0] ?? '';
        expect(slot).not.toMatch(/w-36!/);
        expect(slot).toMatch(/flex-1 min-w-0/);
    });

    // 筛选区默认折叠（用户明确要求）：类型轴由切换条常驻承载、关键字走工具条简易搜索条，
    // 多条件筛选收在展开箭头后；页面也不再造「刷新」按钮（DataTable 工具条的搜索图标就是重查）
    it('筛选区默认折叠，且工具条不重复放刷新入口', () => {
        const tag = list.match(/<data-table[\s\S]*?>/)?.[0] ?? '';
        expect(tag, '没扫到主 data-table').not.toBe('');
        expect(tag, '筛选区不该默认展开全部条件').not.toMatch(/show-search/);
        expect(list, '刷新与 DataTable 的搜索按钮功能重复').not.toMatch(/icon="refresh"/);
        expect(list).not.toMatch(/\$t\('common\.refresh'\)/);
    });

    // 折叠态的简易搜索条：宽度必须不随字段变化，否则切字段时控件跳位（+ DataTable 的 :key 重建）就是闪现
    it('简易搜索条给所有字段固定宽度（属性成对控件装得下，切字段不跳位）', () => {
        expect(list).toMatch(/\.simple-search-bar \.el-form-item \{[\s\S]{0,40}width: 260px/);
        expect(list, '不得只在属性字段下变宽（会造成切字段时宽度跳变）').not.toMatch(/simple-search-bar \.el-form-item:has\(/);
    });

    // 占位文案要装得进一个搜索列（内容宽 ~140px）：写长了会被省略号截到看不出能搜什么
    it('关键字占位文案足够短且中英成对', () => {
        const zh = read('i18n/zh-cn/resource.ts').match(/keywordPlaceholder: '([^']+)'/)?.[1] ?? '';
        const en = read('i18n/en/resource.ts').match(/keywordPlaceholder: '([^']+)'/)?.[1] ?? '';
        expect(zh, '没扫到 zh keywordPlaceholder').not.toBe('');
        expect(zh.length).toBeLessThanOrEqual(8);
        expect(en.length).toBeLessThanOrEqual(18);
    });

    // 下拉占位不重复标签文字（字段名已是「子类型」），且新键必须中英成对
    it('子类型/属性下拉有独立的占位文案键且中英成对', () => {
        expect(list).toMatch(/withPlaceholder\('resource\.variantFilterPlaceholder'\)/);
        expect(list).toMatch(/\$t\('resource\.attrFilterKeyPlaceholder'\)/);
        const zh = read('i18n/zh-cn/resource.ts');
        const en = read('i18n/en/resource.ts');
        for (const key of ['variantFilterPlaceholder', 'attrFilterKeyPlaceholder']) {
            expect(zh, `zh 缺 ${key}`).toMatch(new RegExp(`${key}:`));
            expect(en, `en 缺 ${key}`).toMatch(new RegExp(`${key}:`));
        }
    });

    it('下拉选中即查询（否则值改了列表不动）', () => {
        const slot = list.match(/<template #attrFilter>[\s\S]*?<\/template>/)?.[0] ?? '';
        expect(slot).toMatch(/<el-select[\s\S]*?@change="onSearch"/);
        expect(slot).toMatch(/<el-input[\s\S]*?@keyup\.enter="onSearch"/);
    });
});
