import { ResourceTypeEnum } from '@/common/commonEnum';
import { defineResourceConfig } from '@/views/ops/resource';
import { authCertTargets } from '@/views/ops/resource';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNodeData } from '@/views/ops/resource';
import { createResourceOpTab } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';
import type { ResourceAuthCert } from '@/types/common';

export interface MilvusNodeParams {
    code: string;
    name: string;
    host: string;
    selectAuthCert?: ResourceAuthCert;
    authCerts?: ResourceAuthCert[];
    [key: string]: unknown;
}

export const MilvusIcon = {
    name: ResourceTypeEnum.Milvus.extra.icon,
    color: ResourceTypeEnum.Milvus.extra.iconColor,
};

const AuthCertIcon = { name: 'Ticket', color: '#409eff' };

const MilvusOp = defineAsyncComponent(() => import('./MilvusOp.vue'));

const NodeMilvus = defineAsyncComponent(() => import('./NodeMilvus.vue'));
const NodeMilvusAc = defineAsyncComponent(() => import('./NodeMilvusAc.vue'));

/**
 * milvus 资源树节点 kind 常量
 */
export const MilvusKind = 'milvus';
export const MilvusAcKind = 'milvus-ac';

const getMilvusOpTab = async (milvus: MilvusNodeParams, acName: string, nodeKey?: string | number) => {
    const tabKey = `milvus.${milvus.code}.${acName}`;
    // 页签名带上凭证用户名：tabKey 含凭证名（一个实例多凭证会开多个页签），只写实例名会分不清
    const acUsername = milvus.selectAuthCert?.username;
    return await createResourceOpTab({
        key: tabKey,
        nodeKey,
        name: acUsername ? `${milvus.name} (${acUsername})` : milvus.name,
        component: MilvusOp,
        componentProps: {
            milvusCode: milvus.code,
            acName,
            tabKey,
        },
        tabComponentProps: { icon: MilvusIcon },
    });
};

/**
 * MilvusOp tab 组件对外方法契约（与 MilvusOp.vue 的 defineExpose 通过 satisfies 双向校验）
 */
export interface MilvusOpTabApi {
    initMilvus: (milvus: MilvusNodeParams) => void;
    onActivate: () => void;
}

const getMilvusOpTabCompInst = async (milvus: MilvusNodeParams, acName: string, nodeKey?: string | number): Promise<MilvusOpTabApi | undefined> => {
    return (await getMilvusOpTab(milvus, acName, nodeKey)).componentInstance as MilvusOpTabApi | undefined;
};

// 授权凭证节点单击：打开独立标签页
registerCommand({
    id: 'milvus.ac.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        try {
            const milvus = (ctx.node.params ?? {}) as MilvusNodeParams;
            const acName = milvus.selectAuthCert?.name || '';
            // 仅在首次创建时初始化（已存在的标签页只是激活，不重置状态）
            const compRef = await getMilvusOpTabCompInst(milvus, acName, ctx.node.key);
            compRef?.initMilvus?.(milvus);
        } catch {
            // 打开页签失败已由页签创建流程提示；吞掉拒绝避免树点击产生未处理 Promise 拒绝
        }
    },
});

registerMenu({ command: 'milvus.ac.open', kinds: [MilvusAcKind], trigger: 'click' });

const toNodeParams = (x: ResourceVO, tagPath: string): MilvusNodeParams => ({
    ...x,
    code: x.code,
    name: x.name,
    host: x.host ?? '',
    authCerts: x.authCerts,
    tagPath,
});

// milvus 实例节点：loadRoots 列出标签下实例，loadChildren 展开实例列出授权凭证
registerContributor({
    kind: MilvusKind,
    resourceType: ResourceTypeEnum.Milvus.value,
    hasChildren: true,
    renderer: NodeMilvus,
    // 节点 key 用 `milvus.${code}`，定位 code 取 params.code（= 实例 code）而非 key
    locateCode: (node) => (node.params as MilvusNodeParams).code,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Milvus.value, tagPath ?? '');
        return list.map((x) => ({
            key: `milvus.${x.code}`,
            kind: MilvusKind,
            label: x.name,
            params: toNodeParams(x, tagPath ?? ''),
        }));
    },
    loadChildren: async (node) => {
        const milvus = node.params as MilvusNodeParams;
        const authCerts = milvus.authCerts || [];
        return authCerts.map((x: ResourceAuthCert): TreeNodeData => ({
            key: `milvus.${milvus.code}.${x.name}`,
            kind: MilvusAcKind,
            label: x.username || x.name,
            icon: AuthCertIcon,
            params: { ...milvus, selectAuthCert: x },
        }));
    },
});

// 授权凭证节点（叶子，单击打开实例操作 tab）：选择场景的终级粒度
registerContributor({
    kind: MilvusAcKind,
    selectable: true,
    renderer: NodeMilvusAc,
    // 凭证节点 params 展开了父实例参数，定位 code 取凭证自身 name（后端凭证 Code=rac.Name）
    locateCode: (node) => (node.params as MilvusNodeParams).selectAuthCert?.name,
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

/** 从列表行打开 milvus 操作 tab（凭证由公共层选定，未指定时回落首份） */
const openRowMilvusOp = (row: ResourceVO, certName?: string) => {
    const ac = (row.authCerts ?? []).find((a) => a.name === certName) ?? row.authCerts?.[0];
    const acName = ac?.name || '';
    void getMilvusOpTab(
        {
            code: row.code,
            name: row.name,
            host: row.host ?? '',
            authCerts: row.authCerts,
            selectAuthCert: ac,
        },
        acName
    ).catch(() => undefined);
};

const milvusRowActions: ResourceAction[] = [
    {
        key: 'milvusData',
        labelKey: 'resource.dataOp',
        perm: 'milvus:base',
        needs: authCertTargets,
        scope: 'workspace',
        handler: ({ row, target }) => row && openRowMilvusOp(row, target?.value),
    },
];

export default defineResourceConfig({
    order: 7,
    resourceType: ResourceTypeEnum.Milvus.value,
    list: {
        rowActions: milvusRowActions,
    },
});
