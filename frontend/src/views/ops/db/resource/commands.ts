/**
 * DB 资源树 - 命令与菜单注册
 */
import { registerCommand, registerMenu, registerNodeAction, type TreeCommandCtx } from '@/views/ops/resource';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { dbApi } from '../api';
import type { Db, DbNodeParams, DbTableNodeParams } from '../types';
import { buildTablePage } from './contributors';
import { openDbManage, openDbRecordEdit, openSchemaDiff, openSqlExecLog, type DbRecordOpParams } from './dbManage';
import {
    DbInstKind,
    DbDbsKind,
    DbKind,
    DbSchemaKind,
    DbTableMenuKind,
    DbSqlMenuKind,
    DbObjectMenuKind,
    DbTableKind,
    DbSqlKind,
    DbObjectKind,
    DbTableLoadMoreKind,
    ObjectKind,
    dbNodeParams,
    dbTableNodeParams,
    dbObjectNodeParams,
    getDbOpTabCompInst,
    toTableCallbackData,
} from './helpers';

const CmdRefresh = 'db.node.refresh';

/**
 * 叶子节点的更强不变式：这些命令经 registerMenu 只挂在对应 kind 上，
 * 而该 kind 的 params 由 contributors.ts 生产时必然带上相应字段。
 * 在此显式声明，避免调用点出现 `!` 或 `?? ''` 之类的兜底掩盖问题。
 */
type TableLeafParams = DbTableNodeParams & { tableName: string };
/** 库记录节点（DbDbsKind）的 params：contributors.ts 把 Db 记录字段整体摊进节点 params */
type DbRecordParams = DbNodeParams & Pick<Db, 'authCertName' | 'getDatabaseMode' | 'database' | 'remark'>;
type SqlLeafParams = DbNodeParams & { sqlName: string };

// ---------------------------------- 命令注册 ----------------------------------

// 刷新：与活动会话同样属库/节点级动作，复用已有工作区即可——为拿一个组件实例而新建 tab，
// 会让 pg 在库节点上点刷新时凭空多出一个 tab（其 state.db 也不含 schema，反而失效不到真正在用的元数据缓存）
registerCommand({
    id: CmdRefresh,
    txt: 'common.refresh',
    icon: 'RefreshRight',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key, true))?.reloadNode(ctx.node.key),
});

// 新建查询控制台：库（及带 schema 层的方言的 schema 分支）级直达入口。
// 此前唯一入口在工作区页签条的 #extra，而页签全关时那条不渲染 —— 想直接开一个 SQL 控制台
// 必须先随便点一张表（多一个无关页签）。复用已有工作区（reuseDbWorkspace），避免凭空多开一个 tab。
registerCommand({
    id: 'db.query.new',
    txt: 'db.newQuery',
    icon: 'Plus',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams(ctx.node);
        const workspace = await getDbOpTabCompInst(params, ctx.node.key, true);
        workspace?.addQueryTab({ code: params.dbCode, dbCode: params.dbCode, instCode: params.instCode, dbs: params.dbs, nodeKey: ctx.node.key }, params.db);
    },
});

registerCommand({
    id: 'db.table.create',
    txt: 'db.createTable',
    icon: 'Plus',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onEditTable(toTableCallbackData(ctx.node)),
});

registerCommand({
    id: 'db.table.op',
    txt: 'db.tableOp',
    icon: 'Setting',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams(ctx.node);
        (await getDbOpTabCompInst(params, ctx.node.key))?.addTablesOpTab({
            code: params.dbCode,
            dbCode: params.dbCode,
            instCode: params.instCode,
            db: params.db,
            type: params.type,
            nodeKey: ctx.node.key,
        });
    },
});

registerCommand({
    id: 'db.table.copy',
    txt: 'db.copyTable',
    icon: 'copyDocument',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onCopyTable(toTableCallbackData(ctx.node)),
});

registerCommand({
    id: 'db.table.rename',
    txt: 'db.renameTable',
    icon: 'edit',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onRenameTable(toTableCallbackData(ctx.node)),
});

registerCommand({
    id: 'db.table.edit',
    txt: 'db.editTable',
    icon: 'edit',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onEditTable(toTableCallbackData(ctx.node)),
});

registerCommand({
    id: 'db.table.delete',
    txt: 'db.delTable',
    icon: 'Delete',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onDeleteTable(toTableCallbackData(ctx.node)),
});

registerCommand({
    id: 'db.table.ddl',
    txt: 'DDL',
    icon: 'Document',
    handler: async (ctx: TreeCommandCtx) => (await getDbOpTabCompInst(dbNodeParams(ctx.node), ctx.node.key))?.onGenDdl(toTableCallbackData(ctx.node)),
});

// 表节点单击：打开表数据 tab
registerCommand({
    id: 'db.table.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbTableNodeParams<TableLeafParams>(ctx.node);
        (await getDbOpTabCompInst(params, ctx.node.key))?.loadTableData(
            { code: params.dbCode, dbCode: params.dbCode, instCode: params.instCode, nodeKey: ctx.node.key },
            params.db,
            params.tableName,
            false,
            ctx.node.labelRemark
        );
    },
});

// sql 模板节点单击：打开查询 tab
registerCommand({
    id: 'db.sql.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams<SqlLeafParams>(ctx.node);
        (await getDbOpTabCompInst(params, ctx.node.key))?.addQueryTab({ code: params.dbCode, dbCode: params.dbCode, instCode: params.instCode, nodeKey: ctx.node.key, dbs: params.dbs }, params.db, params.sqlName);
    },
});

registerCommand({
    id: 'db.sql.delete',
    txt: 'common.delete',
    icon: 'delete',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams<SqlLeafParams>(ctx.node);
        (await getDbOpTabCompInst(params, ctx.node.key))?.deleteSql(params.dbCode, params.db, params.sqlName);
    },
});

// 扩展对象：查看 DDL（右键菜单项，复用表 DDL 对话框，经后端 MetaNavigator.NodeDDL）
registerCommand({
    id: 'db.object.ddl',
    txt: 'DDL',
    icon: 'Document',
    handler: async (ctx: TreeCommandCtx) => {
        const o = dbObjectNodeParams(ctx.node);
        (await getDbOpTabCompInst(o, ctx.node.key))?.onGenObjectDdl({ dbCode: o.dbCode, db: o.db, type: o.type, schema: o.schema, kind: o.objKind, name: o.objName });
    },
});

// 视图：可查询，单击像表一样浏览其结果数据（默认看数据，DDL 走右键菜单）
// 视图一般不可更新（尤其含 JOIN/聚合），故以只读网格打开，禁用编辑/新增/删除，避免生成不可执行的 UPDATE/DELETE
registerCommand({
    id: 'db.object.data',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const o = dbObjectNodeParams(ctx.node);
        (await getDbOpTabCompInst(o, ctx.node.key))?.loadTableData({ code: o.dbCode, dbCode: o.dbCode, instCode: o.instCode, nodeKey: ctx.node.key }, o.db, o.objName, true, ctx.node.labelRemark);
    },
});

// 表名搜索结果「加载更多」：取下一页并增量追加到结果容器尾部，同时替换掉自身占位行（不重建已有子级）
// in-flight 锁防同一页并发双击重复追加（锁粒度含 loaded：不同页互不阻塞，刷新后新页续载不被旧页飞行请求误挡）；
// 发起前记录结果节点 loadSeq，回来后若已变（期间被刷新/折叠释放）则丢弃，避免把旧过滤词/旧页的数据追加进已重置的结果集
const loadingResults = new Set<string>();
registerCommand({
    id: 'db.table.loadMore',
    txt: 'db.loadMoreTables',
    handler: async (ctx: TreeCommandCtx) => {
        const resultsKey = ctx.node.params.resultsKey as string;
        if (!resultsKey) {
            return;
        }
        const resultsNode = ctx.tree.getNode(resultsKey);
        if (!resultsNode) {
            return;
        }
        const like = (ctx.node.params.like as string | undefined) ?? '';
        const loaded = (ctx.node.params.loaded as number | undefined) ?? 0;
        // 锁键含 loaded：同页(快速连点)互斥去重，异页(刷新后新续载)互不阻塞；数据正确性仍由下方 loadSeq 比对兑底
        const lockKey = `${resultsKey}:${loaded}`;
        if (loadingResults.has(lockKey)) {
            return;
        }
        const seq = resultsNode.loadSeq ?? 0;
        loadingResults.add(lockKey);
        try {
            const nodes = await buildTablePage(resultsNode, like, loaded);
            if ((ctx.tree.getNode(resultsKey)?.loadSeq ?? 0) !== seq) {
                return;
            }
            ctx.tree.appendChildren(resultsKey, nodes, { replaceKey: ctx.node.key });
        } finally {
            loadingResults.delete(lockKey);
        }
    },
});

// 序列：无行数据可浏览，单击查看其定义属性面板（数据类型/起始/步长/范围/缓存/当前值/循环），DDL 走右键
registerCommand({
    id: 'db.object.props',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const o = dbObjectNodeParams(ctx.node);
        (await getDbOpTabCompInst(o, ctx.node.key))?.onShowObjectProps({
            dbCode: o.dbCode,
            db: o.db,
            type: o.type,
            schema: o.schema,
            kind: o.objKind,
            name: o.objName,
            attrs: o.objAttrs ?? {},
        });
    },
});

// ---------------------------------- 菜单挂载 ----------------------------------
// 库节点：活动会话（看这个实例上谁在跑什么、停掉指定会话）
// 会话属库级视图，而 pg 等带 schema 层的方言的工作区 tab 按 `库/schema` 分支建立，
// 故这里复用该库已有的工作区，否则会在已有 tab 旁边凭空多出一个只含会话的 tab（mysql 无此问题）
registerCommand({
    id: 'db.session.list',
    txt: 'db.sessionList',
    icon: 'Odometer',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams(ctx.node);
        (await getDbOpTabCompInst(params, ctx.node.key, true))?.openSessionTab({ code: params.dbCode, dbCode: params.dbCode, instCode: params.instCode, nodeKey: ctx.node.key }, params.db);
    },
});

// 刷新固定首位用显式 order 0，不靠「未声明则回落全局注册序号」：那个序号取决于哪个模块先被
// import，任何资源模块调整注册顺序都会把这里挤下首行，而「刷新在业务动作之前」是本模块的定调
// 库记录（实例下的数据库）配置：统一资源列表只管到实例（t_resource），库是 t_db 子资源，
// 其增删改在树侧与列表行内共用 dbManage.ts 的同一实现（一个动作只写一次）
registerCommand({
    id: 'db.manage',
    txt: 'db.dbManage',
    icon: 'Coin',
    handler: (ctx: TreeCommandCtx) => {
        const params = dbNodeParams(ctx.node);
        openDbManage(params.instCode, ctx.node.label);
    },
});

registerCommand({
    id: 'db.record.edit',
    txt: 'common.edit',
    icon: 'Edit',
    handler: (ctx: TreeCommandCtx) => {
        const params = dbNodeParams<DbRecordParams>(ctx.node);
        openDbRecordEdit(params.instCode, {
            code: params.dbCode,
            name: params.name ?? params.dbCode,
            authCertName: params.authCertName,
            getDatabaseMode: params.getDatabaseMode,
            database: params.database,
            remark: params.remark,
        });
    },
});

registerCommand({
    id: 'db.record.delete',
    txt: 'common.delete',
    icon: 'Delete',
    handler: async (ctx: TreeCommandCtx) => {
        const params = dbNodeParams(ctx.node);
        if (!(await useI18nDeleteConfirm(params.name))) {
            return;
        }
        await dbApi.deleteDb.request({ dbCode: params.dbCode });
        Msg.deleteSuccess();
        // 库记录是实例节点的直接子级：不刷新就会在树上留着一条已删的库（点进去才报错）
        ctx.tree.refresh(params.instCode);
    },
});

/**
 * 库记录节点 → 浮层入参：树侧与列表行内共用 dbManage 的同一实现，
 * 字段从节点 params 取（contributors.ts 把 Db 记录字段整体摊进了 params）。
 */
const dbRecordParams = (node: TreeCommandCtx['node']): DbRecordOpParams => {
    const p = dbNodeParams<DbRecordParams>(node);
    return {
        dbCode: p.dbCode,
        name: p.name ?? p.dbCode,
        getDatabaseMode: p.getDatabaseMode,
        database: p.database,
        authCertName: p.authCertName,
    };
};

// SQL 执行记录：旧「数据库列表页」行内按钮的下线遗留——页面与 t_db_sql_exec 数据都在，
// 只是没人引用了。审计视图属于库记录级，因此挂回库记录节点。
registerCommand({
    id: 'db.record.sqlLog',
    txt: 'db.sqlRecord',
    icon: 'Tickets',
    handler: (ctx: TreeCommandCtx) => openSqlExecLog(dbRecordParams(ctx.node)),
});

// 库表结构对比：同上，源库是当前库记录，目标库在面板里选
registerCommand({
    id: 'db.record.schemaDiff',
    txt: 'db.schemaDiff',
    icon: 'DataAnalysis',
    handler: (ctx: TreeCommandCtx) => openSchemaDiff(dbRecordParams(ctx.node)),
});

registerMenu({ command: CmdRefresh, kinds: [DbKind, DbSchemaKind, DbTableMenuKind], order: 0 });
// 新建查询挂「已确定单一库/schema 上下文」的全部容器节点：库、schema，以及它们展开出的表 /
// 扩展对象（视图、序列…）/ SQL 三个分组节点。分组节点的 params 由 buildMenuChildren 从上层整体
// 继承（含 dbs/schema），命令入参与库节点一致。不挂实例（DbInstKind）与库列表（DbDbsKind）：
// 那里库还没选定，开了控制台也不知道连哪个库。
//
// 同一份 kinds 开两个面：菜单（右键 / hover 「…」）与常驻（资源空态按钮）。只挂菜单的话，
// 「不先打开某张表就想写 SQL」必须靠一个看不出来的手势；只挂常驻则菜单里反而缺项。
// 共用一个数组也是为了两处永不分叉。
//
// 菜单排序：刷新 order 0 恒在首，本项 order 1 是第一个业务动作
const queryNewKinds = [DbKind, DbSchemaKind, DbTableMenuKind, DbObjectMenuKind, DbSqlMenuKind];
registerMenu({ command: 'db.query.new', kinds: queryNewKinds, order: 1 });
registerNodeAction({ command: 'db.query.new', kinds: queryNewKinds });

// 权限声明与后端接口的 RequiredPermissionCode 同源（server/internal/db/api）：
//   - 表结构变更（新建/复制/重命名/编辑/删除表）最终都执行 DDL SQL → db:sqlscript:run
//     （copy-table、ddl-precheck 等接口即用此码）；
//   - 活动会话列表 → db:session:list（sessions / slow-queries / accounts 等接口用此码）。
// 只读入口（查看 DDL、打开查询控制台、SQL 模板删除等无显式权限码的接口）不加声明，
// 避免把「能看」误收窄成「能改」。
registerMenu({ command: 'db.session.list', kinds: [DbKind], order: 9, permission: 'db:session:list' });
registerMenu({ command: 'db.table.create', kinds: [DbTableMenuKind], order: 2, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.table.op', kinds: [DbTableMenuKind], order: 3 });

registerMenu({ command: 'db.table.copy', kinds: [DbTableKind], order: 1, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.table.rename', kinds: [DbTableKind], order: 2, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.table.edit', kinds: [DbTableKind], order: 3, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.table.delete', kinds: [DbTableKind], order: 4, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.table.ddl', kinds: [DbTableKind], order: 5 });
registerMenu({ command: 'db.table.open', kinds: [DbTableKind], trigger: 'click' });

registerMenu({ command: 'db.sql.open', kinds: [DbSqlKind], trigger: 'click' });
registerMenu({ command: 'db.sql.delete', kinds: [DbSqlKind] });
// 扩展对象：视图单击看数据、序列单击看属性；DDL 统一走右键菜单
registerMenu({ command: 'db.object.data', kinds: [DbObjectKind], trigger: 'click', when: ({ node }) => node.params.objKind === ObjectKind.View });
registerMenu({ command: 'db.object.props', kinds: [DbObjectKind], trigger: 'click', when: ({ node }) => node.params.objKind === ObjectKind.Sequence });
registerMenu({ command: 'db.object.ddl', kinds: [DbObjectKind] });
// 表搜索结果「加载更多」伪节点：单击续载
registerMenu({ command: 'db.table.loadMore', kinds: [DbTableLoadMoreKind], trigger: 'click' });

// 实例节点：库管理（新增/编辑/删除库记录的统一入口）；库记录节点：单条编辑与删除
registerMenu({ command: 'db.manage', kinds: [DbInstKind], order: 1, permission: 'db:save' });
registerMenu({ command: 'db.record.edit', kinds: [DbDbsKind], order: 1, permission: 'db:save' });
registerMenu({ command: 'db.record.delete', kinds: [DbDbsKind], order: 2, permission: 'db:save' });
// 审计与比对视图：不改变数据，但后端列表接口与执行 SQL 同权限码（/dbs/sql-execs → db:sqlscript:run）
registerMenu({ command: 'db.record.sqlLog', kinds: [DbDbsKind], order: 3, permission: 'db:sqlscript:run' });
registerMenu({ command: 'db.record.schemaDiff', kinds: [DbDbsKind], order: 4, permission: 'db:sqlscript:run' });
