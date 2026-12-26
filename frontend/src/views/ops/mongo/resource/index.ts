import { ResourceTypeEnum } from '@/common/commonEnum';
import { defineResourceConfig } from '@/views/ops/resource';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNodeData } from '@/views/ops/resource';
import { encodeNodePath } from '@/views/ops/resource';
import { createResourceOpTab, showResourceOpOverlay } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction, ResourceTarget } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';
import { mongoApi } from '../api';
import { formatByteSize } from '@/common/utils/format';

const Icon = {
    name: ResourceTypeEnum.Mongo.extra.icon,
    color: ResourceTypeEnum.Mongo.extra.iconColor,
};

const DbIcon = { name: 'Coin', color: '#67c23a' };
const CollIcon = { name: 'Document' };

const MongoDataOp = defineAsyncComponent(() => import('./MongoDataOp.vue'));

// 实例级浮层：两个面板自带 el-dialog 与 v-model:visible，这里只做懒加载与入参装配
const MongoDbsPanel = defineAsyncComponent(() => import('../MongoDbs.vue'));
const MongoRunCommandPanel = defineAsyncComponent(() => import('../MongoRunCommand.vue'));

const NodeMongo = defineAsyncComponent(() => import('./NodeMongo.vue'));
const NodeMongoDb = defineAsyncComponent(() => import('./NodeMongoDb.vue'));

/**
 * mongo 资源树节点 kind 常量
 */
export const MongoKind = 'mongo';
export const MongoDbKind = 'mongo-db';
export const MongoCollMenuKind = 'mongo-coll-menu';
export const MongoCollKind = 'mongo-coll';

/** mongo 实例根节点 path 段 */
export const mongoNodePath = (code: string) => [{ kind: MongoKind, code }];

/** mongo 实例根节点 key（path 编码） */
export const mongoNodeKey = (code: string) => encodeNodePath(mongoNodePath(code));

/** mongo 数据库节点 path：实例段后追加库名段 */
export const mongoDbNodePath = (instCode: string, database: string) => [...mongoNodePath(instCode), { kind: MongoDbKind, code: database }];

/** mongo 数据库节点 key（path 编码） */
export const mongoDbNodeKey = (instCode: string, database: string) => encodeNodePath(mongoDbNodePath(instCode, database));

/**
 * 打开 mongo 操作 tab 所需的实例定位信息（统一资源模型：实例身份统一使用 code）。
 */
interface MongoTabTarget {
    code: string;
    name?: string;
    instName?: string;
}

const getMongoOpTab = async (target: MongoTabTarget, nodeKey?: string | number) => {
    return await createResourceOpTab({
        key: target.code,
        nodeKey,
        name: target.instName || target.name || '',
        component: MongoDataOp,
        tabComponentProps: { icon: Icon },
    });
};

/**
 * 从树节点参数取实例定位。
 */
function tabTargetOf(params: Record<string, unknown>): MongoTabTarget {
    return { code: params.code as string, instName: (params.instName ?? params.name) as string };
}

/**
 * 库/集合管理面板（列库、展开集合、建集合、删库/集合、dbStats）。
 *
 * 树命令与列表行内动作共用这两个工厂：一个动作只写一次实现，不会因入口不同而行为分叉。
 */
export function openMongoDbsPanel(code: string, name = '') {
    if (!code) {
        return;
    }
    showResourceOpOverlay(`mongo_dbs_${code}`, MongoDbsPanel, { code, name });
}

/** 命令控制台（服务端命令模板 + 自定义 runCommand），无凭证/未授权时的降级提示在面板内 */
export function openMongoCommandPanel(code: string) {
    if (!code) {
        return;
    }
    showResourceOpOverlay(`mongo_cmd_${code}`, MongoRunCommandPanel, { code });
}

/** 从树节点参数取集合定位 */
function collectionTargetOf(params: Record<string, unknown>): MongoCollectionTarget {
    return {
        code: params.code as string,
        instName: params.instName as string,
        database: params.database as string,
        collection: params.collection as string,
        readOnly: params.readOnly as boolean | undefined,
    };
}

/** 集合节点的定位参数（由 contributor 构造，形状固定） */
export interface MongoCollectionTarget {
    code: string;
    instName: string;
    database: string;
    collection: string;
    readOnly?: boolean;
}

export interface MongoOpTabApi {
    changeCollection: (code: string, database: string, collection: string, readOnly?: boolean) => Promise<void>;
    onRefresh: () => void;
}

const getMongoOpTabCompInst = async (target: MongoTabTarget, nodeKey?: string | number): Promise<MongoOpTabApi | undefined> => {
    return (await getMongoOpTab(target, nodeKey)).componentInstance as MongoOpTabApi | undefined;
};

/**
 * 打开某个集合的数据视图（供资源树以外的入口复用）。
 */
export async function openMongoCollection(target: MongoCollectionTarget) {
    const comp = await getMongoOpTabCompInst({ code: target.code, instName: target.instName });
    await comp?.changeCollection?.(target.code, target.database, target.collection, Boolean(target.readOnly));
}

// 实例节点单击：打开 mongo 操作 tab
registerCommand({
    id: 'mongo.inst.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        try {
            await getMongoOpTabCompInst(tabTargetOf(ctx.node.params), ctx.node.key);
        } catch {
            // 打开失败由调用层提示，捕获拒绝避免未处理的 Promise rejection
        }
    },
});

// 集合节点单击：打开集合并切换
registerCommand({
    id: 'mongo.coll.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const params = collectionTargetOf(ctx.node.params);
        try {
            const compRef = await getMongoOpTabCompInst({ code: params.code, instName: params.instName }, ctx.node.key);
            await compRef?.changeCollection?.(params.code, params.database, params.collection, Boolean(params.readOnly));
        } catch {
            // 打开/切换失败保持当前界面
        }
    },
});

registerMenu({ command: 'mongo.inst.open', kinds: [MongoKind], trigger: 'click' });
registerMenu({ command: 'mongo.coll.open', kinds: [MongoCollKind], trigger: 'click' });

// 实例节点的库/集合管理与命令控制台：两者都是实例级（不依赖已选集合），故与「打开数据视图」
// 同层挂。权限码取 `mongo:base`（后端 databases/commands/run-command 无额外权限码，靠资源可达性控制）
registerCommand({
    id: 'mongo.db.list',
    txt: 'mongo.dbList',
    icon: 'Coin',
    handler: (ctx: TreeCommandCtx) => {
        const target = tabTargetOf(ctx.node.params);
        openMongoDbsPanel(target.code, target.instName ?? '');
    },
});

registerCommand({
    id: 'mongo.command.console',
    txt: 'mongo.commandConsole',
    icon: 'Terminal',
    handler: (ctx: TreeCommandCtx) => openMongoCommandPanel(tabTargetOf(ctx.node.params).code),
});

registerMenu({ command: 'mongo.db.list', kinds: [MongoKind], order: 2, permission: 'mongo:base' });
registerMenu({ command: 'mongo.command.console', kinds: [MongoKind], order: 3, permission: 'mongo:base' });

// mongo 实例节点：loadRoots 列出标签下实例，loadChildren 展开实例列出数据库
registerContributor({
    kind: MongoKind,
    resourceType: ResourceTypeEnum.Mongo.value,
    hasChildren: true,
    renderer: NodeMongo,
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Mongo.value, tagPath ?? '');
        return list.map((x) => ({
            key: mongoNodeKey(x.code),
            path: mongoNodePath(x.code),
            kind: MongoKind,
            label: x.name,
            params: {
                code: x.code,
                name: x.name,
                host: x.host,
                port: x.port,
                variant: x.variant,
                status: x.status,
                remark: x.remark,
                tagPath: tagPath ?? '',
            },
        }));
    },
    loadChildren: async (node) => {
        const inst = node.params as { code: string; name: string };
        // 点击mongo -> 加载mongo数据库列表
        const databases = await mongoApi.databases.request({ code: inst.code });
        return (databases ?? []).map((database): TreeNodeData => {
            const path = [...node.path, { kind: MongoDbKind, code: database.name }];
            return {
                key: encodeNodePath(path),
                path,
                kind: MongoDbKind,
                label: database.name,
                icon: DbIcon,
                params: {
                    // code 一路透传：所有层级的入口最终都要落到同一个操作面板
                    code: inst.code,
                    instName: inst.name,
                    database: database.name,
                    size: database.sizeOnDisk,
                },
            };
        });
    },
});

// 数据库节点：展开列出集合菜单；选择场景为有效选择目标（选库即可操作）
registerContributor({
    kind: MongoDbKind,
    hasChildren: true,
    selectable: true,
    renderer: NodeMongoDb,
    // 外部跳转要能定位到具体库：按 params.database 匹配（与 mongoDbTargets 的 child.code 同源）
    locateCode: (node) => node.params.database as string,
    loadChildren: async (node) => {
        const p = node.params as { code?: string; instName?: string; database?: string; size?: number };
        const path = [...node.path, { kind: MongoCollMenuKind, code: 'mongo-coll' }];
        return [
            {
                key: encodeNodePath(path),
                path,
                kind: MongoCollMenuKind,
                label: '',
                labelKey: 'mongo.coll',
                icon: CollIcon,
                params: { code: p.code, instName: p.instName, database: p.database, size: p.size },
            },
        ];
    },
});

// 集合菜单节点：展开加载集合列表（集合数可能上千，折叠释放子树回收内存，再展开重新拉取）
registerContributor({
    kind: MongoCollMenuKind,
    hasChildren: true,
    icon: CollIcon,
    releaseOnCollapse: true,
    loadChildren: async (node) => {
        const { code, database, instName } = node.params as { code: string; database: string; instName: string };
        // 点击数据库集合节点 -> 加载集合列表
        const colls = await mongoApi.collections.request({ code, database });
        return (colls ?? []).map((coll): TreeNodeData => {
            const path = [...node.path, { kind: MongoCollKind, code: coll.name }];
            return {
                key: encodeNodePath(path),
                path,
                kind: MongoCollKind,
                // 视图与集合在树上必须能看出来：视图不可写，只读图标提示比点开报错便宜
                label: coll.type && coll.type !== 'collection' ? `${coll.name} (${coll.type})` : coll.name,
                icon: CollIcon,
                params: {
                    code,
                    instName,
                    database,
                    collection: coll.name,
                    // 视图不可写：把判据带到操作视图，写入口就地收敛
                    readOnly: coll.readOnly,
                },
            };
        });
    },
});

// 集合节点（叶子，单击打开集合数据）：选择场景的终级粒度
registerContributor({
    kind: MongoCollKind,
    selectable: true,
    icon: CollIcon,
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

/** 从列表行打开 mongo 数据操作 tab（进入后在左侧资源树选择集合） */
const openRowMongoDataOp = (row: ResourceVO) => {
    // 打开失败由调用层提示，捕获拒绝避免未处理的 Promise rejection
    void createResourceOpTab({
        key: row.code,
        name: row.name,
        component: MongoDataOp,
        tabComponentProps: { icon: Icon },
    }).catch(() => undefined);
};

/**
 * 库候选：mongo 的库要连服务端（listDatabases）才列得出。
 *
 * 没配凭证的实例匿名 ping 能过但 listDatabases 会 Unauthorized，这里必然抛错——
 * 公共层对「抛错」的处置是跳过选择直接进工作区，不阻断入口（面板自己会报认证错误）。
 * 库不是标签树节点类型，故给 path 段定位到库节点并展开。
 */
const mongoDbTargets = async (row: ResourceVO): Promise<ResourceTarget[]> => {
    const databases = await mongoApi.databases.request({ code: row.code }, { silentError: true });
    return (databases ?? []).map((d) => ({
        value: d.name,
        path: [{ kind: MongoDbKind, code: d.name }],
    }));
};

const mongoRowActions: ResourceAction[] = [
    {
        key: 'mongoData',
        labelKey: 'resource.dataOp',
        perm: 'mongo:base',
        needs: mongoDbTargets,
        scope: 'workspace',
        handler: ({ row }) => row && openRowMongoDataOp(row),
    },
    // 浮层动作不依赖已选集合，故不声明 needs（与机器 rdp 新窗口同一口径）
    {
        key: 'mongoDbs',
        labelKey: 'mongo.dbList',
        perm: 'mongo:base',
        handler: ({ row }) => row && openMongoDbsPanel(row.code, row.name),
    },
    {
        key: 'mongoCommand',
        labelKey: 'mongo.commandConsole',
        perm: 'mongo:base',
        handler: ({ row }) => row && openMongoCommandPanel(row.code),
    },
];

export default defineResourceConfig({
    order: 4,
    resourceType: ResourceTypeEnum.Mongo.value,
    list: {
        rowActions: mongoRowActions,
    },
});
