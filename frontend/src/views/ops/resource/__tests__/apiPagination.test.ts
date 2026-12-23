import { afterEach, describe, expect, it, vi } from 'vitest';
import { listResourcesByTag, listSortedResourcesByTag, resourceApi } from '../api';
import type { ResourceVO } from '../types';

const mk = (n: number, prefix = 'r') =>
    Array.from({ length: n }, (_, i) => ({ code: `${prefix}${i}`, name: `${prefix}${String(i).padStart(3, '0')}` })) as ResourceVO[];

/**
 * 资源树根节点加载的分页口径：单页上限有限，必须循环翻页取全——
 * 截断会让大标签下的资源在树里静默消失（只有换页才补得回来，用户根本不知道）。
 */
describe('listResourcesByTag 分页取全', () => {
    afterEach(() => vi.restoreAllMocks());

    it('循环翻页直到取全（满页继续，短页即停）', async () => {
        const spy = vi
            .spyOn(resourceApi.page, 'request')
            .mockResolvedValueOnce({ list: mk(200), total: 230, pageNum: 1, pageSize: 200 })
            .mockResolvedValueOnce({ list: mk(30, 'x'), total: 230, pageNum: 2, pageSize: 200 });

        const out = await listResourcesByTag(1, '/t/');
        expect(out).toHaveLength(230);
        expect(spy).toHaveBeenCalledTimes(2);
        expect(spy.mock.calls[1][0]).toMatchObject({ type: 1, tagPath: '/t/', pageNum: 2, pageSize: 200 });
    });

    it('首页即短页 / 空页时只发一次请求', async () => {
        const spy = vi.spyOn(resourceApi.page, 'request').mockResolvedValue({ list: mk(3), total: 3, pageNum: 1, pageSize: 200 });
        expect(await listResourcesByTag(1, '')).toHaveLength(3);
        expect(spy).toHaveBeenCalledTimes(1);

        spy.mockResolvedValueOnce({ list: [], total: 0, pageNum: 1, pageSize: 200 });
        expect(await listResourcesByTag(1, '')).toEqual([]);
        expect(spy).toHaveBeenCalledTimes(2);
    });

    it('total 缺失时按「满页继续、短页即停」翻页，不在首页整页时静默截断', async () => {
        const spy = vi
            .spyOn(resourceApi.page, 'request')
            .mockResolvedValueOnce({ list: mk(200), total: undefined as unknown as number, pageNum: 1, pageSize: 200 })
            .mockResolvedValueOnce({ list: mk(5, 'z'), total: undefined as unknown as number, pageNum: 2, pageSize: 200 });

        const out = await listResourcesByTag(1, '');
        expect(out).toHaveLength(205);
        expect(spy).toHaveBeenCalledTimes(2);
    });

    it('服务端给出 total 且已取满时不再多发一次请求', async () => {
        const spy = vi.spyOn(resourceApi.page, 'request').mockResolvedValue({ list: mk(200), total: 200, pageNum: 1, pageSize: 200 });
        expect(await listResourcesByTag(1, '')).toHaveLength(200);
        expect(spy).toHaveBeenCalledTimes(1);
    });
});

describe('listSortedResourcesByTag 统一排序口径', () => {
    afterEach(() => vi.restoreAllMocks());

    it('按名称升序返回（各模块根贡献者共用同一口径，不随模块各自实现漂移）', async () => {
        vi.spyOn(resourceApi.page, 'request').mockResolvedValue({
            list: [
                { code: 'b', name: 'beta' },
                { code: 'a', name: 'alpha' },
                { code: 'c', name: 'gamma' },
            ] as ResourceVO[],
            total: 3,
            pageNum: 1,
            pageSize: 200,
        });
        const out = await listSortedResourcesByTag(1, '');
        expect(out.map((r) => r.name)).toEqual(['alpha', 'beta', 'gamma']);
    });
});
