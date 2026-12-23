import type { Ref, UnwrapNestedRefs } from 'vue';
import type { TableColumnDef } from '../../types';

/** DbTableData 组件通过 defineExpose 暴露的方法 */
export interface DbTableDataRef {
    active: () => void;
    submitUpdateFields: () => void;
    cancelUpdateFields: () => void;
}

/** 多条 SQL 的一轮执行令牌：任一段取消后，外层循环必须立即停止，不能继续写库 */
export interface SqlRunBatchToken {
    cancelled: boolean;
}

export class ExecResTab {
    id: number;

    /**
     * 当前结果集对应的sql
     */
    sql: string;

    /**
     * 响应式loading
     */
    loading: Ref<boolean>;

    dbTableRef: DbTableDataRef | null = null;

    abortFn?: () => void;

    tableColumn: TableColumnDef[] = [];

    data: Record<string, unknown>[] = [];

    execTime: number;

    /**
     * 当前单表操作sql关联的表信息
     */
    table: string;

    /**
     * 是否有更新字段
     */
    hasUpdatedFields: boolean;

    errorMsg: string;

    /**
     * 本次执行是否被操作者取消（点了取消按钮，请求被中断）。
     *
     * 与 errorMsg 分开存：取消不是失败，不能渲染成红色「执行失败」；
     * 也不能什么都不显示——结果页签会落进「成功」分支，看起来像正常跑完了
     */
    cancelled = false;

    /**
     * 被触发策略要求审批的语句原文。
     *
     * 与 errorMsg 分开存：失败提示可能是语法错误、权限不足等任何原因，
     * 只有这一列非空才该出现「提交工单」入口
     */
    needApprovalSqls: string[] = [];

    /**
     * 命中「仅提醒」后操作者选择先不执行时的提示。
     *
     * 与 errorMsg 分开存：语句根本没跑，不是执行失败。混在 errorMsg 里会渲染成红色「执行失败」，
     * 操作者会以为语句出了错，而真实情况只是「等你确认或提单」
     */
    notice = '';

    /**
     * 结果集是否被行数上限截断（只由服务端给的 truncated 决定，不按行数反推）
     */
    truncated = false;

    /** 本次生效的行数上限，截断时用于告诉用户「只显示了前 N 行」 */
    rowLimit = 0;

    /**
     * 产出该结果集的那一条语句（只单条执行路径有值）。
     *
     * 全量导出需要重跑它；批量路径一个 tab 里是多条语句，导出哪一条没有答案，
     * 因此不供导出入口而不是「猜第一条」
     */
    exportSql = '';

    constructor(id: number) {
        this.id = id;
    }
}

/** reactive 解包后的结果集tab类型 (loading 字段的 Ref 被解包为 boolean) */
export type ExecResTabState = UnwrapNestedRefs<ExecResTab>;

/**
 * ExecResTab 实例 → reactive 解包视图的唯一跨型入口。
 *
 * 实例被推入 reactive 数组后，Vue 在代理层把内部的 Ref 字段解包（loading: Ref<boolean> → boolean），
 * 所以对外形状就是 ExecResTabState；这个变化无法由「push 原始实例」的静态行为推知，只在写入点跨一次。
 */
export function toExecResTabState(tab: ExecResTab): ExecResTabState {
    return tab as unknown as ExecResTabState;
}

/** 事件处理函数参数用的tab结构 (不含 loading，兼容原始与解包两种类型) */
export interface ExecResTabLike {
    id: number;
    dbTableRef: DbTableDataRef | null;
    hasUpdatedFields: boolean;
    data: Record<string, unknown>[];
    table: string;
}
