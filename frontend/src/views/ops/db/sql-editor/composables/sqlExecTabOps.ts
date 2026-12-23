import type { DbInst } from '../../db';
import type { ExecResTabLike } from './sqlExecTab';

interface ExecTabItem extends ExecResTabLike {
    abortFn?: () => void;
}

interface SqlExecTabOpsState {
    activeTab: number;
    execResTabs: ExecTabItem[];
}

/** 结果页签的本地数据维护与选中/关闭切换 */
export function createSqlExecTabOps(state: SqlExecTabOpsState, dbName: string, getNowDbInst: () => DbInst) {
    const changeUpdatedField = (hasUpdatedFields: boolean, dt: ExecResTabLike) => {
        // 存在待提交的单元格变更时，该结果页签才显示提交和取消按钮
        dt.hasUpdatedFields = hasUpdatedFields;
    };

    /**
     * 数据删除事件：真实 DELETE 已由数据网格按全主键列生成并执行，
     * 此处仅把被删行从当前结果页签的本地数据里剔除。
     * 必须按【全部主键列】联合匹配——只按首列会在联合主键下误删共享首列值的其它显示行；
     * 无主键无法可靠定位单行，跳过本地剔除（不兜底首列），交由刷新兜底。
     */
    const onDeleteData = async (deleteDatas: Record<string, unknown>[], dt: ExecResTabLike) => {
        const dbInst = getNowDbInst();
        // 元数据请求失败由请求层 toast；跳过本地剔除（刷新兜底），避免模板事件未处理 rejection
        const keyColumns = await dbInst.loadPrimaryKeys(dbName, dt.table).catch(() => []);
        if (keyColumns.length === 0) {
            return;
        }
        const keyNames = keyColumns.map((c) => c.columnName);
        const rowKey = (row: Record<string, unknown>) => keyNames.map((k) => String(row[k])).join('\u0000');
        const deletedKeys = new Set(deleteDatas.map(rowKey));
        dt.data = dt.data.filter((d: Record<string, unknown>) => !deletedKeys.has(rowKey(d)));
    };

    const submitUpdateFields = (dt: ExecResTabLike) => {
        dt?.dbTableRef?.submitUpdateFields();
    };

    const cancelUpdateFields = (dt: ExecResTabLike) => {
        dt?.dbTableRef?.cancelUpdateFields();
    };

    const onRemoveTab = (targetId: number) => {
        const tabs = state.execResTabs;
        const index = tabs.findIndex((tab) => tab.id === targetId);
        if (index < 0) {
            return;
        }
        // 关闭运行中的结果页签必须先取消：否则语句继续在库里跑，
        // 页签却已经没了——用户既看不到结果也不知道它还在执行，
        // 下次再执行同一批语句时还可能与上一次的残留事务撞上。
        tabs[index].abortFn?.();
        const nextTab = tabs[index + 1] || tabs[index - 1];
        tabs.splice(index, 1);
        state.activeTab = nextTab ? nextTab.id : 0;
    };

    /**
     * 页签切换回调：把「当前激活页签」同步成用户点中的那个（tab-change 带来新页签 name，即 tab id）。
     *
     * 不同步的话，state.activeTab 会停在「上一次运行写入的页签」上——用户在结果-1 里执行，结果却被
     * 写进结果-2。找页签一律按 id（不能用 activeTab-1 当下标：删过页签后 id 与下标不再对齐）。
     */
    const activeTab = (name?: string | number) => {
        if (name !== undefined && name !== '') {
            state.activeTab = Number(name);
        }
        const resTab = state.execResTabs.find((x) => x.id === state.activeTab);
        resTab?.dbTableRef?.active();
    };

    return { changeUpdatedField, onDeleteData, submitUpdateFields, cancelUpdateFields, onRemoveTab, activeTab };
}
