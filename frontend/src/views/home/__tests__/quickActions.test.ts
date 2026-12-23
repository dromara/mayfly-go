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

const mountActions = (permissions: string[], menuCodes: string[] = []) => {
    const pinia = createPinia();
    setActivePinia(pinia);
    useUserInfo().userInfo = { username: 'operator', name: 'Operator', permissions, menuCodes };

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
 * 动作可见性只看权限码（任一命中即可见）：「新建资源」入口能保存任一资源类型就渲染（与统一
 * 资源管理页「新建」同源），发起流程/AI 助手各自对应 flow:base / ai:chat；一个动作都没有但有
 * resource:base 时退回「我的资源」导航入口。
 */
describe('快捷操作动作与权限过滤', () => {
    const ALL_ACTIONS = ['resource:machine:save', 'flow:base', 'ai:chat'];

    it('持有全部动作权限时渲染三个动作（新建资源已合并）', () => {
        const wrapper = mountActions(ALL_ACTIONS);
        expect(wrapper.findAll('.quick-action').length).toBe(3);
        expect(wrapper.text()).toContain('home.newResource');
        expect(wrapper.text()).toContain('home.startFlow');
        expect(wrapper.text()).toContain('home.goAiAssistant');
        // 不再有独立的「新建机器 / 新建数据库」入口
        expect(wrapper.text()).not.toContain('home.newMachine');
        expect(wrapper.text()).not.toContain('home.newDatabase');
        // 3 个入口时最后一个（奇数行末尾）占满整行，不留半格空位
        expect(wrapper.findAll('.quick-action')[2].classes()).toContain('is-wide');
    });

    it('缺少 ai:chat 时隐藏 AI 助手动作', () => {
        const wrapper = mountActions(['resource:machine:save', 'flow:base']);
        expect(wrapper.findAll('.quick-action').length).toBe(2);
        expect(wrapper.text()).not.toContain('home.goAiAssistant');
    });

    it('能保存任一资源类型即展示「新建资源」入口（不必同时具备机器与数据库权限）', () => {
        const wrapper = mountActions(['resource:db:save', 'flow:base', 'ai:chat']);
        expect(wrapper.findAll('.quick-action').length).toBe(3);
        expect(wrapper.text()).toContain('home.newResource');
    });

    it('点击「新建资源」以就地开抽屉意图触发（不再跳资源列表页）', async () => {
        const wrapper = mountActions(ALL_ACTIONS);
        await wrapper.findAll('.quick-action')[0].trigger('click');
        const [payload] = wrapper.emitted('navigate')?.[0] as [QuickActionItem];
        expect(payload.mode).toBe('dialog');
        expect(payload.routeName).toBeUndefined();
    });

    it('点击发起流程时仍走路由跳转并携带创建意图 query', async () => {
        const wrapper = mountActions(ALL_ACTIONS);
        await wrapper.findAll('.quick-action')[1].trigger('click');
        const [payload] = wrapper.emitted('navigate')?.[0] as [QuickActionItem];
        expect(payload.mode).toBe('route');
        expect(payload.routeName).toBe('ProcinstList');
        expect(payload.query).toEqual({ intent: 'create' });
    });

    it('只有资源查询类权限（无任一保存码）的账号看不到创建动作', () => {
        const wrapper = mountActions(['resource:base', 'db:base', 'db:sqlscript:run', 'machine:terminal']);
        expect(wrapper.findAll('.quick-action').length).toBe(1);
        expect(wrapper.text()).toContain('home.goMyResource');
        expect(wrapper.text()).not.toContain('home.newResource');
    });

    it('没有任何动作权限但有 resource:base 时退回「我的资源」', () => {
        const wrapper = mountActions(['resource:base']);
        expect(wrapper.findAll('.quick-action').length).toBe(1);
        expect(wrapper.text()).toContain('home.goMyResource');
    });

    it('只有 /my-resource 菜单授权、缺 resource:base 时也能退回「我的资源」', () => {
        const wrapper = mountActions(['machine:base'], ['/my-resource']);
        expect(wrapper.findAll('.quick-action').length).toBe(1);
        expect(wrapper.text()).toContain('home.goMyResource');
    });

    it('只剩一个入口时按常规卡片宽度停放，不横拉满整行', () => {
        const wrapper = mountActions(['resource:base']);
        expect(wrapper.find('.quick-actions').classes()).toContain('is-single');
        expect(wrapper.find('.quick-action').classes()).not.toContain('is-wide');
    });

    it('所有入口都无权限时展示空态而不是空面板', () => {
        const wrapper = mountActions([]);
        expect(wrapper.findAll('.quick-action').length).toBe(0);
        expect(wrapper.text()).toContain('home.noQuickAction');
    });
});
