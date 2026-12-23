import { ResourceTypeEnum } from '@/common/commonEnum';
import type { ResourceAuthCert } from '@/types/common';
import { MachineProtocolEnum } from '../enums';
import type { ResourceVO } from '@/views/ops/resource';

/** 机器资源树节点参数与节点元信息（kind/图标/默认凭证口径），贡献者与菜单/选中树共用。 */
export interface MachineNodeParams {
    code: string;
    name: string;
    host: string;
    port?: number;
    variant: string;
    status?: number;
    enableRecorder?: number;
    username?: string;
    tagPath?: string;
    selectAuthCert?: ResourceAuthCert;
    authCerts?: ResourceAuthCert[];
    extra?: Record<string, unknown>;
    [key: string]: unknown;
}

export const MachineIcon = {
    name: ResourceTypeEnum.Machine.extra.icon,
    color: ResourceTypeEnum.Machine.extra.iconColor,
};

export const FileIcon = { name: 'FolderOpened', color: 'var(--el-color-warning)' };
export const AuthCertIcon = { name: 'Ticket', color: 'var(--el-color-primary)' };

/**
 * machine 资源树节点 kind 常量（贡献者协议字符串，跨模块复用如 MachineSelectTree）
 */
export const MachineKind = 'machine';
export const MachineAuthCertKind = 'machine-auth-cert';

export const isSshVariant = (variant?: string) => variant === MachineProtocolEnum.Ssh.value;

/** 机器默认（第一份）授权凭证 */
export const firstAuthCert = (row: { authCerts?: ResourceAuthCert[] }) => row.authCerts?.[0];

export const toNodeParams = (x: ResourceVO): MachineNodeParams => {
    const first = firstAuthCert(x);
    const enableRecorder = Number(x.extra?.enableRecorder ?? 0) == 1 ? 1 : 0;
    return {
        ...x,
        host: x.host ?? '',
        variant: x.variant ?? '',
        selectAuthCert: first,
        username: first?.username,
        enableRecorder,
    };
};
