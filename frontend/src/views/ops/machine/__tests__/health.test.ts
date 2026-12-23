import { describe, expect, it } from 'vitest';
import {
    HealthMetric,
    healthLabel,
    healthMapByCode,
    healthMetricStatus,
    healthPct,
    healthRank,
    healthSummary,
    healthTagType,
    priorityTagType,
} from '../health';
import type { MachineHealth } from '../types';

/**
 * 机器健康判定原语的契约（首页资源卡片与「健康总览」弹窗共用本模块）。
 *
 * 最容易被改坏的一条是「未判定 ≠ 正常」：取不到当前值时若给绿色/「正常」文案，
 * 运维会把「没观测到」读成「没问题」。这里把排序、色阶、文案三条口径一起锁住。
 */
const row = (over: Partial<MachineHealth>): MachineHealth =>
    ({ machineCode: 'm1', name: 'm1', status: 1, priority: -1, triaged: true, hits: null, cpuUsage: 0, memUsage: 0, diskUsage: 0, ...over }) as MachineHealth;

const t = (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key);

describe('healthRank 分诊序', () => {
    it('离线最前，命中规则按优先级，未判定排在正常之前', () => {
        const offline = healthRank(row({ status: 0 }));
        const p0 = healthRank(row({ priority: 0 }));
        const p2 = healthRank(row({ priority: 2 }));
        const unknown = healthRank(row({ triaged: false }));
        const normal = healthRank(row({}));
        expect([offline, p0, p2, unknown, normal]).toEqual([0, 1, 3, 5, 6]);
        expect(unknown, '未判定必须排在正常之前').toBeLessThan(normal);
    });
});

describe('色阶与文案同一口径', () => {
    it('离线红、P0/P1 红、P2 黄、P3 灰、未判定灰、正常绿', () => {
        expect(healthTagType(row({ status: 0 }))).toBe('danger');
        expect(healthTagType(row({ priority: 0 }))).toBe('danger');
        expect(healthTagType(row({ priority: 2 }))).toBe('warning');
        expect(healthTagType(row({ priority: 3 }))).toBe('info');
        expect(healthTagType(row({ triaged: false }))).toBe('info');
        expect(healthTagType(row({}))).toBe('success');
        expect(priorityTagType(1)).toBe('danger');
    });

    it('未判定不得翻译成「正常」', () => {
        expect(healthLabel(row({ triaged: false }), t)).toBe('machine.healthNotTriaged');
        expect(healthLabel(row({}), t)).toBe('machine.healthNormal');
        expect(healthLabel(row({ status: 0 }), t)).toBe('machine.healthOffline');
        expect(healthLabel(row({ priority: 0 }), t)).toBe('alert.priorityCritical');
    });

    it('越线指标标红，未判定标黄，正常无状态', () => {
        const hit = row({ hits: [{ metric: HealthMetric.Disk, priority: 1 }] as never, triaged: true });
        expect(healthMetricStatus(hit, HealthMetric.Disk)).toBe('exception');
        expect(healthMetricStatus(hit, HealthMetric.Cpu)).toBeUndefined();
        expect(healthMetricStatus(row({ triaged: false }), HealthMetric.Cpu)).toBe('warning');
    });
});

describe('healthPct 数值收敛', () => {
    it('字符串（json-bigint 回传）、越界与 NaN 都落回 0-100 整数', () => {
        expect(healthPct('63.7')).toBe(64);
        expect(healthPct(142)).toBe(100);
        expect(healthPct(-5)).toBe(0);
        expect(healthPct(undefined)).toBe(0);
        expect(healthPct('abc')).toBe(0);
    });
});

describe('healthMapByCode', () => {
    it('按 code 建索引，重复 code 保留先到者，空 code 丢弃', () => {
        const map = healthMapByCode([row({ machineCode: 'a', name: 'first' }), row({ machineCode: 'a', name: 'second' }), row({ machineCode: '' })]);
        expect([...map.keys()]).toEqual(['a']);
        expect(map.get('a')?.name).toBe('first');
    });
});

describe('healthSummary 首页 tile 摘要', () => {
    it('无机器时不给摘要（0 个资源本就不占位）', () => {
        expect(healthSummary([], 0, t)).toBeUndefined();
    });

    it('有机器但零健康记录 → 「未采集」，不得显示成全部在线', () => {
        const s = healthSummary([], 3, t);
        expect(s?.text).toBe('machine.healthNoData');
        expect(s?.tone).toBe('muted');
    });

    it('优先级：离线 > 越线 > 未判定 > 全部在线', () => {
        expect(healthSummary([row({ status: 0 }), row({ priority: 0 })], 2, t)?.text).toBe('machine.healthOfflineCount:{"n":1}');
        expect(healthSummary([row({ priority: 0 }), row({ priority: 2 })], 2, t)?.text).toBe('machine.healthHitCount:{"n":2}');
        expect(healthSummary([row({ triaged: false })], 1, t)?.text).toBe('machine.healthUnknownCount:{"n":1}');
        expect(healthSummary([row({}), row({})], 2, t)?.text).toBe('machine.healthAllOnline');
    });

    it('色阶：P0/P1 越线为 bad，P2 及以后为 warn，离线为 bad', () => {
        expect(healthSummary([row({ priority: 1 })], 1, t)?.tone).toBe('bad');
        expect(healthSummary([row({ priority: 2 })], 1, t)?.tone).toBe('warn');
        expect(healthSummary([row({ status: 0 })], 1, t)?.tone).toBe('bad');
        expect(healthSummary([row({})], 1, t)?.tone).toBe('ok');
    });
});
