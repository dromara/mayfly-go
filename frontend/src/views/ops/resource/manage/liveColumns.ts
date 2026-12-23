import type { ResourceLiveColumn } from '../contracts';
import type { ResourceVO } from '../types';

/** 运行态列批量取数结果：values[key][code] = 单元格值；failed[key] = 该列本页取数失败 */
export interface LiveColumnResult {
    values: Record<string, Record<string, unknown>>;
    failed: Record<string, boolean>;
}

/**
 * 按列并发批量取数（每列一次 loader 调用，入参为当前页资源行）。
 * 单列失败不影响其它列与列表本身：该列标记 failed，单元格降级为 `-` 并提示。
 */
export async function loadLiveColumnValues(cols: ResourceLiveColumn[], rows: ResourceVO[]): Promise<LiveColumnResult> {
    const result: LiveColumnResult = { values: {}, failed: {} };
    if (!cols.length || !rows.length) {
        return result;
    }
    // 包一层 Promise.resolve().then：loader 同步抛错也变成该列 failed，不拖垮其余列
    const settled = await Promise.allSettled(cols.map((col) => Promise.resolve().then(() => col.loader(rows))));
    settled.forEach((item, idx) => {
        const key = cols[idx].key;
        if (item.status === 'fulfilled' && item.value) {
            result.values[key] = item.value;
        } else {
            result.failed[key] = true;
            if (item.status === 'rejected') {
                console.warn(`[resource] live column ${key} load failed:`, item.reason);
            }
        }
    });
    return result;
}
