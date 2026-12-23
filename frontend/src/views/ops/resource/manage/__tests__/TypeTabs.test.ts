import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';

vi.mock('@/components/svg-icon/index.vue', () => ({ default: { name: 'SvgIcon', render: () => null } }));
vi.mock('vue-i18n', async (importOriginal) => ({
    ...(await importOriginal<typeof import('vue-i18n')>()),
    useI18n: () => ({ t: (key: string) => key }),
}));

const { default: TypeTabs } = await import('../TypeTabs.vue');

/**
 * 类型切换条是统一资源列表的视图轴，交互契约都在这里：
 * 0 计数项不可进（它们是计数未取到的首帧才可能出现的防御）、方向键按 tablist 标准漫游、
 * 「全部」计数等于各类型之和（不是后端另给的数，避免两处口径不一致）。
 * 计数就绪后 0 计数类型不占位由调用方经 visibleTypeItems 过滤（见 model/__tests__/typeAxis.test.ts）。
 */
const items = [
    { value: 1, label: '机器', icon: { name: 'machine', color: '#1' }, count: 3 },
    { value: 2, label: '数据库', icon: { name: 'db', color: '#2' }, count: 10 },
    { value: 3, label: 'Kafka', icon: { name: 'kafka', color: '#3' }, count: 0 },
];

const mountTabs = (modelValue = 0) =>
    mount(TypeTabs, {
        props: { modelValue, items },
        global: { mocks: { $t: (key: string) => key } },
    });

describe('TypeTabs', () => {
    it('首项是「全部」，计数等于各类型之和', () => {
        const wrapper = mountTabs();
        const tabs = wrapper.findAll('[role="tab"]');
        expect(tabs).toHaveLength(4);
        expect(tabs[0].text()).toContain('resource.allResourceTypes');
        expect(tabs[0].text()).toContain('13');
    });

    it('传入的 0 计数类型（计数未就绪的首帧）禁用且不可选中', async () => {
        const wrapper = mountTabs();
        const kafka = wrapper.findAll('[role="tab"]')[3];
        expect(kafka.attributes('disabled')).toBeDefined();
        await kafka.trigger('click');
        expect(wrapper.emitted('update:modelValue')).toBeUndefined();
    });

    it('点击可用类型上抛该类型值', async () => {
        const wrapper = mountTabs();
        await wrapper.findAll('[role="tab"]')[2].trigger('click');
        expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([2]);
    });

    it('aria-selected 只落在当前项，tabindex 实现 roving focus', () => {
        const wrapper = mountTabs(2);
        const tabs = wrapper.findAll('[role="tab"]');
        expect(tabs.map((t) => t.attributes('aria-selected'))).toEqual(['false', 'false', 'true', 'false']);
        expect(tabs.map((t) => t.attributes('tabindex'))).toEqual(['-1', '-1', '0', '-1']);
    });

    it('右方向键跳过零计数项，落到下一个有资源的类型', async () => {
        const wrapper = mountTabs(2);
        await wrapper.find('[role="tablist"]').trigger('keydown', { key: 'ArrowRight' });
        // Kafka 计数为 0，应绕回「全部」
        expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([0]);
    });

    // 切到一个空标签时全部计数都是 0，此时「全部」必须仍可停留（空态与创建入口都在这）
    it('全空时「全部」仍可选，类型项全部禁用', async () => {
        const wrapper = mount(TypeTabs, {
            props: { modelValue: 0, items: items.map((x) => ({ ...x, count: 0 })) },
            global: { mocks: { $t: (key: string) => key } },
        });
        const tabs = wrapper.findAll('[role="tab"]');
        expect(tabs[0].attributes('disabled')).toBeUndefined();
        expect(tabs.slice(1).every((t) => t.attributes('disabled') !== undefined)).toBe(true);
        await tabs[1].trigger('click');
        expect(wrapper.emitted('update:modelValue')).toBeUndefined();
    });

    it('左方向键回到上一项', async () => {
        const wrapper = mountTabs(2);
        await wrapper.find('[role="tablist"]').trigger('keydown', { key: 'ArrowLeft' });
        expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([1]);
    });
});
