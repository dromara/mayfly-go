/**
 * DB 资源树 - 贡献者注册
 */
import { defineAsyncComponent } from 'vue';
import { ResourceTypeEnum, TagResourceTypeEnum } from '@/common/commonEnum';
import { formatByteSize } from '@/common/utils/format';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { registerContributor, type TreeNode, type TreeNodeData } from '@/views/ops/resource';
import { registerRefLeaf } from '@/views/ops/resource';
import { dbApi } from '../api';
import { DbInst } from '../db';
import type { Db, DbTableInfo, DbSql, DbNamesParam, DbMetadataObject } from '../types';
import {
    DbInstKind,
    DbDbsKind,
    DbKind,
    DbSchemaKind,
    DbTableMenuKind,
    DbSqlMenuKind,
    DbTableKind,
    DbSqlKind,
    DbObjectMenuKind,
    DbObjectKind,
    DbTableSearchKind,
    DbTableResultsKind,
    DbTableLoadMoreKind,
    DbTableEmptyKind,
    DB_TABLE_SEARCH_THRESHOLD,
    DB_TABLE_PAGE_SIZE,
    tableResultsKey,
    DB_OBJECT_KINDS,
    ObjectIcon,
    DbIcon,
    SchemaIcon,
    TableIcon,
    SqlIcon,
    dbNodeParams,
    buildDbNodeKey,
    buildDbResourceNodeKey,
} from './helpers';
import { getDbCapabilities } from './composables/useCapabilities';

const NodeDbInst = defineAsyncComponent(() => import('./NodeDbInst.vue'));
const NodeDb = defineAsyncComponent(() => import('./NodeDb.vue'));
const NodeDbTable = defineAsyncComponent(() => import('./NodeDbTable.vue'));
const NodeDbTableSearch = defineAsyncComponent(() => import('./NodeDbTableSearch.vue'));

// 数据库实例节点（统一资源模型：身份为 t_resource.code，实例方言取 variant）
registerContributor({
    kind: DbInstKind,
    resourceType: ResourceTypeEnum.Db.value,
    hasChildren: true,
    renderer: NodeDbInst,
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Db.value, tagPath ?? '');
        return list.map((x: ResourceVO): TreeNodeData => ({
                key: `${x.code}`,
                kind: DbInstKind,
                label: x.name,
                params: {
                    ...x,
                    code: x.code,
                    instCode: x.code,
                    name: x.name,
                    type: x.variant,
                    variant: x.variant,
                    host: x.host,
                    port: x.port,
                    remark: x.remark,
                    status: x.status,
                    authCerts: x.authCerts,
                    extra: x.extra,
                    tagPath: tagPath ?? '',
                },
            }));
    },
    loadChildren: async (node) => {
        const params = node.params;
        const tagPath = params.tagPath as string;
        const authCerts = {} as Record<string, Record<string, unknown>>;
        for (const authCert of (params.authCerts as Record<string, unknown>[]) ?? []) {
            authCerts[authCert.name as string] = authCert;
        }
        const dbInfoRes = await dbApi.dbs.request({
            tagPath: `${tagPath}${TagResourceTypeEnum.DbInstance.value}|${params.code}`,
        });
        return (dbInfoRes.list ?? []).map((x: Db) => ({
            key: buildDbResourceNodeKey(node.key, x.code),
            kind: DbDbsKind,
            label: x.name,
            icon: DbIcon,
            params: {
                ...x,
                tagPath,
                username: authCerts[x.authCertName || '']?.username,
                instCode: params.instCode as string,
                instanceCode: params.instCode as string,
                dbCode: x.code,
            },
        }));
    },
});

// 数据库列表名节点
registerContributor({
    kind: DbDbsKind,
    hasChildren: true,
    icon: DbIcon,
    // 库记录名后补上所属凭证的账号：同一库名在不同凭证下能做的事不同（只读账号/管理员），
    // 光看节点名猜不出用的是哪个账号
    renderer: NodeDb,
    // 对应 codePath 最深段 22|dbCode（TagTypeDb 资源 code=Db.code）；账号段(5|)无对应树层级会被定位解析跳过
    locateCode: (node) => node.params.dbCode as string,
    loadChildren: async (node) => {
        const params = node.params;
        const dbs = (await DbInst.getDbNames(params))?.sort();
        if (!dbs?.length) {
            return [];
        }
        // 兼容版本取不到不阻断库列表展开，方言回落默认版本
        let version = '';
        try {
            version = await dbApi.getCompatibleDbVersion.request({ dbCode: params.dbCode as string, db: dbs[0] }, { silentError: true });
        } catch {
            version = '';
        }
        return dbs.map((x: string) => ({
            key: buildDbNodeKey(params.instCode as string, params.dbCode as string, x),
            kind: DbKind,
            label: x,
            icon: DbIcon,
            params: {
                tagPath: params.tagPath,
                instCode: params.instCode as string,
                instanceCode: params.instCode as string,
                dbCode: params.dbCode as string,
                code: params.dbCode as string,
                name: params.name,
                type: params.type,
                version: version || 'unset',
                host: `${params.host}:${params.port}`,
                dbs: dbs,
                db: x,
                // 库记录绑定的授权账号随物理库叶子透传：引用选到库时，芯片才能带上 authCertName/username
                authCertName: params.authCertName as string,
                username: params.username as string,
            },
        }));
    },
});

// 物理 database 节点
registerContributor({
    kind: DbKind,
    hasChildren: true,
    selectable: true,
    icon: DbIcon,
    loadChildren: async (node) => {
        const params = node.params;
        // schema 层是否展开、支持哪些扩展对象，均由后端 /capabilities 单一事实源自描述（新增方言/能力前端零改动）
        const caps = await getDbCapabilities(params.dbCode as string, params.db as string);
        if (caps.namespace.HasSchema) {
            const { dbCode, db } = params;
            const schemaNames = await dbApi.dbSchemas.request({ dbCode: dbCode as string, db: db as string });
            return schemaNames.map((sn: string) => ({
                key: `${node.key}/${sn}`,
                kind: DbSchemaKind,
                label: sn,
                icon: SchemaIcon,
                // 把已协商到的 backendFeatures 向下传递，schema 子节点展开时无需再请求 /capabilities
                params: { ...params, schema: sn, db: `${db}/${sn}`, capsFeatures: caps.backendFeatures },
            }));
        }
        return buildMenuChildren(node, caps.backendFeatures);
    },
});

// 引用叶子：AI `@` 引用选到物理库即完整引用（db 工具的 dbName 参数直接可取，账号信息一并透传）
registerRefLeaf({
    kind: DbKind,
    rootResourceType: ResourceTypeEnum.Db.value,
    // 物理库节点叶子化：引用选到库即可，不展开表/schema
    transformNode: (node) => ({ ...node, hasChildren: false }),
    build: (m) => {
        const dbName = String(m.db ?? '');
        const dbCode = String(m.dbCode ?? '');
        return {
            resourceType: 'db',
            // label 对齐 ops 打开 tab 的 `配置名/库名` 形式
            label: dbName ? `${m.name}/${dbName}` : String(m.name ?? ''),
            description: dbCode,
            // extra 携带 dbCode/dbName/账号完整定位标识，db 工具参数直接可取不中断
            extra: {
                code: dbCode,
                db: dbName,
                authCertName: String(m.authCertName ?? ''),
                username: String(m.username ?? ''),
            },
        };
    },
});

// postgres schema 节点
registerContributor({
    kind: DbSchemaKind,
    hasChildren: true,
    selectable: true,
    icon: SchemaIcon,
    loadChildren: async (node) => {
        // 优先复用父 db 节点向下传递的 features；缺失（如直接定位到 schema 节点）才回源协商
        const inherited = node.params.capsFeatures as string[] | undefined;
        const features = inherited ?? (await getDbCapabilities(dbNodeParams(node).dbCode, dbNodeParams(node).db)).backendFeatures;
        return buildMenuChildren(node, features);
    },
});

// 数据库表菜单节点
registerContributor({
    kind: DbTableMenuKind,
    hasChildren: true,
    icon: TableIcon,
    releaseOnCollapse: true,
    loadChildren: async (node) => {
        // 表菜单节点是库粒度：params 形状由上面的 DbKind/DbSchemaKind 生产，此处经访问器单点收窄。
        // 注意：这里不能顺手 getDbOpTabCompInst——那会作为副作用创建资源级工作区 tab，
        // 用户只是展开「表」菜单浏览表名，右侧却凭空多出一个「暂无打开的标签」的空工作区。
        // 表列表直接走 dbApi.tableInfos，与操作面板组件实例无关。
        const params = dbNodeParams(node);
        // 以 limit=阈值+1 做「限量探测」判断表是否过多，不必然全量拉取
        const probe = (await dbApi.tableInfos.request({ dbCode: params.dbCode, db: params.db, limit: DB_TABLE_SEARCH_THRESHOLD + 1 })) ?? [];
        if (probe.length <= DB_TABLE_SEARCH_THRESHOLD) {
            // 少量：直接全量渲染（探测结果即全量），无需搜索框
            return tableLeafNodes(node, params, probe);
        }
        // 超阈值：稳定的搜索框节点 + 并列结果容器节点。输入只刷新结果容器，
        // 搜索框不处于被刷新子树内 → 不重挂载，光标/焦点与输入值得以保留。
        return [tableSearchNode(node, params), tableResultsNode(node, params)];
    },
});

// 表名搜索框节点（仅表过多或处于搜索态时出现）：输入即回写父表菜单节点 params.tableFilter 并刷新之
registerContributor({
    kind: DbTableSearchKind,
    renderer: NodeDbTableSearch,
    hasChildren: false,
    selectable: false,
});

// 搜索结果容器节点：展开时按已提交的 tableFilter（可为空）走服务端 LIKE + 分页下推，首屏固定加载第一页
registerContributor({
    kind: DbTableResultsKind,
    hasChildren: true,
    icon: TableIcon,
    releaseOnCollapse: true,
    loadChildren: async (node) => buildTablePage(node, (node.params.tableFilter as string | undefined) ?? '', 0),
});

// 「加载更多」伪节点：单击由 commands.ts 的 db.table.loadMore 取下一页并增量追加到结果容器尾部
registerContributor({
    kind: DbTableLoadMoreKind,
    hasChildren: false,
    selectable: false,
});

// 数据库 sql 模板菜单节点
registerContributor({
    kind: DbSqlMenuKind,
    hasChildren: true,
    icon: SqlIcon,
    loadChildren: async (node) => {
        const params = dbNodeParams(node);
        const sqls = await dbApi.getSqlNames.request({ dbCode: params.dbCode, db: params.db });
        return sqls.map((x: DbSql) => ({
            key: `${node.key}.${x.name}`,
            kind: DbSqlKind,
            label: x.name,
            icon: SqlIcon,
            // parentKey 指向 sql 叶子真正的父（SQL 菜单节点），而非继承来的库节点 key
            params: { ...params, parentKey: node.key, sqlName: x.name },
        }));
    },
});

// 表节点（叶子）
registerContributor({
    kind: DbTableKind,
    renderer: NodeDbTable,
});

// sql 模板节点（叶子）
registerContributor({
    kind: DbSqlKind,
    icon: SqlIcon,
});

// 扩展对象分类菜单节点（视图/序列/存储过程…）：展开时按 kind 懒加载后端 MetaNavigator 节点
registerContributor({
    kind: DbObjectMenuKind,
    hasChildren: true,
    icon: ObjectIcon,
    loadChildren: async (node) => {
        const p = dbNodeParams(node);
        const objKind = node.params.objKind as string;
        const nodes = await dbApi.metaObjects.request({ dbCode: p.dbCode, db: p.db, kind: objKind, schema: p.schema as string | undefined });
        return (nodes ?? []).map((n: DbMetadataObject) => ({
            key: `${node.key}.${n.name}`,
            kind: DbObjectKind,
            label: n.name,
            labelRemark: n.comment ? `${n.name} | ${n.comment}` : n.name,
            icon: ObjectIcon,
            // parentKey 指向对象叶子真正的父（视图/序列等对象菜单节点），而非继承来的库节点 key
            params: { ...p, parentKey: node.key, objName: n.name, objKind, objAttrs: n.attrs },
        }));
    },
});

// 扩展对象叶子节点（具体视图/序列等）
registerContributor({
    kind: DbObjectKind,
    icon: ObjectIcon,
});

/** 表叶子节点集合（表菜单在搜索态/普通态复用同一映射） */
const tableLeafNodes = (node: TreeNode, params: Record<string, unknown>, tables: DbTableInfo[]): TreeNodeData[] =>
    tables.map((x: DbTableInfo) => {
        const tableSize = x.dataLength + x.indexLength;
        return {
            key: `${node.key}.${x.tableName}`,
            kind: DbTableKind,
            label: x.tableName,
            labelRemark: `${x.tableName} ${x.tableComment ? '| ' + x.tableComment : ''}`,
            icon: TableIcon,
            params: {
                ...params,
                // parentKey 必须指向表叶子的实际树父节点（表菜单 / 搜索结果容器），
                // 而非从上层继承来的库节点 key：否则改表后 reloadNode(parentKey) 会去刷新库节点，
                // 只重建菜单子节点（不发 t-infos），令表菜单节点停在「加载中」永不水合。
                parentKey: node.key,
                tableName: x.tableName,
                tableComment: x.tableComment,
                size: tableSize == 0 ? '' : formatByteSize(tableSize, 1),
            },
        };
    });

/** 表名搜索框节点：携带库粒度 params 与父表菜单 key（渲染器据此定位并列结果节点） */
const tableSearchNode = (node: TreeNode, params: Record<string, unknown>): TreeNodeData => ({
    key: `${node.key}.table-search`,
    kind: DbTableSearchKind,
    label: '',
    params: { ...params, menuKey: node.key },
});

/** 搜索结果容器节点：稳定 key；输入刷新它而非表菜单，保证搜索框不被重挂载 */
const tableResultsNode = (node: TreeNode, params: Record<string, unknown>): TreeNodeData => ({
    key: tableResultsKey(node.key),
    kind: DbTableResultsKind,
    label: 'db.tableSearchResults',
    icon: TableIcon,
    params: { ...params, menuKey: node.key, tableFilter: '' },
});

/** 「加载更多」伪节点：携带结果容器 key + 当前过滤词 + 已累计条数，供续载命令定位父容器与计算 offset */
const tableLoadMoreNode = (resultsNode: TreeNode, params: Record<string, unknown>, like: string, loaded: number): TreeNodeData => ({
    key: `${resultsNode.key}__more`,
    kind: DbTableLoadMoreKind,
    label: 'db.loadMoreTables',
    icon: TableIcon,
    params: { ...params, resultsKey: resultsNode.key, like, loaded },
});

/**
 * 加载一页表节点（首屏/续载/搜索共用同一映射，保证三处产出节点形状一致）：
 * 服务端按 like 过滤 + offset/limit 取页；满页即认为还有下一页，尾部追加「加载更多」；
 * 搜索态零命中给就地提示，浏览态（无 like）不会为空（超阈值即有表）。
 */
export const buildTablePage = async (resultsNode: TreeNode, like: string, offset: number): Promise<TreeNodeData[]> => {
    const params = dbNodeParams(resultsNode);
    const rows = (await dbApi.tableInfos.request({ dbCode: params.dbCode, db: params.db, like, limit: DB_TABLE_PAGE_SIZE, offset })) ?? [];
    if (!rows.length) {
        // 续载到底（offset>0 的空页）：不追加任何节点，仅由调用方 replaceKey 摘掉「加载更多」占位；
        // 只有首屏零命中且处于搜索态才给「未匹配到表」提示，避免在已展示命中结果尾部误插自相矛盾的提示行
        if (offset > 0) {
            return [];
        }
        return like ? [{ key: `${resultsNode.key}__empty`, kind: DbTableEmptyKind, label: 'db.noTableMatch', disabled: true }] : [];
    }
    const nodes = tableLeafNodes(resultsNode, params, rows);
    if (rows.length >= DB_TABLE_PAGE_SIZE) {
        nodes.push(tableLoadMoreNode(resultsNode, params, like, offset + rows.length));
    }
    return nodes;
};

/** 库/schema 展开后子节点：表菜单 + 后端声明支持的扩展对象分类菜单（视图/序列…，能力位驱动显隐）+ SQL 菜单置最后 */
const buildMenuChildren = (node: TreeNode, features: string[]): TreeNodeData[] => {
    const params = { ...node.params, parentKey: node.key };
    const children: TreeNodeData[] = [
        {
            key: `${node.key}.table-menu`,
            kind: DbTableMenuKind,
            label: 'db.table',
            icon: TableIcon,
            params: { ...params, key: `${node.key}.table-menu` },
        },
    ];
    for (const obj of DB_OBJECT_KINDS) {
        if (!features.includes(obj.feature)) continue;
        children.push({
            key: `${node.key}.obj-${obj.kind}`,
            kind: DbObjectMenuKind,
            label: obj.label,
            icon: ObjectIcon,
            params: { ...params, key: `${node.key}.obj-${obj.kind}`, objKind: obj.kind },
        });
    }
    // SQL 菜单置于最后（表/视图/序列等对象之后），与用户浏览优先级一致
    children.push({
        key: `${node.key}.sql-menu`,
        kind: DbSqlMenuKind,
        label: 'SQL',
        icon: SqlIcon,
        params: { ...params, key: `${node.key}.sql-menu` },
    });
    return children;
};
