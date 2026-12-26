export interface WaitForOptions {
    /** 最长等待毫秒数 */
    timeout: number;
    /** 轮询间隔毫秒数（默认 16） */
    interval?: number;
    /** 中止信号：置位后提前退出并返回 false */
    signal?: AbortSignal;
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/**
 * 轮询等待条件成立（条件已成立时零延迟返回）。
 * 超时或 signal 中止时返回 false，调用方据此区分「等到了」与「放弃」。
 */
export async function waitFor(predicate: () => boolean, options: WaitForOptions): Promise<boolean> {
    if (options.signal?.aborted) {
        return false;
    }
    if (predicate()) {
        return true;
    }
    const interval = options.interval ?? 16;
    const deadline = Date.now() + options.timeout;
    while (Date.now() < deadline) {
        await sleep(interval);
        if (options.signal?.aborted) {
            return false;
        }
        if (predicate()) {
            return true;
        }
    }
    return options.signal?.aborted ? false : predicate();
}
