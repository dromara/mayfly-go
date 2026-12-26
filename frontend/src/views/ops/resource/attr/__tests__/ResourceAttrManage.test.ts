import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AutoFormItem } from '@/components/auto-form/types';
import type { ResourceAttrDef, ResourceTypeDesc, ResourceTypeState } from '../../types';

// 页面只关心表单配置与交互，宿主抽屉用可捕获 props 的 stub 替代
vi.mock('@/components/auto-form', async () => {
    const { defineComponent, h } = await import('vue');
    return {
        defineFormItems: (items: unknown[]) => items,
        AutoFormDrawer: defineComponent({
            name: 'AutoFormDrawer',
            props: {
                visible: Boolean,
                title: String,
                items: { type: Array, default: () => [] },
                data: { type: Object, default: () => ({}) },
                confirmApi: Function,
                size: String,
            },
            emits: ['update:visible', 'opened', 'submitted', 'cancel'],
            setup: () => () => h('div', { class: 'auto-form-drawer-stub' }),
        }),
    };
});

// DataTable 统一承载列表：测试用轻量 stub 渲染工具栏与行内操作按钮，验证页面列声明与交互契约
vi.mock('@/components/data-table/DataTable.vue', async () => {
    const { defineComponent, h } = await import('vue');
    return {
        default: defineComponent({
            name: 'DataTableStub',
            props: {
                data: { type: Array, default: () => [] },
                columns: { type: Array, default: () => [] },
            },
            setup(props, { slots }) {
                return () =>
                    h('div', { class: 'data-table-stub' }, [
                        slots.tableHeader?.(),
                        ...(props.data as Record<string, any>[]).flatMap((row) => {
                            const actionCol = (props.columns as any[]).find((c) => c.actions);
                            return (actionCol?.actions ?? []).map((a: any) =>
                                h(
                                    'button',
                                    {
                                        class: `row-action-${a.key}`,
                                        disabled: !!a.disabled?.(row),
                                        onClick: () => a.onClick(row),
                                    },
                                    a.label
                                )
                            );
                        }),
                    ]);
            },
        }),
    };
});

// 权限判定：单测聚焦页面逻辑，统一放行
vi.mock('@/components/auth/auth', () => ({ hasPerm: () => true, hasPerms: () => ({}) }));

// SvgIcon 带样式块会触发 postcss 加载；本组件只关心类型名称
vi.mock('@/components/svg-icon/index.vue', () => ({ default: { name: 'SvgIcon', render: () => null } }));

vi.mock('vue-i18n', async (importOriginal) => ({
    ...(await importOriginal<typeof import('vue-i18n')>()),
    useI18n: () => ({ t: (key: string) => key }),
}));

const msg = vi.hoisted(() => ({
    confirm: vi.fn(),
    error: vi.fn(),
    deleteSuccess: vi.fn(),
}));
vi.mock('@/hooks/useI18n', () => ({
    useI18nConfirm: msg.confirm,
    Msg: { error: msg.error, deleteSuccess: msg.deleteSuccess },
}));

const api = vi.hoisted(() => ({
    typesRequest: vi.fn(),
    attrList: vi.fn(),
    attrState: vi.fn(),
    attrSave: vi.fn(),
    attrDel: vi.fn(),
    attrSpec: vi.fn(),
}));
/**
 * 能力声明表桩：与后端 `entity.attrDataTypeCaps` 同构。
 * 界面判据全部来自这里，所以测试必须喂它，否则能力位会全落 false（保守分支）。
 */
const caps = (value: string, over: Record<string, boolean> = {}) => ({
    value,
    labelKey: `resource.attr.dataTypes.${value}`,
    creatable: true,
    searchable: true,
    unique: true,
    listVisible: true,
    defaultValue: true,
    requiresOptions: false,
    rulesNumeric: false,
    rulesString: false,
    ...over,
});

vi.mock('@/views/ops/resource/api', () => ({
    resourceApi: { types: { request: api.typesRequest } },
    resourceAttrApi: {
        list: { request: api.attrList },
        state: { request: api.attrState },
        save: { request: api.attrSave },
        del: { request: api.attrDel },
        spec: { request: api.attrSpec },
    },
}));

const invalidateSpy = vi.hoisted(() => vi.fn());
// 资源模块按需加载与本页无关：mock 成立即完成，避免动态 import 延迟类型发布（测试只关心页面逻辑）
vi.mock('@/views/ops/resource/resourceModules', () => ({
    ensureResourceModulesLoaded: async () => {},
}));

vi.mock('@/views/ops/resource/model/useResourceTypes', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/views/ops/resource/model/useResourceTypes')>();
    return { ...actual, invalidateResourceTypes: invalidateSpy };
});

import ResourceAttrManage from '../ResourceAttrManage.vue';

const typeDesc = (type: number, key: string): ResourceTypeDesc => ({
    type,
    key,
    label: `tag.${key}`,
    icon: '',
    category: '',
    schemaVersion: 1,
    variants: [],
    capabilities: { usesAuthCert: false, requireAuthCert: false, tunnelProvider: false },
    perm: { save: '', delete: '' },
});

const TYPES: ResourceTypeDesc[] = [typeDesc(1, 'machine'), typeDesc(2, 'db')];

const def = (patch: Partial<ResourceAttrDef> = {}): ResourceAttrDef => ({
    id: 7,
    creatorId: 1,
    creator: 'admin',
    modifierId: 1,
    modifier: 'admin',
    resourceType: 0,
    attrKey: 'region',
    label: '区域',
    dataType: 'enum',
    required: false,
    uniqueAttr: false,
    searchable: true,
    listVisible: true,
    groupKey: 'custom',
    sort: 0,
    options: '',
    rules: '',
    defaultValue: '',
    description: '',
    ...patch,
});

const mountPage = () => mount(ResourceAttrManage, { global: { mocks: { $t: (key: string) => key } } });

const drawerOf = (wrapper: ReturnType<typeof mountPage>) => wrapper.findComponent({ name: 'AutoFormDrawer' });
const itemOf = (items: AutoFormItem[], prop: string) => {
    const found = items.find((i) => i.prop === prop);
    if (!found) throw new Error(`form item not found: ${prop}`);
    return found;
};
const disabledOf = (item: AutoFormItem, form: Record<string, any>) => {
    const d = item.disabled;
    return typeof d === 'function' ? d(form) : !!d;
};
const whenOf = (item: AutoFormItem, form: Record<string, any>) => {
    const w = item.when;
    return typeof w === 'function' ? w(form) : true;
};
const requiredOf = (item: AutoFormItem, form: Record<string, any>) => {
    const r = item.required;
    return typeof r === 'function' ? r(form) : !!r;
};

beforeEach(() => {
    vi.clearAllMocks();
    api.typesRequest.mockResolvedValue(TYPES);
    api.attrList.mockResolvedValue([]);
    api.attrState.mockResolvedValue([]);
    api.attrSave.mockResolvedValue({});
    api.attrDel.mockResolvedValue(undefined);
    api.attrSpec.mockResolvedValue({
        keyPattern: '^[a-z][a-zA-Z0-9_]{0,31}$',
        reservedKey: 'custom',
        dataTypes: [
            caps('string', { rulesString: true }),
            caps('text', { searchable: false, unique: false, rulesString: true }),
            caps('int', { rulesNumeric: true }),
            caps('decimal', { rulesNumeric: true }),
            caps('bool'),
            caps('enum', { requiresOptions: true, rulesString: true }),
            caps('multiEnum', { unique: false, requiresOptions: true, rulesString: true }),
            caps('date'),
            caps('datetime'),
            caps('ip', { rulesString: true }),
            caps('url', { rulesString: true }),
            caps('tags', { unique: false, rulesString: true }),
            caps('secret', { searchable: false, unique: false, listVisible: false, defaultValue: false }),
            caps('object', { creatable: false, searchable: false, unique: false, listVisible: false, defaultValue: false }),
            caps('array', { searchable: false, unique: false, listVisible: false, defaultValue: false }),
        ],
    });
    msg.confirm.mockResolvedValue(true);
});

describe('资源属性定义管理页', () => {
    it('类型列表含「所有类型通用」且列出全部已注册类型，切换类型按作用域重拉定义', async () => {
        const wrapper = mountPage();
        await flushPromises();

        expect(api.typesRequest).toHaveBeenCalledTimes(1);
        expect(api.attrState).toHaveBeenCalledTimes(1);
        expect(api.attrList).toHaveBeenCalledWith({ type: 0 });

        const items = wrapper.findAll('.resource-attr-type-item');
        expect(items.map((b) => b.attributes('data-testid'))).toEqual([
            'resource-attr-type-0',
            'resource-attr-type-1',
            'resource-attr-type-2',
        ]);
        expect(items[0].text()).toContain('resource.attr.allTypes');
        expect(wrapper.find('[data-testid="resource-attr-type-0"]').classes()).toContain('is-active');

        await wrapper.find('[data-testid="resource-attr-type-2"]').trigger('click');
        await flushPromises();
        expect(api.attrList).toHaveBeenLastCalledWith({ type: 2 });
        expect(wrapper.find('[data-testid="resource-attr-type-2"]').classes()).toContain('is-active');
        expect(wrapper.text()).toContain('tag.db');

        // 重复点击当前类型不重复请求
        const calls = api.attrList.mock.calls.length;
        await wrapper.find('[data-testid="resource-attr-type-2"]').trigger('click');
        expect(api.attrList).toHaveBeenCalledTimes(calls);
    });

    it('维护状态为 rebuilding 时全局作用域告警并禁用写操作，切到就绪类型后恢复', async () => {
        api.attrState.mockResolvedValue([
            { resourceType: 1, schemaVersion: 1, state: 2 } as ResourceTypeState,
            { resourceType: 2, schemaVersion: 1, state: 1 } as ResourceTypeState,
        ]);
        const wrapper = mountPage();
        await flushPromises();

        // 全局作用域下任一类型重建中即视为阻塞
        expect(wrapper.text()).toContain('resource.attr.rebuilding');
        expect(wrapper.find('[data-testid="resource-attr-create"]').attributes('disabled')).toBeDefined();

        await wrapper.find('[data-testid="resource-attr-type-2"]').trigger('click');
        await flushPromises();
        expect(wrapper.text()).not.toContain('resource.attr.rebuilding');
        expect(wrapper.find('[data-testid="resource-attr-create"]').attributes('disabled')).toBeUndefined();

        await wrapper.find('[data-testid="resource-attr-type-1"]').trigger('click');
        await flushPromises();
        expect(wrapper.text()).toContain('resource.attr.rebuilding');
        expect(wrapper.find('[data-testid="resource-attr-create"]').attributes('disabled')).toBeDefined();
    });

    it('维护状态为 failed 时展示错误详情', async () => {
        api.attrState.mockResolvedValue([
            { resourceType: 1, schemaVersion: 1, state: 3, lastError: 'index rebuild timeout' } as ResourceTypeState,
        ]);
        const wrapper = mountPage();
        await flushPromises();
        expect(wrapper.text()).toContain('resource.attr.stateFailed');
        expect(wrapper.text()).toContain('index rebuild timeout');
        // 失败不阻塞写操作（服务端保存时仍会 fail-closed 校验）
        expect(wrapper.find('[data-testid="resource-attr-create"]').attributes('disabled')).toBeUndefined();
    });

    it('按数据类型收口非法能力组合，并与后端校验同口径', async () => {
        const wrapper = mountPage();
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');

        const drawer = drawerOf(wrapper);
        const items = drawer.props('items') as AutoFormItem[];
        const form = drawer.props('data') as Record<string, any>;
        const dataType = itemOf(items, 'dataType');
        const uniqueAttr = itemOf(items, 'uniqueAttr');
        const searchable = itemOf(items, 'searchable');
        const listVisible = itemOf(items, 'listVisible');
        const options = itemOf(items, 'options');
        const attrKey = itemOf(items, 'attrKey');
        const resourceType = itemOf(items, 'resourceType');

        // 新建默认值：全部类型下默认归属全局，且允许显式选择归属
        expect(form).toMatchObject({ resourceType: 0, dataType: 'string', required: false, sort: 0 });
        expect(disabledOf(resourceType, form)).toBe(false);
        const typeOptions = await (resourceType.options as (f: Record<string, any>) => Promise<unknown[]>)(form);
        expect(typeOptions).toEqual([
            { value: 0, label: 'resource.attr.globalType' },
            { value: 1, label: 'tag.machine' },
            { value: 2, label: 'tag.db' },
        ]);

        // secret：密文不可检索/唯一/列表可见，且不保留默认值
        Object.assign(form, { dataType: 'secret', searchable: true, uniqueAttr: true, listVisible: true, defaultValue: 'plain' });
        dataType.onChange?.('secret', form);
        expect(form).toMatchObject({ searchable: false, uniqueAttr: false, listVisible: false, defaultValue: '' });
        expect(disabledOf(uniqueAttr, form)).toBe(true);
        expect(disabledOf(searchable, form)).toBe(true);
        expect(disabledOf(listVisible, form)).toBe(true);
        expect(whenOf(itemOf(items, 'defaultValue'), form)).toBe(false);

        // text：不可检索/唯一
        Object.assign(form, { dataType: 'text', searchable: true, uniqueAttr: true });
        dataType.onChange?.('text', form);
        expect(form).toMatchObject({ searchable: false, uniqueAttr: false });
        expect(disabledOf(uniqueAttr, form)).toBe(true);
        expect(disabledOf(searchable, form)).toBe(true);

        // multiEnum / tags：不可唯一，可检索
        for (const dt of ['multiEnum', 'tags']) {
            Object.assign(form, { dataType: dt, uniqueAttr: true });
            dataType.onChange?.(dt, form);
            expect(form.uniqueAttr).toBe(false);
            expect(disabledOf(uniqueAttr, form)).toBe(true);
            expect(disabledOf(searchable, form)).toBe(false);
        }

        // 切换类型后隐藏字段的旧配置一并清空，避免把不支持的能力配置提交给后端
        Object.assign(form, { dataType: 'enum', options: 'a=b', rules: '{"maxLength":3}' });
        dataType.onChange?.('enum', form);
        expect(form).toMatchObject({ options: 'a=b', rules: '{"maxLength":3}' });
        Object.assign(form, { dataType: 'secret', options: 'a=b', rules: '{"maxLength":3}' });
        dataType.onChange?.('secret', form);
        expect(form).toMatchObject({ options: '', rules: '' });

        // 勾选唯一自动开启可检索；取消可检索自动取消唯一
        Object.assign(form, { dataType: 'string', uniqueAttr: false, searchable: false });
        uniqueAttr.onChange?.(true, form);
        expect(form.searchable).toBe(true);
        searchable.onChange?.(false, form);
        expect(form.uniqueAttr).toBe(false);

        // 枚举项仅 enum/multiEnum 显示且必填，校验「值=显示名」逐行格式
        Object.assign(form, { dataType: 'string' });
        expect(whenOf(options, form)).toBe(false);
        expect(requiredOf(options, form)).toBe(false);
        expect(options.validate?.('bad', form)).toBe(true);

        Object.assign(form, { dataType: 'enum' });
        expect(whenOf(options, form)).toBe(true);
        expect(requiredOf(options, form)).toBe(true);
        expect(options.validate?.('prod=生产\nstaging=预发', form)).toBe(true);
        expect(options.validate?.('bad', form)).toBe('resource.attr.optionsInvalid');
        expect(options.validate?.('=生产', form)).toBe('resource.attr.optionsInvalid');
        expect(options.validate?.('prod=', form)).toBe('resource.attr.optionsInvalid');

        // attr_key 与后端同口径：小写开头 + 保留命名空间 custom
        expect(attrKey.validate?.('env', form)).toBe(true);
        expect(attrKey.validate?.('env_1', form)).toBe(true);
        expect(attrKey.validate?.('Env', form)).toBe('resource.attr.attrKeyPlaceholder');
        expect(attrKey.validate?.('1env', form)).toBe('resource.attr.attrKeyPlaceholder');
        expect(attrKey.validate?.('custom', form)).toBe('resource.attr.attrKeyPlaceholder');
        expect(attrKey.validate?.('a'.repeat(33), form)).toBe('resource.attr.attrKeyPlaceholder');

        // 新建态 attrKey/dataType 可编辑；编辑态锁定
        expect(disabledOf(attrKey, form)).toBe(false);
        expect(disabledOf(dataType, form)).toBe(false);
        Object.assign(form, { id: 7 });
        expect(disabledOf(attrKey, form)).toBe(true);
        expect(disabledOf(dataType, form)).toBe(true);
        expect(disabledOf(resourceType, form)).toBe(true);
    });

    it('列表展示归属类型列；具体类型页签下新建归属锁定当前类型', async () => {
        api.attrList.mockResolvedValue([def({ id: 1, resourceType: 0 }), def({ id: 2, resourceType: 2 })]);
        const wrapper = mountPage();
        await flushPromises();

        const table = wrapper.findComponent({ name: 'DataTableStub' });
        const cols = table.props('columns') as any[];
        const typeCol = cols.find((c) => c.prop === 'resourceType');
        expect(typeCol).toBeTruthy();
        expect(typeCol.getValueByData({ resourceType: 0 })).toBe('resource.attr.globalType');
        expect(typeCol.getValueByData({ resourceType: 2 })).toBe('tag.db');

        // 指定类型页签：新建归属固定为当前类型且不可改
        await wrapper.find('[data-testid="resource-attr-type-2"]').trigger('click');
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');
        let drawer = drawerOf(wrapper);
        let form = drawer.props('data') as Record<string, any>;
        expect(form.resourceType).toBe(2);
        expect(disabledOf(itemOf(drawer.props('items') as AutoFormItem[], 'resourceType'), form)).toBe(true);

        // 全部类型页签：默认全局归属，允许在表单里选择归属
        drawer.vm.$emit('cancel');
        await wrapper.find('[data-testid="resource-attr-type-0"]').trigger('click');
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');
        drawer = drawerOf(wrapper);
        form = drawer.props('data') as Record<string, any>;
        expect(form.resourceType).toBe(0);
        expect(disabledOf(itemOf(drawer.props('items') as AutoFormItem[], 'resourceType'), form)).toBe(false);
    });

    // 规则字段只在该类型真的支持规则时出现：填了永不生效的规则比不给入口更糟
    it('rules/options/defaultValue 字段按服务端能力位显隐', async () => {
        const wrapper = mountPage();
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');
        const drawer = drawerOf(wrapper);
        const items = drawer.props('items') as AutoFormItem[];
        const rules = itemOf(items, 'rules');
        const options = itemOf(items, 'options');
        const form = drawer.props('data') as Record<string, any>;

        const visibleFor = (dt: string) => {
            Object.assign(form, { dataType: dt });
            return { rules: whenOf(rules, form), options: whenOf(options, form) };
        };

        // 数值类：可写 min/max，无枚举项
        expect(visibleFor('int')).toEqual({ rules: true, options: false });
        expect(visibleFor('decimal')).toEqual({ rules: true, options: false });
        // 文本类：可写 pattern/长度，无枚举项
        expect(visibleFor('string')).toEqual({ rules: true, options: false });
        expect(visibleFor('url')).toEqual({ rules: true, options: false });
        // 枚举：可写文本规则且必须声明枚举项
        expect(visibleFor('enum')).toEqual({ rules: true, options: true });
        // 布尔/日期/敏感值/列表：任何规则都不生效 → 不给入口
        expect(visibleFor('bool').rules).toBe(false);
        expect(visibleFor('date').rules).toBe(false);
        expect(visibleFor('secret').rules).toBe(false);
        expect(visibleFor('array').rules).toBe(false);
    });

    it('保存时把枚举行文本序列化为 JSON 数组并刷新类型缓存', async () => {
        const wrapper = mountPage();
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');

        const drawer = drawerOf(wrapper);
        const form = drawer.props('data') as Record<string, any>;
        Object.assign(form, {
            attrKey: 'env',
            label: '环境',
            dataType: 'enum',
            required: true,
            uniqueAttr: false,
            searchable: true,
            listVisible: true,
            groupKey: 'custom',
            sort: '2',
            options: 'prod=生产\nstaging=预发',
            defaultValue: 'prod',
            description: '部署环境',
        });
        drawer.vm.$emit('opened', form);

        await (drawer.props('confirmApi') as () => Promise<void>)();

        expect(api.attrSave).toHaveBeenCalledTimes(1);
        expect(api.attrSave).toHaveBeenCalledWith({
            id: undefined,
            resourceType: 0,
            attrKey: 'env',
            label: '环境',
            dataType: 'enum',
            required: true,
            uniqueAttr: false,
            searchable: true,
            listVisible: true,
            groupKey: 'custom',
            sort: 2,
            rules: '',
            defaultValue: 'prod',
            description: '部署环境',
            options: JSON.stringify([
                { value: 'prod', label: '生产' },
                { value: 'staging', label: '预发' },
            ]),
        });
        expect(invalidateSpy).toHaveBeenCalledTimes(1);

        // 宿主提交成功后关闭抽屉并重拉列表
        const listCalls = api.attrList.mock.calls.length;
        drawer.vm.$emit('submitted');
        await flushPromises();
        expect(drawer.props('visible')).toBe(false);
        expect(api.attrList).toHaveBeenCalledTimes(listCalls + 1);
    });

    it('枚举文本非法时拒绝提交且不落库', async () => {
        const wrapper = mountPage();
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');

        const drawer = drawerOf(wrapper);
        const form = drawer.props('data') as Record<string, any>;
        Object.assign(form, { attrKey: 'env', label: '环境', dataType: 'enum', options: 'broken' });
        drawer.vm.$emit('opened', form);

        await expect((drawer.props('confirmApi') as () => Promise<void>)()).rejects.toThrow('invalid options');
        expect(msg.error).toHaveBeenCalledWith('resource.attr.optionsInvalid');
        expect(api.attrSave).not.toHaveBeenCalled();
        expect(invalidateSpy).not.toHaveBeenCalled();
    });

    it('非枚举类型提交时清空 options，密文类型不提交默认值', async () => {
        const wrapper = mountPage();
        await flushPromises();
        await wrapper.find('[data-testid="resource-attr-create"]').trigger('click');

        const drawer = drawerOf(wrapper);
        const form = drawer.props('data') as Record<string, any>;
        Object.assign(form, {
            attrKey: 'token',
            label: '令牌',
            dataType: 'secret',
            options: 'stale=遗留',
            defaultValue: 'should-not-send',
        });
        drawer.vm.$emit('opened', form);

        await (drawer.props('confirmApi') as () => Promise<void>)();
        expect(api.attrSave).toHaveBeenCalledWith(
            expect.objectContaining({ attrKey: 'token', dataType: 'secret', options: '', defaultValue: '' })
        );
    });

    it('编辑回显把枚举 JSON 还原为行文本，删除需确认后刷新', async () => {
        api.attrList.mockResolvedValue([
            def({
                id: 7,
                attrKey: 'region',
                label: '区域',
                dataType: 'enum',
                required: true,
                options: '[{"value":"cn","label":"中国"},{"value":"us","label":"美国"}]',
                defaultValue: 'cn',
                sort: 3,
            }),
        ]);
        const wrapper = mountPage();
        await flushPromises();

        const editBtn = wrapper.find('.row-action-edit');
        expect(editBtn.exists()).toBe(true);
        await editBtn.trigger('click');
        const drawer = drawerOf(wrapper);
        expect(drawer.props('data')).toMatchObject({
            id: 7,
            attrKey: 'region',
            label: '区域',
            dataType: 'enum',
            required: true,
            options: 'cn=中国\nus=美国',
            defaultValue: 'cn',
            sort: 3,
        });
        const items = drawer.props('items') as AutoFormItem[];
        expect(disabledOf(itemOf(items, 'attrKey'), drawer.props('data') as Record<string, any>)).toBe(true);
        expect(disabledOf(itemOf(items, 'dataType'), drawer.props('data') as Record<string, any>)).toBe(true);

        // 取消确认不删除
        msg.confirm.mockResolvedValueOnce(false);
        const deleteBtn = wrapper.find('.row-action-del');
        expect(deleteBtn.exists()).toBe(true);
        await deleteBtn.trigger('click');
        await flushPromises();
        expect(api.attrDel).not.toHaveBeenCalled();
        expect(invalidateSpy).not.toHaveBeenCalled();

        // 确认后删除并失效类型缓存 + 重拉列表
        const listCalls = api.attrList.mock.calls.length;
        await deleteBtn.trigger('click');
        await flushPromises();
        expect(msg.confirm).toHaveBeenLastCalledWith('resource.attr.deleteConfirm', { label: '区域' });
        expect(api.attrDel).toHaveBeenCalledWith({ id: 7 });
        expect(msg.deleteSuccess).toHaveBeenCalledTimes(1);
        expect(invalidateSpy).toHaveBeenCalledTimes(1);
        expect(api.attrList).toHaveBeenCalledTimes(listCalls + 1);
    });
});
