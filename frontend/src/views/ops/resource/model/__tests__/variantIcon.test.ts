import { describe, expect, it } from 'vitest';
import { registerVariantIconResolver, variantIconOf } from '../variantIcon';

/**
 * 子类型图标解析注册表：基层零具体引擎知识，模块按「资源类型」登记解析器即接入。
 * 解析器清单是模块级累加（无清场入口），故用例用互不重叠的类型号并只断言相对行为。
 */
describe('resource/model variantIcon 解析注册表', () => {
    it('空值/无资源类型直接返回 undefined，不进解析器', () => {
        let calls = 0;
        registerVariantIconResolver(101, () => {
            calls++;
            return 'x';
        });
        expect(variantIconOf(101, undefined)).toBeUndefined();
        expect(variantIconOf(101, '')).toBeUndefined();
        expect(variantIconOf(undefined, 'mysql')).toBeUndefined();
        expect(calls).toBe(0);
    });

    it('按「资源类型 + 值」命中已登记解析器才返回图标，别的类型同名值不串图标', () => {
        registerVariantIconResolver(102, (variant) => (variant === 'mysql' ? 'icon db/mysql' : undefined));
        expect(variantIconOf(102, 'mysql')).toBe('icon db/mysql');
        expect(variantIconOf(102, 'unknown-engine')).toBeUndefined();
        // 跨资源类型隔离：103 没登记解析器，同名 "mysql" 不得借用 102 的图标
        expect(variantIconOf(103, 'mysql')).toBeUndefined();
        // 未登记的类型返回 undefined
        expect(variantIconOf(9999, 'mysql')).toBeUndefined();
    });

    it('同一类型多个解析器：按登记顺序取首个命中，前一个抛错不冒泡', () => {
        registerVariantIconResolver(104, () => {
            throw new Error('dialect not ready');
        });
        registerVariantIconResolver(104, (variant) => (variant === 'ssh' ? 'icon machine/ssh' : undefined));
        expect(variantIconOf(104, 'ssh')).toBe('icon machine/ssh');

        registerVariantIconResolver(105, (variant) => (variant === 'a' ? 'first' : undefined));
        registerVariantIconResolver(105, (variant) => (variant === 'a' ? 'second' : variant === 'b' ? 'only-second' : undefined));
        expect(variantIconOf(105, 'a')).toBe('first');
        expect(variantIconOf(105, 'b')).toBe('only-second');
    });
});
