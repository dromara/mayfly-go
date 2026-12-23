import { describe, expect, it } from 'vitest';
import { controlNameOf, fieldPropOf, isSecretField } from '../schema';
import type { ResourceSchemaField } from '../../types';

/**
 * 敏感字段判定的单一真源是后端下发的 `secret` 标志：
 * 敏感属性可以配模块级控件，此时 type/control 都不是 password/tlsMaterial，
 * 靠启发式会把密文当普通字段写进 extra（保存即丢、列表即泄）。
 */
describe('schema 敏感字段判定', () => {
    it('显式标志优先：模块控件的敏感字段仍按敏感处理', () => {
        const field: ResourceSchemaField = { prop: 'kubeconfig', label: 'k8s.kubeconfig', type: 'kubeconfig', control: 'kubeconfig', secret: true };

        expect(isSecretField(field)).toBe(true);
        expect(fieldPropOf(field)).toEqual({ prop: 'secret_kubeconfig', source: 'secret', key: 'kubeconfig' });
        // 控件仍按模块控件渲染（不是回落成普通输入框）
        expect(controlNameOf(field)).toBe('kubeconfig');
    });

    it('显式非敏感：即使控件名叫 password 也按普通字段处理', () => {
        const field: ResourceSchemaField = { prop: 'token', label: 'token', type: 'password', control: 'password', secret: false };

        expect(isSecretField(field)).toBe(false);
        expect(fieldPropOf(field).source).not.toBe('secret');
    });

    it('标志缺省（历史缓存）时回落启发式', () => {
        expect(isSecretField({ prop: 'p', type: 'password' } as ResourceSchemaField)).toBe(true);
        expect(isSecretField({ prop: 'p', control: 'tlsMaterial' } as ResourceSchemaField)).toBe(true);
        expect(isSecretField({ prop: 'p', type: 'input' } as ResourceSchemaField)).toBe(false);
    });
});
