/**
 * TreeContainer 挂载回归：复现「展开→水合→数据重建」链路下 el-tree-v2 虚拟列表在
 * vue 3.6-beta 下的补丁崩溃（Cannot set properties of null (setting '__vnode')）。
 */
import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, h, nextTick } from 'vue';
import { ElTreeV2 } from 'element-plus';
import { describe, expect, it, vi, beforeEach } from 'vitest';

import { VirtualTree } from '@/components/virtual-tree';
import { registerChildProvider, resetChildProvidersForTest } from '../childRegistry';
import { registerContributor, resetContributorsForTest } from '../registry';
import { registerCommand, registerMenu, resetCommandsForTest } from '../commands';
import { encodeNodePath } from '../nodePath';
import { MachineKind } from '@/views/ops/machine/resource/machineNodeModel';
import TreeContainer from '../TreeContainer.vue';
import { LOADING_KIND } from '../types';
import type { TreeNodeData } from '../types';

// @/components 依赖链隔离
vi.mock('@/i18n', () => ({ i18n: { global: { t: (k: string) => k, locale: 'zh-cn' } } }));
vi.mock('@/hooks/useI18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }));
vi.mock('@/components/auth/auth', () => ({ hasPerm: vi.fn(() => true), hasPerms: vi.fn() }));
// 桩件要暴露 closeContextmenu：容器在每次 node-click 里都会调它（真实组件 expose 了该方法）
vi.mock('@/components/contextmenu', async () => {
    const item = await import('@/components/contextmenu/item');
    return {
        ...item,
        Contextmenu: defineComponent({
            name: 'ContextmenuStub',
            setup: (_props: Record<string, unknown>, ctx: { expose: (v: Record<string, unknown>) => void }) => {
                ctx.expose({ closeContextmenu: () => undefined });
                return () => h('div');
            },
        }),
    };
});

let seq = 0;
const makeChildren = (parent: string, kind: string) => Array.from({ length: 3 }, () => ({ key: `${parent}-c${++seq}`, kind, label: 'leaf' }));

beforeEach(() => {
    // 注册表是模块级单例：先清空再注册，避免跨用例重复注册触发 [dev-registration] 告警
    resetContributorsForTest();
    resetChildProvidersForTest();
    resetCommandsForTest();
    registerContributor({
        kind: 'root',
        hasChildren: true,
        loadRoots: async () => makeChildren('root', 'mid'),
    });
    registerContributor({
        kind: 'mid',
        hasChildren: true,
        loadChildren: async (n) => makeChildren(n.key, 'leaf'),
    });
    registerContributor({ kind: 'leaf' });
    registerCommand({ id: 't.cmd', txt: 't', handler: vi.fn() });
    registerMenu({ command: 't.cmd', kinds: ['leaf'], when: (ctx) => !!ctx.node });
});

describe('TreeContainer 单击行的展开语义', () => {
    /**
     * 挂了单击命令（打开操作面板）的可展开节点，命令不能吞掉展开。
     *
     * 没有该命令的资源（DB/Redis 实例）点行本来就能展开，两类资源行为不一致时，
     * 用户点 mongo 实例只会看到一块空面板，误判成「点了没反应/展不开」。
     */
    it('命令执行的同时展开节点，且已展开时再单击不折叠', async () => {
        // 双击判定用的是 Date.now() 时间窗，需假时钟才能跨过 300ms 而不真的等
        vi.useFakeTimers();
        const handler = vi.fn();
        registerCommand({ id: 'clickable.open', txt: '', handler });
        registerMenu({ command: 'clickable.open', kinds: ['mid'], trigger: 'click' });

        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: 'c1', kind: 'mid', label: 'inst', params: {}, hasChildren: true }],
                interactive: true,
            },
            global: {
                config: { globalProperties: { $t: (k: string) => k } as any },
            },
        });
        await nextTick();
        await nextTick();

        const engine = wrapper.findComponent(VirtualTree);
        expect(engine.exists()).toBe(true);
        const node = { key: 'c1', kind: 'mid', label: 'inst', params: {}, hasChildren: true };

        expect(engine.props('expandedKeys') as string[]).not.toContain('c1');
        // VirtualTree 声明的是 camel emits（nodeClick），kebab $emit 会触发未声明事件警告
        engine.vm.$emit('nodeClick', node);
        await nextTick();
        await nextTick();
        expect(handler).toHaveBeenCalledTimes(1);
        expect(engine.props('expandedKeys') as string[]).toContain('c1');

        // 第二次单击已越过双击判定窗口：仍只展开、不折叠（收起归箭头与双击管）
        vi.advanceTimersByTime(400);
        engine.vm.$emit('nodeClick', node);
        await nextTick();
        await nextTick();
        expect(handler).toHaveBeenCalledTimes(2);
        expect(engine.props('expandedKeys') as string[]).toContain('c1');

        wrapper.unmount();
        vi.useRealTimers();
    });

    it('无子节点的节点单击只执行命令，不产生展开状态', async () => {
        const handler = vi.fn();
        registerCommand({ id: 'leaf.open', txt: '', handler });
        registerMenu({ command: 'leaf.open', kinds: ['leaf'], trigger: 'click' });

        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: 'l1', kind: 'leaf', label: 'table', params: {}, hasChildren: false }],
                interactive: true,
            },
            global: { config: { globalProperties: { $t: (k: string) => k } as any } },
        });
        await nextTick();
        await nextTick();

        const engine = wrapper.findComponent(VirtualTree);
        engine.vm.$emit('nodeClick', { key: 'l1', kind: 'leaf', label: 'table', params: {}, hasChildren: false });
        await nextTick();
        await nextTick();
        expect(handler).toHaveBeenCalledTimes(1);
        expect(engine.props('expandedKeys') as string[]).not.toContain('l1');
        wrapper.unmount();
    });
});

describe('TreeContainer 挂载与水合', () => {
    it('根加载后展开触发水合且不抛补丁错误', async () => {
        const patchErrors: unknown[] = [];
        const err = vi.spyOn(console, 'error').mockImplementation((...args: unknown[]) => {
            patchErrors.push(args);
        });

        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: 'top1', kind: 'root', label: 'top' }],
                interactive: false,
            },
            global: {
                components: { ElTreeV2 },
                config: {
                    globalProperties: { $t: (k: string) => k } as any,
                    errorHandler: (_err) => {
                        patchErrors.push(_err);
                    },
                },
            },
        });
        await nextTick();
        await nextTick();
        expect(wrapper.exists()).toBe(true);

        // 模拟树内部展开事件：容器收到后执行水合并重建数据
        const treeV2 = wrapper.findComponent(ElTreeV2);
        expect(treeV2.exists()).toBe(true);
        // EP tree-v2 的 node-expand 校验器为 (data, node) => data && node，须补齐第二参 node
        treeV2.vm.$emit('node-expand', { key: 'top1', kind: 'root', label: 'top', params: {}, hasChildren: true }, { key: 'top1', level: 0, data: { key: 'top1' } });
        await nextTick();
        await nextTick();
        await nextTick();

        wrapper.unmount();

        const fatal = patchErrors.filter((c) => String(c).includes('__vnode') || String(c).includes('emitsOptions'));
        err.mockRestore();
        expect(fatal).toEqual([]);
    });

    it('交互模式：水合后行渲染与 when 判定正常（回归：ctxPayload 误传 ref 导致渲染期崩溃）', async () => {
        const patchErrors: unknown[] = [];
        const err = vi.spyOn(console, 'error').mockImplementation((...args: unknown[]) => {
            patchErrors.push(args);
        });

        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: 'top1', kind: 'root', label: 'top' }],
            },
            global: {
                components: { ElTreeV2 },
                config: {
                    globalProperties: { $t: (k: string) => k } as any,
                    errorHandler: (_err) => {
                        patchErrors.push(_err);
                    },
                },
            },
        });
        await nextTick();
        await nextTick();

        const treeV2 = wrapper.findComponent(ElTreeV2);
        // 同上：EP node-expand 双参校验，补第二参 node
        treeV2.vm.$emit('node-expand', { key: 'top1', kind: 'root', label: 'top', params: {}, hasChildren: true }, { key: 'top1', level: 0, data: { key: 'top1' } });
        await nextTick();
        await nextTick();
        await nextTick();

        // 水合完成：DOM 出现叶子行（渲染链路完整未被中断）
        expect(wrapper.html()).toContain('leaf');

        // 叶子行挂着注册的菜单（when 读取 node.params 不抛错）
        expect(wrapper.findComponent({ name: 'TreeNodeRow' }).exists()).toBe(true);

        wrapper.unmount();

        const fatal = patchErrors.filter((c) => String(c).includes('__vnode') || String(c).includes('emitsOptions') || String(c).includes('TypeError'));
        err.mockRestore();
        expect(fatal).toEqual([]);
    });
});

describe('TreeContainer ChildProvider 子级挂载与聚合', () => {
    it('不改父贡献者即可挂 provider 子级：展开水合后按 (order, id) 聚合渲染', async () => {
        const rootPath = [{ kind: 'prov-root', code: 'p1' }];
        const rootKey = encodeNodePath(rootPath);
        registerContributor({ kind: 'prov-root', hasChildren: true });
        registerContributor({ kind: 'prov-child' });
        const loadLate = vi.fn(async (n: { path: Array<{ kind: string; code: string }> }) => [
            { path: [...n.path, { kind: 'prov-child', code: 'second' }], kind: 'prov-child', label: 'second-child' },
        ]);
        const loadEarly = vi.fn(async (n: { path: Array<{ kind: string; code: string }> }) => [
            { path: [...n.path, { kind: 'prov-child', code: 'first' }], kind: 'prov-child', label: 'first-child' },
        ]);
        registerChildProvider({ id: 'ut.tc.late', parentKinds: ['prov-root'], order: 20, childKinds: ['prov-child'], loadChildren: loadLate });
        registerChildProvider({ id: 'ut.tc.early', parentKinds: ['prov-root'], order: 10, childKinds: ['prov-child'], loadChildren: loadEarly });

        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: rootKey, kind: 'prov-root', label: 'prov', path: rootPath }],
                interactive: true,
            },
            global: {
                components: { ElTreeV2 },
                config: { globalProperties: { $t: (k: string) => k } as any },
            },
        });
        await nextTick();
        await nextTick();
        const treeV2 = wrapper.findComponent(ElTreeV2);
        treeV2.vm.$emit(
            'node-expand',
            { key: rootKey, kind: 'prov-root', label: 'prov', params: {}, hasChildren: true },
            { key: rootKey, level: 0, data: { key: rootKey } }
        );
        await nextTick();
        await nextTick();
        await nextTick();
        await flushPromises();

        expect(loadEarly).toHaveBeenCalledTimes(1);
        expect(loadLate).toHaveBeenCalledTimes(1);
        const html = wrapper.html();
        expect(html).toContain('first-child');
        expect(html).toContain('second-child');
        expect(html.indexOf('first-child')).toBeLessThan(html.indexOf('second-child'));
        wrapper.unmount();
    });

    it('跨域 provider 夹具：子域 provider 挂到 MachineKind，不改机器模块即可在主树展开加载', async () => {
        const scriptCfgKind = 'machine-script-config';
        registerContributor({ kind: MachineKind, hasChildren: true });
        registerContributor({ kind: scriptCfgKind });
        registerChildProvider({
            id: 'machine.scripts',
            parentKinds: [MachineKind],
            order: 20,
            childKinds: [scriptCfgKind],
            loadChildren: async (n) => [
                { path: [...n.path, { kind: scriptCfgKind, code: 'self' }], kind: scriptCfgKind, label: 'Script Config' },
            ],
        });
        const rootPath = [{ kind: MachineKind, code: 'machine_1' }];
        const rootKey = encodeNodePath(rootPath);
        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [{ key: rootKey, kind: MachineKind, label: 'machine_1', path: rootPath }],
                interactive: true,
            },
            global: {
                components: { ElTreeV2 },
                config: { globalProperties: { $t: (k: string) => k } as any },
            },
        });
        await nextTick();
        await nextTick();
        const treeV2 = wrapper.findComponent(ElTreeV2);
        treeV2.vm.$emit(
            'node-expand',
            { key: rootKey, kind: MachineKind, label: 'machine_1', path: rootPath, params: {}, hasChildren: true },
            { key: rootKey, level: 0, data: { key: rootKey } }
        );
        await nextTick();
        await nextTick();
        await flushPromises();

        expect(wrapper.html()).toContain('Script Config');
        wrapper.unmount();
    });
});

describe('TreeContainer 查找接线', () => {
    /**
     * 计数与高亮都靠容器这一层接线（expose matchedKeys / provide 生效查询词），接错不会编译报错，
     * 表现是「计数永远为 0」或「整棵树都不标色」。
     *
     * 同时钉住「只认引擎已生效的词」：防抖未到点时派生 UI 不得抢跑，
     * 否则会出现已标色/已计数但该行还没被过滤掉，此时 Enter 跳转还会静默跳空。
     */
    const mountFiltered = async () => {
        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [
                    { key: 'a', kind: 'leaf', label: 't_order' },
                    { key: 'b', kind: 'leaf', label: 't_user' },
                ],
                filterText: '',
            },
            global: { components: { ElTreeV2 }, config: { globalProperties: { $t: (k: string) => k } as any } },
        });
        await nextTick();
        await nextTick();
        return wrapper;
    };

    it('防抖生效前不抢跑，生效后同步更新 matchedKeys 与命中片段标色', async () => {
        vi.useFakeTimers();
        const wrapper = await mountFiltered();

        await wrapper.setProps({ filterText: 'order' });
        expect(wrapper.vm.matchedKeys).toEqual([]);
        expect(wrapper.findAll('.tree-label-hit')).toHaveLength(0);

        // 防抖到点：VirtualTree 把词打到引擎并上报 filterApplied，容器据此重算
        vi.advanceTimersByTime(300);
        await nextTick();

        expect(wrapper.vm.matchedKeys).toEqual(['a']);
        const hits = wrapper.findAll('.tree-label-hit');
        expect(hits).toHaveLength(1);
        expect(hits[0].text()).toBe('order');

        // 自算行序必须与真引擎的 flatten 对得上：分叉时 locate 会发 DEV 告警并跳过滚动（就是上轮「计数在涨、视图不动」的形状）
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        await wrapper.vm.locate('a');
        await nextTick();
        expect(warn.mock.calls.map((c) => String(c[0])).join('\n')).not.toContain('不在自算可见行序内');
        warn.mockRestore();

        wrapper.unmount();
        vi.useRealTimers();
    });

    it('宿主注入的视图级判定参与命中计数与引擎过滤（类型筛选与搜索同一口径）', async () => {
        vi.useFakeTimers();
        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [
                    { key: 'a', kind: 'leaf', label: 't_order' },
                    { key: 'b', kind: 'other', label: 'order_db' },
                ],
                filterText: '',
                // 只看 kind=leaf：b 文本上也命中，但不属于当前筛选类型
                nodeFilter: (node: { kind?: unknown }) => node.kind === 'leaf',
            },
            global: { components: { ElTreeV2 }, config: { globalProperties: { $t: (k: string) => k } as any } },
        });
        await nextTick();
        await nextTick();

        await wrapper.setProps({ filterText: 'order' });
        vi.advanceTimersByTime(300);
        await nextTick();

        expect(wrapper.vm.matchedKeys).toEqual(['a']);

        wrapper.unmount();
        vi.useRealTimers();
    });

    // 真机抓到：选类型筛选后未展开节点（如标签）的展开箭头集体消失（is-hidden）——
    // 占位子节点是懒加载水合层产物，必须由容器统一包成「跟随父节点」再交给引擎
    it('宿主视图谓词经容器包装后，懒加载占位跟随父节点（保住未展开节点的展开箭头）', async () => {
        const wrapper = mount(TreeContainer, {
            props: {
                loadRoot: async () => [
                    { key: 'r1', kind: 'root', label: 'root' },
                    { key: 'o1', kind: 'leaf', label: 'other' },
                ],
                filterText: '',
                nodeFilter: (node: { kind?: unknown }) => node.kind === 'root',
            },
            global: { components: { ElTreeV2 }, config: { globalProperties: { $t: (k: string) => k } as any } },
        });
        await flushPromises();
        await nextTick();

        const fm = wrapper.findComponent(ElTreeV2).props('filterMethod') as (query: string, node: Record<string, unknown>) => boolean;
        expect(typeof fm).toBe('function');
        const loading = (parentKey: string) => ({ key: `${parentKey}__loading`, kind: LOADING_KIND, label: '', labelKey: 'common.processing', params: {}, parentKey });
        // 父节点命中视图筛选 → 占位放行（el-tree-v2 才不会判「子节点全隐藏」而藏掉箭头）
        expect(fm('', loading('r1'))).toBe(true);
        // 父节点不命中 → 占位照常隐藏，不把无关子树顺带放出来
        expect(fm('', loading('o1'))).toBe(false);
        // 父链查不到 → 不放行
        expect(fm('', loading('missing'))).toBe(false);

        wrapper.unmount();
    });
});

describe('TreeContainer 选择场景的键盘游标（引用面板的方向键/Enter）', () => {
    /** 等过懒加载的 promise 链与 post-flush watch（水合是异步的，两次 nextTick 不够） */
    const flush = async () => {
        for (let i = 0; i < 6; i++) {
            await Promise.resolve();
            await nextTick();
        }
    };

    const mountPanel = async (roots: TreeNodeData[]) => {
        const wrapper = mount(TreeContainer, {
            props: { loadRoot: async () => roots, interactive: false },
            global: { components: { ElTreeV2 }, config: { globalProperties: { $t: (k: string) => k } as any } },
        });
        await nextTick();
        await nextTick();
        await flush();
        return wrapper;
    };

    type CursorVm = {
        visibleRowCount: number;
        moveCurrent: (delta: number) => string;
        confirmCurrent: () => boolean;
    };

    it('游标只在「可选且引擎会渲染」的行之间走，非可选行直接跳过', async () => {
        registerContributor({ kind: 'pick', selectable: true });
        const wrapper = await mountPanel([
            { key: 'm1', kind: 'mid', label: 'inst', params: {}, hasChildren: true },
            { key: 'p1', kind: 'pick', label: 'p1', params: {}, hasChildren: false },
            { key: 'p2', kind: 'pick', label: 'p2', params: {}, hasChildren: false },
        ]);
        const vm = wrapper.vm as unknown as CursorVm;

        // 收起态下引擎只渲染这三行：宿主据此定高，不能拿「已水合总数」当行数
        expect(vm.visibleRowCount).toBe(3);
        // 首帧向前从第一行开始，且不可选的 m1 被跳过
        expect(vm.moveCurrent(1)).toBe('p1');
        expect(vm.moveCurrent(1)).toBe('p2');
        // 走到末尾再向前绕回第一个（与查找条同一条循环算式）
        expect(vm.moveCurrent(1)).toBe('p1');
        expect(vm.moveCurrent(-1)).toBe('p2');

        wrapper.unmount();
    });

    it('无可选行时 moveCurrent 返回空串：按键交回编辑器，不留死键', async () => {
        const wrapper = await mountPanel([{ key: 'm1', kind: 'mid', label: 'inst', params: {}, hasChildren: true }]);
        const vm = wrapper.vm as unknown as CursorVm;

        expect(vm.moveCurrent(1)).toBe('');
        expect(vm.confirmCurrent()).toBe(false);
        expect(wrapper.emitted('node-click')).toBeUndefined();

        wrapper.unmount();
    });

    it('确认游标走与鼠标点击同一条 node-click 路径', async () => {
        registerContributor({ kind: 'pick', selectable: true });
        const wrapper = await mountPanel([
            { key: 'p1', kind: 'pick', label: 'p1', params: {}, hasChildren: false },
            { key: 'p2', kind: 'pick', label: 'p2', params: {}, hasChildren: false },
        ]);
        const vm = wrapper.vm as unknown as CursorVm;

        // 没落游标就不该凭空选中第一行（用户常把 `@本地库/xx 帮我…` 当正文直接发）
        expect(vm.confirmCurrent()).toBe(false);
        expect(vm.moveCurrent(1)).toBe('p1');
        expect(vm.confirmCurrent()).toBe(true);

        const emitted = wrapper.emitted('node-click');
        expect(emitted).toHaveLength(1);
        expect((emitted![0][0] as { key: string }).key).toBe('p1');

        wrapper.unmount();
    });

    it('行序变化后游标失效：收起的分支不会被 Enter 选中', async () => {
        registerContributor({ kind: 'pick', selectable: true });
        registerContributor({
            kind: 'branch',
            hasChildren: true,
            loadChildren: async (n) => [{ key: `${n.key}-pick`, kind: 'pick', label: 'pick', params: {}, hasChildren: false }],
        });
        const wrapper = await mountPanel([{ key: 'b1', kind: 'branch', label: 'b', params: {}, hasChildren: true }]);
        const engine = wrapper.findComponent(VirtualTree);
        const vm = wrapper.vm as unknown as CursorVm;

        // 收起时 branch 不可选 → 无游标可落
        expect(vm.moveCurrent(1)).toBe('');

        engine.vm.$emit('nodeExpand', { key: 'b1' });
        await flush();
        expect(vm.moveCurrent(1)).toBe('b1-pick');
        expect(vm.confirmCurrent()).toBe(true);
        expect(wrapper.emitted('node-click')).toHaveLength(1);

        // 收起后该行不在引擎行序里：旧游标必须失效，否则 Enter 会选中一个看不见的行
        engine.vm.$emit('nodeCollapse', { key: 'b1' });
        await flush();
        expect(vm.confirmCurrent()).toBe(false);
        expect(wrapper.emitted('node-click')).toHaveLength(1);

        wrapper.unmount();
    });
});
