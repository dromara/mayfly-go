/**
 * 授权策略作用域选择：任意层级节点 = 该节点子树的作用域，且可跨层级同时勾选多个节点。
 *
 * 语义由后端 scopeCovers 的路径前缀覆盖承载（已有 TestScopeCoversPathIsSubtree 守护），
 * 前端这三点必须同时成立，否则会出现「选了父节点但策略静默不生效」：
 *  1. 选择器写回的引用必须是 codePath（含 "/"），不能是裸 code——
 *     编码型引用是精确匹配，挂标签/实例节点上永远不命中。
 *  2. 列表展示交给统一的资源路径组件（TagCodePath），不再自己拼一份名称映射。
 *  3. 对外模型统一是数组：一条规则挂多个节点是旧「命令配置」就有的能力（拆行存、按组聚合）。
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { createI18n } from 'vue-i18n';
import { clearScopeTreeCache, scopeTreeType } from '@/views/ops/tag/access-policy/scopeTree';

const getTagTrees = vi.fn(async (_params: unknown): Promise<unknown[]> => []);

vi.mock('@/views/ops/tag/api', () => ({
    tagApi: { getTagTrees: { request: (params: unknown) => getTagTrees(params) } },
}));

import ScopeTreeSelect from '@/views/ops/tag/access-policy/ScopeTreeSelect.vue';

beforeEach(() => {
    // 会话缓存跨用例保留：不清理时后续用例会直接命中上一棵缓存树，加载态与请求断言都是假象
    clearScopeTreeCache();
    getTagTrees.mockClear();
});

const i18n = createI18n({ missingWarn: false, fallbackWarn: false, legacy: false, locale: 'zh', messages: { zh: {} } });

/**
 * 模拟父组件改选中值。
 *
 * 组件用 defineModel 且带默认值，VTU 推导的 setProps 入参类型里剔掉了 modelValue（mount 时又能传），
 * 而「父组件改值」正是这里要验的场景，因此局部补回类型而不是改成绕路驱动。
 */
const setModel = (wrapper: VueWrapper, modelValue: string[]) =>
    (wrapper as unknown as { setProps: (props: Record<string, unknown>) => Promise<void> }).setProps({ modelValue });

const tree = [
    {
        id: 1,
        type: -1,
        code: 'default',
        codePath: 'default/',
        name: '默认',
        children: [
            {
                id: 2,
                type: -1,
                code: 'aliyun',
                codePath: 'default/aliyun/',
                name: 'aliyun',
                children: [{ id: 3, type: 1, code: 'rootCode', codePath: 'default/aliyun/1|rootCode/', name: 'root', children: [] }],
            },
        ],
    },
];

describe('作用域树类型映射', () => {
    it('机器用「机器/凭证」联合树，其它类型用自身', () => {
        expect(scopeTreeType(1)).toBe('1/5');
        expect(scopeTreeType(22)).toBe(22);
        expect(scopeTreeType(undefined)).toBeUndefined();
    });
});

describe('作用域树选择器', () => {
    it('按资源类型拉树，回写选中节点的 codePath（含 "/" 才构成子树作用域）', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1 },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        // 机器类型（1）必须拉「机器/凭证」联合树：命令策略要能选到账号（凭证）粒度，
        // 只拉机器树会让「选 root = 只限制 root 账号」这种配置无法表达
        expect(getTagTrees).toHaveBeenCalledWith({ type: '1/5' });

        // 模拟用户在树上选中「aliyun」标签节点：写回的必须是 codePath
        const treeSelect = wrapper.findComponent({ name: 'ElTreeSelect' });
        expect(treeSelect.exists()).toBe(true);
        treeSelect.vm.$emit('update:modelValue', 'default/aliyun/');
        await flushPromises();
        const emitted = wrapper.emitted('update:modelValue') || [];
        expect(emitted.length).toBeGreaterThan(0);
        // 单选模式也统一回写数组，调用方不必在 string / string[] 两种形态间分叉
        expect(emitted[emitted.length - 1][0]).toEqual(['default/aliyun/']);
    });

    // 旧「命令配置」就是一棵内联勾选树：目录、机器、凭证不同层级可同时勾多个，合成一条规则。
    // 退化成单选会让「一条规则罩多台机器」必须重复配置，与迁移前的能力不对等。
    it('多选模式展开内联勾选树，可同时勾选跨层级节点', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        // 多选不能是下拉式 tree-select：EP 勾一次就收面板，连续勾选多个节点得反复重开
        expect(wrapper.findComponent({ name: 'ElTreeSelect' }).exists()).toBe(false);
        const checkTree = wrapper.findComponent({ name: 'ElTree' });
        expect(checkTree.exists()).toBe(true);
        expect(checkTree.props('showCheckbox')).toBe(true);
        // check-strictly：勾父节点不能连带把整棵子树都勾上（那会表达不出「目录 + 某台机器」）
        expect(checkTree.props('checkStrictly')).toBe(true);
        // 当前值要回显成勾选态（编辑整组回显）
        expect(checkTree.props('defaultCheckedKeys')).toEqual([]);
        // 深层节点默认未渲染，关闭 render-after-expand 才能直接搜到并勾选
        expect(checkTree.props('renderAfterExpand')).toBe(false);

        const vm = checkTree.vm as unknown as { getCheckedKeys: () => string[] };
        vm.getCheckedKeys = () => ['default/', 'default/aliyun/1|rootCode/'];
        checkTree.vm.$emit('check', {}, { checkedKeys: ['default/', 'default/aliyun/1|rootCode/'] });
        await flushPromises();
        const emitted = wrapper.emitted('update:modelValue') || [];
        expect(emitted[emitted.length - 1][0]).toEqual(['default/', 'default/aliyun/1|rootCode/']);
    });

    it('多选模式打开时已选节点回显为勾选态', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: ['default/aliyun/'], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        expect(wrapper.findComponent({ name: 'ElTree' }).props('defaultCheckedKeys')).toEqual(['default/aliyun/']);
    });

    it('树里没有当前值时补「不在资源树中」节点，不吞历史取值', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            // 历史编码型引用：不在树节点的 codePath 集合里
            props: { modelValue: ['legacyCode'], tagType: 22 },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        const treeSelect = wrapper.findComponent({ name: 'ElTreeSelect' });
        const data = treeSelect.props('data') as { codePath: string; orphan?: boolean }[];
        expect(data[0]?.codePath).toBe('legacyCode');
        expect(data[0]?.orphan).toBe(true);
        // 原树节点仍在（orphan 只是补在最前，不替换真实层级）
        expect(data.some((node) => node.codePath === 'default/')).toBe(true);
    });

    // el-tree 对 data 是 deep watch，引用一变就清 nodesMap 重建整棵树（实测每勾一次卡一下、展开态被收回去）
    it('有树外引用时，选中值变化不再重建 data 数组', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: ['legacyCode'], tagType: 22 },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        const treeSelect = wrapper.findComponent({ name: 'ElTreeSelect' });
        const first = treeSelect.props('data');
        // 再选一个树内节点：orphan 集合没变，data 必须是同一个数组引用
        await setModel(wrapper, ['legacyCode', 'default/']);
        await flushPromises();
        expect(treeSelect.props('data')).toBe(first);
        // 但真多出一个树外引用时必须换引用，否则新值在树里无处显示
        await setModel(wrapper, ['legacyCode', 'otherCode']);
        await flushPromises();
        expect(treeSelect.props('data')).not.toBe(first);
        // 新数组仍带真实层级（缓存不能把晚到货的树挡在外面）
        expect((treeSelect.props('data') as { codePath: string }[]).some((node) => node.codePath === 'default/')).toBe(true);
    });

    it('选中值变化不重挂下拉树（重挂等于整棵树 Node 重建）', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 22 },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        const nodeEl = wrapper.findComponent({ name: 'ElTreeSelect' }).element;
        await setModel(wrapper, ['default/aliyun/']);
        await flushPromises();
        expect(wrapper.findComponent({ name: 'ElTreeSelect' }).element).toBe(nodeEl);
    });

    // 标签路径是「类型|随机编码」，没人记得住；写错也不报错，只会静默不生效——因此只给树勾选
    it('不提供手输路径入口', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        expect(wrapper.findAll('button').some((btn) => btn.text().includes('scopeRefManualMode'))).toBe(false);
        // 唯一的输入框是关键字过滤，不是路径输入
        expect(wrapper.findComponent({ name: 'ElInput' }).props('placeholder')).toBe('tag.keywordFilterPlaceholder');
    });

    it('已选计数随勾选变化，清空一键去掉全部选中', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: ['default/', 'default/aliyun/'], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();

        expect(wrapper.find('.scope-check-count').text()).toContain('tag.accessPolicy.scopeSelectedCount');
        const clear = wrapper.findAll('button').find((btn) => btn.text().includes('common.clear'));
        expect(clear).toBeTruthy();
        await clear!.trigger('click');
        await flushPromises();
        const emitted = wrapper.emitted('update:modelValue') || [];
        expect(emitted[emitted.length - 1][0]).toEqual([]);
        // 没选中时不渲染无意义的清空按钮
        expect(wrapper.find('.scope-check-count').exists()).toBe(false);
    });

    it('默认展开顶层节点：首屏就能看到一级资源，不只显示折叠的「默认」', async () => {
        getTagTrees.mockResolvedValueOnce(tree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        const checkTree = wrapper.findComponent({ name: 'ElTree' });
        expect(checkTree.props('defaultExpandedKeys')).toContain('default/');
    });

    it('树加载中给出占位文案，到货后切换为可勾选树', async () => {
        let resolveTree: (value: unknown[]) => void = () => {};
        getTagTrees.mockImplementationOnce(
            () =>
                new Promise<unknown[]>((resolve) => {
                    resolveTree = resolve;
                })
        );
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        expect(wrapper.get('.scope-check-loading').text()).toContain('tag.accessPolicy.scopeLoading');
        expect(wrapper.findComponent({ name: 'ElTree' }).exists()).toBe(false);
        resolveTree(tree);
        await flushPromises();
        expect(wrapper.find('.scope-check-loading').exists()).toBe(false);
        expect(wrapper.findComponent({ name: 'ElTree' }).exists()).toBe(true);
    });

    it('快速切换资源类型时丢弃旧树响应，不覆盖当前类型的树', async () => {
        let resolveOld: (value: unknown[]) => void = () => {};
        const oldTree = [{ id: 9, type: -1, code: 'old', codePath: 'old/', name: '旧树', children: [] }];
        const newTree = [{ id: 10, type: -1, code: 'new', codePath: 'new/', name: '新树', children: [] }];
        getTagTrees.mockImplementationOnce(
            () =>
                new Promise<unknown[]>((resolve) => {
                    resolveOld = resolve;
                })
        );
        getTagTrees.mockResolvedValueOnce(newTree);
        const wrapper = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 1, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        await wrapper.setProps({ tagType: 22 });
        await flushPromises();
        expect(wrapper.text()).toContain('新树');
        // 旧请求晚到：不得覆盖已经切到新类型的树
        resolveOld(oldTree);
        await flushPromises();
        expect(wrapper.text()).toContain('新树');
        expect(wrapper.text()).not.toContain('旧树');
    });

    it('内嵌筛选框与单选树不触发外层 form-item 提前校验（validate-event 关闭）', async () => {
        const multiple = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 22, multiple: true },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        const filter = multiple.findComponent({ name: 'ElInput' });
        expect(filter.exists()).toBe(true);
        expect(filter.props('validateEvent')).toBe(false);
        const single = mount(ScopeTreeSelect, {
            props: { modelValue: [], tagType: 22 },
            global: { plugins: [ElementPlus, i18n] },
        });
        await flushPromises();
        const treeSelect = single.findComponent({ name: 'ElTreeSelect' });
        expect(treeSelect.exists()).toBe(true);
        expect(treeSelect.props('validateEvent')).toBe(false);
    });
});
