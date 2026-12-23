import { mount } from '@vue/test-utils';
import { ElButton } from 'element-plus';
import { expect, it, vi } from 'vitest';

// SvgIcon 带样式块会触发 postcss 加载；本组件只关心动作区是否出现
vi.mock('@/components/svg-icon/index.vue', () => ({ default: { name: 'SvgIcon', render: () => null } }));

import ResourceOpEmpty from '../op/ResourceOpEmpty.vue';

/**
 * 资源空态的常驻动作区契约。
 *
 * 这个组件存在的意义就是「不打开任何资源也能执行选中节点的高频动作」，所以三件事必须锁住：
 * 有动作时按钮真的渲染出来并按声明顺序排；没有动作时整块不出现（否则等于对未接入常驻动作的
 * 资源类型撒谎）；作用对象文本只是原样展示——把它从 i18n key 转成人话是树侧的职责（见 useNodeActions）。
 */
const ACTIONS = [
    { id: 'db.query.new', txt: 'db.newQuery', icon: 'Plus', handler: vi.fn() },
    { id: 'db.session.list', txt: 'db.sessionList', handler: vi.fn() },
];

/** $t 带参时把参数拼进返回值，便于断言作用对象到底传了什么进去 */
const mocks = { $t: (key: string, params?: Record<string, unknown>) => (params ? `${key}=${(params as { label: string }).label}` : key) };

const mountEmpty = (actions: typeof ACTIONS = ACTIONS, scopeLabel = 'mayfly_go') =>
    mount(ResourceOpEmpty, {
        props: { actions, scopeLabel },
        global: { mocks, components: { ElButton } },
    });

/** 取出渲染里的作用对象文本（$t 被拼成 key=label） */
const scopeOf = (wrapper: ReturnType<typeof mountEmpty>) => /actionScope=(.*)$/.exec(wrapper.text().replace(/\s+$/m, ' '))?.[1] ?? '';

it('有常驻动作时按声明顺序渲染按钮，并标出作用对象', () => {
    const wrapper = mountEmpty();

    expect(wrapper.findAll('button').map((b) => b.text())).toEqual(['db.newQuery', 'db.sessionList']);
    expect(scopeOf(wrapper)).toContain('mayfly_go');
});

// 未选中节点（或节点已被刷新摘除）时不留一句「当前选中「」的破话
it('无作用对象文本时不渲染作用对象行，按钮区不受影响', () => {
    const wrapper = mountEmpty(ACTIONS, '');

    expect(wrapper.text()).not.toContain('components.resourceOpEmpty.actionScope');
    expect(wrapper.findAll('button')).toHaveLength(2);
});

it('点击按钮回传命令 id，由宿主按当前选中节点执行', async () => {
    const wrapper = mountEmpty();

    await wrapper.findAll('button')[1].trigger('click');

    expect(wrapper.emitted('run')).toEqual([['db.session.list']]);
});

it('无常驻动作时不渲染按钮也不渲染作用对象行', () => {
    const wrapper = mountEmpty([]);

    expect(wrapper.findAll('button')).toHaveLength(0);
    expect(wrapper.text()).not.toContain('components.resourceOpEmpty.actionScope');
    // 基础引导文案仍在，空态不会退化成一片空白
    expect(wrapper.text()).toContain('components.resourceOpEmpty.title');
});
