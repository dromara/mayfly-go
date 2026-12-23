import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus, { ElTreeSelect } from 'element-plus';
import ResourceSelect from '../ResourceSelect.vue';

const mocks = vi.hoisted(() => ({ ensure: vi.fn(), loadTags: vi.fn() }));

vi.mock('../../resourceModules', () => ({ ensureResourceModulesLoaded: mocks.ensure }));
vi.mock('../../tagResources', async (importOriginal) => {
    const actual = await importOriginal<typeof import('../../tagResources')>();
    return { ...actual, loadResourceTags: mocks.loadTags };
});

const mountSelect = (resourceType: number | string = 2) =>
    mount(ResourceSelect, {
        props: { resourceType },
        global: { plugins: [ElementPlus] },
    });

const getLoadNode = (wrapper: ReturnType<typeof mountSelect>) =>
    wrapper.findComponent(ElTreeSelect).props('load') as (node: { level: number; data: Record<string, unknown> }, resolve: (nodes: unknown[]) => void) => Promise<void>;

describe('ResourceSelect 资源模块按需加载', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mocks.ensure.mockResolvedValue(undefined);
        mocks.loadTags.mockResolvedValue([{ key: 'default/', kind: 'tag', label: '默认', params: { resourceTypes: [2] } }]);
    });

    it('根节点加载前先确保对应资源类型模块已注册', async () => {
        const wrapper = mountSelect();
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);

        expect(mocks.ensure).toHaveBeenCalledWith([2]);
        expect(mocks.ensure.mock.invocationCallOrder[0]).toBeLessThan(mocks.loadTags.mock.invocationCallOrder[0]);
        expect(mocks.loadTags).toHaveBeenCalledWith([2]);
        expect(resolve).toHaveBeenCalledWith([expect.objectContaining({ key: 'default/' })]);
        wrapper.unmount();
    });

    it('字符串类型键原样透传，由模块加载器按 manifest.key 解析', async () => {
        const wrapper = mountSelect('db');
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);

        expect(mocks.ensure).toHaveBeenCalledWith(['db']);
        expect(mocks.loadTags).toHaveBeenCalledWith(['db']);
        wrapper.unmount();
    });

    it('模块加载失败不影响骨架展示，并记录可观测错误', async () => {
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
        mocks.ensure.mockRejectedValue(new Error('chunk load failed'));
        const wrapper = mountSelect();
        const load = getLoadNode(wrapper);
        const resolve = vi.fn();

        await load({ level: 0, data: {} }, resolve);
        await flushPromises();

        expect(mocks.loadTags).toHaveBeenCalledWith([2]);
        expect(resolve).toHaveBeenCalledWith([expect.objectContaining({ key: 'default/' })]);
        expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('资源模块加载失败'), 2, expect.any(Error));
        errorSpy.mockRestore();
        wrapper.unmount();
    });
});
