import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';
import { KeepAlive, defineComponent, h, type VNode } from 'vue';
import { useCreateIntent } from '../useCreateIntent';
import { useUserInfo } from '@/store/userInfo';

const mountWithIntent = async (permissions: string[], initialQuery: Record<string, string>) => {
    const pinia = createPinia();
    setActivePinia(pinia);
    useUserInfo().userInfo = { username: 'operator', name: 'Operator', permissions };

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/machine/list', name: 'MachineList', component: { template: '<div />' } },
            { path: '/other', name: 'Other', component: { template: '<div />' } },
        ],
    });
    await router.push({ name: 'MachineList', query: initialQuery });
    await router.isReady();

    const openCreate = vi.fn();
    const Host = defineComponent({
        setup() {
            useCreateIntent('machine:add', openCreate);
            return () => h('div');
        },
    });
    mount(Host, { global: { plugins: [pinia, router] } });
    await flushPromises();
    return { router, openCreate };
};

describe('useCreateIntent 创建意图消费', () => {
    it('有权限时打开创建弹窗并清掉 intent，保留其它 query 参数', async () => {
        const { router, openCreate } = await mountWithIntent(['machine:add'], { intent: 'create', tagPath: 'default/prod/' });

        expect(openCreate).toHaveBeenCalledTimes(1);
        expect(router.currentRoute.value.query.intent).toBeUndefined();
        expect(router.currentRoute.value.query.tagPath).toBe('default/prod/');
    });

    it('权限不足时不打开弹窗，但同样把意图清掉避免重复触发', async () => {
        const { router, openCreate } = await mountWithIntent([], { intent: 'create' });

        expect(openCreate).not.toHaveBeenCalled();
        expect(router.currentRoute.value.query.intent).toBeUndefined();
    });

    it('没有 intent=create 时不触发任何动作', async () => {
        const { openCreate } = await mountWithIntent(['machine:add'], { tagPath: 'default/prod/' });
        expect(openCreate).not.toHaveBeenCalled();
    });

    it('keep-alive 页面切走后再带着 intent 进入能再次打开弹窗', async () => {
        const pinia = createPinia();
        setActivePinia(pinia);
        useUserInfo().userInfo = { username: 'operator', name: 'Operator', permissions: ['machine:add'] };

        const openCreate = vi.fn();
        const Host = defineComponent({
            name: 'MachineListPage',
            setup() {
                useCreateIntent('machine:add', openCreate);
                return () => h('div');
            },
        });
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [
                { path: '/machine/list', name: 'MachineList', component: Host },
                { path: '/other', name: 'Other', component: { template: '<div />' } },
            ],
        });
        const App = defineComponent({
            // router-view 不能再直接嵌在 keep-alive 里，走作用域插槽把解析出的页面组件交给 keep-alive
            render: () =>
                h(RouterView, null, {
                    default: ({ Component }: { Component?: VNode }) => (Component ? h(KeepAlive, null, [Component]) : null),
                }),
        });

        await router.push({ name: 'MachineList', query: { intent: 'create' } });
        await router.isReady();
        mount(App, { global: { plugins: [pinia, router] } });
        await flushPromises();
        expect(openCreate).toHaveBeenCalledTimes(1);
        expect(router.currentRoute.value.query.intent).toBeUndefined();

        // 切到其它页签（keep-alive 停用而不是卸载），再从首页带着 intent 回来
        await router.push({ name: 'Other' });
        await flushPromises();
        await router.push({ name: 'MachineList', query: { intent: 'create' } });
        await flushPromises();

        expect(openCreate).toHaveBeenCalledTimes(2);
        expect(router.currentRoute.value.query.intent).toBeUndefined();
    });
});
