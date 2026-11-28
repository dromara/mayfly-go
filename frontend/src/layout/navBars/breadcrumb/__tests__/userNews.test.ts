import { flushPromises, mount } from '@vue/test-utils';
import { ElButton, ElScrollbar, ElSkeleton, ElSkeletonItem, ElTag } from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import UserNews from '../userNews.vue';
import { i18n } from '@/i18n';

/**
 * 顶栏通知弹层的渲染契约。
 *
 * 三类回归是这一版改动的核心，且都只能在「数据分支」上观测（真机常态有历史数据，
 * 空态与骨架态几乎撞不到；未登记子类型也只在后端先上线时才出现）：
 *  1. 未读=圆点+底色、已读=无标识，点未读行后必须立刻降级；
 *  2. 子类型未登记时不渲染空白药丸（后端 db.task.run.fail / db.schema.drift 曾漏登记）；
 *  3. 首屏骨架 → 列表 → 空态三分支互斥，骨架行数固定 3。
 */

const getMsgs = vi.fn();
const readMsg = vi.fn();
const getUnreadMsgCount = vi.fn();

vi.mock('@/views/personal/api', () => ({
    personApi: {
        getMsgs: { request: (...args: unknown[]) => getMsgs(...args) },
        readMsg: { request: (...args: unknown[]) => readMsg(...args) },
        getUnreadMsgCount: { request: (...args: unknown[]) => getUnreadMsgCount(...args) },
    },
}));

// 消息体走真实组件会解析 HTML 并拉取详情组件，这里只需要它占位
vi.mock('@/components/message/message', () => ({
    MessageRenderer: { props: ['content'], template: '<span class="msg-body">{{ content }}</span>' },
}));

const t = (key: string) => i18n.global.t(key);

const msg = (over: Record<string, unknown> = {}) => ({
    id: 1,
    type: 1,
    subtype: 'user.login',
    status: 1,
    msg: '登录',
    createTime: '2026-11-25 13:08:42',
    ...over,
});

const mountPanel = () =>
    mount(UserNews, {
        global: {
            plugins: [i18n],
            components: { ElButton, ElScrollbar, ElSkeleton, ElSkeletonItem, ElTag },
            stubs: { SvgIcon: true },
        },
    });

/**
 * 列表不由组件自己挂载时就拉：弹层靠父级在 el-popover 的 show 事件里调 loadMsgs(true)，
 * 所以用例必须走同一个入口，否则测的是一条真机上不存在的路径
 */
const openPanel = async () => {
    const wrapper = mountPanel();
    await (wrapper.vm as unknown as { loadMsgs: (research?: boolean) => Promise<void> }).loadMsgs(true);
    await flushPromises();
    return wrapper;
};

beforeEach(() => {
    getMsgs.mockReset();
    readMsg.mockReset().mockResolvedValue(undefined);
    getUnreadMsgCount.mockReset().mockResolvedValue(0);
});

describe('通知弹层的数据分支', () => {
    it('首屏未返回时只渲染 3 行骨架，不渲染空态', async () => {
        getMsgs.mockReturnValue(new Promise(() => {}));
        const wrapper = mountPanel();
        void (wrapper.vm as unknown as { loadMsgs: (research?: boolean) => Promise<void> }).loadMsgs(true);
        await flushPromises();

        expect(wrapper.findAll('.user-news__skeleton-row')).toHaveLength(3);
        expect(wrapper.find('.user-news__empty').exists()).toBe(false);
        wrapper.unmount();
    });

    it('无消息时渲染空态文案，且不出「加载更多」', async () => {
        getMsgs.mockResolvedValue({ total: 0, list: [] });
        const wrapper = await openPanel();

        expect(wrapper.find('.user-news__empty-text').text()).toBe(t('layout.user.newDesc'));
        expect(wrapper.find('.user-news__more').exists()).toBe(false);
        wrapper.unmount();
    });

    it('还有下一页时才给「加载更多」', async () => {
        getMsgs.mockResolvedValue({ total: 12, list: [msg()] });
        const wrapper = await openPanel();

        expect(wrapper.find('.user-news__more').exists()).toBe(true);
        wrapper.unmount();
    });
});

describe('未读态与已读降级', () => {
    it('status=-1 加 is-unread（圆点靠该类的子选择器点亮），已读不加', async () => {
        getMsgs.mockResolvedValue({ total: 2, list: [msg({ id: 1, status: -1 }), msg({ id: 2, status: 1 })] });
        getUnreadMsgCount.mockResolvedValue(1);
        const wrapper = await openPanel();

        const rows = wrapper.findAll('.user-news__item');
        expect(rows[0].classes()).toContain('is-unread');
        expect(rows[0].attributes('role')).toBe('button');
        expect(rows[1].classes()).not.toContain('is-unread');
        expect(rows[1].attributes('role')).toBeUndefined();
        wrapper.unmount();
    });

    it('点未读行调已读接口并就地降级、未读计数减一', async () => {
        getMsgs.mockResolvedValue({ total: 1, list: [msg({ id: 9, status: -1 })] });
        getUnreadMsgCount.mockResolvedValue(1);
        const wrapper = await openPanel();

        await wrapper.find('.user-news__item').trigger('click');
        await flushPromises();

        expect(readMsg).toHaveBeenCalledWith({ id: 9 });
        expect(wrapper.find('.user-news__item').classes()).not.toContain('is-unread');
        expect(wrapper.find('.user-news__count').exists()).toBe(false);
        expect(wrapper.emitted('update:count')?.at(-1)).toEqual([0]);
        wrapper.unmount();
    });

    it('点已读行不发请求（整行可点但不该产生副作用）', async () => {
        getMsgs.mockResolvedValue({ total: 1, list: [msg({ id: 5, status: 1 })] });
        const wrapper = await openPanel();

        await wrapper.find('.user-news__item').trigger('click');
        await flushPromises();

        expect(readMsg).not.toHaveBeenCalled();
        wrapper.unmount();
    });
});

describe('子类型标签', () => {
    it('已登记子类型渲染本地化标签', async () => {
        getMsgs.mockResolvedValue({ total: 1, list: [msg({ subtype: 'db.task.run.fail' })] });
        const wrapper = await openPanel();

        expect(wrapper.find('.el-tag').text()).toBe(t('db.dbTaskRunFail'));
        wrapper.unmount();
    });

    it('未登记子类型不渲染空白药丸', async () => {
        getMsgs.mockResolvedValue({ total: 1, list: [msg({ subtype: 'brand.new.subtype' })] });
        const wrapper = await openPanel();

        expect(wrapper.find('.el-tag').exists()).toBe(false);
        wrapper.unmount();
    });
});