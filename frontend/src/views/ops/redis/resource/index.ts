import { ResourceTypeEnum } from '@/common/commonEnum';
import { defineResourceConfig } from '@/views/ops/resource';
import { registerAuthCertFields } from '@/views/ops/resource';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNodeData } from '@/views/ops/resource';
import { createResourceOpTab, showResourceOpOverlay } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction, ResourceTarget } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';
import { redisApi } from '../api';
import { RedisDbKind, RedisKind, redisDbNodeKey, redisDbNodePath, redisNodeKey, redisNodePath } from './helpers';

export { RedisDbKind, redisDbNodeKey, redisNodeKey, redisNodePath, RedisKind } from './helpers';

// 凭证扩展字段：哨兵模式的节点口令存在凭证 extra 中（后端落库前加密、读取时解密）
registerAuthCertFields(ResourceTypeEnum.Redis.value, [
    {
        prop: 'extra.redisNodePassword',
        label: 'ac.redisNodePassword',
        type: 'password',
        placeholder: 'ac.redisNodePasswordPlaceholder',
    },
]);

export const RedisIcon = {
    name: ResourceTypeEnum.Redis.extra.icon,
    color: ResourceTypeEnum.Redis.extra.iconColor,
};

const RedisDataOp = defineAsyncComponent(() => import('./RedisDataOp.vue'));
const RedisInfoDialog = defineAsyncComponent(() => import('../Info.vue'));

const NodeRedis = defineAsyncComponent(() => import('./NodeRedis.vue'));
const NodeRedisDb = defineAsyncComponent(() => import('./NodeRedisDb.vue'));

/**
 * RedisDataOp tab 组件对外方法契约（与 RedisDataOp.vue 的 defineExpose 通过 satisfies 双向校验）
 */
export interface RedisOpTabApi {
    onDbClick: (dbInfo: Record<string, unknown>) => Promise<void>;
    onRefresh: () => void;
}

/** redis 节点参数（统一资源模型：身份统一使用 code，db 为实例配置的库号列表） */
export interface RedisNodeParams {
    code: string;
    name: string;
    host?: string;
    port?: number;
    variant?: string;
    mode?: string;
    /** 实例配置的库号列表（如 "0,1,2"） */
    db?: string;
    tagPath?: string;
    remark?: string;
    [key: string]: unknown;
}

/** 取实例配置的首个库号（数据操作默认落点） */
const firstDbOf = (db: unknown): number => {
    const first = String(db ?? '0')
        .split(',')
        .map((x) => Number.parseInt(x.trim()))
        .find((x) => !Number.isNaN(x));
    return first ?? 0;
};

// 库节点单击：打开 redis 操作 tab 并切库
registerCommand({
    id: 'redis.db.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const params = ctx.node.params;

        const key = `${params?.code}`;
        try {
            const resourceOpTab = await createResourceOpTab({
                key,
                nodeKey: ctx.node.key,
                name: String(params?.redisName ?? params?.name ?? ''),

                component: RedisDataOp,
                componentProps: {
                    redisInfo: params,
                },

                tabComponentProps: {
                    icon: RedisIcon,
                },
            });
            // 请求失败由请求层统一提示，这里捕获拒绝避免未处理的 Promise rejection
            await (resourceOpTab.componentInstance as RedisOpTabApi | undefined)?.onDbClick(params);
        } catch {
            // 打开失败保持原界面
        }
    },
});

registerMenu({ command: 'redis.db.open', kinds: [RedisDbKind], trigger: 'click' });

// 实例节点菜单（右键与悬浮操作按钮同源）：查看 Redis 实例 INFO 各分段信息
registerCommand({
    id: 'redis.info',
    txt: 'redis.viewInfo',
    icon: 'InfoFilled',
    handler: (ctx: TreeCommandCtx) => {
        const redis = ctx.node.params as RedisNodeParams;
        showResourceOpOverlay('redis_info', RedisInfoDialog, {
            code: redis.code,
            host: redis.host ?? '',
            title: redis.host ? `${redis.name} => ${redis.host}` : redis.name,
        });
    },
});

// 实例信息接口无额外权限码（靠资源可达性控制），菜单挂基础权限码与 mongo 实例入口同口径
registerMenu({ command: 'redis.info', kinds: [RedisKind], order: 1, permission: 'redis:base' });

/** 资源列表 VO → redis 节点显式字段快照（禁止 `...x` 全量展开） */
const toNodeParams = (x: ResourceVO, tagPath: string): RedisNodeParams => ({
    code: x.code,
    name: x.name,
    host: x.host,
    port: x.port,
    variant: x.variant,
    mode: x.variant,
    db: String(x.extra?.db ?? '0'),
    tagPath,
    remark: x.remark,
});

// redis 实例节点：loadRoots 列出标签下实例，loadChildren 展开实例列出库（带 key 数角标）
registerContributor({
    kind: RedisKind,
    resourceType: ResourceTypeEnum.Redis.value,
    hasChildren: true,
    renderer: NodeRedis,
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Redis.value, tagPath ?? '');
        return list.map((x) => ({
            key: redisNodeKey(x.code),
            path: redisNodePath(x.code),
            kind: RedisKind,
            label: x.name,
            params: toNodeParams(x, tagPath ?? ''),
        }));
    },
    loadChildren: async (node) => {
        const redisInfo = node.params as RedisNodeParams;

        const dbs: TreeNodeData[] = String(redisInfo.db)
            .split(',')
            .filter((x) => x.trim() !== '')
            .map((x: string) => {
                const db = x.trim();
                const path = redisDbNodePath(redisInfo.code, db);
                return {
                    key: redisDbNodeKey(redisInfo.code, db),
                    path,
                    kind: RedisDbKind,
                    label: `db${db}`,
                    params: {
                        mode: redisInfo.mode ?? redisInfo.variant,
                        tagPath: redisInfo.tagPath,
                        redisName: redisInfo.name,
                        code: redisInfo.code,
                        db: Number(db),
                        dbs: redisInfo.db,
                        name: `db${db}`,
                        keys: 0,
                    },
                };
            });

        if (redisInfo.mode == 'cluster') {
            return dbs;
        }

        const res = await redisApi.redisInfo.request({ code: redisInfo.code, host: redisInfo.host, section: 'Keyspace' });
        const keyspace = res?.Keyspace ?? {};
        for (const db in keyspace) {
            for (const d of dbs) {
                if (db == d.params?.name) {
                    d.params.keys = keyspace[db]?.split(',')[0]?.split('=')[1] || 0;
                }
            }
        }
        return dbs;
    },
});

// 库节点（叶子，单击打开库数据，角标展示 key 数量）：选择场景的终级粒度
registerContributor({
    kind: RedisDbKind,
    selectable: true,
    renderer: NodeRedisDb,
    // 外部跳转要能定位到具体库：按 params.db 匹配（与 redisDbTargets 的 child.code 同源）
    locateCode: (node) => String(node.params.db ?? ''),
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

// 实例配置的库号列表（数据操作选库与树定位共用同一来源）
const dbListOf = (row: ResourceVO): string[] =>
    String(row.extra?.db ?? '0')
        .split(',')
        .map((x) => x.trim())
        .filter((x) => x !== '');

/**
 * 库号候选：一个 redis 实例常配多个库（db0..db15），进去哪个直接决定看到的数据。
 *
 * 库号不是标签树节点类型（只存在于实例 extra.db），进不了 codePath，
 * 因此给出 path 段（kind=redis-db + code=库号），由 resolveLocateIdentity 定位到实例后再下钻一层，
 * 顺带把库层展开，避免跳转后树停在实例上还需用户自己点开库。
 */
const redisDbTargets = (row: ResourceVO): ResourceTarget[] =>
    dbListOf(row).map((db) => ({
        value: db,
        path: [{ kind: RedisDbKind, code: db }],
    }));

/** 从列表行打开 redis 数据操作 tab（进入选定库，未指定时回落首个） */
const openRowRedisDataOp = (row: ResourceVO, pickedDb?: string) => {
    const dbConfig = String(row.extra?.db ?? '0');
    const picked = pickedDb === undefined || pickedDb === '' ? NaN : Number(pickedDb);
    const db = Number.isFinite(picked) ? picked : firstDbOf(dbConfig);
    const tabKey = row.code;
    // 打开 tab 失败由调用层提示，捕获拒绝避免未处理的 Promise rejection
    void createResourceOpTab({
        key: tabKey,
        name: row.name,
        component: RedisDataOp,
        componentProps: {
            tabKey,
            redisInfo: {
                code: row.code,
                name: row.name,
                redisName: row.name,
                host: row.host,
                port: row.port,
                variant: row.variant,
                mode: row.variant,
                tagPath: '',
                db,
                dbs: dbConfig,
                remark: row.remark,
            },
        },
        tabComponentProps: { icon: RedisIcon },
    }).catch(() => undefined);
};

const redisRowActions: ResourceAction[] = [
    {
        key: 'redisData',
        labelKey: 'resource.dataOp',
        perm: 'redis:data',
        needs: redisDbTargets,
        scope: 'workspace',
        handler: ({ row, target }) => row && openRowRedisDataOp(row, target?.value),
    },
];

export default defineResourceConfig({
    order: 3,
    resourceType: ResourceTypeEnum.Redis.value,
    list: {
        rowActions: redisRowActions,
    },
});
