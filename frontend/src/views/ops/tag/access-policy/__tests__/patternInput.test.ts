/**
 * 对象名模式编辑器（PatternEditor）的结构化形态契约。
 *
 * 控件形态完全由种类声明的 pattern.fields 驱动：
 * - 单字段 + 候选源 → 真实清单多选（picker），可 allow-create 通配；
 * - 多字段 + 候选链 → 上层单选/留空 → 下层多选 → 添加结构化条目（cascade）；
 * - 单字段自由输入 → 每行一个可编辑表达式（expression，如命令正则），带快捷项与样例试算。
 * 断言同时盯「交互结果（结构化 PatternFields）」「发出的请求参数」与「按种类渲染的形态」。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { defineComponent, nextTick } from 'vue';
import type { VueWrapper } from '@vue/test-utils';
import type { ComponentPublicInstance } from 'vue';
import { ElInput, ElOption, ElSelect } from 'element-plus';
import { i18n } from '@/i18n';

const probe = vi.fn();
vi.mock('@/views/ops/tag/access-policy/api', () => ({
    accessPolicyApi: {
        probe: { request: (param: unknown) => probe(param) },
    },
}));

const targets = vi.hoisted(() => [{ key: '1:mayfly', label: '本地库.mayfly', dbId: 1, db: 'mayfly' }]);
const fetchers = vi.hoisted((): Record<string, unknown> => ({}));

vi.mock('@/views/ops/tag/access-policy/candidates', () => ({
    hasCandidateFetcher: (source?: string) => !!source && source in fetchers,
    CANDIDATE_FETCHERS: fetchers,
}));

import PatternEditor from '../PatternEditor.vue';
import { patternFieldsDisplay, patternFieldsKey, toPolicySave } from '../shared';
import type { AccessKind, PatternField, PatternFields, PatternSpec } from '../types';

type AnyWrapper = VueWrapper<ComponentPublicInstance>;

const tableField: PatternField = { key: 'table', candidates: 'db.tables', wildcard: true };
const columnField: PatternField = { key: 'column', candidates: 'db.columns', wildcard: true };
const databaseField: PatternField = { key: 'database', candidates: 'mongo.databases', wildcard: true };
const collectionField: PatternField = { key: 'collection', candidates: 'mongo.collections', wildcard: true };
const regexField: PatternField = { key: 'regex', candidates: '', wildcard: false };

function kindOf(fields: PatternField[], spec: Partial<PatternSpec> = {}, matcher = 'glob'): AccessKind {
    return {
        key: 'test.kind',
        actions: [],
        parent: [22],
        defaultEffect: 'defer',
        filterMode: 'none',
        matcher,
        pattern: { fields, ...spec },
    };
}

function regexKind(): AccessKind {
    return kindOf(
        [regexField],
        { syntax: 'regex', quickAdd: ['rm', 'mkfs'], samples: ['rm -rf /data', 'systemctl restart nginx'], matcherLocked: true },
        'regex'
    );
}

/** 候选 fetcher 的返回项（只含对象名；带备注的用例自行构造 comment） */
function cand(...values: string[]) {
    return values.map((value) => ({ value }));
}

function mountEditor(props: Record<string, unknown>): AnyWrapper {
    return mount(PatternEditor, { props, global: { plugins: [i18n] } });
}

/** 真实 v-model 宿主（与 AccessPolicyEdit 同形）：测连续追加/替换的写入时序 */
function mountEditorVModel(props: Record<string, unknown>, initial: PatternFields[]): AnyWrapper {
    const Host = defineComponent({
        components: { PatternEditor },
        data() {
            return { patterns: initial.map((item) => ({ ...item })), extra: props };
        },
        template: '<pattern-editor v-model="patterns" v-bind="extra" />',
    });
    return mount(Host, { global: { plugins: [i18n] } });
}

function vmodelPatterns(wrapper: AnyWrapper): PatternFields[] {
    return (wrapper.vm as unknown as { patterns: PatternFields[] }).patterns;
}

type ProbeItem = { patternFields: PatternFields; pattern?: string; count?: number; hits?: boolean[]; error?: string };

function stubProbe(items: ProbeItem[], names: string[] = []) {
    probe.mockResolvedValue({
        matcher: 'glob',
        names,
        patterns: items.map((item) => ({
            pattern: item.pattern ?? patternFieldsDisplay(item.patternFields),
            patternFields: item.patternFields,
            count: item.count ?? 0,
            hits: item.hits ?? [],
            error: item.error,
        })),
    });
}

beforeEach(() => {
    vi.useFakeTimers();
    probe.mockReset();
    stubProbe([]);
    for (const key of Object.keys(fetchers)) delete fetchers[key];
});

afterEach(() => {
    vi.useRealTimers();
});

/** 放行试算的 250ms 防抖与元数据的微任务链 */
async function flush() {
    await vi.advanceTimersByTimeAsync(300);
    await nextTick();
    await nextTick();
}

function selectOf(wrapper: AnyWrapper, index = 0) {
    const select = wrapper.findAllComponents(ElSelect)[index];
    expect(select, `未找到第 ${index} 个 el-select`).toBeTruthy();
    return select;
}

async function emitSelect(wrapper: AnyWrapper, index: number, value: unknown): Promise<void> {
    const select = selectOf(wrapper, index);
    select.vm.$emit('update:modelValue', value);
    select.vm.$emit('change', value);
    await nextTick();
    await nextTick();
}

describe('shared 结构化模式工具与 toPolicySave', () => {
    const base = {
        scopeType: 22,
        scopeRefs: ['default/'],
        objectKind: 'db.table',
        subjectType: 'all',
        subjectIds: [],
        actions: ['access'],
        effect: 'deny',
        matcher: '',
        filter: '',
    };

    it('patternFieldsDisplay 按声明字段链拼接，缺声明时按字段键字典序拼接', () => {
        expect(patternFieldsDisplay({ table: 't_order', column: 'phone' }, [tableField, columnField])).toBe('t_order.phone');
        // 缺声明时不得硬编码任何资源字段顺序：按字段键字典序（column < table）
        expect(patternFieldsDisplay({ table: 't_order', column: 'phone' })).toBe('phone.t_order');
        expect(patternFieldsDisplay({ regex: '^rm' })).toBe('^rm');
        expect(patternFieldsDisplay({ value: 'foo' })).toBe('foo');
        expect(patternFieldsDisplay({ database: 'app', collection: 'users' }, [databaseField, collectionField], '/')).toBe('app/users');
    });

    it('patternFieldsKey 与字段键顺序无关', () => {
        expect(patternFieldsKey({ table: 't_order', column: 'phone' })).toBe(patternFieldsKey({ column: 'phone', table: 't_order' }));
        expect(patternFieldsKey({ table: 't_order' })).not.toBe(patternFieldsKey({ table: 't_pay' }));
        // 值里带分隔符/控制字符时不同字段集也不得碰撞
        expect(patternFieldsKey({ a: '1\u0000b\u0001c' })).not.toBe(patternFieldsKey({ a: '1', b: 'c' }));
    });

    it('一条规则的全部模式进同一个保存体，id 原样保留（改整条规则）', () => {
        const payload = toPolicySave({ ...base, id: 9, patterns: [{ table: 't_a' }, { table: 't_b' }] });
        expect(payload.patterns).toEqual([{ table: 't_a' }, { table: 't_b' }]);
        expect(payload.id).toBe(9);
        expect(Object.keys(payload)).not.toContain('pattern');
    });

    it('空字段、空项与重复结构被收口', () => {
        const payload = toPolicySave({
            ...base,
            patterns: [{ table: 't_a', column: '' }, {}, { table: '   ' }, { table: 't_a' }, { table: 't_b' }],
        });
        expect(payload.patterns).toEqual([{ table: 't_a' }, { table: 't_b' }]);
    });

    it('顺序就是用户填写顺序（批量生成后运维按列表对得上）', () => {
        const payload = toPolicySave({ ...base, patterns: [{ table: 'c' }, { table: 'a' }, { table: 'b' }] });
        expect(payload.patterns).toEqual([{ table: 'c' }, { table: 'a' }, { table: 'b' }]);
    });
});

describe('picker：单字段有候选源（如表）', () => {
    beforeEach(() => {
        fetchers['db.tables'] = { targets: async () => targets, list: async () => cand('t_account', 't_user'), complete: () => true };
    });

    it('自动加载真实清单，多选结果落成结构化字段表', async () => {
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField]), matcher: 'glob', scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] },
            []
        );
        await flush();
        const select = selectOf(wrapper);
        expect(select.props('multiple')).toBe(true);
        expect(select.props('allowCreate')).toBe(true);
        await emitSelect(wrapper, 0, ['t_account', 't_user']);
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_account' }, { table: 't_user' }]);
        await flush();
        // 逐条命中数由后端试算给出，请求带的是结构化模式与真实表清单
        expect(probe).toHaveBeenLastCalledWith({
            objectKind: 'test.kind',
            matcher: 'glob',
            patterns: [{ table: 't_account' }, { table: 't_user' }],
            names: ['t_account', 't_user'],
        });
    });

    it('表候选带备注时下拉展示次要说明，选中值与试算名仍只含表名', async () => {
        fetchers['db.tables'] = {
            targets: async () => targets,
            list: async () => [
                { value: 't_account', comment: '账户表' },
                { value: 't_user', comment: '用户表' },
                { value: 't_plain' },
            ],
            complete: () => true,
        };
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField]), matcher: 'glob', scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] },
            []
        );
        await flush();
        const options = wrapper.findAllComponents(ElOption);
        expect(options.map((option) => option.props('value'))).toEqual(['t_account', 't_plain', 't_user']);
        expect(options.map((option) => option.props('label'))).toEqual(['t_account', 't_plain', 't_user']);
        // 备注只作为次要说明渲染：无备注的候选不占位
        expect(options.map((option) => option.text())).toEqual([
            't_account账户表',
            't_plain',
            't_user用户表',
        ]);
        // 选中的结构与试算名单都只用规范表名，备注不得污染保存值
        await emitSelect(wrapper, 0, ['t_account']);
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_account' }]);
        await flush();
        expect(probe).toHaveBeenLastCalledWith(expect.objectContaining({ names: ['t_account', 't_plain', 't_user'] }));
    });

    it('快捷项填入 * / t_*，新增项去重且回显已添加态', async () => {
        const wrapper = mountEditorVModel(
            {
                kind: kindOf([tableField], { quickAdd: ['*', 't_*'] }),
                matcher: 'glob',
                scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            },
            [{ table: 't_account' }]
        );
        await flush();
        const quicks = wrapper.findAll('.pattern-quick');
        expect(quicks.map((item) => item.text())).toEqual(['*', 't_*']);
        await quicks[0].trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_account' }, { table: '*' }]);
        // 再点一次 * 不再追加
        await quicks[0].trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_account' }, { table: '*' }]);
    });

    it('完整清单给出命中总数，命中数徽标落在已选对象上', async () => {
        stubProbe(
            [
                { patternFields: { table: 't_user*' }, count: 1, hits: [false, true] },
                { patternFields: { table: 't_account' }, count: 1, hits: [true, false] },
            ],
            ['t_account', 't_user']
        );
        const wrapper = mountEditor(
            {
                kind: kindOf([tableField]),
                matcher: 'glob',
                scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
                modelValue: [{ table: 't_user*' }, { table: 't_account' }],
            }
        );
        await flush();
        expect(wrapper.get('.pattern-preview').text()).toContain('2/2');
        expect(wrapper.findAll('.pattern-preview-line')).toHaveLength(3);
    });

    it('坏模式红标只落在对应条目，不影响另一条', async () => {
        stubProbe(
            [
                { patternFields: { table: 't_account' }, count: 1, hits: [true] },
                { patternFields: { table: 't_*' }, error: 'invalid', count: 0, hits: [] },
            ],
            ['t_account']
        );
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [{ table: 't_account' }, { table: 't_*' }],
        });
        await flush();
        // 模式错误由预览行逐条给出（候选模式不强行在标签里放错误文案）
        // 预览行顺序：命中总数 + 按填写顺序逐条，坏模式是第二条（lines[2]）
        const lines = wrapper.findAll('.pattern-preview-line');
        expect(lines[2].classes()).toContain('is-error');
        expect(lines[2].text()).toContain('invalid');
    });

    it('精确匹配器 + 通配模式的死组合当场标红', async () => {
        stubProbe([{ patternFields: { table: 't_*' }, count: 0, hits: [false, false] }], ['t_account', 't_user']);
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'exact',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [{ table: 't_*' }],
        });
        await flush();
        const chip = wrapper.get('.pattern-chip');
        expect(chip.classes()).toContain('pattern-chip--danger');
    });

    it('多个物理库目标显示「数据来源」并可切换', async () => {
        const second = { key: '2:other', label: '另一实例.other', dbId: 2, db: 'other' };
        const list = vi.fn(async (target: { db: string }) => (target.db === 'other' ? cand('t_other') : cand('t_account')));
        fetchers['db.tables'] = { targets: async () => [...targets, second], list, complete: () => true };
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [],
        });
        await flush();
        expect(wrapper.find('.pattern-target').exists()).toBe(true);
        expect(list).toHaveBeenLastCalledWith(targets[0]);
        await emitSelect(wrapper, 0, second.key);
        await flush();
        expect(list).toHaveBeenLastCalledWith(second);
    });

    it('作用域解析不到具体资源时不发取数请求，仍保留手输（allow-create）', async () => {
        const list = vi.fn(async () => cand('t_account'));
        fetchers['db.tables'] = { targets: async () => [], list, complete: () => true };
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/'],
            modelValue: [],
        });
        await flush();
        expect(list).not.toHaveBeenCalled();
        expect(wrapper.get('.pattern-note').text()).toContain('直接输入');
        expect(selectOf(wrapper).props('allowCreate')).toBe(true);
    });

    it('元数据失败时给出错误提示与重试入口', async () => {
        const list = vi.fn(async () => cand('t_account'));
        let fail = true;
        fetchers['db.tables'] = {
            targets: async () => {
                if (fail) throw new Error('db down');
                return targets;
            },
            list,
            complete: () => true,
        };
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [],
        });
        await flush();
        expect(wrapper.get('.pattern-note.is-error').text()).toContain('元数据读取失败');
        fail = false;
        await wrapper.get('.pattern-retry').trigger('click');
        await flush();
        expect(list).toHaveBeenCalled();
        expect(wrapper.find('.pattern-note.is-error').exists()).toBe(false);
    });

    it('换作用域后重新取数，不得拿着旧库清单勾选', async () => {
        let dbCode = 'A';
        fetchers['db.tables'] = {
            targets: async () => targets,
            list: async () => (dbCode === 'A' ? cand('t_account') : cand('t_new')),
            complete: () => true,
        };
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|A/'],
            modelValue: [{ table: 't_*' }],
        });
        await flush();
        expect(probe).toHaveBeenLastCalledWith(expect.objectContaining({ names: ['t_account'] }));
        dbCode = 'B';
        await wrapper.setProps({ scopeRefs: ['default/2|inst/22|B/'] });
        await flush();
        expect(probe).toHaveBeenLastCalledWith(expect.objectContaining({ names: ['t_new'] }));
    });

    it('未选作用域时禁用候选选择并引导先选作用域（不发取数、不显示通配快捷项）', async () => {
        const targetFn = vi.fn(async () => targets);
        const list = vi.fn(async () => cand('t_account'));
        fetchers['db.tables'] = { targets: targetFn, list, complete: () => true };
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField], { quickAdd: ['*'] }), matcher: 'glob', scopeRefs: [] },
            []
        );
        await flush();
        const select = selectOf(wrapper);
        expect(select.props('disabled')).toBe(true);
        expect(select.props('placeholder')).toContain('先选择作用域');
        expect(wrapper.get('.pattern-note').text()).toContain('先在上方选择作用域');
        expect(targetFn).not.toHaveBeenCalled();
        expect(list).not.toHaveBeenCalled();
        expect(wrapper.findAll('.pattern-quick')).toHaveLength(0);
        expect(wrapper.find('.pattern-hint').exists()).toBe(false);
    });

    it('选定作用域后候选控件启用并加载清单，引导消失', async () => {
        const list = vi.fn(async () => cand('t_account'));
        fetchers['db.tables'] = { targets: async () => targets, list, complete: () => true };
        const wrapper = mountEditor({ kind: kindOf([tableField]), matcher: 'glob', scopeRefs: [], modelValue: [] });
        await flush();
        expect(selectOf(wrapper).props('disabled')).toBe(true);
        expect(wrapper.find('.pattern-note').exists()).toBe(true);
        await wrapper.setProps({ scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] });
        await flush();
        expect(selectOf(wrapper).props('disabled')).toBe(false);
        expect(selectOf(wrapper).props('placeholder')).not.toContain('先选择作用域');
        expect(wrapper.find('.pattern-note').exists()).toBe(false);
        expect(list).toHaveBeenCalledWith(targets[0]);
    });

    it('已选模式后隐藏操作提示，只保留命中预览（提示不堆叠）', async () => {
        stubProbe([{ patternFields: { table: 't_account' }, count: 1, hits: [true, false] }], ['t_account', 't_user']);
        fetchers['db.tables'] = { targets: async () => targets, list: async () => cand('t_account', 't_user'), complete: () => true };
        const wrapper = mountEditor({
            kind: kindOf([tableField], { quickAdd: ['*'] }),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [{ table: 't_account' }],
        });
        await flush();
        expect(wrapper.find('.pattern-hint').exists()).toBe(false);
        expect(wrapper.get('.pattern-preview').text()).toContain('1/2');
    });
});

describe('cascade：多字段级联（如表 → 列、库 → 集合）', () => {
    it('未选作用域时级联控件与添加按钮禁用，只给先选作用域引导', async () => {
        const tableList = vi.fn(async () => cand('t_order'));
        fetchers['db.tables'] = { targets: async () => targets, list: tableList, complete: () => true };
        fetchers['db.columns'] = { targets: async () => targets, list: async () => cand('phone'), complete: () => false };
        const wrapper = mountEditor({
            kind: kindOf([tableField, columnField]),
            matcher: 'glob',
            scopeRefs: [],
            modelValue: [],
        });
        await flush();
        const selects = wrapper.findAllComponents(ElSelect);
        expect(selects).toHaveLength(2);
        for (const select of selects) {
            expect(select.props('disabled')).toBe(true);
        }
        expect(wrapper.get('.pattern-add-btn').attributes('disabled')).toBeDefined();
        expect(wrapper.get('.pattern-note').text()).toContain('先在上方选择作用域');
        expect(tableList).not.toHaveBeenCalled();
    });

    it('自动选中上层首个候选并加载下层清单；改变上层级联重取', async () => {
        const tableList = vi.fn(async () => cand('t_order', 't_pay'));
        const columnList = vi.fn(async (_target: unknown, qualifier?: string) =>
            qualifier === 't_pay' ? cand('amount', 'channel') : cand('phone', 'secret')
        );
        fetchers['db.tables'] = { targets: async () => targets, list: tableList, complete: () => true };
        fetchers['db.columns'] = { targets: async () => targets, list: columnList, complete: () => false };
        const wrapper = mountEditorVModel(
            {
                kind: kindOf([tableField, columnField]),
                matcher: 'glob',
                scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            },
            []
        );
        await flush();
        // 自动选中首张表 t_order，并据此取列
        expect(selectOf(wrapper, 0).props('modelValue')).toBe('t_order');
        expect(columnList).toHaveBeenCalledWith(targets[0], 't_order');
        // 切换上层表 → 列清单按新限定符重取
        await emitSelect(wrapper, 0, 't_pay');
        await flush();
        expect(selectOf(wrapper, 0).props('modelValue')).toBe('t_pay');
        expect(columnList).toHaveBeenLastCalledWith(targets[0], 't_pay');
        // 下层多选两张表列，一次「添加」落成两条结构化模式
        await emitSelect(wrapper, 1, ['amount', 'channel']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([
            { table: 't_pay', column: 'amount' },
            { table: 't_pay', column: 'channel' },
        ]);
        await flush();
        expect(probe).toHaveBeenLastCalledWith({
            objectKind: 'test.kind',
            matcher: 'glob',
            patterns: [
                { table: 't_pay', column: 'amount' },
                { table: 't_pay', column: 'channel' },
            ],
            names: ['t_pay.amount', 't_pay.channel'],
        });
    });

    it('级联上层表候选同样展示表备注，自动选中的仍是纯表名', async () => {
        fetchers['db.tables'] = {
            targets: async () => targets,
            list: async () => [{ value: 't_order', comment: '订单表' }],
            complete: () => true,
        };
        fetchers['db.columns'] = { targets: async () => targets, list: async () => cand('phone'), complete: () => false };
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField, columnField]), matcher: 'glob', scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] },
            []
        );
        await flush();
        expect(selectOf(wrapper, 0).props('modelValue')).toBe('t_order');
        const tableOption = wrapper.findAllComponents(ElOption)[0];
        expect(tableOption.props('value')).toBe('t_order');
        expect(tableOption.text()).toContain('订单表');
        await emitSelect(wrapper, 0, 't_order');
        await emitSelect(wrapper, 1, ['phone']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_order', column: 'phone' }]);
    });

    it('上层是通配模式时不按字面表名取下层清单，不报元数据错，保留手输', async () => {
        const tableList = vi.fn(async () => cand('t_order', 't_user'));
        const columnList = vi.fn(async () => cand('phone'));
        fetchers['db.tables'] = { targets: async () => targets, list: tableList, complete: () => true };
        fetchers['db.columns'] = { targets: async () => targets, list: columnList, complete: () => false };
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField, columnField]), matcher: 'glob', scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] },
            []
        );
        await flush();
        // 初始自动选中首张表：取列一次
        expect(columnList).toHaveBeenCalledTimes(1);
        await emitSelect(wrapper, 0, 't_*');
        await flush();
        expect(columnList).toHaveBeenCalledTimes(1);
        expect(columnList).not.toHaveBeenCalledWith(targets[0], 't_*');
        expect(wrapper.find('.pattern-note.is-error').exists()).toBe(false);
        // 手输下层通配仍可添加结构化条目
        await emitSelect(wrapper, 1, ['phone*']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_*', column: 'phone*' }]);
    });

    it('上层可留空：全局列规则只写 column 字段，仍可手输通配', async () => {
        fetchers['db.tables'] = { targets: async () => targets, list: async () => cand('t_order'), complete: () => true };
        const columnList = vi.fn(async () => cand('phone'));
        fetchers['db.columns'] = { targets: async () => targets, list: columnList, complete: () => false };
        const wrapper = mountEditorVModel(
            {
                kind: kindOf([tableField, columnField]),
                matcher: 'glob',
                scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            },
            []
        );
        await flush();
        // 清空上层表 → 不再用旧表限定下层
        await emitSelect(wrapper, 0, '');
        await flush();
        expect(columnList).toHaveBeenCalledTimes(1);
        // 下层 allow-create 手输列名（通配）
        await emitSelect(wrapper, 1, ['phone*']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ column: 'phone*' }]);
    });

    it('重复添加同一组合只保留一条，条目可逐条移除', async () => {
        fetchers['db.tables'] = { targets: async () => targets, list: async () => cand('t_order'), complete: () => true };
        fetchers['db.columns'] = { targets: async () => targets, list: async () => cand('phone'), complete: () => false };
        const wrapper = mountEditorVModel(
            { kind: kindOf([tableField, columnField]), matcher: 'glob', scopeRefs: ['default/2|inst/22|T6txf4tTxU/'] },
            []
        );
        await flush();
        await emitSelect(wrapper, 1, ['phone']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        // 第一次添加后下层选择被清空，按钮禁用：再选一次才可加
        await emitSelect(wrapper, 1, ['phone']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ table: 't_order', column: 'phone' }]);
        expect(wrapper.findAll('.pattern-entries .pattern-chip')).toHaveLength(1);
        await wrapper.get('.pattern-chip-close').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([]);
    });

    it('库 → 集合：上层库可切换，集合按库取数（mongo 形态）', async () => {
        const dbList = vi.fn(async () => cand('app', 'report'));
        const collList = vi.fn(async (_target: unknown, qualifier?: string) =>
            qualifier === 'report' ? cand('quarterly') : cand('users', 'orders')
        );
        fetchers['mongo.databases'] = { targets: async () => targets, list: dbList, complete: () => true };
        fetchers['mongo.collections'] = { targets: async () => targets, list: collList, complete: () => true };
        const wrapper = mountEditorVModel(
            {
                kind: kindOf([databaseField, collectionField], { separator: '.' }),
                matcher: 'glob',
                scopeRefs: ['default/4|mongoCode/'],
            },
            []
        );
        await flush();
        expect(collList).toHaveBeenLastCalledWith(targets[0], 'app');
        await emitSelect(wrapper, 0, 'report');
        await flush();
        expect(collList).toHaveBeenLastCalledWith(targets[0], 'report');
        await emitSelect(wrapper, 1, ['quarterly']);
        await wrapper.get('.pattern-add-btn').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ database: 'report', collection: 'quarterly' }]);
    });

    it('已有条目回填可编辑：展示串按字段链拼接并参与试算对齐', async () => {
        fetchers['db.tables'] = { targets: async () => targets, list: async () => cand('t_order'), complete: () => true };
        fetchers['db.columns'] = { targets: async () => targets, list: async () => cand('phone'), complete: () => false };
        stubProbe(
            [{ patternFields: { table: 't_order', column: 'phone' }, count: 1, hits: [true] }],
            ['t_order.phone']
        );
        const wrapper = mountEditor({
            kind: kindOf([tableField, columnField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|T6txf4tTxU/'],
            modelValue: [{ table: 't_order', column: 'phone' }],
        });
        await flush();
        expect(wrapper.get('.pattern-entries .pattern-chip').text()).toContain('t_order.phone');
    });
});

describe('expression：单字段自由输入（如命令正则）', () => {
    it('自由输入模式不依赖作用域：未选作用域仍可编辑，且不渲染选作用域引导', async () => {
        const wrapper = mountEditorVModel({ kind: regexKind(), matcher: 'regex', scopeRefs: [] }, []);
        await flush();
        // 尚未填写模式：保留操作提示（含正则语法说明）
        expect(wrapper.get('.pattern-hint').text()).toContain('按正则匹配');
        const input = wrapper.get('.pattern-expr-input input');
        expect(input.attributes('disabled')).toBeUndefined();
        await input.setValue('rm');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }]);
        expect(wrapper.find('.pattern-note').exists()).toBe(false);
        // 已填写模式后提示让位，不堆叠
        expect(wrapper.find('.pattern-hint').exists()).toBe(false);
    });

    it('结构化录入正则原文，试算请求带结构化模式与种类样例', async () => {
        stubProbe(
            [{ patternFields: { regex: 'rm' }, pattern: 'rm', count: 1, hits: [true, false] }],
            ['rm -rf /data', 'systemctl restart nginx']
        );
        const wrapper = mountEditorVModel({ kind: regexKind(), matcher: 'regex', scopeRefs: [] }, []);
        await flush();
        expect(wrapper.findAll('.pattern-expr-row')).toHaveLength(1);
        const input = wrapper.get('.pattern-expr-input input');
        await input.setValue('rm');
        await flush();
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }]);
        expect(probe).toHaveBeenLastCalledWith({
            objectKind: 'test.kind',
            matcher: 'regex',
            patterns: [{ regex: 'rm' }],
            names: ['rm -rf /data', 'systemctl restart nginx'],
        });
        // 样例试算结果直接显示命中与未命中
        const rows = wrapper.findAll('.pattern-trial-row');
        expect(rows[0].classes()).toContain('is-hit');
        expect(rows[0].text()).toContain('命中');
        expect(rows[1].classes()).toContain('is-miss');
    });

    it('快捷项填入末尾空行或追加新行，重复不再新增', async () => {
        const wrapper = mountEditorVModel({ kind: regexKind(), matcher: 'regex', scopeRefs: [] }, []);
        await flush();
        const quickRm = wrapper.findAll('.pattern-quick')[0];
        await quickRm.trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }]);
        // 末尾空行被填上后，再点另一个快捷项应追加新行
        await wrapper.findAll('.pattern-quick')[1].trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }, { regex: 'mkfs' }]);
        // 已添加的快捷项带 is-added 且再点不重复
        expect(wrapper.findAll('.pattern-quick')[0].classes()).toContain('is-added');
        await wrapper.findAll('.pattern-quick')[0].trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }, { regex: 'mkfs' }]);
    });

    it('可手动添加/编辑/删除正则行，空行不参与试算与保存', async () => {
        const wrapper = mountEditorVModel({ kind: regexKind(), matcher: 'regex', scopeRefs: [] }, [{ regex: 'rm' }]);
        await flush();
        await wrapper.get('.pattern-regex-add').trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }, { regex: '' }]);
        // 只编辑第二条
        const inputs = wrapper.findAll('.pattern-expr-input input');
        await inputs[1].setValue('^shutdown');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: 'rm' }, { regex: '^shutdown' }]);
        await flush();
        expect(probe).toHaveBeenLastCalledWith(
            expect.objectContaining({ patterns: [{ regex: 'rm' }, { regex: '^shutdown' }] })
        );
        // 删除第一条
        await wrapper.findAll('.pattern-row-remove')[0].trigger('click');
        expect(vmodelPatterns(wrapper)).toEqual([{ regex: '^shutdown' }]);
    });

    it('坏正则红标落在该行并给出原因', async () => {
        stubProbe(
            [{ patternFields: { regex: '[a-z' }, pattern: '[a-z', error: 'missing ]', count: 0, hits: [] }],
            ['rm -rf /data', 'systemctl restart nginx']
        );
        const wrapper = mountEditor({
            kind: regexKind(),
            matcher: 'regex',
            scopeRefs: [],
            modelValue: [{ regex: '[a-z' }],
        });
        await flush();
        expect(wrapper.get('.pattern-expr-row').classes()).toContain('is-danger');
        expect(wrapper.get('.pattern-row-error').text()).toContain('missing ]');
    });

    it('自定义样例在试算到货前不显示「未命中」', async () => {
        stubProbe(
            [{ patternFields: { regex: 'rm' }, pattern: 'rm', count: 1, hits: [true, false] }],
            ['rm -rf /data', 'systemctl restart nginx']
        );
        const wrapper = mountEditor({ kind: regexKind(), matcher: 'regex', scopeRefs: [], modelValue: [{ regex: 'rm' }] });
        await flush();
        const sampleInput = wrapper.get('.pattern-trial-add input');
        await sampleInput.setValue('format c:');
        await sampleInput.trigger('keydown.enter');
        const row = () => wrapper.findAll('.pattern-trial-row').find((r) => r.text().includes('format c:'))!;
        expect(row().classes()).not.toContain('is-miss');
        expect(row().text()).not.toContain('未命中');
        stubProbe(
            [{ patternFields: { regex: 'rm' }, pattern: 'rm', count: 2, hits: [true, false, true] }],
            ['rm -rf /data', 'systemctl restart nginx', 'format c:']
        );
        await flush();
        expect(row().classes()).toContain('is-hit');
    });

    it('精确/前缀匹配器 + 通配正则的死组合也有红标', async () => {
        stubProbe([{ patternFields: { regex: 'rm*' }, pattern: 'rm*', count: 0, hits: [false, false] }], [
            'rm -rf /data',
            'systemctl restart nginx',
        ]);
        const wrapper = mountEditor({
            kind: regexKind(),
            matcher: 'exact',
            scopeRefs: [],
            modelValue: [{ regex: 'rm*' }],
        });
        await flush();
        expect(wrapper.get('.pattern-expr-row').classes()).toContain('is-danger');
        expect(wrapper.get('.pattern-row-error').text()).toContain('不会命中');
    });
});

describe('内嵌控件不触发外层 form-item 提前校验', () => {
    it('picker / cascade / expression 的内嵌 select 与 input 全部关闭 validate-event', async () => {
        const other = { key: '2:other', label: '另一实例.other', dbId: 2, db: 'other' };
        fetchers['db.tables'] = {
            targets: async () => [...targets, other],
            list: async () => cand('t_a'),
            complete: () => true,
        };
        fetchers['db.columns'] = { targets: async () => targets, list: async () => cand('phone'), complete: () => false };

        const picker = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|A/'],
            modelValue: [],
        });
        await flush();
        // 数据来源（多目标）+ 表多选
        expect(picker.findAllComponents(ElSelect).length).toBeGreaterThanOrEqual(2);
        for (const select of picker.findAllComponents(ElSelect)) {
            expect(select.props('validateEvent')).toBe(false);
        }

        const cascade = mountEditor({
            kind: kindOf([tableField, columnField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|A/'],
            modelValue: [],
        });
        await flush();
        expect(cascade.findAllComponents(ElSelect).length).toBeGreaterThanOrEqual(2);
        for (const select of cascade.findAllComponents(ElSelect)) {
            expect(select.props('validateEvent')).toBe(false);
        }

        // 级联尾层无候选源时退化为输入框
        const cascadeInput = mountEditor({
            kind: kindOf([tableField, regexField]),
            matcher: 'glob',
            scopeRefs: ['default/2|inst/22|A/'],
            modelValue: [],
        });
        await flush();
        expect(cascadeInput.findAllComponents(ElInput).length).toBeGreaterThanOrEqual(1);
        for (const input of cascadeInput.findAllComponents(ElInput)) {
            expect(input.props('validateEvent')).toBe(false);
        }

        // 自由输入形态：正则行输入 + 试算自定义样例输入
        const expression = mountEditor({
            kind: regexKind(),
            matcher: 'regex',
            scopeRefs: [],
            modelValue: [{ regex: 'rm' }],
        });
        await flush();
        expect(expression.findAllComponents(ElInput).length).toBeGreaterThanOrEqual(2);
        for (const input of expression.findAllComponents(ElInput)) {
            expect(input.props('validateEvent')).toBe(false);
        }
    });
});

describe('通用提示与形态约束', () => {
    it('未选种类（无字段声明）时不渲染形态控件', () => {
        const wrapper = mountEditor({ kind: undefined, matcher: '', scopeRefs: [], modelValue: [] });
        expect(wrapper.find('.pattern-expr-row').exists()).toBe(false);
        expect(wrapper.find('.pattern-select').exists()).toBe(false);
        expect(wrapper.find('.pattern-builder').exists()).toBe(false);
        expect(wrapper.find('.pattern-hint').exists()).toBe(false);
    });

    it('多个模式当场说明同属一条规则（任一命中即生效）', () => {
        const wrapper = mountEditor({
            kind: kindOf([tableField]),
            matcher: 'glob',
            scopeRefs: [],
            modelValue: [{ table: 't_a' }, { table: 't_b' }],
        });
        const text = wrapper.get('.pattern-split').text();
        expect(text).toContain('2');
        expect(text).toContain('同属一条规则');
    });
});
