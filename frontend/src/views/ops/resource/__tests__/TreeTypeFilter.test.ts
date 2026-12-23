import { flushPromises, mount } from '@vue/test-utils';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { defineComponent, type PropType } from 'vue';
import { beforeEach, expect, it, vi } from 'vitest';

// SvgIcon 带样式块会触发 postcss 加载；本组件只关心「显示了哪个类型」
vi.mock('@/components/svg-icon/index.vue', () => ({ default: { name: 'SvgIcon', render: () => null } }));

const typesRequest = vi.hoisted(() => vi.fn());
const countsRequest = vi.hoisted(() => vi.fn());
vi.mock('../api', () => ({
    resourceApi: {
        types: { request: typesRequest },
        counts: { request: countsRequest },
    },
}));

import { loadResourceTypes } from '../model/useResourceTypes';
import { resetTypeCountsForTest } from '../model/typeCounts';
import { registerContributor } from '../tree/registry';
import TreeTypeFilter from '../op/TreeTypeFilter.vue';

/**
 * 类型筛选控件契约：选项由「资源注册表 + 根贡献者 + 计数」推导（新增资产零改动接入），
 * 未筛选态是图标、生效态必须把当前类型写在控件上（窄侧栏自解释要求），上抛后端类型码。
 * 0 计数类型不占位（与列表类型切换条同口径）；选中项计数归零时自动回落「所有资源」。
 */

const TYPE = 9311;
const KIND = 'ut-filter-kind';
const EMPTY_TYPE = 9312;
const EMPTY_KIND = 'ut-filter-empty-kind';

// ElDropdown 用直通 stub：真实组件的下拉内容是懒渲染的，挂载时取不到菜单项
const DropdownStub = defineComponent({
    name: 'ElDropdown',
    emits: ['command'],
    template: '<div class="dropdown-stub"><slot /><slot name="dropdown" /></div>',
});
const DropdownMenuStub = defineComponent({ name: 'ElDropdownMenu', template: '<ul><slot /></ul>' });
const DropdownItemStub = defineComponent({
    name: 'ElDropdownItem',
    props: {
        command: { type: [Number, String] as PropType<number | string>, default: 0 },
        disabled: { type: Boolean, default: false },
    },
    template: '<li class="dd-item" :class="{ disabled }"><slot /></li>',
});
const globalOpts = {
    mocks: { $t: (key: string) => key },
    components: {
        ElDropdown: DropdownStub,
        ElDropdownMenu: DropdownMenuStub,
        ElDropdownItem: DropdownItemStub,
    },
};

registerContributor({ kind: KIND, resourceType: TYPE });
registerContributor({ kind: EMPTY_KIND, resourceType: EMPTY_TYPE });

beforeEach(async () => {
    resetTypeCountsForTest();
    typesRequest.mockResolvedValue([
        { type: TYPE, key: 'machine', label: 'tag.machine', viewable: true },
        { type: EMPTY_TYPE, key: 'kafka', label: 'tag.kafka', viewable: true },
    ]);
    countsRequest.mockResolvedValue({ machine: 2, kafka: 0 });
    await loadResourceTypes(true);
});

const mountFilter = async (modelValue = 0) => {
    const w = mount(TreeTypeFilter, { props: { modelValue }, global: globalOpts });
    await flushPromises();
    return w;
};

it('未筛选态只有图标入口，生效态把当前类型写在控件上', async () => {
    expect((await mountFilter(0)).find('.tree-type-trigger').exists()).toBe(true);
    expect((await mountFilter(0)).find('.tree-type-chip').exists()).toBe(false);

    const active = await mountFilter(TYPE);
    expect(active.find('.tree-type-chip').exists()).toBe(true);
    expect(active.text()).toContain('tag.machine');
});

// 值空间与统一列表的类型切换条一致：上抛的是后端类型码，不是树侧 kind
it('选择项上抛类型码，选「所有资源」上抛 0', async () => {
    const w = await mountFilter(0);
    const dropdown = w.findComponent(DropdownStub);

    dropdown.vm.$emit('command', TYPE);
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([TYPE]);

    dropdown.vm.$emit('command', 0);
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([0]);
});

it('生效值不在选项里时回落图标态（不显示空胶囊）', async () => {
    const w = await mountFilter(9999);
    expect(w.find('.tree-type-chip').exists()).toBe(false);
});

// 用户明确要求：下拉里数字为 0 的类型也不展示（与列表切换条同口径）
it('0 计数类型不出现在下拉里，只留有资源的类型与「所有资源」', async () => {
    const w = await mountFilter(0);
    const items = w.findAll('.dd-item').map((x) => x.text());
    expect(items).toHaveLength(2);
    expect(items[0]).toContain('tag.allResource');
    expect(items[1]).toContain('tag.machine');
    expect(items.some((t) => t.includes('tag.kafka'))).toBe(false);
});

// 计数未取到前的首帧仍按全量项渲染（不然会先塌空再整排冒出），但 0 计数项禁用
it('计数未返回前不过滤，0 计数项置灰不可点', async () => {
    const w = mount(TreeTypeFilter, { props: { modelValue: 0 }, global: globalOpts });
    const before = w.findAll('.dd-item');
    expect(before).toHaveLength(3);
    expect(before[2].classes()).toContain('disabled');

    await flushPromises();
    expect(w.findAll('.dd-item')).toHaveLength(2);
});

// 选中的类型被删光后下拉隐藏该项；若不回落，树是空的、控件上却看不到生效中的筛选
it('选中的类型计数归零（被隐藏）后自动回落「所有资源」', async () => {
    const w = await mountFilter(EMPTY_TYPE);
    expect(w.find('.tree-type-chip').exists()).toBe(false);
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([0]);
});

// 用户明确要求：菜单里计数展示在最右侧——逐行数字右缘对齐成一列，而非紧跟长短不一的名称
it('菜单项撑满、计数靠右成一列，勾位恒定占位不挤动数字', () => {
    const src = readFileSync(join(process.cwd(), 'src/views/ops/resource/op/TreeTypeFilter.vue'), 'utf8');
    expect(src).toMatch(/\.tree-type-item\s*\{[^}]*flex: 1;/);
    expect(src).toMatch(/\.tree-type-count\s*\{[^}]*margin-left: auto;/);
    // 勾改恒占位（未选中 invisible）：否则只有选中行多出一个勾，会把那一行的数字挤左、与其他行不齐
    expect(src).toMatch(/:class="\{ invisible: option\.type !== modelValue \}"/);
});
