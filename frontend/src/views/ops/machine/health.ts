import type { MachineHealth, MachineHealthHit } from './types';

/**
 * 机器健康判定的前端单一真源。
 *
 * 阈值与优先级由服务端按已启用的告警规则判定（`priority` / `triaged` / `hits`），机器侧不自带第二套判定；
 * 本模块只负责把那套判定翻译成「排序、颜色、文案」，让健康总览弹窗与首页资源卡片共用同一口径。
 * 色阶必须单源：两处各写一份会把「没观测到」画成绿色，运维读成「没问题」。
 */
export type HealthTagType = 'danger' | 'warning' | 'info' | 'success';

/** 使用率百分比取整（0-100）：接口数值可能因 json-bigint 回传成字符串，先收敛为 number */
export const healthPct = (value: number | string | null | undefined): number => {
    const n = Number(value);
    return Math.max(0, Math.min(100, Math.round(Number.isFinite(n) ? n : 0)));
};

/** 指标键：与后端 MachineHealthHit.metric（即告警侧指标名）对齐，不自创第二套命名 */
export const HealthMetric = {
    Cpu: 'cpu_rate',
    Mem: 'mem_rate',
    Disk: 'disk_usage',
} as const;

/**
 * 分诊序：离线最前，其次按命中规则优先级（P0 最优先），再次是「未判定」，最后是正常。
 *
 * 「未判定」排在正常之前：取不到当前值不等于健康，排在后面会被当成没问题扫过去。
 */
export const healthRank = (row: MachineHealth): number => {
    if (row.status !== 1) return 0;
    if (row.priority >= 0) return 1 + row.priority;
    return row.triaged === false ? 5 : 6;
};

export const priorityTagType = (priority: number): HealthTagType => (priority <= 1 ? 'danger' : priority === 2 ? 'warning' : 'info');

/** 标签色：离线红，命中规则按优先级，未判定灰（不是绿），正常绿 */
export const healthTagType = (row: MachineHealth): HealthTagType => {
    if (row.status !== 1) return 'danger';
    if (row.priority >= 0) return priorityTagType(row.priority);
    return row.triaged === false ? 'info' : 'success';
};

export const priorityLabel = (priority: number, t: (key: string) => string): string =>
    [t('alert.priorityCritical'), t('alert.priorityHigh'), t('alert.priorityMedium'), t('alert.priorityLow')][priority] ?? '';

/** 结论文案：未判定不得写成正常，文本要与排序、颜色同一口径 */
export const healthLabel = (row: MachineHealth, t: (key: string) => string): string => {
    if (row.status !== 1) return t('machine.healthOffline');
    if (row.priority >= 0) return priorityLabel(row.priority, t);
    return row.triaged === false ? t('machine.healthNotTriaged') : t('machine.healthNormal');
};

export const healthHitOf = (row: MachineHealth, metric: string): MachineHealthHit | undefined =>
    row.hits?.find((h) => h.metric === metric);

/** 越线的指标标红，未判定的标黄：颜色只表达「要不要看」，具体阈值在详情里 */
export const healthMetricStatus = (row: MachineHealth, metric: string): 'exception' | 'warning' | undefined => {
    if (healthHitOf(row, metric)) return 'exception';
    return row.triaged === false ? 'warning' : undefined;
};

/** 按机器 code 建索引，供列表/卡片按行取用（同 code 重复时以先到者为准） */
export const healthMapByCode = (list: MachineHealth[]): Map<string, MachineHealth> => {
    const map = new Map<string, MachineHealth>();
    for (const item of list) {
        if (item.machineCode && !map.has(item.machineCode)) {
            map.set(item.machineCode, item);
        }
    }
    return map;
};

/**
 * 运行态使用率色阶（剩余占比：内存可用/总量、CPU 空闲/100、磁盘可用/总量）。
 * 机器列表的「运行状态」「磁盘」单元格共用同一口径，避免两处各写一份阈值。
 */
export const usageClass = (available: number, total: number): string => {
    if (!total) {
        return '';
    }
    const ratio = available / total;
    if (ratio < 0.1) return 'color-danger';
    if (ratio < 0.2) return 'color-warning';
    return 'color-success';
};

export type HealthTone = 'ok' | 'warn' | 'bad' | 'muted';

export interface HealthSummary {
    text: string;
    tone: HealthTone;
}

/**
 * 机器清单的首页 tile 摘要：一条结论，不铺开指标。
 *
 * 顺序即优先级：离线 > 越线 > 未判定 > 全部在线 > 未采集。
 * 「未采集」（健康接口没有这些机器的记录）必须与「全部在线」区分，否则没观测到会被读成没问题。
 */
export const healthSummary = (
    list: MachineHealth[],
    totalCount: number,
    t: (key: string, params?: Record<string, unknown>) => string
): HealthSummary | undefined => {
    if (!totalCount) {
        return undefined;
    }
    if (!list.length) {
        // 有机器但一条健康记录都没有（未采集 / 非 SSH）：给「未采集」而不是「全部在线」
        return { text: t('machine.healthNoData'), tone: 'muted' };
    }
    const offline = list.filter((r) => r.status !== 1).length;
    if (offline) {
        return { text: t('machine.healthOfflineCount', { n: offline }), tone: 'bad' };
    }
    const hits = list.filter((r) => r.priority >= 0).length;
    if (hits) {
        const worst = Math.min(...list.filter((r) => r.priority >= 0).map((r) => r.priority));
        return { text: t('machine.healthHitCount', { n: hits }), tone: worst <= 1 ? 'bad' : 'warn' };
    }
    const unknown = list.filter((r) => r.triaged === false).length;
    if (unknown) {
        return { text: t('machine.healthUnknownCount', { n: unknown }), tone: 'muted' };
    }
    return { text: t('machine.healthAllOnline'), tone: 'ok' };
};
