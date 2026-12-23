import { describe, expect, it } from 'vitest';
import type { AutoFormItem } from '@/components/auto-form';
import { authCertFieldsOf, registerAuthCertFields } from '../authCert';

describe('授权凭证扩展字段注册表', () => {
    it('按资源类型登记后按类型取回，未登记类型返回空数组', () => {
        const fields: AutoFormItem[] = [{ prop: 'extra.nodePassword', label: 'ac.nodePassword', type: 'password' }];

        expect(authCertFieldsOf(801)).toEqual([]);
        registerAuthCertFields(801, fields);

        expect(authCertFieldsOf(801)).toBe(fields);
        expect(authCertFieldsOf('801')).toBe(fields);
        expect(authCertFieldsOf(802)).toEqual([]);
        expect(authCertFieldsOf(undefined)).toEqual([]);
    });

    it('字段必须落在 extra. 命名空间下（不得覆盖凭证公共字段）', () => {
        expect(() => registerAuthCertFields(803, [{ prop: 'username', label: 'common.username' }])).toThrow(/extra\./);
        expect(() => registerAuthCertFields(803, [{ prop: 'ciphertext', label: 'common.password' }])).toThrow(/extra\./);

        // 抛错后不得留下半登记状态
        expect(authCertFieldsOf(803)).toEqual([]);
    });

    it('空类型或空字段列表被忽略', () => {
        registerAuthCertFields(0, [{ prop: 'extra.x', label: 'x' }]);
        registerAuthCertFields(804, []);

        expect(authCertFieldsOf(0)).toEqual([]);
        expect(authCertFieldsOf(804)).toEqual([]);
    });
});
