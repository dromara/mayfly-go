import { readFileSync } from 'node:fs';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from 'vue-i18n';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h, onMounted } from 'vue';

// 首页时间口径走 i18n.global.t，这里只固定输出形态；组件内的 $t 用下面真实实例渲染中文
vi.mock('@/i18n', () => ({
    i18n: { global: { t: (key: string) => key } },
}));

// 各面板接口收成一个可断言调用次数的桩：无权限模块必须一个请求都不发
const apiMock = vi.hoisted(() => ({
    tasks: vi.fn(),
    alerts: vi.fn(),
    unread: vi.fn(),
    opLogs: vi.fn(),
    accountInfo: vi.fn(),
}));

vi.mock('@/views/ops/alert/api', () => ({
    alertEventApi: { list: { request: apiMock.alerts } },
}));

vi.mock('@/views/flow/api', () => ({
    procinstTaskApi: { tasks: { request: apiMock.tasks } },
}));

vi.mock('@/views/personal/api', () => ({
    personApi: { accountInfo: { request: apiMock.accountInfo }, getUnreadMsgCount: { request: apiMock.unread } },
}));

vi.mock('@/views/ops/tag/api', () => ({
    tagApi: { listByQuery: { request: vi.fn().mockResolvedValue([]) } },
    resourceOpLogApi: { getAccountResourceOpLogs: { request: apiMock.opLogs } },
}));

// 创建抽屉桩：首页就地打开的就是这两个编辑组件（真实表单行为在各自列表页覆盖）。
// 工厂在异步组件首次渲染时才执行，此时顶部 import 已生效，可直接用 defineComponent/h
const editDrawerStub = (className: string, name: string) =>
    defineComponent({
        name,
        props: { title: { type: String, default: '' }, data: { type: Object, default: null }, visible: { type: Boolean, default: false } },
        emits: ['update:visible', 'val-change'],
        setup: (props) => () => h('div', { class: className }, props.title),
    });

// defineAsyncComponent 动态 import 的 mock 必须声明 ESM 语义，否则 Vue 会把整个 mock 对象当组件渲染
vi.mock('@/views/ops/machine/MachineEdit.vue', () => ({ __esModule: true, default: editDrawerStub('machine-edit-stub', 'MachineEditStub') }));
vi.mock('@/views/ops/db/pages/InstanceEdit.vue', () => ({ __esModule: true, default: editDrawerStub('instance-edit-stub', 'InstanceEditStub') }));

// 资源卡桩：8 张卡各自上报的总数/失败由测试场景配置（真实 Base 的三态行为由 resourceTotal.test.ts 覆盖）
const resourceMock = vi.hoisted(() => ({
    totals: [3, 3, 3, 3, 3, 3, 3, 3] as number[],
    failed: [false, false, false, false, false, false, false, false],
    reloads: [0, 0, 0, 0, 0, 0, 0, 0] as number[],
}));

vi.mock('../resources', () => {
    const makeStub = (index: number) =>
        defineComponent({
            name: `ResourceStub${index}`,
            emits: ['loaded', 'failed'],
            setup(_, { emit, expose }) {
                // 真实 Base 通过 defineExpose 提供 reload，首页据此在新建后立即重取计数
                expose({ reload: () => (resourceMock.reloads[index] += 1) });
                onMounted(() => {
                    if (resourceMock.failed[index]) {
                        emit('failed');
                    } else {
                        emit('loaded', resourceMock.totals[index]);
                    }
                });
                return () => h('div', { class: 'resource-stub' });
            },
        });
    return { resourceComponents: Array.from({ length: 8 }, (_, index) => makeStub(index)) };
});

import zhHome from '@/i18n/zh-cn/home';
import zhCommon from '@/i18n/zh-cn/common';
import { useUserInfo } from '@/store/userInfo';
import Home from '../Home.vue';

const createTestI18n = () =>
    createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'zh-cn', messages: { 'zh-cn': { ...zhHome, ...zhCommon } } });

const createTestRouter = () =>
    createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/home', name: 'Home', component: { template: '<div />' } },
            { path: '/my-resource', name: 'ResourceOp', component: { template: '<div />' } },
            { path: '/flow/procinst-tasks', name: 'ProcinstTaskList', component: { template: '<div />' } },
            { path: '/alert/alert-events', name: 'AlertEventList', component: { template: '<div />' } },
            { path: '/ai/assistant', name: 'AiAssistant', component: { template: '<div />' } },
            { path: '/flow/procinsts', name: 'ProcinstList', component: { template: '<div />' } },
            { path: '/personal', name: 'Personal', component: { template: '<div />' } },
            // memory history 初始 location 为 '/'：无匹配会刷 VUE_ROUTER_R0004 警告，补 catch-all 兜底
            { path: '/:pathMatch(.*)*', name: 'NotFound', component: { template: '<div />' } },
        ],
    });

const FULL_PERMISSIONS = ['machine:add', 'db:instance:save', 'flow:base', 'ai:chat', 'flow:task:base', 'alert:event', 'resource:base'];

const mountHome = (permissions: string[] = FULL_PERMISSIONS) => {
    const pinia = createPinia();
    setActivePinia(pinia);
    // 快捷入口与面板跳转都按权限码控制，这里给全首页涉及的码
    useUserInfo().userInfo = { username: 'admin', name: '管理员', permissions };

    const router = createTestRouter();
    const wrapper = mount(Home, {
        global: {
            plugins: [pinia, router, createTestI18n(), ElementPlus],
            // main.ts 里 SvgIcon 是全局注册的，TagCodePath 这类间接子组件依赖它
            components: { SvgIcon: defineComponent({ name: 'SvgIcon', render: () => h('i') }) },
            // 创建抽屉 teleport 到 body（避开容器查询宿主对 fixed 遮罩的包含块劫持），
            // 测里把 Teleport 桩成就地渲染，断言仍可读 wrapper 内的桩组件
            stubs: { teleport: true },
            mocks: { $t: (key: string) => key },
        },
    });
    return { wrapper, router };
};

describe('首页工作台', () => {
    beforeEach(() => {
        for (let i = 0; i < 8; i += 1) {
            resourceMock.totals[i] = 3;
            resourceMock.failed[i] = false;
            resourceMock.reloads[i] = 0;
        }
        vi.clearAllMocks();
        apiMock.tasks.mockResolvedValue({
            total: 3,
            list: [{ id: 11, procinstId: 7, nodeName: 'SQL 变更审批', bizKey: 'db_sql_exec_flow', createTime: new Date().toISOString() }],
        });
        apiMock.alerts.mockResolvedValue({
            total: 2,
            list: [
                {
                    id: 1,
                    ruleName: 'CPU 使用率过高',
                    priority: 1,
                    resourceType: 1,
                    resourceId: 8,
                    resourceName: 'prod-web-01',
                    metric: 'cpu_rate',
                    currentValue: 93.5,
                    lastTriggerTime: new Date().toISOString(),
                },
            ],
        });
        apiMock.unread.mockResolvedValue(9);
        apiMock.opLogs.mockResolvedValue({ total: 1, list: [{ id: 1, codePath: 'default/prod/', createTime: new Date().toISOString() }] });
        apiMock.accountInfo.mockResolvedValue({ roles: [{ id: 1, roleName: '管理员' }] });
    });

    it('渲染三张指标卡、工作台面板，并把资源卡总数汇总到资源概览徽标', async () => {
        const { wrapper } = mountHome();

        await flushPromises();

        // 指标卡去掉了与资源概览重复的「资源总数」，只留待办 3 / 告警 2 / 未读 9
        expect(wrapper.findAll('.stat-tile__value').map((node) => node.text())).toEqual(['3', '2', '9']);
        expect(wrapper.find('.home-stats').attributes('class')).toContain('home-stats--3');

        // 资源总数 8×3 只出现在资源概览标题的计数徽标上
        const counts = wrapper.findAll('.section-card__count').map((node) => node.text());
        expect(counts).toContain('24');
        expect(wrapper.find('.resource-empty').exists()).toBe(false);

        // 工作台面板与最近操作都拿到了数据
        expect(wrapper.text()).toContain('SQL 变更审批');
        expect(wrapper.text()).toContain('CPU 使用率过高');
        expect(wrapper.text()).toContain('prod-web-01');
        expect(wrapper.findAll('.op-item').length).toBe(1);

        // 快捷操作四个动作都在（无权限的动作会按权限码自动隐藏）
        expect(wrapper.findAll('.quick-action').length).toBe(4);
        // 没点创建动作前不应挂上任何编辑抽屉（异步 chunk 只在打开时才需要拉入）
        expect(wrapper.find('.machine-edit-stub').exists()).toBe(false);
        expect(wrapper.find('.instance-edit-stub').exists()).toBe(false);
    });

    it('无待办/告警菜单权限时整块隐藏，且一个请求都不发', async () => {
        // 只有资源操作权限的只读账号（能查表，不管工单也不看告警）
        const { wrapper } = mountHome(['machine:add', 'resource:base']);

        await flushPromises();

        expect(apiMock.tasks).not.toHaveBeenCalled();
        expect(apiMock.alerts).not.toHaveBeenCalled();
        // 未读消息是自身数据，始终保留
        expect(apiMock.unread).toHaveBeenCalledTimes(1);

        // 指标卡只剩未读消息一张，布局按实际张数分栏
        expect(wrapper.findAll('.stat-tile').length).toBe(1);
        expect(wrapper.find('.home-stats').attributes('class')).toContain('home-stats--1');
        // 待办/告警面板整行不渲染，面板里也不出现 mock 数据
        expect(wrapper.find('.home-split').exists()).toBe(false);
        expect(wrapper.text()).not.toContain('SQL 变更审批');
        expect(wrapper.text()).not.toContain('CPU 使用率过高');
    });

    it('无 resource:base 时资源概览区块不渲染，8 张资源卡一个都不挂载', async () => {
        const { wrapper } = mountHome(['machine:add', 'flow:task:base', 'alert:event']);

        await flushPromises();

        expect(wrapper.findAll('.resource-stub').length).toBe(0);
        expect(wrapper.find('.resource-grid').exists()).toBe(false);
        expect(wrapper.text()).not.toContain('home.resourceOverview');
        // 快捷操作只剩新建机器（无 flow:base/ai:chat），仍占满整行不留空白
        expect(wrapper.findAll('.quick-action').length).toBe(1);
    });

    it('所有资源类型都为 0 时渲染接入引导，点击就地打开新建机器抽屉', async () => {
        for (let i = 0; i < 8; i += 1) {
            resourceMock.totals[i] = 0;
        }
        const { wrapper, router } = mountHome(['machine:add', 'resource:base', 'flow:task:base', 'alert:event']);

        await flushPromises();

        // 8 个资源槽位仍在（骨架/挂载保活）但被隐藏，整块显示空态引导
        expect(wrapper.find('.resource-grid').attributes('style')).toContain('display: none');
        const empty = wrapper.find('.resource-empty');
        expect(empty.exists()).toBe(true);
        // $t 在挂载时 mock 为返回 key：断言空态词条命中（真实中文词条见 zhHome）
        expect(empty.text()).toContain('home.resourceEmptyTitle');
        expect(zhHome.home.resourceEmptyTitle).toBe('尚未纳管任何资源');

        // 0 值不在标题上挂 0 徽标
        expect(wrapper.findAll('.section-card__count').map((node) => node.text())).not.toContain('0');

        // 空态主按钮就地打开创建抽屉（资源列表页不是独立路由，不能再跳页）
        const actionButton = empty.find('button');
        expect(actionButton.text()).toContain('home.resourceEmptyAction');
        await actionButton.trigger('click');
        await flushPromises();
        expect(wrapper.find('.machine-edit-stub').exists()).toBe(true);
        expect(wrapper.find('.instance-edit-stub').exists()).toBe(false);
        expect(router.currentRoute.value.path).toBe('/');
    });

    it('快捷动作的新建数据库也在首页就地打开实例抽屉', async () => {
        const { wrapper, router } = mountHome();

        await flushPromises();

        const dbAction = wrapper.findAll('.quick-action')[1];
        expect(dbAction.text()).toContain('home.newDatabase');
        await dbAction.trigger('click');
        await flushPromises();
        expect(wrapper.find('.instance-edit-stub').exists()).toBe(true);
        expect(wrapper.find('.machine-edit-stub').exists()).toBe(false);
        // 首页就地弹窗，不发生路由跳转
        expect(router.currentRoute.value.path).toBe('/');
    });

    it('空态无 machine:add 权限时只说明授权口径，不给创建按钮', async () => {
        for (let i = 0; i < 8; i += 1) {
            resourceMock.totals[i] = 0;
        }
        const { wrapper } = mountHome(['resource:base', 'flow:task:base', 'alert:event']);

        await flushPromises();

        const empty = wrapper.find('.resource-empty');
        expect(empty.text()).toContain('home.resourceEmptyNoPermTitle');
        expect(zhHome.home.resourceEmptyNoPermTitle).toBe('暂无已授权的资源');
        expect(empty.find('button').exists()).toBe(false);
        expect(wrapper.find('.machine-edit-stub').exists()).toBe(false);
    });

    it('抽屉保存成功后资源卡立即重取（不等 keep-alive 新鲜度窗口）', async () => {
        const { wrapper } = mountHome();

        await flushPromises();
        expect(resourceMock.reloads.every((count) => count === 0)).toBe(true);

        await wrapper.findAll('.quick-action')[1].trigger('click');
        await flushPromises();
        const drawer = wrapper.findComponent({ name: 'InstanceEditStub' });
        expect(drawer.exists()).toBe(true);
        drawer.vm.$emit('val-change', {});
        await flushPromises();

        // 8 类资源卡全部重取一次
        expect(resourceMock.reloads).toEqual([1, 1, 1, 1, 1, 1, 1, 1]);
    });

    it('创建抽屉必须 teleport 到 body：容器查询宿主会把 fixed 遮罩的包含块算成零高（真机拍到过“打开了但看不见”）', () => {
        const source = readFileSync('src/views/home/Home.vue', 'utf8');
        expect(source).toMatch(/<Teleport to="body">[\s\S]*<MachineEdit[\s\S]*<InstanceEdit[\s\S]*<\/Teleport>/);
    });

    it('任一资源类型加载失败时不当作 0：不显示空态，也不展示不可信的资源总数', async () => {
        resourceMock.totals[0] = 5;
        resourceMock.failed[1] = true;
        for (let i = 2; i < 8; i += 1) {
            resourceMock.totals[i] = 0;
        }
        const { wrapper } = mountHome();

        await flushPromises();

        expect(wrapper.find('.resource-empty').exists()).toBe(false);
        const counts = wrapper.findAll('.section-card__count').map((node) => node.text());
        // 总量未知：资源概览不挂总数徽标（5 只来自成功的第 1 类，不能冒充总数）
        expect(counts).not.toContain('5');
        expect(counts).not.toContain('6');
    });
});
