import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ExecTaskCenter from '../ExecTaskCenter.vue';
import { execTaskApi } from '../api';

vi.mock('../api', () => ({
    execTaskApi: {
        list: { request: vi.fn() },
        detail: { request: vi.fn() },
        create: { request: vi.fn() },
        delete: { request: vi.fn() },
        cancel: { request: vi.fn() },
        retry: { request: vi.fn() },
    },
}));
vi.mock('vue-i18n', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/hooks/useI18n', () => ({
    Msg: { success: vi.fn(), deleteSuccess: vi.fn() },
    useI18nConfirm: vi.fn(),
    useI18nDeleteConfirm: vi.fn(),
}));

const tableSearch = vi.fn().mockResolvedValue(undefined);
const DataTableStub = defineComponent({
    props: ['data', 'beforeQueryFn'],
    methods: { search: tableSearch },
    template: '<div class="task-table-stub"><slot name="tableHeader" /><slot name="empty" /></div>',
});
const AutoFormStub = defineComponent({
    props: ['visible', 'items', 'data'],
    template: '<div v-if="visible" class="task-form-stub"><slot /></div>',
});

const mountCenter = () =>
    mount(ExecTaskCenter, {
        props: { visible: true, machineCode: 'machine_7', machineName: 'aliyun', authCertCode: 'ac-7' },
        global: {
            mocks: { $t: (key: string) => key },
            directives: { auth: {} },
            stubs: {
                ElDialog: { props: ['modelValue'], template: '<div class="task-dialog-stub"><slot /></div>' },
                ElButton: {
                    props: { size: String, type: String, plain: Boolean, text: Boolean, loading: Boolean },
                    template: '<button :data-size="size" :data-type="type" :data-text="text" @click="$emit(\'click\')"><slot /></button>',
                },
                ElTag: true,
                ElEmpty: { props: ['description'], template: '<div class="empty-stub">{{ description }}<slot /></div>' },
                ElDescriptions: true,
                ElDescriptionsItem: true,
                ElScrollbar: true,
                DataTable: DataTableStub,
                AutoFormDrawer: AutoFormStub,
                MonacoEditor: true,
            },
        },
    });

describe('ExecTaskCenter', () => {
    beforeEach(() => vi.clearAllMocks());

    it('创建任务时携带当前机器与授权凭证', async () => {
        const wrapper = mountCenter();
        await flushPromises();
        expect(wrapper.find('.ops-dialog-table').exists()).toBe(true);
        await wrapper.find('button').trigger('click');
        await flushPromises();
        const form = wrapper.findComponent(AutoFormStub);
        expect(form.props('data')).toMatchObject({ machineCode: 'machine_7', authCertCode: 'ac-7', timeoutSeconds: 60, retryTimes: 0 });
        expect(form.props('items').map((item: { prop: string }) => item.prop)).toEqual(expect.arrayContaining(['name', 'cmd', 'timeoutSeconds', 'retryTimes']));
    });

    it('工具条按钮使用同一紧凑尺寸，空态提供创建入口', async () => {
        const wrapper = mountCenter();
        await flushPromises();
        const buttons = wrapper.findAll('button');
        expect(buttons[0].attributes('data-size')).toBe('small');
        expect(buttons[0].attributes('data-type')).toBe('primary');
        expect(buttons[1].attributes('data-size')).toBe('small');
        expect(buttons[1].attributes('data-text')).toBe('true');
        expect(wrapper.text()).toContain('machine.taskEmpty');
        expect(wrapper.text()).toContain('machine.taskCreate');
    });

    it('列表查询始终携带当前机器 ID', async () => {
        const wrapper = mountCenter();
        await flushPromises();
        const table = wrapper.findComponent(DataTableStub);
        expect(tableSearch).toHaveBeenCalledOnce();
        expect(table.props('beforeQueryFn')({ pageNum: 1 })).toMatchObject({ pageNum: 1, machineCode: 'machine_7' });
    });
});
