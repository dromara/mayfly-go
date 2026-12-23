/**
 * 终端回放弹窗（MachineRec）的两条取数/展示链路。
 *
 * 钉住的不变式：
 * 1. **以可见态直接挂载也必须发出列表请求**。资源树右键「终端回放」走 overlay 打开（组件挂载时 visible
 *    已为 true），此时 EP dialog 走 onMounted 分支不派发 `open` 事件；曾经把取数挂在 `@open` + `:lazy` 上，
 *    于是请求永不发出，表格停在「假空不显示」的隐藏态，用户只看到一个空壳（机器清单页那条路径
 *    visible 由 false→true，会派发 open，所以缺陷只在右键入口暴露）。
 * 2. **全屏播放器不得靠关闭列表弹窗来腾地方**。overlay 入口下 visible 变 false 会连带卸载整个组件，
 *    Teleport 里的播放器随实例一起消失，点「回放」就变成「页面什么都不剩」。
 */
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ElementPlus from 'element-plus';
import { createPinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import { defineComponent, h, reactive } from 'vue';
import MachineRec from '../MachineRec.vue';
import { machineApi } from '../api';

vi.mock('../api', () => ({
    machineApi: {
        termOpRecs: { request: vi.fn() },
    },
}));

// 播放器桩：用 vi.hoisted 避开 vi.mock 工厂提升导致的「先初始化后引用」问题
const { playerCreate, playerDispose } = vi.hoisted(() => {
    const dispose = vi.fn();
    return { playerCreate: vi.fn(() => ({ dispose })), playerDispose: dispose };
});
vi.mock('asciinema-player', () => ({ create: playerCreate }));
vi.mock('@/common/request', () => ({ getFileUrl: (key: string) => `/sys/files/${key}` }));

const i18n = createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'zh', messages: { zh: {} } });

const fileInfoStub = { props: { fileKey: String }, template: '<span class="file-stub">{{ fileKey }}</span>' };

const mountRec = (machineCode = 'machine_1', visible = true) =>
    mount(MachineRec, {
        props: { visible, machineCode, title: 'aliyun => 59.110.115.25' },
        global: {
            plugins: [ElementPlus, i18n, createPinia()],
            mocks: { $t: (key: string) => key },
            stubs: {
                // 弹窗壳桩成常驻渲染，聚焦「表格是否自己发起取数」而非 dialog 动画
                ElDialog: { props: ['modelValue', 'title'], template: '<div class="dialog-stub"><slot /></div>' },
                // Teleport 透传成普通 div，否则全屏播放器会被 portal 到 body 之外、wrapper 读不到
                Teleport: { template: '<div class="teleport-stub"><slot /></div>' },
                FileInfo: fileInfoStub,
            },
        },
    });

/**
 * 不桩弹窗壳：需要真实 el-dialog 的「未打开不渲染内容」语义来验机器清单页那条路径。
 *
 * 开合由宿主用响应式状态驱动，而不是 wrapper.setProps：MachineList.vue 里的 <machine-rec> 常驻且无
 * v-if（v-model:visible 切换同一个实例），宿主驱动才是真实形态；顺带绕开 VTU 的 setProps 类型
 * 不包含 defineModel 生成 prop 这个限制（写 setProps 过不了 vue-tsc）。
 */
const mountRecHost = (machineCode = '', visible = false) => {
    const host = reactive({ machineCode, visible });
    const Host = defineComponent({
        setup: () => () =>
            h(MachineRec, {
                machineCode: host.machineCode,
                visible: host.visible,
                'onUpdate:visible': (val: boolean) => (host.visible = val),
                title: 'aliyun => 59.110.115.25',
            }),
    });
    const wrapper = mount(Host, {
        global: {
            plugins: [ElementPlus, i18n, createPinia()],
            mocks: { $t: (key: string) => key },
            stubs: { Teleport: { template: '<div class="teleport-stub"><slot /></div>' }, FileInfo: fileInfoStub },
        },
    });
    return { host, wrapper };
};

describe('MachineRec 终端回放列表取数', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.mocked(machineApi.termOpRecs.request).mockResolvedValue({
            list: [{ id: 191, creator: 'admin', fileKey: 'a05f3e18' }],
            total: 1,
        } as any);
    });

    it('以可见态直接挂载时立即加载该机器的终端操作记录', async () => {
        const wrapper = mountRec('machine_1');
        await flushPromises();

        expect(machineApi.termOpRecs.request).toHaveBeenCalledTimes(1);
        expect(vi.mocked(machineApi.termOpRecs.request).mock.calls[0][0]).toMatchObject({ machineCode: 'machine_1' });
        // 数据落到表格：曾经这里连表头都没渲染出来
        expect(wrapper.text()).toContain('admin');
    });

    it('查询条件用挂载时的 machineCode，不残留上一台机器', async () => {
        mountRec('machine_7');
        await flushPromises();

        expect(vi.mocked(machineApi.termOpRecs.request).mock.calls[0][0]).toMatchObject({ machineCode: 'machine_7' });
    });

    it('点行内「回放」开全屏播放器，且不关闭列表弹窗（overlay 入口下关闭会连带卸载播放器）', async () => {
        const wrapper = mountRec('machine_1');
        await flushPromises();

        // 行内动作文案走的是全局 i18n 单例（真实语言包），不随本用例的 i18n 插件而变，两种形态都接
        const playBtn = wrapper.findAll('button').find((b) => ['回放', 'machine.playback'].includes(b.text().trim()));
        expect(playBtn, '行内操作列应渲染「回放」入口').toBeTruthy();

        await playBtn!.trigger('click');
        await flushPromises();

        expect(wrapper.find('.rec-player-fullscreen').exists()).toBe(true);
        expect(playerCreate).toHaveBeenCalledTimes(1);
        // 关键：不得 emit update:visible=false，否则注册表会移除 overlay、整个组件被卸载
        expect((wrapper.emitted('update:visible') ?? []).some(([val]) => val === false)).toBe(false);

        // 收起播放器回到列表，弹窗全程未关
        await wrapper.find('.rec-player__header button').trigger('click');
        await flushPromises();
        expect(wrapper.find('.rec-player-fullscreen').exists()).toBe(false);
        expect(playerDispose).toHaveBeenCalledTimes(1);
        expect(wrapper.find('.dialog-stub').exists()).toBe(true);
    });

    it('先隐藏后打开（机器清单页入口）同样取数，且用的是打开时的 machineCode', async () => {
        const { host } = mountRecHost('', false);
        await flushPromises();
        // 弹窗未打开时表格还没挂载，不应提前发请求
        expect(machineApi.termOpRecs.request).not.toHaveBeenCalled();

        host.machineCode = 'machine_3';
        host.visible = true;
        await flushPromises();

        expect(machineApi.termOpRecs.request).toHaveBeenCalledTimes(1);
        expect(vi.mocked(machineApi.termOpRecs.request).mock.calls[0][0]).toMatchObject({ machineCode: 'machine_3' });
    });
});
