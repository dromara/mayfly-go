import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent } from 'vue';
import { useUserInfo } from '@/store/userInfo';

// 资源卡只在挂载时取一次列表，这里直接把一个总数喂进去，验证它是否真的上报到父级
const dbRequestMock = vi.hoisted(() => vi.fn());

vi.mock('@/views/ops/resource', () => ({
    resourceApi: {
        page: {
            request: dbRequestMock,
        },
    },
    // Base.vue 默认项与点击跳转依赖这两个导出，桩成空实现避免真实取数/路由
    openResourceWorkspace: vi.fn(),
    variantIconOf: vi.fn(() => undefined),
}));

import Database from '../resources/Database.vue';
import { openResourceWorkspace } from '@/views/ops/resource';

/**
 * 首页「资源总数」= 8 张资源卡各自上报的 total 之和。
 *
 * 资源卡外层（Database.vue 等）没有声明 loaded/failed 事件，监听器靠 attrs 透传到根节点 Base.vue 的 emits。
 * 这条链路一旦被后续改动打断（外层加根节点、改成多根模板），首屏不会报错，只会永远显示「—」，
 * 因此这里用真实挂载把「包装组件 → Base → 父级」的透传钉住
 */
const mountWithParent = (permissions: string[] = ['resource:base'], menuCodes: string[] = []) => {
    const pinia = createPinia();
    setActivePinia(pinia);
    useUserInfo().userInfo = { username: 'admin', name: '管理员', permissions, menuCodes };

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: '/', component: { template: '<div />' } }],
    });

    const Parent = defineComponent({
        components: { Database },
        data() {
            return { totals: [] as number[], failedCount: 0 };
        },
        methods: {
            onLoaded(total: number) {
                this.totals.push(total);
            },
            onFailed() {
                this.failedCount += 1;
            },
        },
        template: '<Database :resource-type="2" @loaded="onLoaded" @failed="onFailed" />',
    });

    const wrapper = mount(Parent, {
        global: {
            plugins: [pinia, router, ElementPlus],
            mocks: { $t: (key: string) => key },
        },
    });
    return { wrapper, vm: wrapper.vm as unknown as { totals: number[]; failedCount: number } };
};

describe('资源卡总数上报与三态', () => {
    beforeEach(() => {
        dbRequestMock.mockReset();
        dbRequestMock.mockResolvedValue({ list: [], total: 7 });
        vi.mocked(openResourceWorkspace).mockClear();
    });

    it('加载完成后把 total 透传给父级监听器', async () => {
        const { wrapper, vm } = mountWithParent();

        await flushPromises();

        expect(vm.totals).toEqual([7]);
        expect(wrapper.text()).toContain('7');
        expect(wrapper.find('.resource-tile.is-failed').exists()).toBe(false);
        // 统一资源分页接口按资源类型取数（Db=2）
        expect(dbRequestMock).toHaveBeenCalledWith({ type: 2, pageSize: 6, pageNum: 1 });
    });

    it('资源卡点击按入口判定：只有 /my-resource 菜单（缺 resource:base）也可跳转，两者皆无时不跳转', async () => {
        dbRequestMock.mockResolvedValue({ list: [{ code: 'db1', name: 'db1', tags: ['default/'] }], total: 7 });
        const allowed = mountWithParent(['machine:base'], ['/my-resource']);
        await flushPromises();
        await allowed.wrapper.find('.resource-tile').trigger('click');
        expect(openResourceWorkspace).toHaveBeenCalledTimes(1);

        vi.mocked(openResourceWorkspace).mockClear();
        const denied = mountWithParent(['machine:base'], []);
        await flushPromises();
        await denied.wrapper.find('.resource-tile').trigger('click');
        expect(openResourceWorkspace).not.toHaveBeenCalled();
    });

    it('0 个资源时不保留空卡占位（0 类型由首页统一隐藏，全空时换接入引导）', async () => {
        dbRequestMock.mockResolvedValueOnce({ list: [], total: 0 });
        const { wrapper, vm } = mountWithParent();

        await flushPromises();

        expect(vm.totals).toEqual([0]);
        expect(wrapper.find('.resource-tile').exists()).toBe(false);
    });

    it('加载失败不当作 0 隐藏：渲染失败卡并上报 failed，点击卡片原样重试', async () => {
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
        dbRequestMock.mockRejectedValueOnce(new Error('network down'));
        const { wrapper, vm } = mountWithParent();

        await flushPromises();

        expect(vm.failedCount).toBe(1);
        expect(vm.totals).toEqual([]);
        const failedTile = wrapper.find('.resource-tile.is-failed');
        expect(failedTile.exists()).toBe(true);
        expect(failedTile.text()).toContain('home.resourceLoadFailed');

        // 点击失败卡重试：下一次请求成功（默认 mock total=7）
        await failedTile.trigger('click');
        await flushPromises();

        expect(wrapper.find('.resource-tile.is-failed').exists()).toBe(false);
        expect(vm.totals).toEqual([7]);
        expect(wrapper.text()).toContain('7');
        errorSpy.mockRestore();
    });

    it('宿主刷新信号经包装组件 attrs 透传到 Base 触发重取（不靠父级实例引用），同值不重取', async () => {
        const pinia = createPinia();
        setActivePinia(pinia);
        useUserInfo().userInfo = { username: 'admin', name: '管理员', permissions: ['resource:base'] };
        const wrapper = mount(Database, {
            props: { resourceType: 2, refreshNonce: 0 },
            global: { plugins: [pinia, ElementPlus], mocks: { $t: (key: string) => key } },
        });
        await flushPromises();
        expect(dbRequestMock).toHaveBeenCalledTimes(1);
        // 递增信号 → Database 根 Base 监听后重取（验证 attrs 透传链路，而非实例引用）
        await wrapper.setProps({ refreshNonce: 1 });
        await flushPromises();
        expect(dbRequestMock).toHaveBeenCalledTimes(2);
        // 同值再设不应触发重取
        await wrapper.setProps({ refreshNonce: 1 });
        await flushPromises();
        expect(dbRequestMock).toHaveBeenCalledTimes(2);
    });
});
