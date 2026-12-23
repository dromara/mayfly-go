import { describe, expect, it, vi } from 'vitest';

/**
 * 终端/RDP 连接地址的 context-path 回归锁。
 *
 * 缺陷形态（读码 + 真机路径核对发现）：RDP 直接把 `/api/machines/rdp/...` 交给
 * guacamole 的 WebSocketTunnel，而它不走 axios baseURL，配置了 context-path 的部署会丢掉
 * 前缀（握手 404）；不带 context-path 时又完全正常，所以这类问题只在子路径部署那天才暴露。
 * 对照：SSH 终端返回的是「待拼接的相对路径」，由 createWebSocket 统一前置 baseWsUrl。
 */
vi.mock('@/common/config', () => ({
    default: {
        baseApiUrl: 'http://host:18888/devops/api',
        baseWsUrl: 'ws://host:18888/devops/api',
    },
}));

const { getMachineRdpSocketUrl, getMachineTerminalSocketUrl, buildFileDownloadUrl } = await import('../api');

describe('机器终端连接地址与 context-path', () => {
    it('RDP ws 地址必须自带前缀（它不经请求封装二次拼接）', () => {
        expect(getMachineRdpSocketUrl('ac1')).toBe('ws://host:18888/devops/api/machines/rdp/ac1');
    });

    it('RDP ws 地址不得退化成站点根绝对路径（丢前缀即握手 404）', () => {
        expect(getMachineRdpSocketUrl('ac1').startsWith('/')).toBe(false);
    });

    it('SSH 终端返回相对路径，由 createWebSocket 前置 baseWsUrl，不得含 /api 前缀', () => {
        const url = getMachineTerminalSocketUrl('ac1');
        expect(url).toBe('/machines/terminal/ac1');
        expect(url).not.toContain('/api');
    });

    it('文件下载走 baseApiUrl，保留 context-path', () => {
        const url = buildFileDownloadUrl({ machineCode: 'machine_7', fileId: 9, path: '/tmp/a', authCertName: 'ac1', variant: 'ssh' });
        expect(url.startsWith('http://host:18888/devops/api/machines/machine_7/files/9/download?')).toBe(true);
    });
});
