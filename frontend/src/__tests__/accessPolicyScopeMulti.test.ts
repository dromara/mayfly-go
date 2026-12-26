import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

import zhTag from '@/i18n/zh-cn/tag';
import enTag from '@/i18n/en/tag';
import { matcherLabelKey, MATCHER_LABEL_KEYS, isDeadWildcardPattern } from '@/views/ops/tag/access-policy/shared';

const editSrc = readFileSync('src/views/ops/tag/access-policy/AccessPolicyEdit.vue', 'utf8');
const listSrc = readFileSync('src/views/ops/tag/access-policy/AccessPolicyList.vue', 'utf8');
const selectSrc = readFileSync('src/views/ops/tag/access-policy/ScopeTreeSelect.vue', 'utf8');
const explainSrc = readFileSync('src/views/ops/tag/access-policy/PolicyExplainDialog.vue', 'utf8');
const sharedSrc = readFileSync('src/views/ops/tag/access-policy/shared.ts', 'utf8');

// 语言模块的默认导出顶层是 `tag`，accessPolicy 是其下一层
function policyDict(dict: unknown): Record<string, string> {
    const scope = (dict as Record<string, unknown>).tag as Record<string, unknown>;
    return scope.accessPolicy as Record<string, string>;
}

function policyText(dict: unknown, key: string): string {
    return policyDict(dict)[key] || '';
}

/**
 * 编辑形态：全站新建/修改表单统一走 auto-form 宿主（docs/frontend/component.md）。
 * 作用域树不再用 fill 抢抽屉剩余高度（那会把树拆到表单最后一行、跑到对象名模式后面），
 * 字段顺序按依赖链自上而下排列，由源码断言钉住。
 */
describe('编辑走声明式抽屉', () => {
    it('宿主是 AutoFormDrawer，两列栅格；不再开启 fill-body', () => {
        expect(editSrc).toContain('<auto-form-drawer');
        expect(editSrc).not.toMatch(/\bfill-body\b/);
        expect(editSrc).toMatch(/:cols="2"/);
    });

    it('不得残留手写表单与提交样板（校验/提示/关闭由宿主承载）', () => {
        expect(editSrc).not.toMatch(/<el-form|<el-dialog|<el-form-item/);
        expect(editSrc).not.toMatch(/Msg\.(success|error)/);
        expect(editSrc).toMatch(/:confirm-api="onSave"/);
    });

    it('字段与校验声明在 items 单一数据源里，作用域是跨全宽的自定义项（位于对象种类之前）', () => {
        expect(editSrc).toMatch(/defineFormItems<AccessPolicyForm>\(\[/);
        const scopeItem = editSrc.match(/prop: 'scopeRefs',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(scopeItem).toContain("type: 'custom'");
        expect(scopeItem).not.toContain('fill: true');
        expect(scopeItem).toContain('span: 24');
        expect(scopeItem).toContain('scopeRequired');
        const typeIdx = editSrc.indexOf("prop: 'scopeType'");
        const scopeIdx = editSrc.indexOf("prop: 'scopeRefs'");
        const kindIdx = editSrc.indexOf("prop: 'objectKind'");
        const patternIdx = editSrc.indexOf("prop: 'patterns'");
        expect(typeIdx).toBeGreaterThan(-1);
        expect(scopeIdx).toBeGreaterThan(typeIdx);
        expect(kindIdx).toBeGreaterThan(scopeIdx);
        expect(patternIdx).toBeGreaterThan(kindIdx);
    });

    it('作用域插槽把树以 multiple 挂上（一条规则挂多个节点），不再传 fill', () => {
        const picker = editSrc.match(/<template #scopeRefs[\s\S]*?<\/template>/)?.[0] ?? '';
        expect(picker).toContain('<scope-tree-select');
        expect(picker).toContain(':model-value="form.scopeRefs"');
        // 自定义控件不走 v-model：变更必须经页面处理器写回并触发重校验，
        // 否则提交失败留下的红字在用户修好字段后不会消失
        expect(picker).toContain('@update:model-value');
        expect(picker).toContain('onScopeRefsChange');
        expect(picker).not.toMatch(/\bfill\b/);
        expect(picker).toMatch(/\bmultiple\b/);
    });

    it('回填只映射表单认识的字段（列表行是 VO，整行灌回去会把展示字段写进保存体）', () => {
        const dataBlock = editSrc.match(/const formData = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        expect(dataBlock).toContain('row.scopeRefs');
        for (const voField of ['createDate', 'modifier', 'scopeHead', 'id:']) {
            // id 例外：后端按 id 区分新增/更新，复制入口要靠它落回新增
            if (voField === 'id:') {
                continue;
            }
            expect(dataBlock).not.toContain(voField);
        }
        expect(dataBlock).toContain('id: row.id');
    });

    it('资源类型下只有一种对象种类时自动选中，其余从属字段交回统一的种类约束收敛', () => {
        const scopeTypeItem = editSrc.match(/prop: 'scopeType'[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(scopeTypeItem).toMatch(/only\.length === 1 \? only\[0\]\.key : ''/);
        // 动作/谓词/效果/匹配器的联动只有一处实现，两个 onChange 分叉写就会漏一条
        expect(scopeTypeItem).toContain('applyKindConstraints(form)');
    });
});

describe('作用域选择只提供树勾选', () => {
    // 标签路径是「类型|随机编码」：没人记得住，写错也不报错，只会静默不生效
    it('源码里没有手输入口与残留文案', () => {
        expect(selectSrc).not.toContain('scopeRefManual');
        expect(selectSrc).not.toContain('manualText');
        expect(editSrc).not.toContain('scopeRefManual');
    });

    it('多选分支是内联勾选树（与旧命令配置同形态，不是勾一次就收的下拉）', () => {
        // `<el-tree ` 带空格才不会匹到 <el-tree-select>（单选分支的下拉形态）
        const inlineTree = selectSrc.match(/<el-tree\s[\s\S]*?<\/el-tree>/)?.[0] ?? '';
        expect(selectSrc).toMatch(/v-if="!multiple"[\s\S]*?<\/el-tree-select>/);
        expect(inlineTree).toContain('show-checkbox');
        expect(inlineTree).toContain('check-strictly');
        expect(inlineTree).toContain(':default-checked-keys="model"');
        expect(inlineTree).toContain(':filter-node-method="filterNode"');
    });

    it('作用域树固定高度内部滚动（加载/展开/收起不引起抽屉跳动，不依赖宿主 fill 高度链）', () => {
        const box = selectSrc.match(/\.scope-check-box\s*\{[^}]*\}/)?.[0] ?? '';
        // 固定高度而非 min/max 弹性盒：高度不再随展开状态或加载占位变化
        expect(box).toContain('height: 192px');
        expect(box).not.toContain('min-height');
        expect(box).not.toContain('max-height');
        expect(box).toContain('overflow: auto');
        expect(selectSrc).not.toContain('scope-check--fill');
        // 加载占位撑满同一高度，占位替换为树的那一刻盒子不塌陷
        const loading = selectSrc.match(/\.scope-check-loading\s*\{[^}]*\}/)?.[0] ?? '';
        expect(loading).toContain('height: 100%');
        expect(loading).toContain('justify-content: center');
    });

    it('重挂 key 不含选中值：单选每选一次重挂就是重建整棵下拉树', () => {
        const keyLine = selectSrc.match(/const treeKey = computed\(\(\) => ([^\n]*)/)?.[1] ?? '';
        expect(keyLine).not.toContain('model.value');
        expect(keyLine).toContain('props.tagType');
    });
});

describe('列表作用域用统一组件展示，列宽按内容自适应', () => {
    it('作用域列走 TagCodePath（与数据同步的资源路径同形态），不再自拼文本', () => {
        const cell = listSrc.match(/<template #scopeRefs[\s\S]*?<\/template>/)?.[0] ?? '';
        expect(cell).toContain('<tag-code-path');
        // 列宽不够时组件自己把前置段折成「…」，而不是把列撑宽或截断
        expect(cell).toContain('auto-fold');
        // 名称解析单源在组件里：列表再维护一份映射就是第二个真源
        expect(listSrc).not.toContain('scopeNameMaps');
        // 折叠图标在只勾了一个目录节点时看起来像名称被截断，节点数要用文本说清
        expect(cell).toContain('tag.accessPolicy.scopeNodeCount');
    });

    it('路径型与编码型引用分别喂给组件的 path / code 入口（混合引用各自分流）', () => {
        expect(listSrc).toMatch(/function scopePathRefs[\s\S]*?refs\.every\(isPathRef\)/);
        expect(listSrc).toMatch(/function scopeCodeRefs[\s\S]*?!isPathRef\(ref\)[\s\S]*?\.join\(','\)/);
        // path 必须传行对象上的原数组：新建数组会让组件 watch 每轮渲染重拉标签信息
        expect(listSrc).toMatch(/if \(refs\.every\(isPathRef\)\) \{\n\s+return refs;/);
        // 混合引用的路径子集按原数组缓存，避免渲染期重复分配触发组件重拉
        expect(listSrc).toContain('new WeakMap<string[], string[]>()');
    });

    it('列声明不得用 setMinWidth——它会关掉 autoWidth，列从此不按内容计宽', () => {
        expect(listSrc).not.toMatch(/\.setMinWidth\(/);
        expect(listSrc).toContain('.setFlexible()');
        expect(listSrc).toContain('.setSlotText(');
    });

    it('标签名异步到货后回量真实内容宽（离线估算量不到图标与分隔箭头）', () => {
        expect(listSrc).toMatch(/@loaded="onScopePathLoaded"/);
        expect(listSrc).toContain('refineMinWidthByDom');
    });

    it('删除整组时确认文案要说明会影响多个节点', () => {
        expect(listSrc).toContain('tag.accessPolicy.deleteConfirmMulti');
    });

    it('判定诊断的命中表也用同一个路径组件，不再列原始引用', () => {
        expect(explainSrc).toContain('TagCodePath');
        expect(explainSrc).toMatch(/<tag-code-path\s[^>]*hitPathRef\(row\.scopeRef\)/);
        // 「资源编码」这个字段名在多选作用域下会误导成只能指一个具体资源
        expect(explainSrc).not.toContain("$t('tag.accessPolicy.scopeRef')");
    });
});

describe('多选与作用域文案双语齐备且带插值', () => {
    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：作用域相关 key 都有值', (lang, dict) => {
        for (const key of ['scopeMultiTip', 'scopeSelectedCount', 'scopeNodeCount', 'scopeRequired', 'deleteConfirmMulti']) {
            expect(policyText(dict, key), `${lang}.${key}`).toBeTruthy();
        }
    });

    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：计数插值用 {count}', (lang, dict) => {
        expect(policyText(dict, 'scopeSelectedCount')).toContain('{count}');
        expect(policyText(dict, 'deleteConfirmMulti')).toContain('{count}');
        expect(policyText(dict, 'scopeNodeCount')).toContain('{count}');
    });

    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：提示语要说清「可勾多个且合成一条规则」', (lang, dict) => {
        const tip = policyText(dict, 'scopeMultiTip');
        expect(lang === 'zh' ? tip : tip.toLowerCase()).toMatch(/多个|multiple/);
        expect(lang === 'zh' ? tip : tip.toLowerCase()).toMatch(/一条规则|one rule/);
    });

    // 手输模式与逐字段必填文案已随旧手写表单删除，留着就是第二个真源（会被误当成还在支持的入口）
    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：废弃 key 不复活', (lang, dict) => {
        for (const key of [
            'scopeRefManualMode',
            'scopeRefTreeMode',
            'scopeRefManualPlaceholder',
            'scopeRefTreeTip',
            'actionsRequired',
            'filterRequired',
            'subjectRequired',
            'patternDraftPlaceholder',
            'patternFromResource',
            'patternPickedCount',
            'patternAddSelected',
            'patternPickLevel',
            'patternPreviewTarget',
            'patternPickEmptyChild',
            'scopeTypeDbName',
        ]) {
            expect(policyText(dict, key), `${lang}.${key}`).toBe('');
        }
    });
});

// 旧手写弹窗靠 shared 里的 emptyPolicyForm 起表单；items 的 defaultValue 接手后它就成了第二份默认值真源
it('shared 不残留表单默认值与类型文案映射', () => {
    expect(sharedSrc).not.toContain('emptyPolicyForm');
    expect(sharedSrc).not.toContain('resourceTypeLabel');
});

/**
 * 性能约束：作用域展示与勾选都是高频路径，下面三条都是实测过的放大点，
 * 退回去不会报错，只会让列表页一刷卡、抽屉一勾选就卡。
 */
describe('性能守卫', () => {
    it('标签路径信息走合批加载器（每行一个 /tag-trees/query 是 N+1）', () => {
        const pathSrc = readFileSync('src/views/ops/component/TagCodePath.vue', 'utf8');
        expect(pathSrc).toContain("from './tagPathBatch'");
        expect(pathSrc).not.toContain('tagApi.listByQuery.request');
    });

    it('列宽回填合帧：不得每个 loaded 事件直接写响应式列宽', () => {
        const handler = listSrc.match(/function onScopePathLoaded[\s\S]*?\n\}/)?.[0] ?? '';
        expect(handler).toContain('requestAnimationFrame');
        // 窄值直接返回（只向上修），避免无意义的调度与重排
        expect(handler).toMatch(/width <= pendingScopeWidth/);
    });

    it('树装饰不依赖选中值：每勾一次重建整棵树是 O(n)', () => {
        expect(selectSrc).toContain('const decoratedTree = computed');
        // 装饰只能读 tree.value，不能读 model.value
        const decorated = selectSrc.match(/const decoratedTree = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        expect(decorated).not.toContain('model.value');
        // 树内路径用 Set 索引，不逐值递归找
        expect(selectSrc).toContain('const treePaths = computed');
        expect(selectSrc).not.toContain('containsPath');
    });

    it('有树外引用时 treeData 必须复用数组引用（el-tree 对 data 是 deep watch，换引用就是整树重建）', () => {
        const treeData = selectSrc.match(/const treeData = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        expect(treeData).not.toBe('');
        // 直接 [...orphans.value, ...decoratedTree.value] 会让每勾一个节点都重推一次 data
        expect(treeData).not.toMatch(/\[\.\.\.orphans\.value/);
        expect(treeData).toContain('mergedTreeCache');
        // 缓存键必须是 orphan 路径集合，不能用长度（换一批同长度的引用会命中旧数组）；
        // JSON 序列化避免路径含分隔字符时两组集合拼出同一个键
        expect(treeData).toMatch(/key = JSON\.stringify\(orphanList\.map\(\(node\) => node\.codePath\)\)/);
    });
});

/**
 * 匹配方式（matcher）：后端存储里的一个隐形开关，决定了对象名模式里的 * 与 ? 算不算通配符。
 *
 * 看不见它会出现两个静默失效：编辑一条数据面写入的 exact 规则时静默丢了匹配器（全字段更新），
 * 以及把模式改成通配写法后存下一条永不命中的规则（deny 形同虚设 = 放大授权面）。
 */
describe('匹配方式可见且死组合当场拦住', () => {
    it.each(['exact', 'prefix'])('%s：不展开 * 与 ?，这种组合必须拦', (matcher) => {
        expect(isDeadWildcardPattern(matcher, 'order_*')).toBe(true);
        expect(isDeadWildcardPattern(matcher, 'order_?026')).toBe(true);
        // 按真实对象名精确/前缀管控仍然是正当用法，不能一并堵死
        expect(isDeadWildcardPattern(matcher, 'order_2026')).toBe(false);
    });

    it.each(['glob', 'regex', ''])('%s：通配符会展开（或未显式声明），不拦', (matcher) => {
        expect(isDeadWildcardPattern(matcher, 'order_*')).toBe(false);
    });

    it('编辑表单有匹配方式下拉，选项由共用那张表生成（不留第二份枚举）', () => {
        const item = editSrc.match(/prop: 'matcher',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(item).toContain("type: 'select'");
        expect(item).toContain('options: MATCHER_OPTIONS');
        expect(editSrc).toContain('Object.entries(MATCHER_LABEL_KEYS)');
        // 空值 = 沿用种类默认，必须是个选得回来的选项：保存是全字段更新，不能靠「不带字段」表达
        expect(editSrc).toContain("value: '', label: 'tag.accessPolicy.matcherInherit'");
        // el-select 把空串当未选而显示 placeholder（实测）：placeholder 不设成同一句话，
        // 「没选」与「选回默认」就都看起来像必填项还没填
        expect(item).toContain("placeholder: 'tag.accessPolicy.matcherInherit'");
    });

    it('对象名模式按生效匹配器校验，生效值与后端 EffectiveMatcher 同一口径', () => {
        const patternItem = editSrc.match(/prop: 'patterns',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(patternItem, '模式字段改名后本守卫会抓空（空串永远「通过」）').not.toBe('');
        expect(patternItem).toContain('isDeadWildcardPattern(matcher, patternFieldsDisplay(item, specFields, separator))');
        expect(patternItem).toContain('const specFields = kind?.pattern?.fields');
        expect(patternItem).toContain('const matcher = effectiveMatcher(form)');
        expect(patternItem).toContain('tag.accessPolicy.patternWildcardConflict');
        expect(editSrc).toMatch(/function effectiveMatcher[\s\S]*?form\.matcher \|\| kindOf\(form\.objectKind/);
    });

    it('一条规则的多个模式一次保存请求提交，不再拆成多条规则', () => {
        const saveBlock = editSrc.match(/async function onSave[\s\S]*?\n\}/)?.[0] ?? '';
        expect(saveBlock).not.toBe('');
        expect(saveBlock).toContain('toPolicySave');
        expect((saveBlock.match(/accessPolicyApi\.save\.request/g) || []).length, '一次保存只能发一个请求').toBe(1);
        expect(saveBlock).not.toContain('expandPatterns');
        expect(saveBlock).toContain('form.id = savedId');
        expect(sharedSrc).toContain('export function toPolicySave');
        expect(sharedSrc).not.toContain('export function expandPatterns');
        expect(sharedSrc).not.toContain('withSavedPatternId');
    });

    it('判定诊断的效果列走 i18n 文案，不直接展示 allow/deny 原始枚举值', () => {
        expect(explainSrc).not.toContain('<el-table-column prop="effect"');
        expect(explainSrc).toContain('effectText(row.effect)');
        expect(explainSrc).toContain('tag.accessPolicy.effectDeny');
        expect(explainSrc).toContain('tag.accessPolicy.effectAllow');
    });

    // 用户点名不接受的形态：所有种类共用一个裸输入框。形态由后端声明 + 自定义控件渲染，
    // 因此这里拦住「退回到 type: input」，而不是拦具体控件名（控件可以被换，退化不能）
    it('对象名模式不得退化成裸输入框，必须由声明驱动的自定义控件承载', () => {
        const patternItem = editSrc.match(/prop: 'patterns',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(patternItem).toContain("type: 'custom'");
        expect(patternItem).not.toMatch(/type: 'input'/);
        expect(editSrc).toContain('<pattern-editor');
        expect(editSrc).not.toContain('<pattern-chips');
        // 形态声明只有一个来源：页面不得再按种类 key 写分支（否则又长出第二真源）
        expect(patternItem + editSrc.match(/<template #patterns[\s\S]*?<\/template>/)?.[0]).not.toMatch(/objectKind === '/);
    });

    it('判定诊断列出每条候选策略的生效匹配器', () => {
        expect(explainSrc).toContain('matcherText(row.matcher)');
        expect(explainSrc).toContain('matcherLabelKey');
    });

    it('匹配器表只登记已知的四种，未登记的原样交给调用方展示', () => {
        expect(Object.keys(MATCHER_LABEL_KEYS)).toEqual(['exact', 'prefix', 'glob', 'regex']);
        expect(matcherLabelKey('glob')).toBe('tag.accessPolicy.matcherGlob');
        expect(matcherLabelKey('')).toBeNull();
        expect(matcherLabelKey('unknown')).toBeNull();
    });

    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：匹配方式相关 key 齐备', (lang, dict) => {
        for (const key of [
            'matcher',
            'matcherInherit',
            'matcherExact',
            'matcherPrefix',
            'matcherGlob',
            'matcherRegex',
            'matcherTip',
            'patternWildcardConflict',
        ]) {
            expect(policyText(dict, key), `${lang}.${key}`).toBeTruthy();
        }
        for (const key of Object.values(MATCHER_LABEL_KEYS)) {
            expect(policyText(dict, key.split('.').pop() as string), `${lang}.${key}`).toBeTruthy();
        }
    });
});

/**
 * 保存语义守卫：这里每一条都是「后端不报错、但授权面已经变了」或「按界面引导填完必定存不进去」。
 */
describe('种类切换与回填的保存语义', () => {
    const kindConstraints = editSrc.match(/function applyKindConstraints[\s\S]*?\n\}/)?.[0] ?? '';

    it('换了对象种类就丢掉显式匹配器（exact/glob/regex 是相对种类才有意义的）', () => {
        expect(kindConstraints).not.toBe('');
        expect(kindConstraints).toMatch(/form\.objectKind !== props\.data\?\.objectKind[\s\S]*?form\.matcher = ''/);
    });

    it('谓词必填的种类锁定效果为 allow（后端 filter 非空要求 allow，而这类种类 filter 必填）', () => {
        expect(kindConstraints).toMatch(/isPredicateKind\(form\.objectKind\)[\s\S]*?form\.effect = 'allow'/);
        const effectItem = editSrc.match(/prop: 'effect',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        // 光靠 onChange 不够：用户仍能手点 deny，必须把存不进去的选项禁掉
        expect(effectItem).toMatch(/optionDisabled: \(value, form\) => value === 'deny' && isPredicateKind\(form\.objectKind\)/);
    });

    it('回填归一库里与种类声明冲突的隐藏脏值（否则规则改不动也删不掉）', () => {
        const dataBlock = editSrc.match(/const formData = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        // 种类未到货时保留原 predicate（kind 缺失走外层兜底），种类到货后按 filterMode 归一
        expect(dataBlock).toMatch(/filter: kind \? \(kind\.filterMode \? row\.filter \|\| '' : ''\) : row\.filter \|\| ''/);
        expect(dataBlock).toMatch(/subjectIds: row\.subjectType === 'all' \? \[\] : /);
        expect(dataBlock, '模式回填必须取结构化的 patterns 数组，而不是展示串 pattern').toContain('row.patterns');
    });

    // filter 字段被 when 隐藏时不参与校验，只能在回填与切换两处保证它为空
    it('切到不支持谓词的种类时清空 filter', () => {
        expect(kindConstraints).toMatch(/kind\.filterMode === 'none'[\s\S]*?form\.filter = ''/);
    });

    // 种类展示名走专用 i18n 标签（不能直接把 kind.key 当 i18n key 查，防撞词条）；
    // 主体名是用户数据，仍按原文展示
    it('对象种类走专用 i18n 标签，主体名按原文展示', () => {
        const kindItem = editSrc.match(/prop: 'objectKind',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(kindItem).toContain('kindLabelKey(kind.key)');
        // 有译文时用 i18n key（渲染期随语言切换），仅未配译文的未知种类才回退原键
        expect(kindItem).toMatch(/te\(labelKey\) \? \{ value: kind\.key, label: labelKey \} : \{ value: kind\.key, label: kind\.key, raw: true \}/);
        // 不得无条件把技术键当展示文案
        expect(kindItem).not.toMatch(/map\(\(kind\) => \(\{ value: kind\.key, label: kind\.key, raw: true \}\)\)/);
        const subjectItem = editSrc.match(/prop: 'subjectIds',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(subjectItem).toMatch(/label: item\.label, raw: true/);
    });

    it('列表筛选、列表列与诊断弹窗都消费同一套种类标签', () => {
        expect(listSrc).toMatch(/kindLabel\(kind\.key\)/);
        expect(listSrc).toContain('setFormatFunc((data: AccessPolicy) => kindLabel(data.objectKind))');
        expect(explainSrc).toMatch(/kindLabel\(kind\.key\)/);
        expect(editSrc).toContain('kindLabelKey(kind.key)');
    });
});
