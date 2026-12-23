import { Msg } from '@/hooks/useI18n';
import { asReactiveValue } from '@/common/utils/reactiveValue';
import type { editor, IRange } from 'monaco-editor';
import { ref, unref } from 'vue';
import { useI18n } from 'vue-i18n';

import { DbInst } from '../../db';
import { dbApi } from '../../api';
import { getDialectCapabilities } from '../../dialect';
import { extractAllSql, extractSelectedSql } from './sqlEditorSelection';
import { createSqlExecTabOps } from './sqlExecTabOps';
import { ExecResTab, toExecResTabState, type DbTableDataRef, type ExecResTabLike, type ExecResTabState, type SqlRunBatchToken } from './sqlExecTab';
export { ExecResTab, type DbTableDataRef, type ExecResTabLike, type ExecResTabState } from './sqlExecTab';
import { isDdlSql } from '../../core/sqlKind';
import { confirmWarnAck } from '@/views/flow/warnAck';
import type { PolicyNotice, SqlExecRes, SqlExecResColumn, TableColumnDef } from '../../types';

interface UseSqlExecOptions {
    dbCode: string;
    dbName: string;
    state: {
        execResTabs: ExecResTabState[];
        activeTab: number;
        tableDataEmptyText: string;
    };
    /** 是否以原子批次执行多条语句（取编辑器工具条上的开关状态，随每次执行读取） */
    atomic: () => boolean;
    /** 检测到「需审批」语句时的回调：由编辑器传入提单入口，用于自动打开预填好的工单抽屉；批量场景传多条合并后的语句 */
    onNeedApproval?: (sql: string) => void;
    /** 执行非查询语句前的确认框（备注 + 查看执行计划），由编辑器提供；resolve 备注文本，取消 resolve null */
    askExecRemark?: (sql: string) => Promise<string | null>;
    monacoEditor: editor.IStandaloneCodeEditor | null;
}

export function useSqlExec(options: UseSqlExecOptions) {
    const { t } = useI18n();

    /**
     * 把策略提醒渲染成结果表格里的一列文本。
     *
     * 后端只下发 i18n key，翻译在前端完成；无提醒时留空而不是占位符，
     * 让「有提醒」成为这一列里唯一需要读的东西
     */
    const noticeTexts = (notices: PolicyNotice[] | undefined): string => (notices ?? []).map((notice) => t(notice.title)).join('；');
    const { dbCode, dbName, state, atomic, onNeedApproval, askExecRemark } = options;

    /**
     * 每个结果tab的运行代号。
     *
     * 取消后旧一次运行的请求 promise 仍可能迟到结算（响应与 abort 赛跑）），
     * 其 catch/finally 若照写页签会把新一轮运行的状态抹掉——轻则清掉新运行的 abortFn（取消按钮消失），
     * 重则用旧空值覆盖新结果。只有持当前代号的写入才允许落盘；取消动作在收尾时把代号加一
     */
    const runGens = new Map<number, number>();
    const beginRun = (tabId: number): number => {
        const gen = (runGens.get(tabId) ?? 0) + 1;
        runGens.set(tabId, gen);
        return gen;
    };
    const isCurrentRun = (tabId: number, gen: number): boolean => runGens.get(tabId) === gen;

    /**
     * 从各类抛出物里取出可展示文案。
     *
     * 本地分支抛的是 { msg } 普通对象（提醒确认、服务端 errorMsg），请求层抛的是 Error 实例
     * （业务失败与网络错误，文案在 message 上，没有 msg）——只认一种会让另一类变成空白
     */
    const errorText = (e: unknown): string => {
        if (e instanceof Error) {
            return e.message;
        }
        const msg = (e as Record<string, unknown> | null)?.msg;
        return typeof msg === 'string' ? msg : String(e);
    };

    /** 请求被主动中断（操作者点了取消）时的拒绝类型：不是执行失败，但也不是成功 */
    const isAbortError = (e: unknown): boolean => (e as Error | null)?.name === 'AbortError';

    /** 一次执行开始前清掉上一次的展示态：残留的失败/提醒/取消/截断会盖住或误标本次结果 */
    const resetExecTab = (tab: ExecResTabState) => {
        tab.errorMsg = '';
        tab.notice = '';
        tab.cancelled = false;
        tab.needApprovalSqls = [];
        tab.truncated = false;
        tab.rowLimit = 0;
        tab.exportSql = '';
    };

    const getNowDbInst = () => {
        return DbInst.getInst(dbCode);
    };

    /**
     * 组合「取消」：先请服务端中断该执行（至少不再往回读结果），再断本地 HTTP 收尾界面。
     *
     * 只 abort 前端请求是不够的：连接池会保留那条正在跑的语句，界面转圈结束了库里还在跑。
     * 服务端那一跳会尝试停掉本次执行上下文，但是否真停下来由数据库侧决定，
     * 所以这里不能说「已中断」，只告诉用户「已请求取消」。
     * 结果必须出声：只把遮罩收起而不告诉用户「到底取消了没有」，
     * 他会不知道那条语句是在库里继续跑还是已经停了（服务端可能已回「该执行已结束」）
     */
    const cancelExec = (execId: string, abort: () => void, terminate: () => void) => {
        // 一次取消动作只发一发：主线程卡顿时两次点击可能都落在重渲染之前，
        // 第二发到达时第一发早已结算注销，只能拿回「刚刚结束」——对已成功动作的纯浪费请求
        let fired = false;
        return () => {
            if (fired) {
                return;
            }
            fired = true;
            void dbApi.cancelSqlExec
                .request({ execId })
                .then(() => Msg.success('db.execCancelRequested'))
                // 失败不在这里另发一条：中心层已经把服务端的原话 toast 过了（如「该执行刚刚结束，无需取消」），
                // 再叠一条自己编的文案只会让用户看不出到底哪个是真结论
                .catch(() => undefined);
            abort();
            // 本地执行态同步收尾，不等请求 promise 结算：响应与 abort 无论谁赢，
            // 页签都必须立刻离开「执行中」，否则操作者既看不到取消结果也无法再次执行
            terminate();
        };
    };

    /**
     * 新建结果集tab并存入响应式数组。
     */
    const pushNewTab = (id: number): ExecResTabState => {
        const tab = new ExecResTab(id);
        state.execResTabs.push(toExecResTabState(tab));
        return state.execResTabs[state.execResTabs.length - 1];
    };

    /**
     * 获取/新建本次执行写入的结果页签并切为激活态；当前页签仍在执行时提示并返回 null。
     * runSql 与 runNonQuerySqls 共用，避免两处各自维护「新建/复用」判定后漂移。
     */
    const acquireExecTab = (newTab: boolean): { execRes: ExecResTabState; id: number } | null => {
        let execRes: ExecResTabState;
        let id: number;
        // 新 tab 执行，或当前没有任何结果页签时新建；否则复用当前激活页签
        if (newTab || state.execResTabs.length == 0) {
            id = state.execResTabs.length == 0 ? 1 : state.execResTabs[state.execResTabs.length - 1].id + 1;
            execRes = pushNewTab(id);
        } else {
            let idx = state.execResTabs.findIndex((x) => x.id == state.activeTab);
            if (idx < 0) {
                // activeTab 指向已不存在的页签（状态未同步）：回落到最后一个，避免 undefined 崩溃
                idx = state.execResTabs.length - 1;
            }
            execRes = state.execResTabs[idx];
            if (unref(execRes.loading)) {
                Msg.error('db.currentSqlTabIsRunning');
                return null;
            }
            id = execRes.id;
        }
        state.activeTab = id;
        return { execRes, id };
    };

    /**
     * 执行一批 SQL：
     * - 单条：非查询类先弹出备注输入，再在当前/新 tab 执行；
     * - 多条：按查询/非查询分类合并执行（见 runMultipleSqls）。
     *
     * @param sqls 待执行 SQL 列表
     * @param emptyMsg 列表为空时的提示（已解析的 i18n 文本）
     * @param newTab 是否在新 tab 执行
     */
    const runSqlList = async (sqls: string[], emptyMsg: string, newTab = false) => {
        if (!sqls?.length) {
            // 这里原先是 notBlank 抛错：整条调用链上没有捕获点，也没有全局处理器，
            // 编辑器为空时点「执行」就是彻底没反应，用户只会以为按钮坏了
            Msg.error(emptyMsg);
            return;
        }

        if (sqls.length == 1) {
            const oneSql = sqls[0];
            let execRemark = '';
            if (!getNowDbInst().isQuerySql(oneSql)) {
                // 确认框由编辑器提供（含「查看执行计划」）；取消返回 null → 中止本次执行
                const remark = await (askExecRemark?.(oneSql) ?? Promise.resolve(''));
                if (remark === null) return;
                execRemark = remark;
            }
            await runSql(oneSql, execRemark, newTab);
            return;
        }

        // 处理多条SQL - 合并相同类型的结果
        await runMultipleSqls(sqls, newTab);
    };

    /*
     * 执行sql：有选区则执行选区，否则执行光标所在的单条语句
     */
    const onRunSql = async (newTab = false) => {
        await runSqlList(getSql(), t('db.noSelectRunSqlMsg'), newTab);
    };

    /*
     * 执行编辑器内的全部 SQL：忽略选区与光标位置，拆分为多条后逐类执行
     */
    const onRunAllSql = async (newTab = false) => {
        await runSqlList(getAllSql(), t('db.noSqlToRunMsg'), newTab);
    };

    /**
     * 执行多条SQL：按原始顺序逐段执行
     *
     * 分段规则：连续的写语句合成一段（原子开关开启时整段一次请求、共用一个事务），
     * 查询语句各自成段。分段的目的是**不改变语句之间的先后语义**：
     * 旧实现把写语句全部提前、查询语句全部推后，于是「INSERT 后立刻 SELECT」
     * 看到的是插入前的数据、「UPDATE 后 SELECT」看到的是更新后的数据——
     * 语句顺序本身就是语义的一部分，重排等于执行了另一批语句。
     *
     * 原子批次语义保留在「连续写语句」这一段上：整段写语句仍是一次请求、一个事务，
     * 全成功才提交、任一条失败整批回滚。写与查询交错时无法再合成一个事务
     * （查询不参与事务、也不该被包进写事务），此时按段各自原子。
     */
    const runMultipleSqls = async (sqls: string[], newTab: boolean) => {
        const dbInst = getNowDbInst();

        // 按原始顺序切分执行段
        const segments: { sqls: string[]; isQuery: boolean }[] = [];
        for (const sql of sqls) {
            const isQuery = dbInst.isQuerySql(sql);
            const last = segments[segments.length - 1];
            if (last && !last.isQuery && !isQuery) {
                last.sqls.push(sql);
                continue;
            }
            segments.push({ sqls: [sql], isQuery });
        }

        // 非查询整批的执行备注确认必须先于清空旧结果：清空是不可逆的破坏性动作，而确认框可取消。
        // 一旦先清空再弹窗，用户点「取消」后上一批结果就永久消失且无从恢复。取消即整体中止——
        // 既不新建结果 tab，也不误跑同批的查询语句，旧结果原样留在界面上。
        const writeSqls = segments.filter((seg) => !seg.isQuery).flatMap((seg) => seg.sqls);
        let nonQueryRemark = '';
        if (writeSqls.length > 0 && askExecRemark) {
            const asked = await askExecRemark(writeSqls.join(';\n'));
            if (asked === null) {
                return;
            }
            nonQueryRemark = asked;
        }

        // 已确认真要执行，才用本轮结果替换旧结果集（多条合并执行需要一个干净的起点）
        state.execResTabs = [];

        // 按原始顺序逐段执行
        const batch: SqlRunBatchToken = { cancelled: false };
        let written = false;
        for (let segIndex = 0; segIndex < segments.length; segIndex++) {
            if (batch.cancelled) {
                break;
            }
            const seg = segments[segIndex];
            // 第一段可以复用当前页签；之后每段都另起页签，否则后一段会覆盖前一段的结果
            const useNewTab = newTab || segIndex > 0 || written;
            if (seg.isQuery) {
                await runSql(seg.sqls[0], '', useNewTab, batch);
            } else {
                await runNonQuerySqls(seg.sqls, useNewTab, nonQueryRemark, batch);
                written = true;
            }
        }
    };

    /**
     * 执行非查询类SQL并合并结果
     *
     * 执行备注确认由调用方 runMultipleSqls 在清空旧结果前统一完成（取消即整体中止），
     * 这里直接用传入的 remark 逐条/原子执行，不再重复弹窗
     */
    const runNonQuerySqls = async (sqls: string[], newTab: boolean, remark: string, batch?: SqlRunBatchToken) => {
        const execTab = acquireExecTab(newTab);
        if (!execTab) return;
        const { execRes, id } = execTab;
        const startTime = new Date().getTime();
        const gen = beginRun(id);
        // loading 用自有可写 ref（见 runSql 同处注释）；reactive 代理会把字段写穿到 ref.value
        const loadingRef = ref(false);
        execRes.loading = asReactiveValue(loadingRef);
        // 批量取消标记：取消后逐条循环必须停发新语句
        let batchCancelled = false;
        // 取消收尾：同步让页签离开「执行中」并把代号加一，使旧请求的迟到结算不能再写页签
        const terminate = () => {
            batchCancelled = true;
            if (batch) {
                batch.cancelled = true;
            }
            loadingRef.value = false;
            execRes.cancelled = true;
            execRes.abortFn = undefined;
            runGens.set(id, gen + 1);
        };

        try {
            resetExecTab(execRes);
            execRes.sql = sqls.join('\n\n---\n\n'); // 显示所有SQL

            // 执行所有非查询SQL
            const results: Record<string, unknown>[] = [];
            const needApprovalSqls: string[] = [];

            // 原子批次：整批语句一次请求发出，由后端在同一事务里逐条执行、失败整批回滚。
            // 不能沿用下面的逐条请求：那等于 N 个独立事务，开关只体现在界面上，
            // 失败时前面的语句早已各自提交，界面却仍按「整批原子」显示 —— 属于假承诺
            if (atomic()) {
                const { data, execute, abort, execId } = getNowDbInst().execSql(dbName, sqls.join(';\n'), remark, { ask: false, atomic: true });
                execRes.abortFn = cancelExec(execId, abort, terminate);
                loadingRef.value = true;
                await execute();
                for (const item of (data.value as SqlExecRes[]) ?? []) {
                    if (item.needApproval && item.sql) {
                        needApprovalSqls.push(item.sql);
                    }
                    results.push({
                        sql: item.sql,
                        rowsAffected: item.res?.[0]?.rowsAffected,
                        error: item.errorMsg || '-',
                        notices: noticeTexts(item.notices),
                    });
                }
            } else {
                // 逐条请求也全程暴露取消入口：取消会中断当前语句并停发后续语句，
                // 否则长批量期间页签既无进度也无退出，「执行中」检查也不会拦同页签重跑
                loadingRef.value = true;
                for (const sql of sqls) {
                    if (batchCancelled) {
                        break;
                    }
                    try {
                        // 批量选区不逐条追问提醒：ask=false，命中的提醒随结果回显在「策略提醒」列。
                        // 这里不能改成 ask=true：批量本身就是一条一条发请求，逐条弹窗会让人没法干活
                        const { data, execute, abort, execId } = getNowDbInst().execSql(dbName, sql, remark, { ask: false });
                        execRes.abortFn = cancelExec(execId, abort, terminate);
                        await execute();
                        const result = (data.value as SqlExecRes[])[0];
                        if (result.needApproval && result.sql) {
                            needApprovalSqls.push(result.sql);
                        }
                        results.push({
                            sql: result.sql,
                            rowsAffected: result.res?.[0]?.rowsAffected,
                            error: result.errorMsg || '-',
                            notices: noticeTexts(result.notices),
                        });
                    } catch (error: unknown) {
                        if (batchCancelled) {
                            break;
                        }
                        results.push({
                            sql: sql,
                            error: error instanceof Error ? error.message : String(error),
                            notices: '',
                        });
                    }
                }
            }

            if (batchCancelled) {
                return;
            }

            // 设置表格列：提醒列只在真有提醒时出现（与单条路径一致），否则整列空值看着像缺数据
            const cols: TableColumnDef[] = [
                { columnName: 'SQL', key: 'sql', columnType: 'string', show: true },
                { columnName: 'RowsAffected', key: 'rowsAffected', columnType: 'number', show: true },
                { columnName: t('common.error'), key: 'error', columnType: 'string', show: true },
            ];
            if (results.some((r) => r.notices)) {
                cols.push({ columnName: t('db.policyNotices'), key: 'notices', columnType: 'string', show: true });
            }
            execRes.tableColumn = cols;
            execRes.data = results;
            execRes.needApprovalSqls = needApprovalSqls;
            // 批量（含原子）检测到需审批语句：合并成一张工单（同一次请求里已收集全部），审批通过后整单一起回放
            if (needApprovalSqls.length) {
                onNeedApproval?.(needApprovalSqls.join(';\n'));
            }
            cancelUpdateFields(execRes);
            // 批量执行含 DDL：失效补全元数据缓存，反映最新表/字段/注释
            if (sqls.some(isDdlSql)) {
                getNowDbInst().invalidateSchemaCache(dbName);
            }
        } catch (e: unknown) {
            if (!isCurrentRun(id, gen)) {
                return;
            }
            execRes.data = [];
            execRes.tableColumn = [];
            execRes.table = '';
            if (isAbortError(e) || batchCancelled) {
                // 操作者点了取消（请求被中断）：不是失败，置为已取消，让结果区如实显示状态
                execRes.cancelled = true;
            } else {
                execRes.errorMsg = errorText(e);
            }
            return;
        } finally {
            if (isCurrentRun(id, gen)) {
                loadingRef.value = false;
                execRes.execTime = new Date().getTime() - startTime;
                // 执行结束（无论成功/失败/取消）都清空取消函数：遮罩已收起，按钮不再可见，
                // 但引用残留会让下次打开同一 tab 时 v-if="abortFn" 误判为仍可取消
                execRes.abortFn = undefined;
            }
        }

        execRes.table = '';
    };

    /**
     * 执行单条sql
     *
     * @param sql 单条sql
     * @param remark 执行备注
     * @param newTab 是否新建tab
     */
    const runSql = async (sql: string, remark = '', newTab = false, batch?: SqlRunBatchToken) => {
        const execTab = acquireExecTab(newTab);
        if (!execTab) return;
        const { execRes, id } = execTab;
        const startTime = new Date().getTime();
        const gen = beginRun(id);
        /**
         * loading 用自有可写 ref，而不是把 vueuse 的 isFetching 原样存进页签：
         * isFetching 是 shallowReadonly 包装的只读 ref，存进 reactive 页签后，
         * 任何「收尾写回布尔值」的赋值都会命中 Vue set 的 readonly 分支被静默吞掉（仅 dev 告警），
         * 页签会永久卡在「执行中」——取消后既看不到结果也无法再次执行。
         * 自有 ref 的值完全由本运行器驱动：发起前置 true，结算/取消收尾置 false
         */
        const loadingRef = ref(false);
        // 同上：交给 reactive 代理里的值类型字段，跨型只走 asReactiveValue
        execRes.loading = asReactiveValue(loadingRef);
        // 取消收尾：同步让页签离开「执行中」并把代号加一，使旧请求的迟到结算不能抹掉新一轮运行的状态
        const terminate = () => {
            if (batch) {
                batch.cancelled = true;
            }
            loadingRef.value = false;
            execRes.cancelled = true;
            execRes.abortFn = undefined;
            runGens.set(id, gen + 1);
        };
        try {
            resetExecTab(execRes);
            execRes.sql = '';

            // 一次执行请求的封装：asked=true 才能弹确认（单条场景），acknowledged 只在操作者选过「直接执行」后带上
            const runOnce = async (acknowledged: boolean) => {
                const { data, execute, abort, execId } = getNowDbInst().execSql(dbName, sql, remark, { ask: true, acknowledged });
                execRes.abortFn = cancelExec(execId, abort, terminate);
                loadingRef.value = true;
                await execute();
                return (data.value as SqlExecRes[])[0];
            };

            // 命中提醒后的三态确认：选「直接执行」就带确认重试一次；选「提交工单审批」则语句保持未执行，
            // 并把该语句交给结果区现成的提单入口；关掉弹窗只是暂缓，不给提单按钮
            const askWarnAck = async (res: SqlExecRes, retry: (acknowledged: boolean) => Promise<SqlExecRes>): Promise<SqlExecRes> => {
                const message = res.errorMsg || t('flow.warnAckTitle');
                const choice = await confirmWarnAck(message);
                // 弹窗打开期间可能已发生取消（terminate 已把代号加一并收尾页签）：
                // 此后无论选哪项都不得再写页签或重发语句，否则语句被真正执行、
                // 已收尾的页签被翻回「执行中」永久卡死（迟到结算全被代号守卫丢弃，无人再收尾）。
                // 模态遮挡下取消按钮点不到，但收尾正确性不能依赖这个外部前提
                if (!isCurrentRun(id, gen)) {
                    throw { msg: 'cancelled' };
                }
                if (choice === 'run') {
                    return await retry(true);
                }
                // needApprovalSqls 是提单按钮的唯一出现条件，改它必须先于任何提示分支
                execRes.needApprovalSqls = choice === 'ticket' ? [sql] : [];
                if (choice === 'ticket') {
                    onNeedApproval?.(sql);
                }
                // 语句没执行，必须把提示留在结果区：静默吞掉会让人以为已经跑过了
                throw { msg: message, warnAck: true };
            };

            let colAndData = await runOnce(false);
            if (colAndData.warnAck) {
                // 命中「仅提醒」：此刻语句还没执行，这是唯一能改走审批的时机
                colAndData = await askWarnAck(colAndData, runOnce);
            }
            // 取消在 await 期间发生时，后续写入全部作废：terminate 已把页签收尾，
            // 这里再写会把「已取消」覆盖成半截成功态
            if (!isCurrentRun(id, gen)) {
                return;
            }
            // 单条路径此前会丢掉策略结论：批量路径有提醒列而单条没有，
            // 「仅提醒」级别在最常用的单条执行场景下等于没有出口
            execRes.needApprovalSqls = colAndData.needApproval ? [sql] : [];
            // 单条命中需审批：自动打开预填好的提单抽屉（不再只靠结果区的按钮）
            if (colAndData.needApproval) {
                onNeedApproval?.(sql);
            }
            // 截断事实与源语句一起记下：没有它们，界面无法告知「这只是前 N 行」也发不出全量导出
            execRes.truncated = !!colAndData.truncated;
            execRes.rowLimit = colAndData.rowLimit ?? 0;
            execRes.exportSql = sql;
            if (colAndData.errorMsg) {
                throw { msg: colAndData.errorMsg };
            }

            if (colAndData.res?.length == 0) {
                state.tableDataEmptyText = t('common.empty');
            }

            // 要实时响应，故需要用索引改变数据才生效
            const noticeText = noticeTexts(colAndData.notices);
            const rows = (colAndData.res ?? []).map((row: Record<string, unknown>) => ({ ...row, policyNotice: noticeText }));
            execRes.data = rows.length > 0 || !noticeText ? rows : [{ policyNotice: noticeText }];
            // 兼容表格字段配置
            execRes.tableColumn = (colAndData.columns ?? []).map((x: SqlExecResColumn) => {
                return {
                    columnName: x.name,
                    key: x.key,
                    columnType: x.type,
                    masked: x.masked,
                    show: true,
                };
            });
            // 提醒列只在真有提醒时出现：查询结果的列由语句自身决定，凭空挂一列恒空会被误读成表字段
            if (noticeText) {
                execRes.tableColumn.push({ columnName: t('db.policyNotices'), key: 'policyNotice', columnType: 'string', show: true });
            }
            cancelUpdateFields(execRes);
            // 执行了 DDL：失效补全元数据缓存，使表名/字段/注释联想反映最新结构
            if (isDdlSql(sql)) {
                getNowDbInst().invalidateSchemaCache(dbName);
            }
        } catch (e: unknown) {
            if (!isCurrentRun(id, gen)) {
                return;
            }
            execRes.data = [];
            execRes.tableColumn = [];
            execRes.table = '';
            const err = e && typeof e === 'object' ? (e as Record<string, unknown>) : {};
            // 要实时响应，故需要用索引改变数据才生效
            if (isAbortError(e)) {
                // 操作者点了取消（请求被中断）：不是失败也不产出结果，
                // 落到取消分支如实显示，而不是空的 errorMsg 被当成执行成功
                execRes.cancelled = true;
            } else if (err.warnAck) {
                // 「仅提醒」命中而未执行：走提醒语义，不能渲染成红色的执行失败
                execRes.notice = err.msg as string;
            } else {
                execRes.errorMsg = errorText(e);
            }
            return;
        } finally {
            if (isCurrentRun(id, gen)) {
                loadingRef.value = false;
                execRes.sql = sql;
                execRes.execTime = new Date().getTime() - startTime;
                // 执行结束（无论成功/失败/取消）都清空取消函数，避免残留引用导致重复取消
                execRes.abortFn = undefined;
            }
        }

        // 即只有以该字符串开头的sql才可修改表数据内容
        if (sql.startsWith('SELECT *') || sql.startsWith('select *') || sql.startsWith('SELECT\n  *')) {
            const tableName = sql.split(/from/i)[1];
            if (tableName) {
                const tn = tableName.trim().split(' ')[0].split('\n')[0];
                // 去除表名前后的字符`或者"
                execRes.table = tn.replace(/`/g, '').replace(/"/g, '');
            } else {
                execRes.table = '';
            }
        } else {
            execRes.table = '';
        }
    };

    /**
     * 获取sql，如果有鼠标选中，则返回选中内容，否则返回当前光标附近的sql
     */
    const getSql = (): string[] => extractSelectedSql(options.monacoEditor, getNowDbInst().getDialect());

    const getAllSql = (): string[] => extractAllSql(options.monacoEditor, getNowDbInst().getDialect());

    const { changeUpdatedField, onDeleteData, submitUpdateFields, cancelUpdateFields, onRemoveTab, activeTab } = createSqlExecTabOps(
        state,
        dbName,
        getNowDbInst
    );

    return {
        getNowDbInst,
        pushNewTab,
        onRunSql,
        onRunAllSql,
        runSql,
        runMultipleSqls,
        getSql,
        getAllSql,
        changeUpdatedField,
        onDeleteData,
        submitUpdateFields,
        cancelUpdateFields,
        onRemoveTab,
        activeTab,
    };
}
