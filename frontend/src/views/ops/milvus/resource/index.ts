import { ResourceTypeEnum } from '@/common/commonEnum';
import { defineResourceConfig } from '@/views/ops/resource';
import { authCertTargets } from '@/views/ops/resource';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNodeData } from '@/views/ops/resource';
import { encodeNodePath } from '@/views/ops/resource';
import { createResourceOpTab } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';
import type { ResourceAuthCert } from '@/types/common';
import { authCertWithDisplayUsername, resolvePublicAuthCertMap } from '@/views/ops/tag/authCertDisplay';

export interface MilvusNodeParams {
    code: string;
    name: string;
    host: string;
    port?: number;
    variant?: string;
    status?: number;
    remark?: string;
    tagPath?: string;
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

/** milvus 实例根节点 path 段 */
export const milvusNodePath = (code: string) => [{ kind: MilvusKind, code }];

/** milvus 实例根节点 key（path 编码） */
export const milvusNodeKey = (code: string) => encodeNodePath(milvusNodePath(code));

/** milvus 凭证节点 path：实例段后追加凭证段（code=凭证 code，与 locateCode 同源） */
export const milvusAuthCertNodePath = (instCode: string, certCode: string) => [...milvusNodePath(instCode), { kind: MilvusAcKind, code: certCode }];

/** milvus 凭证节点 key（path 编码） */
export const milvusAuthCertNodeKey = (instCode: string, certCode: string) => encodeNodePath(milvusAuthCertNodePath(instCode, certCode));

const getMilvusOpTab = async (milvus: MilvusNodeParams, acCode: string, nodeKey?: string | number) => {
    const tabKey = `milvus.${milvus.code}.${acCode}`;
    // 页签名带上凭证用户名：tabKey 含凭证编码（一个实例多凭证会开多个页签），只写实例名会分不清
    const acUsername = milvus.selectAuthCert?.username;
    return await createResourceOpTab({
        key: tabKey,
        nodeKey,
        name: acUsername ? `${milvus.name} (${acUsername})` : milvus.name,
        component: MilvusOp,
        componentProps: {
            milvusCode: milvus.code,
            acCode,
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

const getMilvusOpTabCompInst = async (milvus: MilvusNodeParams, acCode: string, nodeKey?: string | number): Promise<MilvusOpTabApi | undefined> => {
    return (await getMilvusOpTab(milvus, acCode, nodeKey)).componentInstance as MilvusOpTabApi | undefined;
};

// 授权凭证节点单击：打开独立标签页
registerCommand({
    id: 'milvus.ac.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        try {
            const milvus = (ctx.node.params ?? {}) as MilvusNodeParams;
            const acCode = milvus.selectAuthCert?.code || '';
            // 仅在首次创建时初始化（已存在的标签页只是激活，不重置状态）
            const compRef = await getMilvusOpTabCompInst(milvus, acCode, ctx.node.key);
            compRef?.initMilvus?.(milvus);
        } catch {
            // 打开页签失败已由页签创建流程提示；吞掉拒绝避免树点击产生未处理 Promise 拒绝
        }
    },
});

registerMenu({ command: 'milvus.ac.open', kinds: [MilvusAcKind], trigger: 'click' });

/** 资源列表 VO → milvus 节点显式字段快照（禁止 `...x` 全量展开） */
const toNodeParams = (x: ResourceVO, tagPath: string): MilvusNodeParams => ({
    code: x.code,
    name: x.name,
    host: x.host ?? '',
    port: x.port,
    variant: x.variant,
    status: x.status,
    remark: x.remark,
    authCerts: x.authCerts,
    tagPath,
});

/** 凭证节点显式字段快照：父实例业务字段 + 选中凭证（禁止 `...milvus` 展开） */
const toAuthCertNodeParams = (milvus: MilvusNodeParams, cert: ResourceAuthCert): MilvusNodeParams => ({
    code: milvus.code,
    name: milvus.name,
    host: milvus.host,
    port: milvus.port,
    variant: milvus.variant,
    status: milvus.status,
    remark: milvus.remark,
    authCerts: milvus.authCerts,
    tagPath: milvus.tagPath,
    selectAuthCert: cert,
});

// milvus 实例节点：loadRoots 列出标签下实例，loadChildren 展开实例列出授权凭证
registerContributor({
    kind: MilvusKind,
    resourceType: ResourceTypeEnum.Milvus.value,
    hasChildren: true,
    renderer: NodeMilvus,
    // 节点 key 由 path 派生（milvus:<code>），定位 code 取 params.code（= 实例 code，与 path 末段一致）
    locateCode: (node) => (node.params as MilvusNodeParams).code,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Milvus.value, tagPath ?? '');
        return list.map((x) => ({
            key: milvusNodeKey(x.code),
            path: milvusNodePath(x.code),
            kind: MilvusKind,
            label: x.name,
            params: toNodeParams(x, tagPath ?? ''),
        }));
    },
    loadChildren: async (node) => {
        const milvus = node.params as MilvusNodeParams;
        const authCerts = milvus.authCerts || [];
        const publicCerts = await resolvePublicAuthCertMap(authCerts);
        return authCerts.map((raw: ResourceAuthCert): TreeNodeData => {
            const x = authCertWithDisplayUsername(raw, publicCerts);
            const path = [...node.path, { kind: MilvusAcKind, code: x.code }];
            return {
                key: encodeNodePath(path),
                path,
                kind: MilvusAcKind,
                label: x.username || x.remark || '-',
                icon: AuthCertIcon,
                params: toAuthCertNodeParams(milvus, x),
            };
        });
    },
});

// 授权凭证节点（叶子，单击打开实例操作 tab）：选择场景的终级粒度
registerContributor({
    kind: MilvusAcKind,
    selectable: true,
    renderer: NodeMilvusAc,
    // 凭证节点 params 携带父实例字段快照，定位 code 取凭证自身 name（后端凭证 Code=rac.Name）
    locateCode: (node) => (node.params as MilvusNodeParams).selectAuthCert?.code,
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

/** 从列表行打开 milvus 操作 tab（凭证由公共层选定，未指定时回落首份） */
const openRowMilvusOp = async (row: ResourceVO, certCode?: string) => {
    const ac = (row.authCerts ?? []).find((a) => a.code === certCode) ?? row.authCerts?.[0];
    const acCode = ac?.code || '';
    const selectAuthCert = ac ? authCertWithDisplayUsername(ac, await resolvePublicAuthCertMap([ac])) : ac;
    await getMilvusOpTab(
        {
            code: row.code,
            name: row.name,
            host: row.host ?? '',
            authCerts: row.authCerts,
            selectAuthCert,
        },
        acCode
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
