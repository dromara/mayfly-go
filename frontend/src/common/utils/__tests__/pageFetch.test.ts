import { describe, expect, it, vi } from 'vitest';
import { fetchAllPages } from '../pageFetch';

const mk = (n: number) => Array.from({ length: n }, (_, i) => ({ id: i }));

/**
 * 分页取全的收口条件。
 *
 * 收口条件的每条通道都要有牙：少收一页会让「以本页为准」的保存把其余记录静默摘掉；
 * 多收一页则让已经取完的请求再跑一次空查（空页通道还能兜住 total 虚高）。
 */
describe('fetchAllPages', () => {
    it('满页继续、取满 total 即停', async () => {
        const load = vi
            .fn()
            .mockResolvedValueOnce({ list: mk(100), total: 130 })
            .mockResolvedValueOnce({ list: mk(30), total: 130 });
        const out = await fetchAllPages(load, 100);
        expect(out).toHaveLength(130);
        expect(load).toHaveBeenCalledTimes(2);
        expect(load.mock.calls[1]).toEqual([2, 100]);
    });

    it('total 恰好等于已取数时不再多发请求', async () => {
        const load = vi.fn().mockResolvedValue({ list: mk(100), total: 100 });
        expect(await fetchAllPages(load, 100)).toHaveLength(100);
        expect(load).toHaveBeenCalledTimes(1);
    });

    it('空页即停（total 虚高也不会死循环）', async () => {
        const load = vi.fn().mockResolvedValue({ list: [], total: 9 });
        expect(await fetchAllPages(load, 100)).toEqual([]);
        expect(load).toHaveBeenCalledTimes(1);
    });

    it('total 缺失时按短页到底，而不是首页即停', async () => {
        const load = vi.fn().mockResolvedValueOnce({ list: mk(100) }).mockResolvedValueOnce({ list: mk(5) });
        const out = await fetchAllPages(load, 100);
        expect(out).toHaveLength(105);
        expect(load).toHaveBeenCalledTimes(2);
    });

    it('服务端把 pageSize 压小仍按 total 取全（短页不等于到底）', async () => {
        const load = vi
            .fn()
            .mockResolvedValueOnce({ list: mk(50), total: 120 })
            .mockResolvedValueOnce({ list: mk(50), total: 120 })
            .mockResolvedValueOnce({ list: mk(20), total: 120 });
        expect(await fetchAllPages(load, 100)).toHaveLength(120);
        expect(load).toHaveBeenCalledTimes(3);
    });
});
