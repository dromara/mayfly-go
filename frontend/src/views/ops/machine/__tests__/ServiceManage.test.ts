import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, unref } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ServiceManage from '../ServiceManage.vue';
import { serviceApi } from '../api';

vi.mock('../api', () => ({
    serviceApi: {
        list: { request: vi.fn() },
        action: { request: vi.fn() },
    },
}));

vi.mock('vue-i18n', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/hooks/useI18n', () => ({ Msg: { success: vi.fn() }, useI18nConfirm: vi.fn().mockResolvedValue(true) }));

const DataTableStub = defineComponent({
    props: ['data'],
    template: `<div class="service-table-stub"><div class="service-header"><slot name="tableHeader" /></div><div class="service-empty"><slot name="empty" /></div><div class="service-data">{{ data.map((item) => item.name).join(',') }}</div></div>`,
});

const deferred = <T>() => {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((done) => (resolve = done));
    return { promise, resolve };
};

const mountDialog = (machineCode = 'machine_1', machineName = '') =>
    mount(ServiceManage, {
        props: { visible: true, machineCode, machineName },
        global: {
            mocks: { $t: (key: string) => key },
            directives: { loading: {} },
            stubs: {
                ElDialog: { props: ['modelValue', 'title'], template: '<div class="dialog-stub"><div class="dialog-title">{{ title }}</div><slot /></div>' },
                ElInput: true,
                ElButton: {
                    props: { size: String, text: Boolean, loading: Boolean },
                    template: '<button :data-size="size" :data-text="text"><slot /></button>',
                },
                ElTag: true,
                ElEmpty: { props: ['description'], template: '<div class="empty-stub">{{ description }}<slot /></div>' },
                DataTable: DataTableStub,
            },
        },
    });

describe('ServiceManage 跨机器加载隔离', () => {
    beforeEach(() => vi.clearAllMocks());

    it('以可见态直接挂载时立即加载当前机器服务', async () => {
        vi.mocked(serviceApi.list.request).mockResolvedValue([{ name: 'ssh.service' }] as any);
        const wrapper = mountDialog('machine_1', 'aliyun');
        await flushPromises();

        expect(serviceApi.list.request).toHaveBeenCalledWith({ machineCode: 'machine_1' });
        expect(wrapper.find('.service-data').text()).toBe('ssh.service');
    });

    it('切换机器后立即清空旧服务，旧请求晚到不得覆盖新机器', async () => {
        const first = deferred<any[]>();
        const second = deferred<any[]>();
        // 入参声明为 MaybeRef（请求层执行时才 unref），断言同样先 unref
        vi.mocked(serviceApi.list.request).mockImplementation((params) => (unref(params)?.machineCode === 'machine_1' ? first.promise : second.promise) as any);

        const wrapper = mountDialog('machine_1');
        await flushPromises();
        expect(wrapper.find('.ops-dialog-table').exists()).toBe(true);
        await wrapper.setProps({ machineCode: 'machine_2' });
        expect(wrapper.find('.service-data').text()).toBe('');

        second.resolve([{ name: 'machine-b.service' }]);
        await flushPromises();
        expect(wrapper.find('.service-data').text()).toBe('machine-b.service');

        first.resolve([{ name: 'machine-a.service' }]);
        await flushPromises();
        expect(wrapper.find('.service-data').text()).toBe('machine-b.service');
    });

    it('标题携带机器上下文，刷新使用紧凑文字按钮', async () => {
        const wrapper = mountDialog('machine_1', 'aliyun');
        await flushPromises();
        expect(wrapper.find('.dialog-title').text()).toBe('aliyun · machine.serviceManage');
        const refresh = wrapper.findAll('button').find((button) => button.text().includes('common.refresh'));
        expect(refresh?.attributes('data-size')).toBe('small');
        expect(refresh?.attributes('data-text')).toBe('true');
    });

    it('关闭弹窗使在途请求失效并清空服务', async () => {
        const request = deferred<any[]>();
        vi.mocked(serviceApi.list.request).mockReturnValue(request.promise as any);
        const wrapper = mountDialog('machine_1');
        await flushPromises();

        await wrapper.setProps({ visible: false });
        request.resolve([{ name: 'stale.service' }]);
        await flushPromises();
        expect(wrapper.find('.service-data').text()).toBe('');
    });
});
