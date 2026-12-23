import { beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';

// 组件在 setup 同步阶段就会调接口，这里把 API 与提示层整体替掉。
// vue-i18n 不能整体替身：组件经统一分页/主题 store 间接引入真实 @/i18n，
// 其后 initI18n 需要真实的 createI18n，只覆写 useI18n。
vi.mock('vue-i18n', async (importOriginal) => {
    const actual = await importOriginal<typeof import('vue-i18n')>();
    return { ...actual, useI18n: () => ({ t: (key: string) => key }) };
});
vi.mock('@/hooks/useI18n', () => ({
    Msg: { success: vi.fn(), warning: vi.fn(), deleteSuccess: vi.fn() },
    useI18nDeleteConfirm: vi.fn(),
}));
vi.mock('../../api', () => ({
    machineApi: {
        files: { request: vi.fn() },
        addConf: { request: vi.fn() },
        delConf: { request: vi.fn() },
    },
}));

import FileConfTable from '../FileConfTable.vue';
import { machineApi } from '../../api';
import { resolveDefaultPageSize } from '@/components/pagination/size';

// 只验证数据获取时机，Element Plus 组件全部空桩（不渲染插槽，避免 jsdom 下真实表格布局开销）
const stubs = {
    ElTable: true,
    ElTableColumn: true,
    ElInput: true,
    ElButton: true,
    ElPagination: true,
    EnumSelect: true,
};

// 模板里用全局 $t，测试环境没装 i18n 插件，直接回显 key；
// 统一分页经 themeConfig store 取全局默认每页条数，需安装 pinia
const global = { stubs, plugins: [createPinia()], mocks: { $t: (key: string) => key } };

const filesRequest = machineApi.files.request as unknown as ReturnType<typeof vi.fn>;

describe('FileConfTable 配置列表拉取', () => {
    beforeEach(() => {
        filesRequest.mockReset();
    });

    /**
     * 回归：watch 是 immediate 的，setup 同步阶段就调用 getFiles。
     * getFiles 一旦写成 const 箭头函数（声明在 watch 之后）会命中 TDZ，
     * 抛「Cannot access 'getFiles' before initialization」，整个文件管理 tab 直接白掉。
     */
    it('带 machineCode 挂载即拉取配置列表，不抛错', async () => {
        filesRequest.mockResolvedValue({ list: [], total: 0 });

        const wrapper = mount(FileConfTable, { props: { machineCode: 'machine_7' }, global });
        await wrapper.vm.$nextTick();

        expect(filesRequest).toHaveBeenCalledTimes(1);
        // 每页条数统一吃全局默认值（按屏高估算），不再硬编码 8
        expect(filesRequest).toHaveBeenCalledWith({ machineCode: 'machine_7', pageNum: 1, pageSize: resolveDefaultPageSize() });

        wrapper.unmount();
    });

    it('未选机器时不请求，且清空已有列表', async () => {
        const wrapper = mount(FileConfTable, { props: { machineCode: null }, global });
        await wrapper.vm.$nextTick();

        expect(filesRequest).not.toHaveBeenCalled();

        wrapper.unmount();
    });

    it('machineCode 变化时重新拉取', async () => {
        filesRequest.mockResolvedValue({ list: [], total: 0 });

        const wrapper = mount(FileConfTable, { props: { machineCode: 'machine_7' }, global });
        await wrapper.setProps({ machineCode: 'machine_8' });
        await wrapper.vm.$nextTick();

        expect(filesRequest).toHaveBeenCalledTimes(2);
        expect(filesRequest).toHaveBeenLastCalledWith({ machineCode: 'machine_8', pageNum: 1, pageSize: resolveDefaultPageSize() });

        wrapper.unmount();
    });
});
