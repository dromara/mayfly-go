/**
 * 把 ws 消息里的数值字段收敛成「有限且非负」的字节数。
 * 非法值（undefined / NaN / 负数，如 HTTP 未知长度的 -1）一律视为无值，
 * 不能直接写进上传进度状态，否则界面会渲染出 NaN。
 *
 * 单文件上传与文件夹上传共用：两处状态字段语义一致，解析口径必须同源。
 */
export function toByteSize(value: unknown): number | undefined {
    const num = typeof value === 'number' ? value : Number(value);
    if (!Number.isFinite(num) || num < 0) {
        return undefined;
    }
    return num;
}
