import { ResourceTypeEnum } from '@/common/commonEnum';
import type { ResourceAuthCert } from '@/types/common';
import { authCertWithDisplayUsername } from '@/views/ops/tag/authCertDisplay';
import { encodeNodePath, type LocateChild, type ResourceVO, type TreeNodeData } from '@/views/ops/resource';
import { MachineProtocolEnum } from '../enums';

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

/** 资源列表 VO → 机器节点显式字段快照（禁止 `...x` 全量展开） */
export const toNodeParams = (x: ResourceVO, tagPath = '', publicCerts?: Map<string, ResourceAuthCert>): MachineNodeParams => {
    // 公共引用行把展示用户名换成被引用公共凭证的可读用户名，后续节点渲染与命令直接用快照字段
    const authCerts = x.authCerts?.map((c) => authCertWithDisplayUsername(c, publicCerts));
    const first = authCerts?.[0];
    const enableRecorder = Number(x.extra?.enableRecorder ?? 0) == 1 ? 1 : 0;
    return {
        code: x.code,
        name: x.name,
        host: x.host ?? '',
        port: x.port,
        variant: x.variant ?? '',
        status: x.status,
        enableRecorder,
        username: first?.username,
        tagPath,
        authCerts,
        extra: x.extra,
        selectAuthCert: first,
    };
};

/** 机器根节点 path 段（唯一编码真源） */
export const machineNodePath = (code: string): LocateChild[] => [{ kind: MachineKind, code }];

/** 机器根节点 key（path 编码） */
export const machineNodeKey = (code: string) => encodeNodePath(machineNodePath(code));

/** 凭证节点 path：机器段后追加凭证段（code=凭证 code，与 locateCode 一致） */
export const machineAuthCertNodePath = (machineCode: string, certCode: string): LocateChild[] => [
    ...machineNodePath(machineCode),
    { kind: MachineAuthCertKind, code: certCode },
];

/** 凭证节点 key（path 编码，供外部定位/测试复用） */
export const machineAuthCertNodeKey = (machineCode: string, certCode: string) => encodeNodePath(machineAuthCertNodePath(machineCode, certCode));

/** 凭证节点显式字段快照：父机器业务字段 + 选中凭证（禁止 `...machine` 展开） */
const toAuthCertNodeParams = (machine: MachineNodeParams, cert: ResourceAuthCert): MachineNodeParams => ({
    code: machine.code,
    name: machine.name,
    host: machine.host,
    port: machine.port,
    variant: machine.variant,
    status: machine.status,
    enableRecorder: machine.enableRecorder,
    username: machine.username,
    tagPath: machine.tagPath,
    selectAuthCert: cert,
    authCerts: machine.authCerts,
    extra: machine.extra,
});

/** 机器节点下的授权凭证子节点（path 基于父节点 path 追加凭证段，key 由 path 派生） */
export const buildMachineAuthCertNodes = (machine: MachineNodeParams, parentPath: LocateChild[]): TreeNodeData[] =>
    (machine.authCerts || []).map((x: ResourceAuthCert) => {
        const path = [...parentPath, { kind: MachineAuthCertKind, code: x.code }];
        return {
            key: encodeNodePath(path),
            path,
            kind: MachineAuthCertKind,
            label: x.username || x.remark || '-',
            icon: AuthCertIcon,
            disabled: machine.status == -1 && isSshVariant(machine.variant),
            params: toAuthCertNodeParams(machine, x),
        };
    });
