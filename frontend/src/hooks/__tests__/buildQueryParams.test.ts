/**
 * 查询参数序列化契约：后端查询参数统一经 `rc.Query(key)` 取单值再按逗号拆分，
 * 前端数组必须拼成一个逗号分隔值；重复同名 key 只会被读到第一个（曾致标签路径除首段外全退化成 code）。
 */
import { describe, expect, it } from 'vitest';
import { buildQueryParams } from '../useRequest';

describe('buildQueryParams', () => {
    it('数组按逗号拼接成单值，对齐后端 rc.Query + strings.Split 的读取约定', () => {
        const search = new URLSearchParams(buildQueryParams({ tagPaths: ['a/', 'a/b/', 'a/b/c/'] }));
        expect(search.getAll('tagPaths')).toEqual(['a/,a/b/,a/b/c/']);
    });

    it('0 / false 是合法查询值，空值跳过', () => {
        expect(buildQueryParams({ pageNum: 0, onlyOnline: false, empty: '', none: undefined, nil: null, name: 'x' })).toBe(
            'pageNum=0&onlyOnline=false&name=x'
        );
    });

    it('数组里的空项被过滤，全空数组不出现在查询串', () => {
        expect(buildQueryParams({ ids: [1, '', null, undefined, 2], gone: ['', null] })).toBe('ids=1%2C2');
    });
});
