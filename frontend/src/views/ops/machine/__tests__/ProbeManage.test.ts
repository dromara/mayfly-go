import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ProbeManage from '../ProbeManage.vue';
import { probeApi } from '../api';

vi.mock('../api', () => ({
    probeApi: {
        types: { request: vi.fn().mockResolvedValue([{ value: 1, labelKey: 'machine.probeTypeTcp' }]) },
        list: { request: vi.fn() },
        save: { request: vi.fn() },
        delete: { request: vi.fn() },
        run: { request: vi.fn() },
        checks: { request: vi.fn() },
    },
}));
vi.mock('vue-i18n', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/hooks/useI18n', () => ({
    Msg: { success: vi.fn(), deleteSuccess: vi.fn() },
    useI18nCreateTitle: () => 'create',
    useI18nEditTitle: () => 'edit',
    useI18nDeleteConfirm: vi.fn(),
}));

const tableSearch = vi.fn().mockResolvedValue(undefined);
const DataTableStub = defineComponent({
    props: ['data', 'beforeQueryFn'],
    methods: { search: tableSearch },
    template: '<div class="probe-table-stub"><slot name="tableHeader" /><slot name="empty" /></div>',
});
const AutoFormStub = defineComponent({
    props: ['modelValue', 'visible', 'items', 'data', 'title'],
    template: '<div v-if="visible" class="probe-form-stub"><slot /></div>',
});

const mountProbe = () =>
    mount(ProbeManage, {
        props: { visible: true, machineCode: 'machine_7', machineName: 'aliyun' },
        global: {
            mocks: { $t: (key: string) => key },
            directives: { auth: {} },
            stubs: {
                ElDialog: { props: ['modelValue'], template: '<div class="probe-dialog-stub"><slot /></div>' },
                ElButton: {
                    props: { size: String, type: String, plain: Boolean, text: Boolean, loading: Boolean },
                    template: '<button :data-size="size" :data-type="type" :data-text="text" @click="$emit(\'click\')"><slot /></button>',
                },
                ElInput: true,
                ElTag: true,
                ElEmpty: { props: ['description'], template: '<div class="empty-stub">{{ description }}<slot /></div>' },
                DataTable: DataTableStub,
                AutoFormDrawer: AutoFormStub,
                MsgTmplSelect: true,
            },
        },
    });

describe('ProbeManage', () => {
    beforeEach(() => vi.clearAllMocks());

    it('加载后端探测类型并创建探测表单', async () => {
        const wrapper = mountProbe();
        await flushPromises();
        expect(probeApi.types.request).toHaveBeenCalledOnce();
        expect(wrapper.find('.probe-dialog-stub').exists()).toBe(true);
        expect(wrapper.find('.ops-dialog-table').exists()).toBe(true);
        await wrapper.find('button').trigger('click');
        await flushPromises();
        expect(wrapper.find('.probe-form-stub').exists()).toBe(true);
        const form = wrapper.findComponent(AutoFormStub);
        expect(form.props('data')).toMatchObject({ machineCode: 'machine_7', type: 1, intervalSeconds: 60, timeoutSeconds: 5, enabled: 1 });
        expect(form.props('items').map((item: { prop: string }) => item.prop)).toEqual(
            expect.arrayContaining(['name', 'type', 'target', 'port', 'intervalSeconds', 'timeoutSeconds', 'notifyTmplCode'])
        );
        const portItem = form.props('items').find((item: { prop: string }) => item.prop === 'port');
        expect(portItem.when({ type: 1 })).toBe(true);
        expect(portItem.when({ type: 2 })).toBe(false);
    });

    it('工具条按钮使用同一紧凑尺寸，空态提供创建入口', async () => {
        const wrapper = mountProbe();
        await flushPromises();
        const buttons = wrapper.findAll('button');
        expect(buttons[0].attributes('data-size')).toBe('small');
        expect(buttons[0].attributes('data-type')).toBe('primary');
        expect(buttons[1].attributes('data-size')).toBe('small');
        expect(buttons[1].attributes('data-text')).toBe('true');
        expect(wrapper.text()).toContain('machine.probeEmpty');
        expect(wrapper.text()).toContain('machine.probeCreate');
    });

    it('列表查询始终携带当前机器 ID', async () => {
        const wrapper = mountProbe();
        await flushPromises();
        const table = wrapper.findComponent(DataTableStub);
        expect(tableSearch).toHaveBeenCalledOnce();
        expect(table.props('beforeQueryFn')({ pageNum: 1 })).toMatchObject({ pageNum: 1, machineCode: 'machine_7' });
    });
});
