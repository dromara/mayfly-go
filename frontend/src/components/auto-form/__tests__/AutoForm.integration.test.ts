/**
 * AutoForm 系列组件级集成测试
 *
 * 以真实 element-plus 渲染 AutoForm / AutoFormDialog / AutoFormDrawer，
 * 覆盖：全部控件类型渲染与双向绑定、嵌套路径、动态 required、when 显隐、
 * options 异步加载与排除、tabs 布局、group 分组、宿主回填与确认流程。
 *
 * 重依赖（monaco / svg-icon）与全局 i18n / request 用 mock 替代；
 * 组件内 vue-i18n 的 useI18n 通过最小 messages 的真实 i18n 实例提供。
 */
import { describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { defineComponent, reactive } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import AutoForm from '../AutoForm.vue';
import { EnumValue } from '@/common/Enum';
import AutoFormDialog from '../AutoFormDialog.vue';
import AutoFormDrawer from '../AutoFormDrawer.vue';
import type { AutoFormItem, AutoFormTab } from '../types';
import type { AutoFormJsonSchema } from '../json';

// monaco 编辑器依赖 worker 与大包，用桩组件替代
vi.mock('@/components/monaco/MonacoEditor.vue', () => ({
    default: defineComponent({ name: 'MonacoEditorStub', props: ['modelValue', 'options'], template: '<div class="monaco-stub" />' }),
}));
// svg-icon 依赖 store，用桩组件替代；声明与生产组件同名的 props 并回写 data-*，
// 否则用例取不到 icon 名，会「桩缺字段也绿」地假通过
vi.mock('@/components/svg-icon/index.vue', () => ({
    default: defineComponent({
        name: 'SvgIconStub',
        props: ['name', 'color', 'size'],
        template: '<i class="svg-icon-stub" :data-icon-name="name" />',
    }),
}));
// 全局 i18n 单例（@/common/rule 的 Rules 依赖它），t 原样返回 key 便于断言
vi.mock('@/i18n', () => ({
    i18n: { global: { t: (key: string, params?: Record<string, unknown>) => (params ? `${key}?${JSON.stringify(params)}` : key) } },
}));
// request 封装（compile 的 optionsSource 依赖它，本测试不触发网络）
vi.mock('@/common/request', () => ({ default: { request: vi.fn().mockResolvedValue([]) } }));

const i18n = createI18n({
    missingWarn: false,
    fallbackWarn: false,
    legacy: false,
    locale: 'en',
    messages: {
        en: {
            common: { pleaseInput: 'Please input {label}', pleaseSelect: 'Please select {label}', cancel: 'Cancel', confirm: 'Confirm' },
            fields: { name: 'Name', type: 'Type', host: 'Host' },
        },
    },
});

const mountForm = (props: Record<string, unknown>, slots: Record<string, string> = {}) =>
    mount(AutoForm, {
        props: { modelValue: {}, ...props },
        slots,
        global: { plugins: [ElementPlus, i18n] },
    });

const mountDialog = (props: Record<string, unknown>) =>
    mount(AutoFormDialog, {
        props: { visible: false, ...props },
        global: { plugins: [ElementPlus, i18n], mocks: {} },
    });

// ── 控件渲染与值绑定 ────────────────────────────────────────────

describe('AutoForm 控件渲染与双向绑定', () => {
    it('基础控件全部渲染，input 输入写入 form 对象', async () => {
        const form = reactive<Record<string, any>>({});
        const wrapper = mountForm({
            modelValue: form,
            items: [
                { prop: 'name', label: 'fields.name', type: 'input' },
                { prop: 'pwd', label: 'fields.name', type: 'password' },
                { prop: 'num', label: 'fields.name', type: 'number' },
                { prop: 'desc', label: 'fields.name', type: 'textarea' },
                { prop: 'sw', label: 'fields.name', type: 'switch' },
                { prop: 'tags', label: 'fields.name', type: 'tags' },
            ] as AutoFormItem[],
        });
        await flushPromises();
        expect(wrapper.find('input[type="password"]').exists()).toBe(true);
        expect(wrapper.find('.el-textarea').exists()).toBe(true);
        expect(wrapper.find('.el-switch').exists()).toBe(true);

        await wrapper.find('input[type="text"]').setValue('hello');
        expect(form.name).toBe('hello');
    });

    it('monaco 字段是异步控件：解析完成后渲染，并透传值与只读位', async () => {
        const form = reactive<Record<string, any>>({ script: 'select 1' });
        const wrapper = mountForm({
            modelValue: form,
            items: [{ prop: 'script', label: 'fields.name', type: 'monaco', props: { language: 'sql' } }] as AutoFormItem[],
        });
        // 异步控件：字段 chunk 经真实动态 import 加载，需轮询等待解析与重渲染
        await vi.waitFor(() => expect(wrapper.find('.monaco-stub').exists()).toBe(true));
        const editor = wrapper.findComponent({ name: 'MonacoEditorStub' });
        expect(editor.props('modelValue')).toBe('select 1');
        expect(editor.props('options')).toEqual({ readOnly: false });
    });

    it('select 渲染静态 options 且 label 经 $t，选择写入 form', async () => {
        const form = reactive<Record<string, any>>({});
        const wrapper = mountForm({
            modelValue: form,
            items: [
                {
                    prop: 'type',
                    label: 'fields.type',
                    type: 'select',
                    options: [
                        { value: 1, label: 'fields.name' },
                        { value: 2, label: 'Raw Label' },
                    ],
                },
            ] as AutoFormItem[],
        });
        await flushPromises();
        // happy-dom 中 el-select 输入框可聚焦展开；直接断言 option 经下拉渲染（el-select 的 dropdown teleport 到 body）
        const select = wrapper.findComponent({ name: 'ElSelect' });
        expect(select.exists()).toBe(true);
        // label 翻译在 option 渲染时进行，通过下拉实例验证
        select.vm.$nextTick;
        await select.trigger('click');
        await flushPromises();
        const options = document.body.querySelectorAll('.el-select-dropdown__item');
        expect(options.length).toBe(2);
        expect(options[0].textContent).toContain('Name');
        expect(options[1].textContent).toContain('Raw Label');

        await select.vm.handleOptionSelect({ value: 1, label: 'Name' });
        await flushPromises();
        expect(form.type).toBe(1);
    });

    it('radio 渲染静态 options 并应用 excludeValues', () => {
        const wrapper = mountForm({
            items: [
                {
                    prop: 'mode',
                    label: 'fields.type',
                    type: 'radio',
                    options: [
                        { value: 'a', label: 'A' },
                        { value: 'b', label: 'B' },
                        { value: 'c', label: 'C' },
                    ],
                    excludeValues: ['c'],
                },
            ] as AutoFormItem[],
        });
        const radios = wrapper.findAll('.el-radio');
        expect(radios.length).toBe(2);
        expect(radios.map((r) => r.text())).toEqual(['A', 'B']);
    });

    // 技术标识/用户数据只是长得像 i18n key（如对象种类 db.table 撞上「表」词条）：
    // raw 选项必须按原文渲染，否则同一下拉里一半译一半不译，与列表/筛选的展示也对不上
    it('raw 选项按原文渲染，不走 $t（select 与 radio 同口径）', async () => {
        const wrapper = mountForm({
            items: [
                { prop: 'kind', label: 'fields.type', type: 'select', options: [{ value: 'db.table', label: 'fields.name', raw: true }] },
                { prop: 'mode', label: 'fields.type', type: 'radio', options: [{ value: 'a', label: 'fields.name', raw: true }] },
            ] as AutoFormItem[],
        });
        await flushPromises();

        expect(wrapper.find('.el-radio').text()).toBe('fields.name');
        // 下拉项 teleport 到 body，会与同文件前面用例留下的弹层混在一起：按组件树取 label 更准
        const labels = wrapper.findAllComponents({ name: 'ElOption' }).map((opt) => opt.props('label'));
        expect(labels).toContain('fields.name');
        expect(labels).not.toContain('Name');
    });

    // 子类型/引擎一类的选项，光看文字要逐个读；声明 icon 后选项行与收起态的选中值都带图标，
    // 与列表同形（图标名由使用方注册表解析，AutoForm 只按声明渲染）
    it('选项声明 icon 时下拉项与选中态都渲染图标，未声明的选项不留空位', async () => {
        const form = reactive<Record<string, any>>({ engine: 'mysql' });
        const wrapper = mountForm({
            modelValue: form,
            items: [
                {
                    prop: 'engine',
                    label: 'fields.type',
                    type: 'select',
                    options: [
                        { value: 'mysql', label: 'MySQL', icon: 'icon db/mysql', raw: true },
                        { value: 'other', label: 'fields.name', raw: true },
                    ],
                },
            ] as AutoFormItem[],
        });
        await flushPromises();

        // 下拉面板 teleport 到 body，按组件树取（DOM 查询看不到传送节点）
        const names = wrapper.findAllComponents({ name: 'SvgIconStub' }).map((i) => i.props('name'));
        // 选中态 1 个 + 选项行 1 个（无 icon 的选项不渲染图标位）
        expect(names).toHaveLength(2);
        expect(names.every((n) => n === 'icon db/mysql')).toBe(true);
    });

    it('enum 渲染枚举选项并应用 excludeValues', () => {
        const wrapper = mountForm({
            items: [
                {
                    prop: 'level',
                    label: 'fields.type',
                    type: 'enum',
                    enums: { A: new EnumValue('a', 'A'), B: new EnumValue('b', 'B') },
                    excludeValues: ['b'],
                },
            ] as AutoFormItem[],
        });
        const options = wrapper.findAllComponents({ name: 'ElOption' });
        expect(options.length).toBe(1);
        expect(options[0].props('value')).toBe('a');
    });

    it('multiEnum 走多选下拉控件：options 渲染且透传 multiple（不回退输入框）', async () => {
        const form = reactive<Record<string, any>>({ tags: ['a'] });
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const wrapper = mountForm({
            modelValue: form,
            items: [
                {
                    prop: 'tags',
                    label: 'fields.type',
                    type: 'multiEnum',
                    multiple: true,
                    options: [
                        { value: 'a', label: 'A' },
                        { value: 'b', label: 'B' },
                    ],
                },
            ] as AutoFormItem[],
        });
        await flushPromises();

        const select = wrapper.findComponent({ name: 'ElSelect' });
        expect(select.exists()).toBe(true);
        expect(select.props('multiple')).toBe(true);
        expect(wrapper.findAllComponents({ name: 'ElOption' }).map((o) => o.props('value'))).toEqual(['a', 'b']);
        expect(warn).not.toHaveBeenCalledWith(expect.stringContaining('未注册的控件类型'));
        warn.mockRestore();
    });

    it('嵌套路径 prop 写入 form 的嵌套对象', async () => {
        const form = reactive<Record<string, any>>({});
        const wrapper = mountForm({ modelValue: form, items: [{ prop: 'meta.icon', label: 'fields.name', type: 'input' }] as AutoFormItem[] });
        await flushPromises();
        await wrapper.find('input').setValue('icon-value');
        expect(form.meta.icon).toBe('icon-value');
    });

    it('custom 类型渲染具名插槽并透传 form/item', () => {
        const wrapper = mountForm(
            { items: [{ prop: 'custom', type: 'custom', slot: 'myField' }] as AutoFormItem[] },
            { myField: `<template #default="{ form, item }"><div class="custom-stub">{{ item.prop }}-{{ form.extra ?? 'none' }}</div></template>` }
        );
        expect(wrapper.find('.custom-stub').text()).toBe('custom-none');
    });

    it('divider 渲染分隔标题（非字段无 form-item）', () => {
        const wrapper = mountForm({ items: [{ type: 'divider', label: 'fields.name' }] as AutoFormItem[] });
        expect(wrapper.find('.el-divider__text').text()).toBe('Name');
    });
});

// ── 显隐 / 必填 / 禁用联动 ──────────────────────────────────────

describe('AutoForm 显隐与校验联动', () => {
    it('when 为 false 的字段不渲染但保留 form 值，翻转后恢复渲染', async () => {
        const form = reactive<Record<string, any>>({ extra: 'keep', mode: 'off' });
        const wrapper = mountForm({
            modelValue: form,
            items: [
                { prop: 'mode', label: 'fields.type', type: 'input' },
                { prop: 'extra', label: 'fields.name', type: 'input', when: (f) => f.mode === 'on' },
            ] as AutoFormItem[],
        });
        await flushPromises();
        const inputs = wrapper.findAll('input');
        // 仅 mode 字段可见
        expect(inputs.length).toBe(1);
        expect(form.extra).toBe('keep');

        form.mode = 'on';
        await flushPromises();
        expect(wrapper.findAll('input').length).toBe(2);
    });

    it('动态 required：条件满足时生成必填规则与星号，条件翻转后规则消失', async () => {
        const form = reactive<Record<string, any>>({ host: '', mode: 'on' });
        const wrapper = mountForm({
            modelValue: form,
            items: [{ prop: 'host', label: 'fields.host', type: 'input', required: (f) => f.mode === 'on' }] as AutoFormItem[],
        });
        await flushPromises();
        // 必填星号显示 + 必填规则生成（happy-dom 下 el-form 全量校验不收集 fields，用 form-item 级校验锁定规则行为）
        expect(wrapper.find('.el-form-item.is-required').exists()).toBe(true);
        const rules = (wrapper.findComponent({ name: 'ElForm' }).props('rules') as Record<string, unknown[]>).host;
        expect(rules?.[0]).toMatchObject({ required: true });

        // 条件翻转后不再必填：星号与规则同时消失
        form.mode = 'off';
        await flushPromises();
        expect(wrapper.find('.el-form-item.is-required').exists()).toBe(false);
        expect((wrapper.findComponent({ name: 'ElForm' }).props('rules') as Record<string, unknown[]>).host).toBeUndefined();
    });

    it('规则对象变化不得触发整表校验：el-form 的 validate-on-rule-change 必须显式关掉', async () => {
        const form = reactive<Record<string, any>>({ host: '', mode: 'on' });
        const wrapper = mountForm({
            modelValue: form,
            items: [{ prop: 'host', label: 'fields.host', type: 'input', required: (f) => f.mode === 'on' }] as AutoFormItem[],
        });
        await flushPromises();
        // 函数式 required 让 formRules 依赖该表单值，值一变就产出新的规则对象；element-plus 默认
        // validate-on-rule-change=true 会借此对整表跑一次 validate()（改一个下拉框，其他未填必填项全部标红，
        // 宿主回填表单时则是抽屉一打开就满屏红）。happy-dom 下 el-form 全量校验不收集 fields，
        // 标红结果在 DOM 上不可观测，故锁定接线本身
        expect(wrapper.findComponent({ name: 'ElForm' }).props('validateOnRuleChange')).toBe(false);
    });

    it('自定义 validate 函数包装为 validator 规则：true 通过，false/string 产生错误', async () => {
        const wrapper = mountForm({
            items: [{ prop: 'name', label: 'fields.name', type: 'input', validate: (v) => (v === 'bad' ? 'common.invalidValue' : true) }] as AutoFormItem[],
        });
        await flushPromises();
        // 同步调用包装后的 validator，锁定 true→通过、string→i18n 错误 的语义
        const validator = ((
            wrapper.findComponent({ name: 'ElForm' }).props('rules') as Record<
                string,
                Array<{ validator: (r: unknown, v: unknown, cb: (e?: Error) => void) => void }>
            >
        ).name ?? [])[0]?.validator;
        expect(validator).toBeTypeOf('function');
        const cb = vi.fn();
        validator({}, 'bad', cb);
        expect(cb).toHaveBeenCalledWith(expect.any(Error));
        validator({}, 'good', cb);
        expect(cb).toHaveBeenCalledWith();
    });

    // required 只为星号与兜底存在；自定义 validate 的文案才是字段真正的「没填好」说明。
    // el-form 展示首条失败规则，所以顺序错了用户就会看到「请输入作用域」这种引导输入的错误提示
    it('required + validate 共存时自定义规则排在前（展示更准确的文案）', async () => {
        const wrapper = mountForm({
            items: [
                {
                    prop: 'scopeRefs',
                    label: 'fields.name',
                    type: 'custom',
                    required: true,
                    validate: (v) => (Array.isArray(v) && v.length > 0 ? true : 'common.scopeRequiredKey'),
                },
            ] as AutoFormItem[],
        });
        await flushPromises();
        const rules = wrapper.findComponent({ name: 'ElForm' }).props('rules') as Record<string, Array<Record<string, unknown>>>;
        expect(typeof rules.scopeRefs[0].validator).toBe('function');
        expect(rules.scopeRefs[1].required).toBe(true);
        // 空数组：两条规则都失败，首条必须是自定义文案
        const cb = vi.fn();
        (rules.scopeRefs[0].validator as (r: unknown, v: unknown, c: (e?: Error) => void) => void)({}, [], cb);
        expect(cb).toHaveBeenCalledWith(new Error('common.scopeRequiredKey'));
    });

    it('异步 validate（Promise）：resolve true 通过，resolve string/reject 产生错误（远程重名场景）', async () => {
        const wrapper = mountForm({
            items: [
                { prop: 'name', label: 'fields.name', type: 'input', validate: async (v) => (v === 'dup' ? 'common.duplicate' : true) },
                { prop: 'conn', label: 'fields.host', type: 'input', validate: (v) => (v === 'fail' ? Promise.reject(new Error('net')) : true) },
            ] as AutoFormItem[],
        });
        await flushPromises();
        const rules = wrapper.findComponent({ name: 'ElForm' }).props('rules') as Record<
            string,
            Array<{ validator: (r: unknown, v: unknown, cb: (e?: Error) => void) => void }>
        >;
        const nameValidator = rules.name[0].validator;
        const connValidator = rules.conn[0].validator;
        expect(nameValidator).toBeTypeOf('function');
        const cb = vi.fn();
        // resolve true → 通过（异步回调，flushPromises 后断言）
        nameValidator({}, 'ok', cb);
        await flushPromises();
        expect(cb).toHaveBeenCalledWith();
        // resolve string → i18n 错误文案
        nameValidator({}, 'dup', cb);
        await flushPromises();
        expect(cb).toHaveBeenLastCalledWith(expect.any(Error));
        // reject → 回退字段默认文案（label 翻译），不产生 unhandled rejection
        connValidator({}, 'fail', cb);
        await flushPromises();
        expect(cb).toHaveBeenLastCalledWith(expect.any(Error));
    });

    it('validateField 单字段校验契约：AutoForm 与 Dialog/Drawer expose 均暴露且可调用', async () => {
        const wrapper = mountForm({ items: [{ prop: 'name', label: 'fields.name', type: 'input', required: true }] as AutoFormItem[] });
        await flushPromises();
        expect(typeof (wrapper.vm as any).validateField).toBe('function');
        // happy-dom 下 fields 收集受限，仅验证可调用（reject 也视为已触达底层实现）
        await (wrapper.vm as any).validateField('name').catch?.(() => {});

        const dialog = mountDialog({ visible: false, items: [{ prop: 'name', type: 'input' }] as AutoFormItem[] });
        await flushPromises();
        expect(typeof (dialog.vm as any).validateField).toBe('function');
        const drawer = mount(AutoFormDrawer, {
            props: { visible: false, items: [{ prop: 'name', type: 'input' }] as AutoFormItem[] },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        expect(typeof (drawer.vm as any).validateField).toBe('function');
    });

    it('全局 readonly 下所有控件禁用', async () => {
        const wrapper = mountForm({
            readonly: true,
            items: [
                { prop: 'name', label: 'fields.name', type: 'input' },
                { prop: 'sw', label: 'fields.name', type: 'switch' },
            ] as AutoFormItem[],
        });
        await flushPromises();
        expect(wrapper.find('input').attributes('disabled')).toBeDefined();
        expect(wrapper.find('.el-switch').classes()).toContain('is-disabled');
    });

    it('optionDisabled 联动禁用指定选项', () => {
        const wrapper = mountForm({
            items: [
                {
                    prop: 'type',
                    label: 'fields.type',
                    type: 'select',
                    options: [
                        { value: 'a', label: 'A' },
                        { value: 'b', label: 'B' },
                    ],
                    optionDisabled: (v) => v === 'b',
                },
            ] as AutoFormItem[],
        });
        const optionComps = wrapper.findAllComponents({ name: 'ElOption' });
        expect(optionComps[0].props('disabled')).toBe(false);
        expect(optionComps[1].props('disabled')).toBe(true);
    });
});

// ── options 异步加载 ────────────────────────────────────────────

describe('AutoForm options 异步加载', () => {
    it('异步 options 加载完成渲染选项，函数依赖 form 值', async () => {
        const form = reactive<Record<string, any>>({});
        const loader = vi.fn(async () => [{ value: 'x', label: 'X' }]);
        const wrapper = mountForm({
            modelValue: form,
            items: [{ prop: 'dep', label: 'fields.type', type: 'select', options: loader }] as AutoFormItem[],
        });
        await flushPromises();
        expect(loader).toHaveBeenCalledWith(form);
        expect(wrapper.findAllComponents({ name: 'ElOption' }).length).toBe(1);
    });
});

// ── Tab 布局 ────────────────────────────────────────────────────

describe('AutoForm Tab 布局', () => {
    const tabs: AutoFormTab[] = [
        { name: 'basic', label: 'fields.name', items: [{ prop: 'a', label: 'fields.name', type: 'input' }] },
        { name: 'adv', label: 'fields.type', items: [{ prop: 'b', label: 'fields.type', type: 'input' }] },
    ];

    it('tabs 渲染并自动激活第一个 Tab（update:activeTab 事件通知外部）', async () => {
        const onActiveTab = vi.fn();
        const wrapper = mountForm({ tabs, 'onUpdate:activeTab': onActiveTab });
        await flushPromises();
        expect(wrapper.findAll('.el-tabs__item').length).toBe(2);
        expect(onActiveTab).toHaveBeenCalledWith('basic');
    });

    it('Tab 禁用支持静态布尔与动态函数', () => {
        const wrapper = mountForm({
            tabs: [
                { name: 'a', label: 'fields.name', items: [], disabled: true },
                { name: 'b', label: 'fields.name', items: [], disabled: (f: any) => f.lock === true },
            ],
        });
        const items = wrapper.findAll('.el-tabs__item');
        expect(items[0].classes()).toContain('is-disabled');
        expect(items[1].classes()).not.toContain('is-disabled');
    });

    it('schema 内置 tabs 编译渲染', () => {
        const schema: AutoFormJsonSchema = { version: 1, fields: [], tabs: [{ name: 't1', label: 'fields.name', fields: [{ prop: 'p', type: 'input' }] }] };
        const wrapper = mountForm({ schema });
        expect(wrapper.find('.el-tabs__item').exists()).toBe(true);
        expect(wrapper.findAll('input').length).toBe(1);
    });
});

// ── group 分组布局 ──────────────────────────────────────────────

describe('AutoForm group 分组布局', () => {
    it('group 渲染标题/描述/容器，组内字段正常渲染', () => {
        const wrapper = mountForm({
            items: [
                { type: 'group', label: 'fields.name', groupDescription: 'fields.type' },
                { prop: 'a', label: 'fields.name', type: 'input' },
            ] as AutoFormItem[],
        });
        expect(wrapper.text()).toContain('Name');
        expect(wrapper.find('.rounded-lg').exists()).toBe(true);
        expect(wrapper.find('.rounded-lg input').exists()).toBe(true);
    });

    it('组内字段全部被 when 隐藏时不渲染空壳容器（动态翻转生效）', async () => {
        const form = reactive<Record<string, any>>({ mode: 'off' });
        const wrapper = mountForm({
            modelValue: form,
            items: [
                { prop: 'mode', label: 'fields.type', type: 'input' },
                { type: 'group', label: 'fields.name' },
                { prop: 'hidden1', label: 'fields.name', type: 'input', when: (f) => f.mode === 'on' },
                { prop: 'hidden2', label: 'fields.name', type: 'input', when: (f) => f.mode === 'on' },
            ] as AutoFormItem[],
        });
        await flushPromises();
        expect(wrapper.find('.rounded-lg').exists()).toBe(false);

        form.mode = 'on';
        await flushPromises();
        expect(wrapper.find('.rounded-lg').exists()).toBe(true);
    });
});

// ── JSON Schema 编译渲染 ────────────────────────────────────────

describe('AutoForm JSON Schema 编译渲染', () => {
    it('schema.fields 编译为表单：label 翻译、required 星号、defaultValue 经宿主回填', async () => {
        const schema: AutoFormJsonSchema = {
            version: 1,
            fields: [
                { prop: 'host', label: 'fields.host', type: 'input', rules: { required: true } },
                { prop: 'port', label: 'fields.name', type: 'number', min: 1, max: 100 },
            ],
        };
        const wrapper = mountForm({ schema });
        await flushPromises();
        expect(wrapper.find('.el-form-item.is-required').exists()).toBe(true);
        expect(wrapper.text()).toContain('Host');
    });

    it('不支持 JSON 下发的类型（custom/enum）跳过并告警', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const wrapper = mountForm({
            schema: {
                version: 1,
                fields: [
                    { prop: 'a', type: 'custom' },
                    { prop: 'b', type: 'input' },
                ],
            },
        });
        expect(wrapper.findAll('input').length).toBe(1);
        expect(warn).toHaveBeenCalled();
        warn.mockRestore();
    });
});

// ── 宿主组件（Dialog / Drawer） ─────────────────────────────────

describe('AutoFormDialog 回填与确认流程', () => {
    it('打开时对象 data 深拷贝回填：编辑表单不污染外部行数据', async () => {
        const rowData = { name: 'orig', meta: { icon: 'a' } };
        const wrapper = mountDialog({
            visible: false,
            data: rowData,
            items: [
                { prop: 'name', type: 'input' },
                { prop: 'meta.icon', type: 'input' },
            ] as AutoFormItem[],
        });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();

        // 编辑深拷贝中的嵌套值
        const inputs = wrapper.findAll('input');
        await inputs[0].setValue('changed');
        await inputs[1].setValue('b');
        expect(rowData.name).toBe('orig');
        expect(rowData.meta.icon).toBe('a');
    });

    it('data 为 null 时按 defaultValue 回填，multiple 字段缺省为数组', async () => {
        const onConfirm = vi.fn();
        const wrapper = mountDialog({
            visible: false,
            data: null,
            items: [
                { prop: 'name', type: 'input', defaultValue: 'default-name' },
                { prop: 'ids', type: 'select', multiple: true },
            ] as AutoFormItem[],
            onConfirm,
        });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        expect((wrapper.vm as any).validate).toBeDefined();
        // 回填结果经 confirm 提交链路验证（组件调用父组件 onConfirm 处理器）
        await (wrapper.vm as any).validate();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm');
        await confirmBtn!.trigger('click');
        await flushPromises();
        expect(onConfirm).toHaveBeenCalledWith(expect.objectContaining({ name: 'default-name', ids: [] }));
    });

    it('confirm 校验期防重：pending 期间重复点击确认只触发一次提交', async () => {
        const onConfirm = vi.fn();
        const wrapper = mountDialog({ visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], onConfirm });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        // 连续同步触发两次：第一次进入校验 pending（confirming=true），第二次被守卫忽略
        const p1 = confirmBtn.trigger('click');
        const p2 = confirmBtn.trigger('click');
        await Promise.all([p1, p2]);
        await flushPromises();
        expect(onConfirm).toHaveBeenCalledTimes(1);
    });

    it('confirm 请求期防重：父组件处理器返回 Promise 期间按钮 loading 且重复点击只调一次，settle 后恢复', async () => {
        let resolveSave!: () => void;
        const onConfirm = vi.fn(() => new Promise<void>((resolve) => (resolveSave = resolve)));
        const wrapper = mountDialog({ visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], onConfirm });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await confirmBtn.trigger('click');
        await flushPromises();
        // 校验通过后调用父组件处理器并透传表单，请求 pending 期间按钮 loading
        expect(onConfirm).toHaveBeenCalledTimes(1);
        expect(onConfirm).toHaveBeenCalledWith(expect.objectContaining({ name: 'x' }));
        expect(confirmBtn.classes()).toContain('is-loading');
        // 保存请求 pending 期间重复点击被守卫
        await confirmBtn.trigger('click');
        expect(onConfirm).toHaveBeenCalledTimes(1);
        // 请求 settle 后按钮恢复（成功关弹窗 / 失败保留弹窗重提均适用）
        resolveSave();
        await flushPromises();
        expect(confirmBtn.classes()).not.toContain('is-loading');
    });

    it('confirm 保存失败（处理器 Promise reject）后按钮恢复可重试，无 unhandled rejection', async () => {
        const onConfirm = vi.fn(() => Promise.reject(new Error('save failed')));
        const wrapper = mountDialog({ visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], onConfirm });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await confirmBtn.trigger('click');
        await flushPromises();
        expect(onConfirm).toHaveBeenCalledTimes(1);
        // 失败后 loading 解除，弹窗保留供修改重提
        expect(confirmBtn.classes()).not.toContain('is-loading');
        expect(wrapper.props('visible')).toBe(true);
        // 失败后可再次提交（重新查询按钮，避免 loading 切换重渲染导致 DOM 引用过期）
        const retryBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await retryBtn.trigger('click');
        await flushPromises();
        expect(onConfirm).toHaveBeenCalledTimes(2);
    });

    it('confirmApi 统一提交：成功 → 调 API/成功提示/submitted/关闭弹窗，confirm 事件不触发', async () => {
        const confirmApi = vi.fn().mockResolvedValue(undefined);
        const wrapper = mountDialog({ visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], confirmApi });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await confirmBtn.trigger('click');
        await flushPromises();
        expect(confirmApi).toHaveBeenCalledTimes(1);
        expect(confirmApi).toHaveBeenCalledWith(expect.objectContaining({ name: 'x' }));
        // 默认提交逻辑：成功提示后通知父组件刷新并关闭弹窗（v-model 语义为 update:visible），confirm 事件不再触发
        expect(wrapper.emitted('confirm')).toBeUndefined();
        expect(wrapper.emitted('submitted')).toHaveLength(1);
        expect(wrapper.emitted('submitted')?.[0]?.[0]).toMatchObject({ name: 'x' });
        expect(wrapper.emitted('update:visible')?.at(-1)).toEqual([false]);
    });

    it('confirmApi 提交失败：弹窗保留供修改重提，按钮恢复，submitted 不触发', async () => {
        // 故意构造的提交失败会连带产品侧 [auto-form] confirmApi submit failed 日志（固有噪声），静音后断言
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
        const confirmApi = vi.fn().mockRejectedValue(new Error('save failed'));
        const wrapper = mountDialog({ visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], confirmApi });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await confirmBtn.trigger('click');
        await flushPromises();
        expect(confirmApi).toHaveBeenCalledTimes(1);
        expect(wrapper.props('visible')).toBe(true);
        expect(confirmBtn.classes()).not.toContain('is-loading');
        expect(wrapper.emitted('submitted')).toBeUndefined();
        // 失败后可再次提交（重新查询按钮，避免重渲染导致 DOM 引用过期）
        const retryBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await retryBtn.trigger('click');
        await flushPromises();
        expect(confirmApi).toHaveBeenCalledTimes(2);
        errorSpy.mockRestore();
    });

    it('confirmApi 抽屉统一提交：成功后触发 submitted 并关闭抽屉', async () => {
        const confirmApi = vi.fn().mockResolvedValue(undefined);
        const wrapper = mount(AutoFormDrawer, {
            props: { visible: false, data: null, items: [{ prop: 'name', type: 'input', defaultValue: 'x' }] as AutoFormItem[], confirmApi },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm')!;
        await confirmBtn.trigger('click');
        await flushPromises();
        expect(confirmApi).toHaveBeenCalledTimes(1);
        expect(wrapper.emitted('submitted')).toHaveLength(1);
        expect(wrapper.emitted('update:visible')?.at(-1)).toEqual([false]);
    });

    it('打开期间外部 data 引用变化不重置表单（保留用户已填内容）', async () => {
        const wrapper = mountDialog({ visible: false, data: { name: 'v1' }, items: [{ prop: 'name', type: 'input' }] as AutoFormItem[] });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        await wrapper.findAll('input')[0].setValue('user-input');

        // 外部 data 替换为新引用（如列表刷新）
        await wrapper.setProps({ data: { name: 'v2' } });
        await flushPromises();
        expect(wrapper.findAll('input')[0].element.value).toBe('user-input');

        // 关闭再打开才重新回填
        await wrapper.setProps({ visible: false });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        expect(wrapper.findAll('input')[0].element.value).toBe('v2');
    });

    it('schema 内置 tabs 场景 defaultValue 不丢失（回归锁定）', async () => {
        const schema: AutoFormJsonSchema = {
            version: 1,
            fields: [],
            tabs: [{ name: 't1', label: 'fields.name', fields: [{ prop: 'p', type: 'input', defaultValue: 'from-tab' }] }],
        };
        const onConfirm = vi.fn();
        const wrapper = mountDialog({ visible: false, data: null, schema, onConfirm });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        const confirmBtn = wrapper.findAll('button').find((b) => b.text() === 'Confirm');
        await confirmBtn!.trigger('click');
        await flushPromises();
        expect(onConfirm).toHaveBeenCalledWith(expect.objectContaining({ p: 'from-tab' }));
    });

    it('默认禁止点击遮罩关闭（防误关丢失表单）', () => {
        const wrapper = mountDialog({ visible: true, items: [{ prop: 'a', type: 'input' }] as AutoFormItem[] });
        expect(wrapper.findComponent({ name: 'ElDialog' }).props('closeOnClickModal')).toBe(false);
    });

    it('tabs 布局 + expose 方法透传可用', async () => {
        const wrapper = mountDialog({
            visible: true,
            tabs: [{ name: 'a', label: 'fields.name', items: [{ prop: 'x', type: 'input' }] }],
        });
        await flushPromises();
        expect(typeof (wrapper.vm as any).validate).toBe('function');
        expect(typeof (wrapper.vm as any).resetFields).toBe('function');
        expect(typeof (wrapper.vm as any).clearValidate).toBe('function');
        // happy-dom 下 el-form 全量校验 resolve(false/true) 均不抛错，可正常调用即验证契约
        await expect((wrapper.vm as any).validate()).resolves.toBeDefined();
    });
});

describe('AutoFormDrawer', () => {
    it('fillBody 显式建立 body→form→row→col→item 的原子类高度链', async () => {
        const wrapper = mount(AutoFormDrawer, {
            props: { visible: true, fillBody: true, items: [{ prop: 'panel', type: 'custom', fill: true }] as AutoFormItem[] },
            slots: { panel: '<div class="fill-panel" />' },
            attachTo: document.body,
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        expect(document.querySelector('.auto-form-drawer')?.classList.contains('auto-form-drawer--fill-body')).toBe(true);
        // 抽屉体横向裁、纵向滚：fill 项有下限高度，字段多/视口矮时内容会顶出箱体，
        // 两轴 hidden 会把下沿剪掉且滑不出来（内容装得下时也不会多出滚动条，不影响高度链）
        expect(Array.from(document.querySelector('.el-drawer__body')?.classList ?? [])).toEqual(
            expect.arrayContaining(['flex', 'min-h-0', 'flex-1', 'flex-col', 'overflow-x-hidden!', 'overflow-y-auto!'])
        );
        expect(document.querySelector('.el-drawer__body')?.classList.contains('overflow-hidden!')).toBe(false);
        expect(Array.from(document.querySelector('.auto-form-drawer__form')?.classList ?? [])).toEqual(
            expect.arrayContaining(['w-full', 'flex', 'flex-1', 'min-h-0', 'flex-col'])
        );
        expect(document.querySelector('.el-row.is-fill-row')).not.toBeNull();
        expect(document.querySelector('.el-col.is-fill')).not.toBeNull();
        expect(document.querySelector('.el-form-item.is-fill')).not.toBeNull();
        expect(document.querySelector('.fill-panel')).not.toBeNull();
        wrapper.unmount();
    });

    // fill 字段的 description 与控件插槽同为 .el-form-item__content 的直接子元素且都带 w-full，
    // 宿主的高度链选择器必须只认插槽包裹层（带 h-full），否则说明文字会与控件均分抽屉剩余高度
    it('fill 字段的描述文字不参与高度分配', async () => {
        const wrapper = mount(AutoFormDrawer, {
            props: {
                visible: true,
                fillBody: true,
                items: [{ prop: 'panel', type: 'custom', fill: true, description: 'common.remark' }] as AutoFormItem[],
            },
            slots: { panel: '<div class="fill-panel" />' },
            attachTo: document.body,
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        const content = document.querySelector('.el-form-item.is-fill .el-form-item__content');
        const slotWrap = content?.querySelector('div.w-full') as HTMLElement | null;
        expect(slotWrap?.classList.contains('h-full')).toBe(true);
        const desc = [...(content?.querySelectorAll('div.w-full') || [])].find((d) => d !== slotWrap);
        expect(desc?.classList.contains('text-xs')).toBe(true);
        expect(desc?.classList.contains('h-full')).toBe(false);
        // jsdom 不跑 flex 布局，高度链本身只能钉住选择器契约（浏览器真机验证看实际尺寸）
        const drawerSrc = readFileSync('src/components/auto-form/AutoFormDrawer.vue', 'utf8');
        expect(drawerSrc).toContain('.el-form-item__content > .w-full.h-full');
        // EP 的 content 默认 flex-wrap: wrap，行高由内容支撑 → 子项 flex:1 拿到的是内容高而不是剩余高
        const contentRule = drawerSrc.match(/\.el-form-item\.is-fill \.el-form-item__content\s*\{[^}]*\}/)?.[0] ?? '';
        expect(contentRule).toContain('flex-wrap: nowrap');
        expect(contentRule).toContain('flex-direction: column');
        wrapper.unmount();
    });

    it('填充字段独占栅格行：普通字段行不被拉伸，字段间不留多余空档', async () => {
        const wrapper = mount(AutoFormDrawer, {
            props: {
                visible: true,
                fillBody: true,
                items: [
                    { prop: 'name', type: 'input' },
                    { prop: 'panel', type: 'custom', fill: true },
                ] as AutoFormItem[],
            },
            slots: { panel: '<div class="fill-panel" />' },
            attachTo: document.body,
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        const rows = Array.from(document.querySelectorAll('.auto-form-drawer__form > .el-row'));
        // 普通字段与填充字段必须分行：同处一行时，该行被拉满高度后
        // 多行 flex 容器的 align-content 会把富余高度均摊到每一行，
        // 普通字段之间会凭空多出几十像素的缝隙
        expect(rows.length).toBe(2);
        expect(rows[0].querySelector('.el-col.is-fill')).toBeNull();
        expect(rows[0].classList.contains('is-fill-row')).toBe(false);
        expect(rows[1].querySelector('.el-col.is-fill')).not.toBeNull();
        expect(rows[1].classList.contains('is-fill-row')).toBe(true);
        wrapper.unmount();
    });

    it('未开启 fillBody 时不建立填充高度链，普通表单保持默认布局', async () => {
        const wrapper = mount(AutoFormDrawer, {
            props: { visible: true, items: [{ prop: 'panel', type: 'custom' }] as AutoFormItem[] },
            slots: { panel: '<div class="plain-panel" />' },
            attachTo: document.body,
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        expect(document.querySelector('.auto-form-drawer')?.classList.contains('auto-form-drawer--fill-body')).toBe(false);
        expect(document.querySelector('.el-drawer__body')?.classList.contains('overflow-hidden!')).toBe(false);
        expect(document.querySelector('.auto-form-drawer__form')?.classList.contains('flex-1')).toBe(false);
        expect(document.querySelector('.is-fill-row')).toBeNull();
        expect(document.querySelector('.plain-panel')).not.toBeNull();
        wrapper.unmount();
    });

    it('打开回填与 expose 与 Dialog 行为一致', async () => {
        const wrapper = mount(AutoFormDrawer, {
            props: { visible: false, data: { name: 'v1' }, items: [{ prop: 'name', type: 'input' }] as AutoFormItem[] },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        await wrapper.setProps({ visible: true });
        await flushPromises();
        expect(wrapper.findAll('input')[0].element.value).toBe('v1');
        expect(typeof (wrapper.vm as any).validate).toBe('function');
    });
});
