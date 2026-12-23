/**
 * 变更记录 diff 的人话化渲染（纯函数，供 ResourceChangeTab 与单测共用）。
 *
 * 审计表是给运维读的：每行「字段：旧 → 新」，敏感键只显「已变更」不带值；
 * 解析失败原样返回（历史脏数据不吞展示）。
 */
type DiffItem = { key?: string; old?: unknown; new?: unknown; changed?: boolean; secret?: boolean };

type Translate = (key: string, params?: Record<string, unknown>) => string;

/** 值短渲染：对象/数组走紧凑 JSON，空值显「空」，避免 old/new 缺失时读不懂 */
function shortVal(v: unknown, t: Translate): string {
    if (v === undefined || v === null || v === '') {
        return t('resource.diffEmpty');
    }
    if (typeof v === 'object') {
        try {
            return JSON.stringify(v);
        } catch {
            return String(v);
        }
    }
    return String(v);
}

export function formatDiffText(diff: string, t: Translate): string {
    if (!diff) {
        return '-';
    }
    try {
        const parsed: unknown = JSON.parse(diff);
        if (!Array.isArray(parsed) || parsed.length === 0) {
            return '-';
        }
        return (parsed as DiffItem[])
            .map((d) => {
                const key = d.key ?? '';
                if (d.secret || d.changed) {
                    return t('resource.diffSecretChanged', { key });
                }
                return t('resource.diffLine', { key, old: shortVal(d.old, t), new: shortVal(d.new, t) });
            })
            .join('\n');
    } catch {
        return diff;
    }
}
