import { ref } from 'vue';
import { dbApi } from '../api';
import type { SqlExplainPlan } from '../types';

/**
 * 执行计划取数的单一入口。
 *
 * 封装「按库 + SQL 逐条 EXPLAIN」的接口调用、并发序号守卫与失败降级：使用方只给
 * dbCode/db/sql，不各自直连 sqlExplain 接口，接口口径一旦调整只需改这一处。
 *
 * fetchPlans 返回本次调用的结果（供提单快照等需要确定返回值的场景），并把最新一次结果
 * 同步到 plans 响应式引用（供对话框这类直接渲染当前取数的场景）；序号守卫丢弃过期响应，
 * 避免并发时旧 SQL 的结果覆盖新 SQL。
 *
 * 失败一律降级为空列表 + 一句原因（error），不抛出也不弹全局提示：本取数是「尽力而为」的
 * 面板补充，会随输入防抖重发，一旦失败（库不可达、表无权访问）每次叠一条红色 toast 会把
 * 一次面板降级说成一场故障；原因交给面板就地呈现（见 SqlPlanList 的 error 属性）。
 */
export function useSqlExplain() {
    const plans = ref<SqlExplainPlan[]>([]);
    const loading = ref(false);
    const error = ref('');
    let seq = 0;

    async function fetchPlans(dbCode: string, db: string, sql: string): Promise<SqlExplainPlan[]> {
        if (!dbCode || !sql?.trim()) {
            plans.value = [];
            error.value = '';
            return [];
        }
        const mine = ++seq;
        loading.value = true;
        try {
            // silentError：失败原因由本 composable 带出去交给面板呈现，不再叠全局 toast
            const res = (await dbApi.sqlExplain.request({ dbCode, db, sql }, { silentError: true })) ?? [];
            if (mine === seq) {
                plans.value = res;
                error.value = '';
            }
            return res;
        } catch (e: unknown) {
            if (mine === seq) {
                plans.value = [];
                error.value = explainFailureText(e);
            }
            return [];
        } finally {
            if (mine === seq) loading.value = false;
        }
    }

    return { plans, loading, error, fetchPlans };
}

/**
 * 取数失败的可读原因。
 *
 * 业务失败由请求层抛带 code 的 Error，文案在 message 上（服务端已按当前语言下发）；
 * 没有 code 就是传输层失败，它的原始文案（如 Failed to fetch）不该直接进界面，
 * 回落到请求层本会弹的那个 i18n 键，由展示处 t() 解析（与 Msg.error 同一口径）。
 * 主动取消不是失败，给空串让面板回到「还没加载」而不是报一场错
 */
export function explainFailureText(e: unknown): string {
    if ((e as Error)?.name === 'AbortError') {
        return '';
    }
    const err = e as { code?: number; message?: string };
    return err?.code != null ? err.message || '' : 'common.networkError';
}
