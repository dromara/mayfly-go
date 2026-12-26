import { onMounted, watch } from 'vue';
import { tagApi } from '@/views/ops/tag/api';

/**
 * 工单详情面板（dbms / redis 等业务回放面板）的公共流程。
 */

/**
 * 解析工单 bizForm / bizHandleRes 这类前端自持的 JSON blob：
 * 空值与非法 JSON 一律返回 null，由调用方按缺省态降级（不能抛错打断详情页）。
 */
export function parseProcinstJson(raw: unknown): any {
    if (typeof raw !== 'string' || !raw.trim()) {
        return null;
    }
    try {
        return JSON.parse(raw);
    } catch {
        return null;
    }
}

/**
 * 挂载即解析，工单切换（bizForm / bizHandleRes 变化）时重解析。
 *
 * 面板组件不再各写一份 onMounted + watch 读字段的样板；解析函数的并发/过期处理
 * 仍由调用方自己负责（不同面板的取数链路与竞态边界各不相同）。
 */
export function watchProcinstBiz(
    procinst: () => { bizForm?: unknown; bizHandleRes?: unknown } | null | undefined,
    parse: (bizForm: string, bizHandleRes: string) => void
): void {
    const run = () => {
        const p = procinst();
        parse((p?.bizForm as string) ?? '', (p?.bizHandleRes as string) ?? '');
    };
    onMounted(run);
    watch(() => [procinst()?.bizForm, procinst()?.bizHandleRes], run);
}

/**
 * 补资源标签路径（codePaths）：只有找到资源后才调用，失败不阻断面板。
 * isStale 用于丢弃过期结果（工单快速切换/重载时只允许最新一次解析回写）。
 */
export function fillResourceCodePaths(resource: { code: string; codePaths?: string[] }, resourceType: number, isStale: () => boolean): void {
    tagApi.listByQuery
        .request({ type: resourceType, codes: resource.code })
        .then((tags) => {
            if (isStale()) {
                return;
            }
            resource.codePaths = (tags ?? []).map((item) => item.codePath);
        })
        .catch(() => {
            // 标签路径只是补充信息，失败不阻断面板
        });
}
