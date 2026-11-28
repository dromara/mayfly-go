import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * 运行期配置推导（common/config.ts）的回归锁。
 *
 * 缺陷形态：无 __APP_CONFIG__ 注入时（vite dev / 第三方静态托管），旧 fallback 按 location.pathname
 * 猜 context-path——深链刷新（/db/instance 无尾斜杠）会被误当成前缀，baseApiUrl 拼成
 * host/db/instance/api，绕过 dev 代理全部接口 404。正确判据是 <base> 标签解析后的目录
 * （document.baseURI）：dev 下 base href="/" 即站点根；托管方改写 base 则得到其前缀目录。
 */
function setupGlobals(opts: {
    ctx?: string;
    host?: string;
    protocol?: string;
    pathname?: string;
    baseURI?: string;
    globalConfig?: Record<string, string>;
}) {
    const host = opts.host ?? 'h:18888';
    const protocol = opts.protocol ?? 'http:';
    vi.stubGlobal('window', {
        location: { host, pathname: opts.pathname ?? '/' },
        __APP_CONFIG__: opts.ctx === undefined ? undefined : { CTX_PATH: opts.ctx },
        globalConfig: opts.globalConfig,
    });
    vi.stubGlobal('location', { protocol, host });
    vi.stubGlobal('document', { baseURI: opts.baseURI ?? `${protocol}//${host}/` });
}

async function importConfig() {
    vi.resetModules();
    return (await import('@/common/config')).default;
}

afterEach(() => {
    vi.unstubAllGlobals();
});

describe('运行期配置 baseApiUrl/baseWsUrl 推导', () => {
    it('后端注入 CTX_PATH 时以前缀为准（生产主路径）', async () => {
        setupGlobals({ ctx: '/devops' });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h:18888/devops/api');
        expect(config.baseWsUrl).toBe('ws://h:18888/devops/api');
    });

    it('注入空 CTX_PATH 时走站点根', async () => {
        setupGlobals({ ctx: '' });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h:18888/api');
    });

    it('https 部署 ws 地址自动升级 wss', async () => {
        setupGlobals({ ctx: '/devops', protocol: 'https:' });
        const config = await importConfig();
        expect(config.baseWsUrl).toBe('wss://h:18888/devops/api');
    });

    it('无注入 + dev 深链刷新：必须按 <base> 推导为站点根，不能把路由路径当前缀', async () => {
        setupGlobals({ host: 'h:8889', pathname: '/db/instance', baseURI: 'http://h:8889/' });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h:8889/api');
        expect(config.baseWsUrl).toBe('ws://h:8889/api');
    });

    it('无注入 + 第三方托管改写了 base：按 base 目录得到前缀（深链不影响）', async () => {
        setupGlobals({ host: 'h', pathname: '/devops/db/instance', baseURI: 'http://h/devops/' });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h/devops/api');
    });

    it('globalConfig 空串覆盖（默认 config.js 形态）应回退推导，不能拼出空 host', async () => {
        setupGlobals({ ctx: '/devops', globalConfig: { BaseApiUrl: '', BaseWsUrl: '' } });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h:18888/devops/api');
        expect(config.baseWsUrl).toBe('ws://h:18888/devops/api');
    });

    it('无注入 + 多级前缀 base：按 base 目录得到 /a/b（深链不影响）', async () => {
        setupGlobals({ host: 'h', pathname: '/a/b/db/instance', baseURI: 'http://h/a/b/' });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://h/a/b/api');
    });

    it('globalConfig 显式覆盖优先于一切推导（前后端分离部署）', async () => {
        setupGlobals({
            ctx: '/devops',
            globalConfig: { BaseApiUrl: 'http://other:18888', BaseWsUrl: 'ws://other:18888' },
        });
        const config = await importConfig();
        expect(config.baseApiUrl).toBe('http://other:18888/api');
        expect(config.baseWsUrl).toBe('ws://other:18888/api');
    });
});