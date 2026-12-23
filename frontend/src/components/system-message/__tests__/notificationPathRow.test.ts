/**
 * 通知卡片路径行契约：必须走 auto-fold + 裁切兜底，后缀限额截断且保留完整悬浮提示。
 * 这层收敛保证任何通知组件都不会把 420px 通知面板撑出横向滚动条。
 */
import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import NotificationPathRow from '../NotificationPathRow.vue';

const TagCodePathStub = {
    props: { code: String, autoFold: Boolean },
    template: '<span class="tag-code-path-stub" :data-code="code" :data-auto-fold="autoFold ? \'true\' : \'false\'" />',
};

const mountRow = (props: Record<string, unknown> = {}, slot = '') =>
    mount(NotificationPathRow, {
        props: { code: 'c1', ...props },
        slots: slot ? { default: slot } : undefined,
        global: { stubs: { TagCodePath: TagCodePathStub } },
    });

describe('NotificationPathRow', () => {
    it('始终以 auto-fold 渲染 TagCodePath，并用 min-w-0 + overflow-hidden 裁切兜底', () => {
        const wrapper = mountRow();
        const stub = wrapper.find('.tag-code-path-stub');
        expect(stub.attributes('data-code')).toBe('c1');
        expect(stub.attributes('data-auto-fold')).toBe('true');
        // 行容器裁切溢出：即便只剩末段仍超宽，也不会把通知面板撑出横向滚动条
        expect(wrapper.classes()).toEqual(expect.arrayContaining(['min-w-0', 'overflow-hidden']));
        // 路径宿主可收缩：宽度受容器约束，autoFold 的 scrollWidth > clientWidth 判定才会命中
        expect(wrapper.find('.flex-1').classes()).toEqual(expect.arrayContaining(['min-w-0']));
    });

    it('无后缀时不渲染后缀占位，路径独占整行', () => {
        const wrapper = mountRow();
        expect(wrapper.find('span.truncate').exists()).toBe(false);
    });

    it('后缀截断限额 50%，并保留完整悬浮提示', () => {
        const wrapper = mountRow({ suffixTitle: 'mydb . t1' }, '/ mydb . t1');
        const suffix = wrapper.find('span.truncate');
        expect(suffix.exists()).toBe(true);
        expect(suffix.text()).toBe('/ mydb . t1');
        expect(suffix.attributes('title')).toBe('mydb . t1');
        expect(suffix.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-[50%]']));
    });
});
