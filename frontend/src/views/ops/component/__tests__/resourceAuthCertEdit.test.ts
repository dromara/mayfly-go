import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';
import { i18n } from '@/i18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';

// 类型元数据替身：机器/redis 使用凭证，container 不使用（能力位决定可绑定类型）
const { types } = vi.hoisted(() => ({
    types: [
        { type: 1, key: 'machine', label: 'tag.machine', capabilities: { usesAuthCert: true, requireAuthCert: true } },
        { type: 3, key: 'redis', label: 'tag.redis', capabilities: { usesAuthCert: true, requireAuthCert: true } },
        { type: 7, key: 'container', label: 'tag.container', capabilities: { usesAuthCert: false, requireAuthCert: false } },
    ],
}));

// 仅替换类型元数据来源（网络请求），其余 barrel 导出（authCertFieldsOf / 模块自注册等）
// 必须保留真实实现，否则组件读不到模块登记的凭证扩展字段
vi.mock('@/views/ops/resource', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/views/ops/resource')>();
    return {
        ...actual,
        getCachedResourceTypes: () => types,
        loadResourceTypes: async () => types,
    };
});

// 组件自带资源模块注册链（副作用导入），redis 模块的凭证扩展字段即随之登记
import ResourceAuthCertEdit from '../ResourceAuthCertEdit.vue';

// el-dialog 会把内容传送出组件树（append-to-body），按组件树查不到内部表单；
// 这里用透传桩把内容留在原位，便于断言传给 AutoForm 的声明
const globalOpts = {
    plugins: [i18n],
    stubs: {
        'el-dialog': { template: '<div class="el-dialog-stub"><slot /><slot name="footer" /></div>' },
    },
};

const itemsOf = (w: ReturnType<typeof mount>) => w.findComponent(AutoForm).props('items') as AutoFormItem[];

describe('ResourceAuthCertEdit：可绑定类型与扩展字段均由声明驱动', () => {
    it('可绑定的资源类型来自后端能力位（usesAuthCert），不再硬编码类型子集', async () => {
        const w = mount(ResourceAuthCertEdit, { props: { visible: true, resourceEdit: false }, global: globalOpts });
        await flushPromises();

        const typeItem = itemsOf(w).find((i) => i.prop === 'resourceType');
        expect(typeItem, 'resourceType 字段必须存在').toBeTruthy();
        expect((typeItem!.enums as { value: number }[]).map((e) => e.value)).toEqual([1, 3]);
    });

    it('redis 类型渲染模块登记的凭证扩展字段，其它类型不渲染', async () => {
        const redis = mount(ResourceAuthCertEdit, { props: { visible: true, resourceType: 3 }, global: globalOpts });
        // 资源模块自注册链为动态 import，等待其完成后扩展字段才会出现在表单声明中
        await vi.waitFor(() => {
            expect(itemsOf(redis).some((i) => i.prop === 'extra.redisNodePassword')).toBe(true);
        });

        const machine = mount(ResourceAuthCertEdit, { props: { visible: true, resourceType: 1 }, global: globalOpts });
        await flushPromises();
        expect(itemsOf(machine).some((i) => i.prop === 'extra.redisNodePassword')).toBe(false);
    });

    it('公共字段口径不变（私钥口令仍随私钥密文类型显隐）', async () => {
        const w = mount(ResourceAuthCertEdit, { props: { visible: true, resourceType: 1 }, global: globalOpts });
        await flushPromises();

        const passphrase = itemsOf(w).find((i) => i.prop === 'extra.passphrase');
        expect(passphrase, '私钥口令字段必须保留').toBeTruthy();
        expect(typeof passphrase!.when).toBe('function');
    });

    it('关闭后 cancel 只上抛一次；300ms 内重开则取消清理不误发', async () => {
        vi.useFakeTimers();
        try {
            const w = mount(ResourceAuthCertEdit, { props: { visible: true, resourceType: 1 }, global: globalOpts });
            await flushPromises();
            // visible 由 defineModel('visible') 声明，经 Object.assign 返回对象绕开 setProps 的字面量多余属性检查
            const setVisible = (visible: boolean) => w.setProps(Object.assign({ resourceType: 1 }, { visible }));
            await setVisible(false);
            await setVisible(true);
            vi.advanceTimersByTime(400);
            expect(w.emitted('cancel')).toBeUndefined();

            await setVisible(false);
            vi.advanceTimersByTime(400);
            expect(w.emitted('cancel')).toHaveLength(1);
        } finally {
            vi.useRealTimers();
        }
    });
});
