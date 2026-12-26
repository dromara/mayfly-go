/**
 * 模块级资源目录缓存（单航请求去重 + 失效代际保护）。
 *
 * 适用于「多个页面/组件共用同一份后端目录（触发源、档位、技能、资源类型等）」的场景：
 * - 成功结果写入缓存，后续 load() 直接命中；
 * - 并发 load() 共享同一个在途请求；
 * - 失败不写缓存（下次可重试），提供 onError 时吞错返回兜底值，否则异常向上抛出；
 * - invalidate() 递增代际并丢弃缓存/在途请求：失效前发出的响应晚到不会写回缓存或触发 onLoaded；
 * - force=true 绕过缓存与在途请求强制重拉，同样作废旧结果。
 */
export interface CachedResourceOptions<T> {
    /** 拉取最新目录（自行把接口的 null 归一为 [] 等默认值） */
    fetch: () => Promise<T>;
    /** 发布前的异步准备（如按需加载资源模块）；仅当前代际执行 */
    prepare?: (value: T) => Promise<void> | void;
    /** 发布后的同步通知（如写入响应式 ref）；仅当前代际执行 */
    onLoaded?: (value: T) => void;
    /** 失败兜底：提供时吞掉异常并返回兜底值（仍不写缓存）；不提供时异常向上抛出 */
    onError?: (err: unknown) => T;
}

export interface CachedResource<T> {
    /** 同步读取已发布缓存（未加载返回 null） */
    peek(): T | null;
    /** 加载（force=true 强制重拉并作废旧结果） */
    load(force?: boolean): Promise<T>;
    /** 失效缓存并作废在途请求 */
    invalidate(): void;
}

export function createCachedResource<T extends object>(options: CachedResourceOptions<T>): CachedResource<T> {
    let cached: T | null = null;
    let inflight: Promise<T> | null = null;
    /** 失效/强制重拉的代际号：旧代际的响应不得写回缓存或触发 onLoaded */
    let generation = 0;

    const load = (force = false): Promise<T> => {
        if (!force) {
            if (cached !== null) {
                return Promise.resolve(cached);
            }
            if (inflight) {
                return inflight;
            }
        }
        const gen = ++generation;
        // 从微任务起步：保证 inflight 已赋值后请求才可能结束（含 fetch 同步抛错的情况）
        const request = Promise.resolve()
            .then(() => options.fetch())
            .then(async (value) => {
                if (gen !== generation) {
                    return value;
                }
                if (options.prepare) {
                    await options.prepare(value);
                    if (gen !== generation) {
                        return value;
                    }
                }
                cached = value;
                options.onLoaded?.(value);
                return value;
            })
            .catch((err) => {
                if (options.onError) {
                    return options.onError(err);
                }
                throw err;
            })
            .finally(() => {
                // 只清理自己这一代：失效/强制重拉后新请求在途时，不能被老请求的 finally 误清
                if (gen === generation) {
                    inflight = null;
                }
            });
        inflight = request;
        return request;
    };

    const invalidate = () => {
        generation++;
        cached = null;
        inflight = null;
    };

    return { peek: () => cached, load, invalidate };
}
