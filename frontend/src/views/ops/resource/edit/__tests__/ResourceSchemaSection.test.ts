import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import { i18n } from '@/i18n';
import ResourceSchemaSection from '../ResourceSchemaSection.vue';
import SecretFieldControl from '../controls/SecretFieldControl.vue';
import NestedControl from '../controls/NestedControl.vue';
import type { ResourceTypeDesc } from '../../types';

const desc: ResourceTypeDesc = {
    type: 3,
    key: 'redis',
    label: 'tag.redis',
    icon: '',
    category: '',
    schemaVersion: '1',
    variants: [],
    capabilities: { usesAuthCert: true, requireAuthCert: true, tunnelProvider: false },
    perm: { save: '', delete: '' },
    schema: {
        version: 1,
        fields: [
            { prop: 'password', label: 'resource.password', type: 'password', rules: { required: true }, group: 'conn', secret: true },
            {
                prop: 'endpoint',
                label: 'endpoint',
                type: 'object',
                group: 'endpoint',
                secret: false,
                children: [{ prop: 'addr', label: 'addr', type: 'input', rules: { required: true }, secret: false }],
            },
            { prop: 'nodes', label: 'nodes', type: 'array', itemType: 'input', minItems: 1, group: 'endpoint', secret: false },
        ],
    },
};

describe('resource/edit/ResourceSchemaSection 共享控件通用分发', () => {
    it('敏感值 / object / array 字段均经注册表渲染并正确透传属性与事件', async () => {
        const form = { secret_password: '', extra_endpoint: {}, extra_nodes: [] };
        const w = mount(ResourceSchemaSection, {
            props: { desc, form, secretsConfigured: ['password'], secretsClear: [] },
            global: { plugins: [i18n] },
        });

        const secret = w.findComponent(SecretFieldControl);
        expect(secret.exists()).toBe(true);
        expect(secret.props('configured')).toBe(true);
        expect(secret.props('cleared')).toBe(false);

        // 嵌套控件由 object / array 两个字段各自挂载
        const nested = w.findAllComponents(NestedControl);
        expect(nested.length).toBe(2);
        expect(nested.map((n) => n.props('field').type)).toEqual(['object', 'array']);

        await secret.vm.$emit('update:cleared', true);
        expect(w.emitted('update:secretsClear')?.at(-1)).toEqual([['password']]);
    });
});
