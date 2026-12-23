import { machineApi } from '@/views/ops/machine/api';
import type { ResourceVO } from '@/views/ops/resource';
import { isSshVariant } from './machineNodeModel';

/** 运行态统计按行数组引用做同页去重：运行状态与磁盘两列共享同一批 SSH 采集结果 */
const statsCache = new WeakMap<ResourceVO[], Promise<Record<string, unknown>>>();

export const loadMachineStats = (rows: ResourceVO[]): Promise<Record<string, unknown>> => {
    const cached = statsCache.get(rows);
    if (cached) {
        return cached;
    }
    const task = (async () => {
        const entries = await Promise.all(
            rows.map(async (r) => {
                // 仅在线 SSH 机器采集实时状态；单台失败只降级该行，不拖垮整列
                if (!isSshVariant(r.variant) || r.status == -1) {
                    return [r.code, undefined] as const;
                }
                try {
                    // 运行态列取数失败按单元格降级（- + tooltip），不弹全局错误提示
                    const stats = await machineApi.stats.request({ machineCode: r.code }, { silentError: true });
                    return [r.code, stats] as const;
                } catch {
                    return [r.code, undefined] as const;
                }
            })
        );
        return Object.fromEntries(entries);
    })();
    statsCache.set(rows, task);
    return task;
};
