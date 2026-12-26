import { mount } from '@vue/test-utils';
import { computed, defineComponent, h } from 'vue';
import { describe, expect, it, vi, afterEach } from 'vitest';

// SvgIcon 带样式块，会触发 postcss 配置加载，测试中 mock 掉；auth/commands 链路隔离真实 i18n 初始化
vi.mock('@/components/svg-icon/index.vue', () => ({ default: { name: 'SvgIcon', render: () => null } }));
vi.mock('@/i18n', () => ({ i18n: { global: { t: (k: string) => k, locale: 'zh-cn' } } }));
vi.mock('@/hooks/useI18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }));
vi.mock('@/components/auth/auth', () => ({ hasPerm: vi.fn(() => true), hasPerms: vi.fn() }));

import { registerContributor } from '../registry';
import { registerCommand, registerMenu } from '../commands';
import { TreeApiKey, TreeFilterQueryKey } from '../context';
import TreeNodeRow from '../TreeNodeRow.vue';
import type { TreeApi, TreeNode } from '../types';

/**
 * 通用行组件专测：labelRenderer 协议（kind 专属 label 渲染归贡献者，行组件零 kind 知识）。
 */
// 显式标为 TreeApi：与 ResourceSelect/commands.test 桩同口径，接口新增方法时此处编译期即报错提醒补齐
const TreeApiStub: TreeApi = { locate: async () => {}, refresh: () => {}, expandNode: async () => {}, getNode: () => undefined, version: 0, appendChildren: () => {} };

const mountRow = (data: TreeNode, showActions = false, extraProvide: Record<symbol, unknown> = {}) =>
    mount(TreeNodeRow, {
        props: { data, showActions },
        global: {
            mocks: { $t: (key: string) => key },
            provide: { [TreeApiKey as symbol]: TreeApiStub, ...extraProvide },
        },
    });

describe('tree/TreeNodeRow 通用行组件', () => {
    it('贡献者声明 labelRenderer 时行内 label 走专属渲染', () => {
        const Custom = defineComponent({
            props: { node: { type: Object, required: true } },
            setup: (p) => () => h('b', { class: 'custom-label' }, p.node.label),
        });
        registerContributor({ kind: 'row-test', labelRenderer: Custom });

        const w = mountRow({ key: 'k', kind: 'row-test', label: 'a/b', params: {}, hasChildren: false, path: [] });
        expect(w.find('.custom-label').exists()).toBe(true);
        expect(w.text()).toContain('a/b');
    });

    it('未声明 labelRenderer 的 kind 用默认 i18n 文本渲染', () => {
        registerContributor({ kind: 'row-plain' });

        const w = mountRow({ key: 'k', kind: 'row-plain', label: 'plain.label', params: {}, hasChildren: false, path: [] });
        expect(w.find('.custom-label').exists()).toBe(false);
        expect(w.text()).toContain('plain.label');
    });

    it('查找态下命中片段标色，且不改写用户看到的文本', () => {
        registerContributor({ kind: 'row-hit' });

        const w = mountRow(
            { key: 'k', kind: 'row-hit', label: 'username', params: {}, hasChildren: false, path: [] },
            false,
            { [TreeFilterQueryKey as symbol]: computed(() => 'uname') }
        );
        expect(w.findAll('.tree-label-hit').map((s) => s.text())).toEqual(['u', 'name']);
        expect(w.text()).toBe('username');
    });

    it('无查找上下文（选择器场景未 provide）与零命中都不产生标色节点', () => {
        registerContributor({ kind: 'row-nosearch' });

        const noQuery = mountRow({ key: 'k', kind: 'row-nosearch', label: 'username', params: {}, hasChildren: false, path: [] });
        expect(noQuery.findAll('.tree-label-hit')).toHaveLength(0);

        const noHit = mountRow(
            { key: 'k', kind: 'row-nosearch', label: 'username', params: {}, hasChildren: false, path: [] },
            false,
            { [TreeFilterQueryKey as symbol]: computed(() => 'zzz') }
        );
        expect(noHit.findAll('.tree-label-hit')).toHaveLength(0);
        expect(noHit.text()).toBe('username');
    });

    it('操作按钮驻留显示：悬浮即时不闪现，驻留 0.5s 后才出现，移开即隐藏', async () => {
        vi.useFakeTimers();
        registerContributor({ kind: 'row-park' });
        registerCommand({ id: 'row-park.cmd', txt: 'cmd', handler: vi.fn() });
        registerMenu({ command: 'row-park.cmd', kinds: ['row-park'] });

        const w = mountRow({ key: 'k', kind: 'row-park', label: 'x', params: {}, hasChildren: false, path: [] }, true);

        // 悬浮即时：未驻留，不出现
        await w.trigger('mouseenter');
        expect(w.find('.tree-row-actions').exists()).toBe(false);

        // 驻留满阈值：出现
        vi.advanceTimersByTime(500);
        await w.vm.$nextTick();
        expect(w.find('.tree-row-actions').exists()).toBe(true);

        // 移开：立即隐藏（且未满阈值的悬浮不残留定时器）
        await w.trigger('mouseleave');
        await w.vm.$nextTick();
        expect(w.find('.tree-row-actions').exists()).toBe(false);

        // 再次短暂悬浮后移开：不出现（定时器已被清除）
        await w.trigger('mouseenter');
        vi.advanceTimersByTime(300);
        await w.trigger('mouseleave');
        vi.advanceTimersByTime(300);
        await w.vm.$nextTick();
        expect(w.find('.tree-row-actions').exists()).toBe(false);

        vi.useRealTimers();
        w.unmount();
    });

    afterEach(() => {
        vi.useRealTimers();
    });
});
