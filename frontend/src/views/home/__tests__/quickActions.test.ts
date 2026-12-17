import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import { createMemoryHistory, createRouter } from 'vue-router';

vi.mock('@/i18n', () => ({
    i18n: { global: { t: (key: string) => key } },
}));

import zhHome from '@/i18n/zh-cn/home';
import { useUserInfo } from '@/store/userInfo';
import QuickActions from '../components/QuickActions.vue';
import type { QuickActionItem } from '../types';

const mountActions = (permissions: string[]) => {
    const pinia = createPinia();
    setActivePinia(pinia);
    useUserInfo().userInfo = { username: 'operator', name: 'Operator', permissions };

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/flow/procinsts', name: 'ProcinstList', component: { template: '<div />' } },
            { path: '/ai/assistant', name: 'AiAssistant', component: { template: '<div />' } },
            { path: '/my-resource', name: 'ResourceOp', component: { template: '<div />' } },
            { path: '/:pathMatch(.*)*', name: 'NotFound', component: { template: '<div />' } },
        ],
    });

    const wrapper = mount(QuickActions, {
        global: {
            plugins: [
                pinia,
                router,
                createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'zh-cn', messages: { 'zh-cn': zhHome } }),
                ElementPlus,
            ],
            mocks: { $t: (key: string) => key },
        },
    });
    return wrapper;
};

/**
 * 动作可见性只看权限码：四个动作各自对应真实创建/使用权限（machine:add / db:instance:save / flow:base / ai:chat，
 * 与资源列表页「新建」按钮同源），缺码就不渲染；一个动作都没有但有 resource:base 时退回「我的资源」导航入口。
 */
describe('快捷操作动作与权限过滤', () => {
    const ALL_ACTIONS = ['machine:add', 'db:instance:save', 'flow:base', 'ai:chat'];

    it('持有全部动作权限时渲染四个动作', () => {
        const wrapper = mountActions(ALL_ACTIONS);
        expect(wrapper.findAll('.quick-action').length).toBe(4);
        expect(wrapper.text()).toContain('home.newMachine');
        expect(wrapper.text()).toContain('home.newDatabase');
        expect(wrapper.text()).toContain('home.startFlow');
        expect(wrapper.text()).toContain('home.goAiAssistant');
    });

    it('缺少 ai:chat 时隐藏 AI 助手动作', () => {
        const wrapper = mountActions(['machine:add', 'db:instance:save', 'flow:base']);
        expect(wrapper.findAll('.quick-action').length).toBe(3);
        expect(wrapper.text()).not.toContain('home.goAiAssistant');
    });

    it('缺少 machine:add 时隐藏新建机器动作', () => {
        const wrapper = mountActions(['db:instance:save', 'flow:base', 'ai:chat']);
        expect(wrapper.findAll('.quick-action').length).toBe(3);
        expect(wrapper.text()).not.toContain('home.newMachine');
    });

    it('点击创建类动作时携带就地开抽屉的意图（不再跳资源列表页）', async () => {
        const wrapper = mountActions(ALL_ACTIONS);
        await wrapper.findAll('.quick-action')[0].trigger('click');
        const [payload] = wrapper.emitted('navigate')?.[0] as [QuickActionItem];
        expect(payload.mode).toBe('dialog');
        expect(payload.dialog).toBe('machine');
        expect(payload.routeName).toBeUndefined();
    });

    it('点击发起流程时仍走路由跳转并携带创建意图 query', async () => {
        const wrapper = mountActions(ALL_ACTIONS);
        await wrapper.findAll('.quick-action')[2].trigger('click');
        const [payload] = wrapper.emitted('navigate')?.[0] as [QuickActionItem];
        expect(payload.mode).toBe('route');
        expect(payload.routeName).toBe('ProcinstList');
        expect(payload.query).toEqual({ intent: 'create' });
    });

    it('只有资源查询类权限的账号看不到任何创建动作', () => {
        const wrapper = mountActions(['resource:base', 'db:base', 'db:sqlscript:run', 'machine:terminal']);
        expect(wrapper.findAll('.quick-action').length).toBe(1);
        expect(wrapper.text()).toContain('home.goMyResource');
        expect(wrapper.text()).not.toContain('home.newMachine');
        expect(wrapper.text()).not.toContain('home.newDatabase');
    });

    it('没有任何动作权限但有 resource:base 时退回「我的资源」', () => {
        const wrapper = mountActions(['resource:base']);
        expect(wrapper.findAll('.quick-action').length).toBe(1);
        expect(wrapper.text()).toContain('home.goMyResource');
    });

    it('所有入口都无权限时展示空态而不是空面板', () => {
        const wrapper = mountActions([]);
        expect(wrapper.findAll('.quick-action').length).toBe(0);
        expect(wrapper.text()).toContain('home.noQuickAction');
    });
});
