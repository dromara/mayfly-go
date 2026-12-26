import { ResourceTypeEnum } from '@/common/commonEnum';
import { Msg } from '@/hooks/useI18n';
import router from '@/router';
import { machineApi } from '@/views/ops/machine/api';
import { MachineProtocolEnum } from '@/views/ops/machine/enums';
import { defineResourceConfig } from '@/views/ops/resource';
import { authCertTargets } from '@/views/ops/resource';
import type { ResourceAction, ResourceActionContext } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import { createResourceOpTab, showResourceOpOverlay } from '@/views/ops/resource';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx, type TreeNode } from '@/views/ops/resource';
import { registerRefLeaf } from '@/views/ops/resource';
import type { ResourceAuthCert } from '@/types/common';
import { loadAuthCertDisplayUsername, resolvePublicAuthCertMap } from '@/views/ops/tag/authCertDisplay';
import {
    buildMachineAuthCertNodes,
    FileIcon,
    MachineIcon,
    MachineKind,
    machineNodeKey,
    machineNodePath,
    MachineAuthCertKind,
    firstAuthCert,
    isSshVariant,
    toNodeParams,
    type MachineNodeParams,
} from './machineNodeModel';
import {
    TerminalTab,
    TerminalTabLabel,
    FileTab,
    ScriptManage,
    MachineDetailDialog,
    MachineStatsComp,
    ProcessList,
    ServiceManage,
    ProbeManage,
    ExecTaskCenter,
    DiskAnalyzeDialog,
    MachineRec,
    NodeMachineAc,
    BatchRunDialog,
    BatchFileDialog,
    MachineHealthDialog,
    MachineLiveStatsCell,
    MachineLiveFsCell,
} from './machineLazyComponents';
import { loadMachineStats } from './machineStats';

export { MachineKind, MachineAuthCertKind } from './machineNodeModel';
export type { MachineNodeParams } from './machineNodeModel';

/** 命令回调统一取参（node.params 可选，machine 节点均携带 params） */
const machineParams = (node: TreeNode) => (node.params ?? {}) as MachineNodeParams;

/** 创建终端 tab（双击凭证节点与"打开终端"菜单共用） */
const openTerminalTab = async (ctx: TreeCommandCtx) => {
    const m = machineParams(ctx.node);
    const ac = m.selectAuthCert;
    // 命令只挂在凭证节点上（params 必带 selectAuthCert）；缺失时静默返回，避免取 undefined.name 抛错
    if (!ac) {
        return;
    }
    const key = `${m.code}.${ac.code}.${new Date().getTime()}`;
    createResourceOpTab({
        key,
        nodeKey: ctx.node.key,
        name: `${ac.username}@${m.name}`,

        component: TerminalTab,
        componentProps: {
            tabKey: key,
            machineCode: m.code,
            authCertCode: ac.code,
            variant: m.variant,
        },

        tabComponent: TerminalTabLabel,
        tabComponentProps: {
            icon: MachineIcon,
            status: 'disconnected',
        },
    });
};

// ---------------------------------- 命令注册 ----------------------------------

// 双击凭证节点打开终端
registerCommand({
    id: 'machine.terminal.open',
    txt: '',
    handler: openTerminalTab,
});

registerCommand({
    id: 'machine.terminal.menu',
    txt: 'machine.openTerminal',
    icon: 'Monitor',
    handler: openTerminalTab,
});

registerCommand({
    id: 'machine.terminal.newTab',
    txt: 'machine.newTabOpenTerminal',
    icon: 'Monitor',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        const ac = m.selectAuthCert?.code || '';

        if (isSshVariant(m.variant)) {
            const { href } = router.resolve({
                path: `/machine/terminal`,
                query: {
                    ac,
                    name: m.name,
                },
            });
            window.open(href, '_blank', 'noopener,noreferrer');
            return;
        }
        if (m.variant == MachineProtocolEnum.Rdp.value) {
            const { href } = router.resolve({
                path: `/machine/terminal-rdp`,
                query: {
                    machineCode: m.code,
                    ac: ac,
                    name: m.name,
                },
            });
            window.open(href, '_blank', 'noopener,noreferrer');
            return;
        }
        // VNC 没有独立页面（terminal-rdp 页固定按 rdp 协议渲染），改开工作区终端页签（按 variant 渲染）
        await openTerminalTab(ctx);
    },
});

registerCommand({
    id: 'machine.file.manage',
    txt: 'machine.fileManage',
    icon: 'FolderOpened',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        const acCode = m.selectAuthCert?.code || '';

        // 直接打开文件管理 tab，FileTab 内部会处理配置选择
        const tabKey = `${m.code}.${acCode}`;
        createResourceOpTab({
            key: tabKey,
            nodeKey: ctx.node.key,
            name: `${m.selectAuthCert?.username || ''}@${m.name}`,
            component: FileTab,
            tabComponentProps: {
                icon: FileIcon,
            },
            componentProps: {
                tabKey: tabKey,
                machineCode: m.code,
                authCertCode: acCode,
                variant: m.variant,
            },
        });
    },
});

registerCommand({
    id: 'machine.script.manage',
    txt: 'machine.scriptManage',
    icon: 'Files',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);

        // 显示脚本管理弹窗（已存在则更新 props，否则注册）
        showResourceOpOverlay('script_manage', ScriptManage, {
            machineCode: m.code,
            authCertCode: m.selectAuthCert?.code || '',
            title: `${m.name} => ${m.selectAuthCert?.username || ''}@${m.host}`,
        });
    },
});

registerCommand({
    id: 'machine.detail',
    txt: 'common.detail',
    icon: 'More',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);

        // 显示机器详情弹窗（已存在则更新 props，否则注册）
        showResourceOpOverlay('machine_detail', MachineDetailDialog, {
            code: m.code,
        });
    },
});

registerCommand({
    id: 'machine.status',
    txt: 'common.status',
    icon: 'Compass',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);

        // 显示机器状态弹窗
        showResourceOpOverlay('machine_stats', MachineStatsComp, {
            machineCode: m.code,
            title: `${m.name} => ${m.host}`,
        });
    },
});

registerCommand({
    id: 'machine.process',
    txt: 'machine.process',
    icon: 'DataLine',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);

        // 显示进程列表弹窗
        showResourceOpOverlay('machine_process', ProcessList, {
            machineCode: m.code,
            title: `${m.name} => ${m.host}`,
        });
    },
});

registerCommand({
    id: 'machine.service.manage',
    txt: 'machine.serviceManage',
    icon: 'Setting',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        showResourceOpOverlay('machine_service', ServiceManage, {
            machineCode: m.code,
            machineName: m.name,
        });
    },
});

registerCommand({
    id: 'machine.probe.manage',
    txt: 'machine.probeManage',
    icon: 'Compass',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        showResourceOpOverlay('machine_probe', ProbeManage, {
            machineCode: m.code,
            machineName: m.name,
        });
    },
});

registerCommand({
    id: 'machine.task.center',
    txt: 'machine.taskCenter',
    icon: 'Tickets',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        showResourceOpOverlay('machine_task', ExecTaskCenter, {
            machineCode: m.code,
            machineName: m.name,
            authCertCode: m.selectAuthCert?.code || '',
        });
    },
});

registerCommand({
    id: 'machine.disk.analyze',
    txt: 'machine.diskAnalyze',
    icon: 'FolderOpened',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);
        showResourceOpOverlay('machine_disk', DiskAnalyzeDialog, {
            machineCode: m.code,
            machineName: m.name,
        });
    },
});

registerCommand({
    id: 'machine.rec',
    txt: 'machine.terminalPlayback',
    icon: 'Compass',
    handler: async (ctx: TreeCommandCtx) => {
        const m = machineParams(ctx.node);

        showResourceOpOverlay('machine_rec', MachineRec, {
            machineCode: m.code,
            title: `${m.name} => ${m.host}`,
        });
    },
});

// ---------------------------------- 菜单挂载 ----------------------------------

const isSsh = (ctx: TreeCommandCtx) => isSshVariant(ctx.node.params?.variant as string | undefined);

registerMenu({ command: 'machine.detail', kinds: [MachineKind], order: 1 });
registerMenu({ command: 'machine.status', kinds: [MachineKind], order: 2, permission: 'machine:terminal', when: isSsh });
registerMenu({ command: 'machine.process', kinds: [MachineKind], order: 3, permission: 'machine:terminal', when: isSsh });
registerMenu({ command: 'machine.service.manage', kinds: [MachineKind], order: 4, permission: 'machine:service:view', when: isSsh });
registerMenu({ command: 'machine.probe.manage', kinds: [MachineKind], order: 5, permission: 'machine:probe' });
registerMenu({ command: 'machine.task.center', kinds: [MachineKind], order: 6, permission: 'machine:task' });
registerMenu({ command: 'machine.disk.analyze', kinds: [MachineKind], order: 7, permission: 'machine:terminal', when: (ctx) => isSsh(ctx) && ctx.node.params?.status != -1 });
// 终端回放：仅开启录制（enableRecorder == 1）时显示
registerMenu({ command: 'machine.rec', kinds: [MachineKind], order: 8, permission: 'machine:update', when: (ctx) => ctx.node.params?.enableRecorder == 1 });

registerMenu({ command: 'machine.terminal.menu', kinds: [MachineAuthCertKind], order: 1, permission: 'machine:terminal' });
registerMenu({ command: 'machine.terminal.newTab', kinds: [MachineAuthCertKind], order: 2, permission: 'machine:terminal' });
registerMenu({ command: 'machine.file.manage', kinds: [MachineAuthCertKind], order: 3, permission: 'machine:file' });
registerMenu({ command: 'machine.script.manage', kinds: [MachineAuthCertKind], order: 4, permission: 'machine:script', when: isSsh });
registerMenu({ command: 'machine.terminal.open', kinds: [MachineAuthCertKind], trigger: 'dblclick' });

// ---------------------------------- 贡献者注册 ----------------------------------

// 机器节点：loadRoots 供标签节点展开（列出标签下机器），loadChildren 展开机器列出授权凭证
registerContributor({
    kind: MachineKind,
    resourceType: ResourceTypeEnum.Machine.value,
    hasChildren: true,
    icon: MachineIcon,
    locateCode: (node) => (node.params as MachineNodeParams).code,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Machine.value, tagPath ?? '');
        const publicCerts = await resolvePublicAuthCertMap(list.flatMap((x) => x.authCerts ?? []));
        return list.map((x) => ({
            key: machineNodeKey(x.code),
            path: machineNodePath(x.code),
            kind: MachineKind,
            label: x.name,
            icon: MachineIcon,
            disabled: x.status == -1 && isSshVariant(x.variant),
            params: toNodeParams(x, tagPath ?? '', publicCerts),
        }));
    },
    loadChildren: async (node) => buildMachineAuthCertNodes(node.params as MachineNodeParams, node.path),
});

// 授权凭证节点（叶子，双击打开终端）：选择/引用场景的终级粒度（选到凭证才是完整授权目标）
registerContributor({
    kind: MachineAuthCertKind,
    selectable: true,
    renderer: NodeMachineAc,
    // 凭证节点显式携带父机器字段，定位 code 必须取凭证自身 name（后端凭证 Code=rac.Name），不能取 params.code
    locateCode: (node) => (node.params as MachineNodeParams).selectAuthCert?.code,
});

// 引用叶子：AI `@` 引用等场景选到凭证即完整引用（机器命令的 authCertCode 参数不再缺失触发中断补全）
registerRefLeaf({
    kind: MachineAuthCertKind,
    rootResourceTypes: [ResourceTypeEnum.Machine.value],
    build: (m) => {
        // 凭证叶子 params = 父机器字段 + selectAuthCert（显式字段快照）
        const cert = m.selectAuthCert || {};
        const username = String(cert.username || '');
        return {
            resourceType: 'machine',
            label: username ? `${m.name}(${username})` : String(m.name ?? ''),
            // 端点取统一资源模型的 host/port（节点参数里没有 ip 字段）
            description: username ? `${username}@${m.host}:${m.port}` : `${m.host}:${m.port}`,
            extra: {
                code: String(m.code ?? ''),
                ip: String(m.host ?? ''),
                port: String(m.port ?? ''),
                authCertCode: String(cert.code ?? ''),
                username,
            },
        };
    },
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

const openRowTerminalTab = async (row: ResourceVO, certCode?: string) => {
    const ac = certOf(row, certCode);
    const username = await loadAuthCertDisplayUsername(ac);
    const key = `${row.code}.${ac?.code ?? ''}.${Date.now()}`;
    createResourceOpTab({
        key,
        name: `${username}@${row.name}`,
        component: TerminalTab,
        componentProps: {
            tabKey: key,
            machineCode: row.code,
            authCertCode: ac?.code ?? '',
            variant: row.variant,
        },
        tabComponent: TerminalTabLabel,
        tabComponentProps: {
            icon: MachineIcon,
            status: 'disconnected',
        },
    });
};

const openRowFileTab = async (row: ResourceVO, certCode?: string) => {
    const ac = certOf(row, certCode);
    const username = await loadAuthCertDisplayUsername(ac);
    const tabKey = `${row.code}.${ac?.code ?? ''}`;
    createResourceOpTab({
        key: tabKey,
        name: `${username}@${row.name}`,
        component: FileTab,
        tabComponentProps: { icon: FileIcon },
        componentProps: {
            tabKey,
            machineCode: row.code,
            authCertCode: ac?.code ?? '',
            variant: row.variant,
        },
    });
};

const openRowRdpNewTab = (row: ResourceVO, certCode?: string) => {
    const ac = certOf(row, certCode);
    const { href } = router.resolve({
        path: `/machine/terminal-rdp`,
        query: { machineCode: row.code, ac: ac?.code ?? '', name: row.name },
    });
    window.open(href, '_blank', 'noopener,noreferrer');
};

const rowAuthCertCode = (row: ResourceVO) => firstAuthCert(row)?.code ?? '';

/** 按选定的凭证编码取凭证（未选或失配时回落首个凭证，与页签取数同一口径） */
const certOf = (row: ResourceVO, code?: string) => (row.authCerts ?? []).find((a) => a.code === code) ?? firstAuthCert(row);

const machineRowActions: ResourceAction[] = [
    {
        key: 'terminal',
        labelKey: 'machine.protocolSsh',
        perm: 'machine:terminal',
        show: (row) => isSshVariant(row?.variant),
        disabled: (row) => row?.status == -1 || !firstAuthCert(row ?? {}),
        needs: authCertTargets,
        scope: 'workspace',
        handler: ({ row, target }) => (row ? void openRowTerminalTab(row, target?.value) : undefined),
    },
    {
        key: 'rdp',
        labelKey: 'machine.protocolRdp',
        perm: 'machine:terminal',
        show: (row) => row?.variant == MachineProtocolEnum.Rdp.value,
        disabled: (row) => row?.status == -1 || !firstAuthCert(row ?? {}),
        // 非 workspace（新窗口）：不声明 needs，handler 内按首个凭证回落，避免多凭证时被拦截无响应
        handler: ({ row }) => row && openRowRdpNewTab(row),
    },
    {
        key: 'vnc',
        labelKey: 'machine.protocolVnc',
        perm: 'machine:terminal',
        show: (row) => row?.variant == MachineProtocolEnum.Vnc.value,
        disabled: (row) => row?.status == -1 || !firstAuthCert(row ?? {}),
        // VNC 无独立页面：terminal-rdp 页不传 variant、恒按 rdp 协议渲染，VNC 机器会被错当 RDP 连接；
        // 这里开工作区终端页签（TerminalTab 按 variant 交给 MachineRdp 走 VNC 分支）
        handler: ({ row }) => (row ? void openRowTerminalTab(row) : undefined),
    },
    {
        key: 'file',
        labelKey: 'machine.file',
        type: 'success',
        perm: 'machine:file',
        disabled: (row) => row?.status == -1 || !firstAuthCert(row ?? {}),
        needs: authCertTargets,
        scope: 'workspace',
        handler: ({ row, target }) => (row ? void openRowFileTab(row, target?.value) : undefined),
    },
    {
        key: 'script',
        labelKey: 'machine.script',
        type: 'warning',
        perm: 'machine:script',
        show: (row) => isSshVariant(row?.variant),
        disabled: (row) => row?.status == -1,
        // 浮层动作：不声明 needs，按首个凭证回落（多凭证时也能打开）
        handler: async ({ row }) => {
            if (!row) return;
            const ac = certOf(row);
            const username = await loadAuthCertDisplayUsername(ac);
            showResourceOpOverlay('script_manage', ScriptManage, {
                machineCode: row.code,
                authCertCode: ac?.code ?? '',
                title: `${row.name} => ${username}@${row.host}`,
            });
        },
    },
    // 注：不在此声明机器专属「详情」。统一列表的操作列已带公共「详情」（ResourceDetailDrawer：
    // 基础信息 + 类型字段 + 授权凭证 + 审计信息），再声明一个同 key 动作会让行内出现两个「详情」；
    // 树节点右键的 machine.detail 是另一个挂载面，保留其专属弹窗。
    {
        key: 'process',
        labelKey: 'machine.process',
        // 进程列表走 GET /machines/:code/process，与终端同码
        perm: 'machine:terminal',
        show: (row) => isSshVariant(row?.variant),
        disabled: (row) => row?.status == -1,
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_process', ProcessList, {
                machineCode: row.code,
                title: `${row.name} => ${row.host}`,
            });
        },
    },
    {
        key: 'service',
        labelKey: 'machine.serviceManage',
        perm: 'machine:service:view',
        show: (row) => isSshVariant(row?.variant),
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_service', ServiceManage, { machineCode: row.code, machineName: row.name });
        },
    },
    {
        key: 'probe',
        labelKey: 'machine.probeManage',
        perm: 'machine:probe',
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_probe', ProbeManage, { machineCode: row.code, machineName: row.name });
        },
    },
    {
        key: 'task',
        labelKey: 'machine.taskCenter',
        perm: 'machine:task',
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_task', ExecTaskCenter, {
                machineCode: row.code,
                machineName: row.name,
                authCertCode: rowAuthCertCode(row),
            });
        },
    },
    {
        key: 'diskAnalyze',
        labelKey: 'machine.diskAnalyze',
        // 磁盘分析走 POST /machines/:code/disk-analyze，与终端同码
        perm: 'machine:terminal',
        show: (row) => isSshVariant(row?.variant) && row?.status != -1,
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_disk', DiskAnalyzeDialog, { machineCode: row.code, machineName: row.name });
        },
    },
    {
        key: 'terminalRec',
        labelKey: 'machine.terminalPlayback',
        perm: 'machine:update',
        show: (row) => Number(row?.extra?.enableRecorder ?? 0) == 1,
        handler: ({ row }) => {
            if (!row) return;
            showResourceOpOverlay('machine_rec', MachineRec, {
                machineCode: row.code,
                title: `${row.name} => ${row.host}`,
            });
        },
    },
];

const requireSelectedRows = (ctx: ResourceActionContext, action: () => void) => {
    if (!ctx.rows?.length) {
        Msg.warning('machine.selectMachineFirst');
        return;
    }
    action();
};

// 机器专属工具统一折进一个带文字的分组：四个按钮在中英文下宽度差很多，全摊开会让工具条
// 在英文态换行（与中文态形态不一致）。分组名按内容命名，不是无信息的「更多」。
const MACHINE_TOOLS_GROUP = { id: 'machineTools', labelKey: 'machine.toolbarGroup', icon: 'operation' };

const machineToolbarActions: ResourceAction[] = [
    {
        key: 'hostKeys',
        group: MACHINE_TOOLS_GROUP,
        labelKey: 'machine.hostKeys',
        icon: 'key',
        perm: 'machine:update',
        handler: () => router.push({ path: '/machine/security' }),
    },
    {
        key: 'batchRunCmd',
        group: MACHINE_TOOLS_GROUP,
        labelKey: 'machine.batchRunCmd',
        icon: 'operation',
        type: 'warning',
        perm: 'machine:terminal',
        handler: (ctx) =>
            requireSelectedRows(ctx, () => {
                showResourceOpOverlay('machine_batch_run', BatchRunDialog, { machines: ctx.rows ?? [] });
            }),
    },
    {
        key: 'batchFile',
        group: MACHINE_TOOLS_GROUP,
        labelKey: 'machine.batchFile',
        icon: 'upload',
        type: 'warning',
        perm: 'machine:terminal',
        handler: (ctx) =>
            requireSelectedRows(ctx, () => {
                showResourceOpOverlay('machine_batch_file', BatchFileDialog, { machines: ctx.rows ?? [] });
            }),
    },
    {
        key: 'healthOverview',
        group: MACHINE_TOOLS_GROUP,
        labelKey: 'machine.healthOverview',
        icon: 'data-line',
        perm: 'machine:update',
        handler: () => showResourceOpOverlay('machine_health', MachineHealthDialog, {}),
    },
];

export default defineResourceConfig({
    order: 1,
    resourceType: ResourceTypeEnum.Machine.value,
    list: {
        liveColumns: [
            {
                key: 'stats',
                labelKey: 'machine.runningStat',
                minWidth: 170,
                loader: loadMachineStats,
                component: MachineLiveStatsCell,
            },
            {
                key: 'fs',
                labelKey: 'machine.fs',
                minWidth: 200,
                loader: loadMachineStats,
                component: MachineLiveFsCell,
            },
        ],
        toolbarActions: machineToolbarActions,
        rowActions: machineRowActions,
    },
});
