/**
 * 标签路径合批加载器：一次列表翻页不得放大成 N 次接口往返。
 *
 * 合批的正确性有三个必须守住的点：
 *  1. 同帧内多个调用方只发一次请求，且各自只拿到自己要的路径；
 *  2. 不跨帧缓存——标签改名/删除后下一次挂载必须拿到新值；
 *  3. 一批失败时所有等待方一起失败（各自回落空白态），且坏批次不留存（下一次能重发）。
 */
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { flushPromises } from '@vue/test-utils';

const listByQuery = vi.fn();

vi.mock('@/views/ops/tag/api', () => ({
    tagApi: { listByQuery: { request: (params: unknown) => listByQuery(params) } },
}));

import { loadTagCodeInfos, loadTagPathInfos } from '../tagPathBatch';

const info = (codePath: string) => ({ code: codePath.split('/').filter(Boolean).pop() ?? '', codePath, name: `${codePath}-name` });

beforeEach(() => {
    listByQuery.mockReset();
});

describe('标签路径合批', () => {
    it('同帧多个调用方合并成一次请求，并集去重', async () => {
        listByQuery.mockImplementation(async ({ tagPaths }: { tagPaths: string[] }) => tagPaths.map(info));

        const first = loadTagPathInfos(['a/', 'a/b/']);
        const second = loadTagPathInfos(['a/b/', 'a/b/c/']);
        const [one, two] = await Promise.all([first, second]);
        await flushPromises();

        expect(listByQuery).toHaveBeenCalledTimes(1);
        expect(listByQuery.mock.calls[0][0]).toEqual({ tagPaths: ['a/', 'a/b/', 'a/b/c/'] });
        // 每个调用方只拿到自己请求的路径，公共段不重复出现在结果里
        expect(Object.keys(one).sort()).toEqual(['a/', 'a/b/']);
        expect(Object.keys(two).sort()).toEqual(['a/b/', 'a/b/c/']);
        expect(two['a/b/'].name).toBe('a/b/-name');
    });

    it('不跨帧缓存：下一帧同样的路径会重新请求（标签改名后必须拿到新值）', async () => {
        listByQuery.mockImplementation(async ({ tagPaths }: { tagPaths: string[] }) => tagPaths.map(info));

        await loadTagPathInfos(['a/']);
        await flushPromises();
        await loadTagPathInfos(['a/']);
        await flushPromises();

        expect(listByQuery).toHaveBeenCalledTimes(2);
    });

    it('接口未返回的路径不出现在结果里（调用方按 code 兜底展示）', async () => {
        listByQuery.mockResolvedValue([info('a/')]);
        const result = await loadTagPathInfos(['a/', 'a/gone/']);
        await flushPromises();
        expect(Object.keys(result)).toEqual(['a/']);
    });

    it('一批失败时所有等待方一起失败，且坏批次不留存', async () => {
        listByQuery.mockRejectedValue(new Error('network'));
        const first = loadTagPathInfos(['a/']);
        const second = loadTagPathInfos(['b/']);

        await expect(first).rejects.toThrow('network');
        await expect(second).rejects.toThrow('network');
        await flushPromises();

        listByQuery.mockImplementation(async ({ tagPaths }: { tagPaths: string[] }) => tagPaths.map(info));
        const retried = await loadTagPathInfos(['a/']);
        await flushPromises();
        expect(retried['a/'].name).toBe('a/-name');
        expect(listByQuery).toHaveBeenCalledTimes(2);
    });

    it('编码入口：一次请求覆盖同帧所有编码，查不到的编码跳过', async () => {
        listByQuery.mockImplementation(async ({ codes }: { codes: string }) =>
            codes
                .split(',')
                .filter((c) => c !== 'miss')
                .map(info)
        );

        const codes = await loadTagCodeInfos(['m1', 'miss', 'm2']);
        await flushPromises();

        expect(listByQuery).toHaveBeenCalledTimes(1);
        expect(listByQuery.mock.calls[0][0]).toEqual({ codes: 'm1,miss,m2' });
        expect(codes.map((item) => item.codePath)).toEqual(['m1', 'm2']);
    });

    it('空入参不发请求', async () => {
        expect(await loadTagPathInfos([])).toEqual({});
        expect(await loadTagCodeInfos([])).toEqual([]);
        await flushPromises();
        expect(listByQuery).not.toHaveBeenCalled();
    });
});
