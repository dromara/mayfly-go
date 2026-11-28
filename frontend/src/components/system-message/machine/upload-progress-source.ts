/**
 * 上传进度的「双来源」取舍规则（单文件 / 文件夹通知共用）
 *
 * ws 进度是服务端已落盘字节数（真实进度），本地进度是浏览器已发出字节数。
 * 两者不能同权：本地进度到本机后端可能秒级完成，同权会让进度条虚高到 100% 后长时间停留。
 * 但也不能让服务端进度无条件压制本地——ws 中途断掉后服务端不再有进度，
 * 若一直让位，进度条会卡在最后一个值直到终态（正是用户报的「进度不动」）。
 */

/** 服务端进度静默多久后允许本地进度接管（毫秒） */
export const LOCAL_PROGRESS_TAKEOVER_MS = 3000;

/**
 * 本地进度是否可以采用
 *
 * - 从未收到服务端进度：可以采用（ws 不可用时本地进度是唯一来源）；
 * - 服务端最近仍在推送进度：让位，避免本地进度虚高；
 * - 服务端静默已超过阈值：接管，ws 中途断链时进度条仍能前进。
 *
 * 判定依据是「最近一次收到服务端进度的时间」而不是 ws 的 readyState：
 * 假连接（readyState=OPEN 但链路已死）下 readyState 永远不可信。
 */
export function shouldApplyLocalProgress(serverProgressAt: number | undefined, now: number = Date.now()): boolean {
    if (!serverProgressAt) {
        return true;
    }
    return now - serverProgressAt >= LOCAL_PROGRESS_TAKEOVER_MS;
}