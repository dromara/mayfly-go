import { ResourceTypeEnum } from '@/common/commonEnum';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNode } from '@/views/ops/resource';
import { encodeNodePath } from '@/views/ops/resource';
import { esApi } from '@/views/ops/es/api';
import type { EsIndex } from '../types';
import { defineResourceConfig } from '@/views/ops/resource';
import { createResourceOpTab } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction, ResourceTarget } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';

const Icon = {
    name: ResourceTypeEnum.Es.extra.icon,
    color: ResourceTypeEnum.Es.extra.iconColor,
};

const EsDashboard = defineAsyncComponent(() => import('../component/EsDashboard.vue'));

const NodeEs = defineAsyncComponent(() => import('./NodeEs.vue'));

/**
 * es 资源树节点 kind 常量
 */
export const EsInstKind = 'es-inst';
export const EsIndexKind = 'es-index';

/** es 实例根节点 path 段 */
export const esNodePath = (code: string) => [{ kind: EsInstKind, code }];

/** es 实例根节点 key（path 编码） */
export const esNodeKey = (code: string) => encodeNodePath(esNodePath(code));

const EsIndexIcon = { name: 'Document' };

const openEsDashboard = (inst: { code: string; name: string }, nodeKey?: string | number) =>
    createResourceOpTab({
        key: `${inst.code}`,
        nodeKey,
        name: inst.name,
        component: EsDashboard,
        componentProps: {
            instCode: inst.code,
        },
        tabComponentProps: { icon: Icon },
    });

// 实例节点单击：打开 es 面板 tab
registerCommand({
    id: 'es.inst.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const inst = ctx.node.params;
        try {
            await openEsDashboard({ code: String(inst?.code ?? ''), name: String(inst?.name ?? '') }, ctx.node.key);
        } catch {
            // 打开失败保持原界面
        }
    },
});

// 索引节点单击：打开/激活 es 面板 tab 并切换到数据管理选中索引
registerCommand({
    id: 'es.index.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const params = ctx.node.params;
        try {
            const tab = await openEsDashboard({ code: String(params?.code ?? ''), name: String(params?.name ?? '') }, ctx.node.key);
            await tab.componentInstance?.onViewIndexData?.(ctx.node.label);
        } catch {
            // 请求失败已由请求层/代理层提示
        }
    },
});

registerMenu({ command: 'es.inst.open', kinds: [EsInstKind], trigger: 'click' });
registerMenu({ command: 'es.index.open', kinds: [EsIndexKind], trigger: 'click' });

// es 实例节点：loadRoots 列出标签下实例；loadChildren 展开实例列出索引列表
registerContributor({
    kind: EsInstKind,
    resourceType: ResourceTypeEnum.Es.value,
    hasChildren: true,
    selectable: true,
    renderer: NodeEs,
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Es.value, tagPath ?? '');
        return list.map((x) => ({
            key: esNodeKey(x.code),
            path: esNodePath(x.code),
            kind: EsInstKind,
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
    loadChildren: async (node: TreeNode) => {
        const code = node.params?.code as string;
        // 代理接口的响应形状随 path 而变，故在调用处按 _cat/indices 的实际列声明
        const list = (await esApi.proxyReq<EsIndex[]>('get', code, '/_cat/indices/?h=index,health,status,docs.count,store.size&format=json')) ?? [];
        return list
            .filter((idx) => !!idx?.index && !idx.index.startsWith('.'))
            .map((idx) => {
                const path = [...node.path, { kind: EsIndexKind, code: idx.index }];
                return {
                    key: encodeNodePath(path),
                    path,
                    kind: EsIndexKind,
                    label: idx.index,
                    icon: EsIndexIcon,
                    badge: idx['docs.count'] || undefined,
                    params: {
                        code: node.params.code,
                        name: node.params.name,
                        tagPath: node.params.tagPath,
                        indexName: idx.index,
                    },
                };
            });
    },
});

// es 索引节点（叶子）
registerContributor({
    kind: EsIndexKind,
    // 外部跳转要能定位到具体索引：按 params.indexName 匹配（与 esIndexTargets 的 child.code 同源）
    locateCode: (node) => node.params.indexName as string,
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

const openRowEsDashboard = (row: ResourceVO) => {
    // 打开 tab 失败由调用层提示，捕获拒绝避免未处理的 Promise rejection
    void openEsDashboard({ code: row.code, name: row.name }).catch(() => undefined);
};

/**
 * 索引候选：es 的索引要连服务端（_cat/indices）才列得出，服务端不可达时必然抛错——
 * 公共层对「抛错」跳过选择直接进工作区，不因为列不出候选就关掉入口。
 * 系统索引（点开头）与树里一致地排除；索引不是标签树节点，用 path 段定位。
 */
const esIndexTargets = async (row: ResourceVO): Promise<ResourceTarget[]> => {
    const list = (await esApi.proxyReq<EsIndex[]>('get', row.code, '/_cat/indices/?h=index&format=json')) ?? [];
    return list
        .filter((idx) => !!idx?.index && !idx.index.startsWith('.'))
        .map((idx) => ({
            value: idx.index,
            path: [{ kind: EsIndexKind, code: idx.index }],
        }));
};

const esRowActions: ResourceAction[] = [
    {
        key: 'esData',
        labelKey: 'resource.dataOp',
        needs: esIndexTargets,
        perm: 'es:data:save',
        scope: 'workspace',
        handler: ({ row }) => row && openRowEsDashboard(row),
    },
];

export default defineResourceConfig({
    order: 5,
    resourceType: ResourceTypeEnum.Es.value,
    list: {
        rowActions: esRowActions,
    },
});
