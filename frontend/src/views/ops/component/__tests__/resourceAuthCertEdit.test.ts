import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';
import { i18n } from '@/i18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { AuthCertCiphertextTypeEnum } from '../../tag/enums';
import { resourceAuthCertApi } from '../../tag/api';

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

    it('切换密文类型清空密文列；公共凭证引用字段仅密文类型为公共凭证时动态必填', async () => {
        const w = mount(ResourceAuthCertEdit, {
            props: {
                visible: false,
                resourceType: 1,
                // 模拟从资源编辑载入的密码凭证：已回显明文密码后改密文类型
                authCert: {
                    id: 1,
                    code: 'c1',
                    type: 1,
                    ciphertextType: AuthCertCiphertextTypeEnum.Password.value,
                    resourceType: 1,
                    resourceCode: 'm1',
                    username: 'u1',
                    ciphertext: 'secret123',
                } as never,
            },
            global: globalOpts,
        });
        await flushPromises();
        // 与真实交互一致：弹窗从关闭切到打开时回填 authCert
        await w.setProps(Object.assign({ resourceType: 1 }, { visible: true }));
        await flushPromises();

        const form = w.findComponent(AutoForm);
        const elForm = form.findComponent({ name: 'ElForm' });
        const rulesOf = () => elForm.props('rules') as Record<string, Array<Record<string, unknown>>>;
        expect((form.props('modelValue') as { ciphertext: string }).ciphertext).toBe('secret123');
        // 密码明文形态下密文列不必填（留空由后端保留旧密文）
        expect(rulesOf().ciphertext).toBeUndefined();

        const ciphertextTypeItem = itemsOf(w).find((i) => i.prop === 'ciphertextType');
        // 模拟下拉切值：v-model 先写回 ciphertextType，再触发 onChange 联动（密码→秘钥）
        form.vm.$emit('update:modelValue', {
            ...(form.props('modelValue') as Record<string, unknown>),
            ciphertextType: AuthCertCiphertextTypeEnum.PrivateKey.value,
        });
        await flushPromises();
        (ciphertextTypeItem!.onChange as (v: number) => void)(AuthCertCiphertextTypeEnum.PrivateKey.value);
        await flushPromises();
        // 明文密码不得残留在切换后的密文列上
        expect((form.props('modelValue') as { ciphertext: string }).ciphertext).toBe('');

        // 切到公共凭证：引用字段动态必填（规则接线；happy-dom 不收集 el-form fields，真实拦截由浏览器兜底验证）
        form.vm.$emit('update:modelValue', {
            ...(form.props('modelValue') as Record<string, unknown>),
            ciphertextType: AuthCertCiphertextTypeEnum.Public.value,
        });
        await flushPromises();
        expect(rulesOf().ciphertext?.some((r) => r.required === true)).toBe(true);
        const pubItem = itemsOf(w).find((i) => i.slot === 'publicAuthCert');
        expect(pubItem, '公共凭证字段必须存在').toBeTruthy();
        const required = pubItem!.required as (f: Record<string, unknown>) => boolean;
        expect(required({ ciphertextType: AuthCertCiphertextTypeEnum.Public.value })).toBe(true);
        expect(required({ ciphertextType: AuthCertCiphertextTypeEnum.Password.value })).toBe(false);
    });

    it('公共凭证下拉选项只展示 username 与备注，不展示编号（code）', async () => {
        const listSpy = vi.spyOn(resourceAuthCertApi.listByQuery, 'request').mockResolvedValue({
            list: [
                { code: 'rawcode1', username: 'root', remark: '主库账号', ciphertextType: AuthCertCiphertextTypeEnum.Password.value },
                { code: 'rawcode2', username: 'readonly', remark: '', ciphertextType: AuthCertCiphertextTypeEnum.Password.value },
            ],
            total: 2,
        } as never);
        try {
            const w = mount(ResourceAuthCertEdit, {
                props: {
                    visible: false,
                    resourceType: 1,
                    authCert: {
                        id: 2,
                        code: 'ref1',
                        type: 1,
                        ciphertextType: AuthCertCiphertextTypeEnum.Public.value,
                        resourceType: 1,
                        resourceCode: 'm1',
                        ciphertext: 'rawcode1',
                        extra: {},
                    } as never,
                },
                global: globalOpts,
            });
            await flushPromises();
            // 打开弹窗回填公共凭证引用时加载公共凭证候选
            await w.setProps(Object.assign({ resourceType: 1 }, { visible: true }));
            await flushPromises();
            expect(listSpy).toHaveBeenCalled();

            const options = w
                .findAllComponents({ name: 'ElOption' })
                .filter((o) => ['rawcode1', 'rawcode2'].includes(String(o.props('value'))));
            const labels = options.map((o) => o.props('label'));
            expect(labels).toEqual(['root · 主库账号', 'readonly']);
            // 下拉筛选与回显都依赖 label：编号不出现在展示文案里
            expect(labels.join('|')).not.toContain('rawcode');
            expect(options.map((o) => o.props('value'))).toEqual(['rawcode1', 'rawcode2']);
        } finally {
            listSpy.mockRestore();
        }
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

    it('公共引用切离时清空 username 残留与引用编码；切离私钥类型时清空已回显私钥口令', async () => {
        const open = async (authCert: Record<string, unknown>) => {
            const w = mount(ResourceAuthCertEdit, {
                props: { visible: false, resourceType: 1, authCert: authCert as never },
                global: globalOpts,
            });
            await flushPromises();
            await w.setProps(Object.assign({ resourceType: 1 }, { visible: true }));
            await flushPromises();
            return w;
        };
        const switchType = async (w: ReturnType<typeof mount>, val: number) => {
            const form = w.findComponent(AutoForm);
            form.vm.$emit('update:modelValue', {
                ...(form.props('modelValue') as Record<string, unknown>),
                ciphertextType: val,
            });
            await flushPromises();
            (itemsOf(w).find((i) => i.prop === 'ciphertextType')!.onChange as (v: number) => void)(val);
            await flushPromises();
            return form.props('modelValue') as { username: string; ciphertext: string; extra: Record<string, unknown> };
        };

        // 公共引用行（详情 VO 未回显密文，由 username 承载引用编码）切到私钥：用户名/引用编码不得残留
        const pub = await open({
            id: 4,
            code: 'ref4',
            type: 1,
            ciphertextType: AuthCertCiphertextTypeEnum.Public.value,
            resourceType: 1,
            resourceCode: 'm1',
            ciphertext: 'pubcode',
            username: 'pubcode',
            extra: {},
        });
        let model = await switchType(pub, AuthCertCiphertextTypeEnum.PrivateKey.value);
        expect(model.username).toBe('');
        expect(model.ciphertext).toBe('');

        // 私钥凭证券已回显口令后切到密码：真实用户名保留，私钥口令清空
        const key = await open({
            id: 5,
            code: 'key5',
            type: 1,
            ciphertextType: AuthCertCiphertextTypeEnum.PrivateKey.value,
            resourceType: 1,
            resourceCode: 'm1',
            ciphertext: 'PRIVATE KEY',
            username: 'root',
            extra: { passphrase: 'pp' },
        });
        model = await switchType(key, AuthCertCiphertextTypeEnum.Password.value);
        expect(model.username).toBe('root');
        expect(model.ciphertext).toBe('');
        expect(model.extra.passphrase).toBeUndefined();
    });

    it('公共凭证下拉循环翻页取全，超过单页上限的候选仍可选', async () => {
        const page1 = Array.from({ length: 100 }, (_, i) => ({ code: `pub${i}`, username: `u${i}`, remark: '' }));
        const page2 = [{ code: 'pub100', username: 'u100', remark: '' }];
        const listSpy = vi.spyOn(resourceAuthCertApi.listByQuery, 'request').mockImplementation(async (param) => {
            const pageNum = Number((param as { pageNum?: number } | undefined)?.pageNum ?? 1);
            return { list: pageNum === 1 ? page1 : page2, total: 101 } as never;
        });
        try {
            const w = mount(ResourceAuthCertEdit, {
                props: {
                    visible: false,
                    resourceType: 1,
                    authCert: {
                        id: 6,
                        code: 'ref6',
                        type: 1,
                        ciphertextType: AuthCertCiphertextTypeEnum.Public.value,
                        resourceType: 1,
                        resourceCode: 'm1',
                        ciphertext: 'pub0',
                        extra: {},
                    } as never,
                },
                global: globalOpts,
            });
            await flushPromises();
            await w.setProps(Object.assign({ resourceType: 1 }, { visible: true }));
            await vi.waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
            await flushPromises();
            const values = w.findAllComponents({ name: 'ElOption' }).map((o) => String(o.props('value')));
            expect(values).toContain('pub100');
        } finally {
            listSpy.mockRestore();
        }
    });
});
