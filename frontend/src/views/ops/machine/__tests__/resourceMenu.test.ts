import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const { showOverlay, createTab, hasPerm, pageRequest } = vi.hoisted(() => ({
    showOverlay: vi.fn(),
    createTab: vi.fn(),
    hasPerm: vi.fn(() => true),
    pageRequest: vi.fn(),
}));

vi.mock('@/components/auth/auth', () => ({ hasPerm }));
vi.mock('@/router', () => ({ default: { resolve: vi.fn() } }));
// 只替换数据来源与浮层入口：其余底座导出（注册表/命令/树）保留真实实现。
// 注意不能 importOriginal('@/views/ops/resource')：那会触发 resource.ts 的 glob 自注册，
// 把被测模块的命令提前登记，导致 resetCommandsForTest 后二次 import 命中的是缓存模块。
vi.mock('@/views/ops/resource', async () => {
    const base = await import('@/views/ops/resource/base');
    const listResourcesByTag = async (type: number, tagPath: string) => (await pageRequest({ type, tagPath })).list;
    return {
        ...base,
        createResourceOpTab: createTab,
        showResourceOpOverlay: showOverlay,
        resourceApi: { page: { request: pageRequest } },
        listResourcesByTag,
        listSortedResourcesByTag: async (type: number, tagPath: string) =>
            (await listResourcesByTag(type, tagPath)).sort((a: { name: string }, b: { name: string }) => a.name.localeCompare(b.name)),
    };
});
vi.mock('@/views/ops/machine/api', () => ({
    machineApi: {},
}));
import { findTriggerCommand, getContributor, resolveNodeMenu, type TreeCommandCtx, type TreeNode } from '@/views/ops/resource';
import { resetCommandsForTest } from '@/views/ops/resource';
import { machineAuthCertNodeKey, machineAuthCertNodePath, machineNodeKey, machineNodePath } from '../resource/machineNodeModel';

let machineResource: typeof import('../resource');
const items = () => resolveNodeMenu(machineResource.MachineKind);

const makeCtx = (params: Record<string, unknown>): TreeCommandCtx => {
    const node: TreeNode = {
        key: machineNodeKey('aliyun'),
        path: machineNodePath('aliyun'),
        kind: machineResource.MachineKind,
        label: 'aliyun',
        hasChildren: true,
        params,
    };
    return {
        node,
        tree: { locate: async () => {}, refresh: () => {}, expandNode: async () => {}, getNode: () => undefined, version: 0, appendChildren: () => {} },
    };
};

beforeAll(async () => {
    resetCommandsForTest();
    machineResource = await import('../resource');
});

beforeEach(() => {
    vi.clearAllMocks();
    hasPerm.mockReturnValue(true);
});

describe('机器资源树操作菜单', () => {
    it('机器节点同时提供服务、探测、执行任务和磁盘分析入口', () => {
        expect(items().map((item) => item.clickId)).toEqual(
            expect.arrayContaining(['machine.service.manage', 'machine.probe.manage', 'machine.task.center', 'machine.disk.analyze'])
        );
    });

    it('服务与磁盘分析仅对 SSH 机器显示，离线机器不显示磁盘分析', () => {
        const ssh = makeCtx({ code: 'm1', variant: 'ssh', status: 1 });
        const rdp = makeCtx({ code: 'm2', variant: 'rdp', status: 1 });
        const offline = makeCtx({ code: 'm3', variant: 'ssh', status: -1 });
        const byId = (ctx: TreeCommandCtx, id: string) => items().find((item) => item.clickId === id)!;

        expect(byId(ssh, 'machine.service.manage').isHide(ssh)).toBe(false);
        expect(byId(ssh, 'machine.disk.analyze').isHide(ssh)).toBe(false);
        expect(byId(rdp, 'machine.service.manage').isHide(rdp)).toBe(true);
        expect(byId(rdp, 'machine.disk.analyze').isHide(rdp)).toBe(true);
        expect(byId(offline, 'machine.disk.analyze').isHide(offline)).toBe(true);
    });

    it('服务、探测和执行任务遵循功能权限码', () => {
        const ctx = makeCtx({ code: 'm1', variant: 'ssh', status: 1 });
        hasPerm.mockReturnValue(false);

        expect(items().find((item) => item.clickId === 'machine.service.manage')!.isHide(ctx)).toBe(true);
        expect(items().find((item) => item.clickId === 'machine.probe.manage')!.isHide(ctx)).toBe(true);
        expect(items().find((item) => item.clickId === 'machine.task.center')!.isHide(ctx)).toBe(true);
        // 磁盘分析后端端点要求 machine:terminal，无权限时同样隐藏
        expect(items().find((item) => item.clickId === 'machine.disk.analyze')!.isHide(ctx)).toBe(true);
    });

    it('终端回放只在机器开启录制时显示', () => {
        const enabled = makeCtx({ code: 'm1', variant: 'ssh', status: 1, enableRecorder: 1 });
        const disabled = makeCtx({ code: 'm2', variant: 'ssh', status: 1, enableRecorder: 0 });
        const item = items().find((entry) => entry.clickId === 'machine.rec')!;

        expect(item.isHide(enabled)).toBe(false);
        expect(item.isHide(disabled)).toBe(true);
    });

    it('点击菜单复用资源操作弹窗，并带上机器上下文', () => {
        const ctx = makeCtx({ code: 'm1', name: 'aliyun', host: '59.110.115.25', variant: 'ssh', status: 1, selectAuthCert: { code: 'ac1' } });

        items().find((item) => item.clickId === 'machine.service.manage')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.probe.manage')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.task.center')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.disk.analyze')!.onClickFunc(ctx);

        expect(showOverlay).toHaveBeenCalledWith('machine_service', expect.anything(), { machineCode: 'm1', machineName: 'aliyun' });
        expect(showOverlay).toHaveBeenCalledWith('machine_probe', expect.anything(), { machineCode: 'm1', machineName: 'aliyun' });
        expect(showOverlay).toHaveBeenCalledWith('machine_task', expect.anything(), { machineCode: 'm1', machineName: 'aliyun', authCertCode: 'ac1' });
        expect(showOverlay).toHaveBeenCalledWith('machine_disk', expect.anything(), { machineCode: 'm1', machineName: 'aliyun' });
    });

    it('机器树节点预置默认凭证，执行任务创建无需再补选', async () => {
        pageRequest.mockResolvedValue({
            list: [
                {
                    type: 1,
                    code: 'm1',
                    name: 'aliyun',
                    variant: 'ssh',
                    status: 1,
                    host: '59.110.115.25',
                    port: 22,
                    authCerts: [{ code: 'ac1', username: 'root' }],
                },
            ],
            total: 1,
            pageNum: 1,
            pageSize: 200,
        });
        const contributor = getContributor(machineResource.MachineKind)!;

        const nodes = await contributor.loadRoots!('default/');

        expect(nodes?.[0]?.params?.selectAuthCert).toEqual({ code: 'ac1', username: 'root' });
        expect(nodes?.[0]?.key).toBe(machineNodeKey('m1'));
        expect(nodes?.[0]?.path).toEqual(machineNodePath('m1'));
        expect(nodes?.[0]?.params?.tagPath).toBe('default/');
    });

    it('凭证子节点 path/key 按机器路径派生，params 为显式快照', async () => {
        const contributor = getContributor(machineResource.MachineKind)!;
        const parent: TreeNode = {
            key: machineNodeKey('m1'),
            path: machineNodePath('m1'),
            kind: machineResource.MachineKind,
            label: 'aliyun',
            hasChildren: true,
            params: {
                code: 'm1',
                name: 'aliyun',
                host: '59.110.115.25',
                port: 22,
                variant: 'ssh',
                status: 1,
                enableRecorder: 0,
                unknownExtraField: 'should-not-leak',
                authCerts: [{ code: 'ac1', username: 'root' }],
                selectAuthCert: { code: 'ac1', username: 'root' },
            },
        };

        const nodes = await contributor.loadChildren!(parent);

        expect(nodes).toHaveLength(1);
        expect(nodes[0].key).toBe(machineAuthCertNodeKey('m1', 'ac1'));
        expect(nodes[0].path).toEqual(machineAuthCertNodePath('m1', 'ac1'));
        expect(nodes[0].params?.selectAuthCert).toEqual({ code: 'ac1', username: 'root' });
        expect(nodes[0].params).not.toHaveProperty('unknownExtraField');
    });

    // 双击凭证节点是终端的唯一默认入口（菜单里不占一项），命令与工厂接线只能在这里守住
    it('双击授权凭证节点开终端页签，页签带机器编码与凭证名', async () => {
        const ctx = makeCtx({
            code: 'm1',
            name: 'aliyun',
            variant: 'ssh',
            host: '59.110.115.25',
            selectAuthCert: { code: 'ac1', username: 'root' },
        });
        ctx.node.kind = machineResource.MachineAuthCertKind;

        const cmd = findTriggerCommand(ctx.node, ctx.tree, 'dblclick');
        expect(cmd?.id).toBe('machine.terminal.open');
        await cmd!.handler(ctx);

        expect(createTab).toHaveBeenCalledTimes(1);
        const arg = createTab.mock.calls[0][0];
        expect(arg.name).toBe('root@aliyun');
        expect(arg.nodeKey).toBe(ctx.node.key);
        expect(arg.componentProps).toMatchObject({ machineCode: 'm1', authCertCode: 'ac1', variant: 'ssh' });
        // 页签键含凭证名与时间戳：同一机器多凭证不得互相覆盖
        expect(arg.key).toMatch(/^m1\.ac1\.\d+$/);
    });

    it('节点参数缺凭证时不开页签（避免把 undefined 当凭证名传下去）', async () => {
        const ctx = makeCtx({ code: 'm1', name: 'aliyun', variant: 'ssh' });
        ctx.node.kind = machineResource.MachineAuthCertKind;

        const cmd = findTriggerCommand(ctx.node, ctx.tree, 'dblclick');
        // handler 是 async：不 await 的话「取 undefined.name 抛错」会变成无人接住的 rejection，
        // 用例依旧报绿（实测变异如此），所以必须等它结算
        await cmd!.handler(ctx);

        expect(createTab).not.toHaveBeenCalled();
    });
});
