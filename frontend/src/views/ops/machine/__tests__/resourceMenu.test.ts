import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const { showOverlay, hasPerm } = vi.hoisted(() => ({
    showOverlay: vi.fn(),
    hasPerm: vi.fn(() => true),
}));

vi.mock('@/components/auth/auth', () => ({ hasPerm }));
vi.mock('@/router', () => ({ default: { resolve: vi.fn() } }));
vi.mock('@/views/ops/resource/resourceOp', () => ({
    createResourceOpTab: vi.fn(),
    showResourceOpOverlay: showOverlay,
}));
vi.mock('@/views/ops/machine/api', () => ({
    machineApi: {
        list: { request: vi.fn() },
    },
}));

import { machineApi } from '@/views/ops/machine/api';
import { getContributor, resolveNodeMenu, type TreeCommandCtx, type TreeNode } from '@/views/ops/resource/tree';
import { resetCommandsForTest } from '@/views/ops/resource/tree/commands';

let machineResource: typeof import('../resource');
const items = () => resolveNodeMenu(machineResource.MachineKind);

const makeCtx = (params: Record<string, unknown>): TreeCommandCtx => {
    const node: TreeNode = {
        key: 'aliyun',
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
        const ssh = makeCtx({ id: 1, protocol: 1, status: 1 });
        const rdp = makeCtx({ id: 2, protocol: 2, status: 1 });
        const offline = makeCtx({ id: 3, protocol: 1, status: -1 });
        const byId = (ctx: TreeCommandCtx, id: string) => items().find((item) => item.clickId === id)!;

        expect(byId(ssh, 'machine.service.manage').isHide(ssh)).toBe(false);
        expect(byId(ssh, 'machine.disk.analyze').isHide(ssh)).toBe(false);
        expect(byId(rdp, 'machine.service.manage').isHide(rdp)).toBe(true);
        expect(byId(rdp, 'machine.disk.analyze').isHide(rdp)).toBe(true);
        expect(byId(offline, 'machine.disk.analyze').isHide(offline)).toBe(true);
    });

    it('服务、探测和执行任务遵循功能权限码', () => {
        const ctx = makeCtx({ id: 1, protocol: 1, status: 1 });
        hasPerm.mockReturnValue(false);

        expect(items().find((item) => item.clickId === 'machine.service.manage')!.isHide(ctx)).toBe(true);
        expect(items().find((item) => item.clickId === 'machine.probe.manage')!.isHide(ctx)).toBe(true);
        expect(items().find((item) => item.clickId === 'machine.task.center')!.isHide(ctx)).toBe(true);
        expect(items().find((item) => item.clickId === 'machine.disk.analyze')!.isHide(ctx)).toBe(false);
    });

    it('终端回放只在机器开启录制时显示', () => {
        const enabled = makeCtx({ id: 1, protocol: 1, status: 1, enableRecorder: 1 });
        const disabled = makeCtx({ id: 2, protocol: 1, status: 1, enableRecorder: 0 });
        const item = items().find((entry) => entry.clickId === 'machine.rec')!;

        expect(item.isHide(enabled)).toBe(false);
        expect(item.isHide(disabled)).toBe(true);
    });

    it('点击菜单复用资源操作弹窗，并带上机器上下文', () => {
        const ctx = makeCtx({ id: 7, code: 'm1', name: 'aliyun', ip: '59.110.115.25', protocol: 1, status: 1, selectAuthCert: { name: 'ac1' } });

        items().find((item) => item.clickId === 'machine.service.manage')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.probe.manage')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.task.center')!.onClickFunc(ctx);
        items().find((item) => item.clickId === 'machine.disk.analyze')!.onClickFunc(ctx);

        expect(showOverlay).toHaveBeenCalledWith('machine_service', expect.anything(), { machineId: 7, machineName: 'aliyun' });
        expect(showOverlay).toHaveBeenCalledWith('machine_probe', expect.anything(), { machineId: 7, machineName: 'aliyun' });
        expect(showOverlay).toHaveBeenCalledWith('machine_task', expect.anything(), { machineId: 7, machineName: 'aliyun', authCertName: 'ac1' });
        expect(showOverlay).toHaveBeenCalledWith('machine_disk', expect.anything(), { machineId: 7, machineName: 'aliyun' });
    });

    it('机器树节点预置默认凭证，执行任务创建无需再补选', async () => {
        vi.mocked(machineApi.list.request).mockResolvedValue({
            list: [{ id: 7, code: 'm1', name: 'aliyun', authCerts: [{ name: 'ac1', username: 'root' }] }],
        } as never);
        const contributor = getContributor(machineResource.MachineKind)!;

        const nodes = await contributor.loadRoots!('default/');

        expect(nodes?.[0]?.params?.selectAuthCert).toEqual({ name: 'ac1', username: 'root' });
    });
});
