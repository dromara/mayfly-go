import { TagResourceTypeEnum } from '@/common/commonEnum';
import { fetchAllPages } from '@/common/utils/pageFetch';
import type { ResourceAuthCert } from '@/types/common';
import { registerChildProvider, type ChildNodeData, type TreeNode } from '@/views/ops/resource';
import { authCertUsername, resolvePublicAuthCertMap } from '@/views/ops/tag/authCertDisplay';
import { dbApi } from '../api';
import type { Db, DbDbsNodeParams, DbNodeParams } from '../types';
import { DbDbsKind, DbIcon, DbInstKind, dbNodeParams } from './helpers';

/**
 * db 域子节点 provider：实例节点下的「库配置」层。
 *
 * 独立文件由 resourceModules 的 childProviders glob 自动加载（不依赖 db 资源模块入口），
 * 父贡献者（contributors.ts）不再硬编码该子级——新增其他子配置无需改父模块。
 */

const DB_PAGE_SIZE = 200;

/** 从父实例节点取认证凭证映射（保持库记录节点展示的账号后缀，公共引用解析被引用凭证） */
const buildUsernameByCert = (authCerts: ResourceAuthCert[], publicCerts?: Map<string, ResourceAuthCert>): Map<string, string | undefined> => {
    const map = new Map<string, string | undefined>();
    for (const cert of authCerts) {
        if (cert?.code) {
            map.set(cert.code, authCertUsername(cert, publicCerts) || undefined);
        }
    }
    return map;
};

const loadDbDbsChildren = async (node: TreeNode): Promise<ChildNodeData[]> => {
    const params = dbNodeParams<DbNodeParams & { authCerts?: ResourceAuthCert[] }>(node);
    const instCode = (params.instCode || (params.code as string | undefined)) ?? '';
    const tagPath = params.tagPath ?? '';
    const certs = Array.isArray(params.authCerts) ? params.authCerts : [];
    const usernameByCert = buildUsernameByCert(certs, await resolvePublicAuthCertMap(certs));

    // 逐页取全：默认单页 100 条会把超过 100 个库配置静默截断
    const list = await fetchAllPages<Db>(
        (pageNum, pageSize) =>
            dbApi.dbs.request({
                tagPath: `${tagPath}${TagResourceTypeEnum.DbInstance.value}|${instCode}`,
                pageNum,
                pageSize,
            }),
        DB_PAGE_SIZE
    );

    return list.map((x): ChildNodeData => {
        const paramsOut: DbDbsNodeParams = {
            instCode,
            instanceCode: instCode,
            dbCode: x.code,
            name: x.name,
            type: x.type,
            host: x.host,
            port: x.port,
            authCertCode: x.authCertCode,
            username: x.authCertCode ? usernameByCert.get(x.authCertCode) : undefined,
            tagPath,
            database: x.database,
            getDatabaseMode: x.getDatabaseMode,
            remark: x.remark,
        };
        return {
            path: [...node.path, { kind: DbDbsKind, code: x.code }],
            kind: DbDbsKind,
            label: x.name,
            icon: DbIcon,
            params: paramsOut,
        };
    });
};

registerChildProvider({
    id: 'db.dbs',
    parentKinds: [DbInstKind],
    order: 10,
    childKinds: [DbDbsKind],
    loadChildren: loadDbDbsChildren,
});
