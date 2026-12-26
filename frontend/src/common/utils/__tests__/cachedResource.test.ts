import { describe, expect, it, vi } from 'vitest';
import { createCachedResource } from '../cachedResource';

/** 可手动决定何时 resolve 的 Promise 控制器 */
function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((res) => {
        resolve = res;
    });
    return { promise, resolve };
}

describe('createCachedResource', () => {
    it('成功结果写入缓存，后续 load 命中缓存不再请求', async () => {
        const fetch = vi.fn().mockResolvedValue(['a']);
        const resource = createCachedResource({ fetch });

        await expect(resource.load()).resolves.toEqual(['a']);
        await expect(resource.load()).resolves.toEqual(['a']);

        expect(fetch).toHaveBeenCalledTimes(1);
        expect(resource.peek()).toEqual(['a']);
    });

    it('并发 load 共享同一个在途请求', async () => {
        const d = deferred<string[]>();
        const fetch = vi.fn(() => d.promise);
        const resource = createCachedResource({ fetch });

        const p1 = resource.load();
        const p2 = resource.load();
        await Promise.resolve();
        expect(fetch).toHaveBeenCalledTimes(1);

        d.resolve(['x']);
        await expect(Promise.all([p1, p2])).resolves.toEqual([['x'], ['x']]);
    });

    it('invalidate 后旧响应晚到被丢弃：不写缓存、不触发 onLoaded', async () => {
        const first = deferred<string[]>();
        const fetch = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValueOnce(['fresh']);
        const onLoaded = vi.fn();
        const resource = createCachedResource({ fetch, onLoaded });

        const staleLoad = resource.load();
        resource.invalidate();
        expect(resource.peek()).toBeNull();

        first.resolve(['stale']);
        await expect(staleLoad).resolves.toEqual(['stale']);
        expect(resource.peek()).toBeNull();
        expect(onLoaded).not.toHaveBeenCalled();

        await expect(resource.load()).resolves.toEqual(['fresh']);
        expect(fetch).toHaveBeenCalledTimes(2);
        expect(resource.peek()).toEqual(['fresh']);
        expect(onLoaded).toHaveBeenCalledTimes(1);
        expect(onLoaded).toHaveBeenCalledWith(['fresh']);
    });

    it('prepare 期间被 invalidate：准备完成后也不发布', async () => {
        const prepareGate = deferred<void>();
        let markPrepareStarted!: () => void;
        const prepareStarted = new Promise<void>((resolve) => {
            markPrepareStarted = resolve;
        });
        const fetch = vi.fn().mockResolvedValue(['v']);
        const onLoaded = vi.fn();
        const resource = createCachedResource({
            fetch,
            prepare: () => {
                markPrepareStarted();
                return prepareGate.promise;
            },
            onLoaded,
        });

        const pending = resource.load();
        await prepareStarted;
        resource.invalidate();
        prepareGate.resolve();
        await pending;

        expect(onLoaded).not.toHaveBeenCalled();
        expect(resource.peek()).toBeNull();
    });

    it('失败不缓存且异常向上抛出，下次 load 重新请求', async () => {
        const fetch = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce(['ok']);
        const resource = createCachedResource({ fetch });

        await expect(resource.load()).rejects.toThrow('boom');
        expect(resource.peek()).toBeNull();

        await expect(resource.load()).resolves.toEqual(['ok']);
        expect(fetch).toHaveBeenCalledTimes(2);
    });

    it('提供 onError 时吞掉异常返回兜底值，且兜底值不写缓存', async () => {
        const onError = vi.fn(() => [] as string[]);
        const fetch = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce(['ok']);
        const resource = createCachedResource({ fetch, onError });

        await expect(resource.load()).resolves.toEqual([]);
        expect(onError).toHaveBeenCalledTimes(1);
        expect(resource.peek()).toBeNull();

        await expect(resource.load()).resolves.toEqual(['ok']);
        expect(fetch).toHaveBeenCalledTimes(2);
    });

    it('force=true 绕过缓存强制重拉并更新缓存', async () => {
        const fetch = vi.fn().mockResolvedValueOnce(['v1']).mockResolvedValueOnce(['v2']);
        const resource = createCachedResource({ fetch });

        await resource.load();
        await expect(resource.load(true)).resolves.toEqual(['v2']);
        expect(fetch).toHaveBeenCalledTimes(2);
        expect(resource.peek()).toEqual(['v2']);
    });

    it('force=true 作废在途旧请求：晚到的旧结果不覆盖新结果', async () => {
        const first = deferred<string[]>();
        const second = deferred<string[]>();
        const fetch = vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
        const onLoaded = vi.fn();
        const resource = createCachedResource({ fetch, onLoaded });

        const p1 = resource.load();
        const p2 = resource.load(true);
        await Promise.resolve();
        expect(fetch).toHaveBeenCalledTimes(2);

        first.resolve(['old']);
        await p1;
        expect(onLoaded).not.toHaveBeenCalled();

        second.resolve(['new']);
        await p2;
        expect(resource.peek()).toEqual(['new']);
        expect(onLoaded).toHaveBeenCalledTimes(1);
        expect(onLoaded).toHaveBeenCalledWith(['new']);
    });
});
