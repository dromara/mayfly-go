/**
 * DB 资源树 - 贡献者注册
 */
import { defineAsyncComponent } from 'vue';
import { ResourceTypeEnum } from '@/common/commonEnum';
import { formatByteSize } from '@/common/utils/format';
import {
    createPagedChildrenKit,
    encodeNodePath,
    listSortedResourcesByTag,
    registerContributor,
    registerRefLeaf,
    type ChildNodeData,
    type ResourceVO,
    type TreeNode,
    type TreeNodeData,
} from '@/views/ops/resource';
import { dbApi } from '../api';
import { DbInst } from '../db';
import type { DbTableInfo, DbSql, DbMetadataObject } from '../types';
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
    DB_OBJECT_KINDS,
    ObjectIcon,
    DbIcon,
    SchemaIcon,
    TableIcon,
    SqlIcon,
    dbNodeParams,
    buildDbInstNodeKey,
} from './helpers';
import { getDbCapabilities } from './composables/useCapabilities';

/**
 * 库粒度节点 params 的显式快照：只复制已知字段（禁止 `...params` 全量展开），
 * 子节点构造统一经此投影，避免字段耦合与影子字段（parentKey/key/menuKey）泄漏。
 */
const dbBaseParams = (params: Record<string, unknown>) => ({
    tagPath: params.tagPath as string | undefined,
    instCode: params.instCode as string,
    instanceCode: (params.instanceCode as string | undefined) ?? (params.instCode as string),
    dbCode: params.dbCode as string,
    code: (params.code as string | undefined) ?? (params.dbCode as string),
    name: params.name as string | undefined,
    type: params.type as string | undefined,
    version: params.version as string | undefined,
    host: params.host as string | undefined,
    dbs: params.dbs as string[] | undefined,
    db: params.db as string,
    authCertCode: params.authCertCode as string | undefined,
    username: params.username as string | undefined,
    ...(typeof params.schema === 'string' ? { schema: params.schema } : {}),
});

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
        return list.map((x: ResourceVO): TreeNodeData => {
            const path = [{ kind: DbInstKind, code: x.code }];
            return {
                key: buildDbInstNodeKey(x.code),
                path,
                kind: DbInstKind,
                label: x.name,
                params: {
                    code: x.code,
                    instCode: x.code,
                    instanceCode: x.code,
                    name: x.name,
                    type: x.variant,
                    variant: x.variant,
                    host: x.host,
                    port: x.port,
                    remark: x.remark,
                    status: x.status,
                    tagPath: tagPath ?? '',
                    authCerts: x.authCerts,
                    extra: x.extra,
                },
            };
        });
    },
    // 库配置子级由 db.dbs ChildProvider（childProviders.ts）聚合产出，父贡献者不再硬编码跨层取数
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
        return dbs.map((x: string): TreeNodeData => {
            const path = [...node.path, { kind: DbKind, code: x }];
            return {
                key: encodeNodePath(path),
                path,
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
                    // 库记录绑定的授权账号随物理库叶子透传：引用选到库时，芯片才能带上 authCertCode/username
                    authCertCode: params.authCertCode as string,
                    username: params.username as string,
                },
            };
        });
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
            const base = dbBaseParams(node.params);
            return schemaNames.map((sn: string): TreeNodeData => {
                const path = [...node.path, { kind: DbSchemaKind, code: sn }];
                return {
                    key: encodeNodePath(path),
                    path,
                    kind: DbSchemaKind,
                    label: sn,
                    icon: SchemaIcon,
                    params: {
                        ...base,
                        schema: sn,
                        db: `${db}/${sn}`,
                        // 把已协商到的 backendFeatures 向下传递，schema 子节点展开时无需再请求 /capabilities
                        capsFeatures: caps.backendFeatures,
                    },
                };
            });
        }
        return buildMenuChildren(node, caps.backendFeatures);
    },
});

// 引用叶子：AI `@` 引用选到物理库即完整引用（db 工具的 dbName 参数直接可取，账号信息一并透传）
registerRefLeaf({
    kind: DbKind,
    rootResourceTypes: [ResourceTypeEnum.Db.value],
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
                authCertCode: String(m.authCertCode ?? ''),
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
    // 表菜单节点是库粒度：params 形状由上面的 DbKind/DbSchemaKind 生产，此处经访问器单点收窄。
    // 注意：这里不能顺手 getDbOpTabCompInst——那会作为副作用创建资源级工作区 tab，
    // 用户只是展开「表」菜单浏览表名，右侧却凭空多出一个「暂无打开的标签」的空工作区。
    // 表列表直接走 dbApi.tableInfos，与操作面板组件实例无关。
    // 阈值探测/搜索框/结果容器/分页状态机统一走 pagedChildren 工厂，模块只提供节点与取页映射。
    loadChildren: (node) => dbTableKit.loadMenuChildren(node),
});

// 表名搜索框节点（仅表过多时出现）：输入即回写并列结果容器的 params.tableFilter 并只刷新结果容器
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
    loadChildren: (node) => dbTableKit.loadResults(node),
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
        const base = dbBaseParams(node.params);
        const sqls = await dbApi.getSqlNames.request({ dbCode: params.dbCode, db: params.db });
        return sqls.map((x: DbSql): TreeNodeData => {
            const path = [...node.path, { kind: DbSqlKind, code: x.name }];
            return {
                key: encodeNodePath(path),
                path,
                kind: DbSqlKind,
                label: x.name,
                icon: SqlIcon,
                params: { ...base, sqlName: x.name },
            };
        });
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
        const base = dbBaseParams(node.params);
        const objKind = node.params.objKind as string;
        const nodes = await dbApi.metaObjects.request({ dbCode: p.dbCode, db: p.db, kind: objKind, schema: p.schema as string | undefined });
        return (nodes ?? []).map((n: DbMetadataObject): TreeNodeData => {
            const path = [...node.path, { kind: DbObjectKind, code: n.name }];
            return {
                key: encodeNodePath(path),
                path,
                kind: DbObjectKind,
                label: n.name,
                labelRemark: n.comment ? `${n.name} | ${n.comment}` : n.name,
                icon: ObjectIcon,
                params: { ...base, objName: n.name, objKind, objAttrs: n.attrs },
            };
        });
    },
});

// 扩展对象叶子节点（具体视图/序列等）
registerContributor({
    kind: DbObjectKind,
    icon: ObjectIcon,
});

/** 库粒度显式快照类型（子节点 params 的统一投影结果） */
type DbFlowParams = ReturnType<typeof dbBaseParams>;

/** 表叶子节点集合（表菜单在搜索态/普通态复用同一映射）：path 从父节点追加表段，params 显式投影 */
const tableLeafNodes = (parent: TreeNode, base: DbFlowParams, tables: DbTableInfo[]): ChildNodeData[] =>
    tables.map((x: DbTableInfo) => {
        const tableSize = x.dataLength + x.indexLength;
        const path = [...parent.path, { kind: DbTableKind, code: x.tableName }];
        return {
            path,
            kind: DbTableKind,
            label: x.tableName,
            labelRemark: `${x.tableName} ${x.tableComment ? '| ' + x.tableComment : ''}`,
            icon: TableIcon,
            params: {
                ...base,
                tableName: x.tableName,
                tableComment: x.tableComment,
                size: tableSize == 0 ? '' : formatByteSize(tableSize, 1),
            },
        };
    });

/**
 * 表层分页/搜索状态机（阈值探测 → 搜索框 + 结果容器 → 加载更多 / 空提示）。
 * 节点构造与 params 显式投影留在本模块，工厂只管编排、续载锁与 loadSeq 校验。
 */
export const dbTableKit = createPagedChildrenKit<DbTableInfo>({
    kinds: {
        search: DbTableSearchKind,
        results: DbTableResultsKind,
        more: DbTableLoadMoreKind,
        empty: DbTableEmptyKind,
    },
    pageSize: DB_TABLE_PAGE_SIZE,
    searchThreshold: DB_TABLE_SEARCH_THRESHOLD,
    probe: async (menu) => {
        const params = dbNodeParams(menu);
        // 以 limit=阈值+1 做「限量探测」判断表是否过多，不必然全量拉取
        return (await dbApi.tableInfos.request({ dbCode: params.dbCode, db: params.db, limit: DB_TABLE_SEARCH_THRESHOLD + 1 })) ?? [];
    },
    leafNodes: (menu, rows) => tableLeafNodes(menu, dbBaseParams(menu.params), rows),
    compositeNodes: (menu) => {
        const base = dbBaseParams(menu.params);
        const searchPath = [...menu.path, { kind: DbTableSearchKind, code: 'search' }];
        const resultsPath = [...menu.path, { kind: DbTableResultsKind, code: 'results' }];
        return {
            // 搜索框携带库粒度 params；父表菜单 key 由树归一写入 parentKey，不再冗余存 menuKey
            search: {
                key: encodeNodePath(searchPath),
                path: searchPath,
                kind: DbTableSearchKind,
                label: '',
                params: { ...base },
            },
            // 搜索结果容器：稳定 path/key；搜索输入只刷新它，保证搜索框不被重挂载
            results: {
                key: encodeNodePath(resultsPath),
                path: resultsPath,
                kind: DbTableResultsKind,
                label: '',
                labelKey: 'db.tableSearchResults',
                icon: TableIcon,
                params: { ...base, tableFilter: '' },
            },
        };
    },
    fetchPage: async (results, like, offset) => {
        const params = dbNodeParams(results);
        return (await dbApi.tableInfos.request({ dbCode: params.dbCode, db: params.db, like, limit: DB_TABLE_PAGE_SIZE, offset })) ?? [];
    },
    resultLeafNodes: (results, rows) => tableLeafNodes(results, dbBaseParams(results.params), rows),
    moreNode: (results, like, loaded) => {
        const path = [...results.path, { kind: DbTableLoadMoreKind, code: 'more' }];
        return {
            key: encodeNodePath(path),
            path,
            kind: DbTableLoadMoreKind,
            label: '',
            labelKey: 'db.loadMoreTables',
            icon: TableIcon,
            // 父结果容器 key 由树归一写入 parentKey；不再冗余存 resultsKey
            params: { ...dbBaseParams(results.params), like, loaded },
        };
    },
    readMore: (more) => ({
        like: (more.params.like as string | undefined) ?? '',
        loaded: (more.params.loaded as number | undefined) ?? 0,
    }),
    emptyNode: (results) => {
        const path = [...results.path, { kind: DbTableEmptyKind, code: 'empty' }];
        return {
            key: encodeNodePath(path),
            path,
            kind: DbTableEmptyKind,
            label: '',
            labelKey: 'db.noTableMatch',
            disabled: true,
        };
    },
});

/** 库/schema 展开后子节点：表菜单 + 后端声明支持的扩展对象分类菜单（视图/序列…，能力位驱动显隐）+ SQL 菜单置最后 */
const buildMenuChildren = (node: TreeNode, features: string[]): TreeNodeData[] => {
    const base = dbBaseParams(node.params);
    const childOf = (seg: { kind: string; code: string }, rest: Omit<TreeNodeData, 'key' | 'path'>): TreeNodeData => {
        const path = [...node.path, seg];
        return { key: encodeNodePath(path), path, ...rest };
    };
    const children: TreeNodeData[] = [
        childOf({ kind: DbTableMenuKind, code: 'table-menu' }, { kind: DbTableMenuKind, label: '', labelKey: 'db.table', icon: TableIcon, params: { ...base } }),
    ];
    for (const obj of DB_OBJECT_KINDS) {
        if (!features.includes(obj.feature)) continue;
        children.push(
            childOf(
                { kind: DbObjectMenuKind, code: `obj-${obj.kind}` },
                {
                    kind: DbObjectMenuKind,
                    label: '',
                    labelKey: obj.labelKey,
                    icon: ObjectIcon,
                    params: { ...base, objKind: obj.kind },
                }
            )
        );
    }
    // SQL 菜单置于最后（表/视图/序列等对象之后），与用户浏览优先级一致
    children.push(childOf({ kind: DbSqlMenuKind, code: 'sql-menu' }, { kind: DbSqlMenuKind, label: 'SQL', icon: SqlIcon, params: { ...base } }));
    return children;
};
