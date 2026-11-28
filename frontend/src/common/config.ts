/**
 * 获取应用配置。
 * 需要后端将index.html文件中的<app-config />标签替换为script标签，并将配置项挂载到全局变量window.__APP_CONFIG__ 上
 * @returns 应用配置
 */
declare global {
    interface Window {
        __APP_CONFIG__?: Record<string, string>;
        globalConfig?: Record<string, string>;
    }
}

export function getAppConfig() {
    return window.__APP_CONFIG__;
}

/**
 * 推导接口/ws 地址的 host 部分（不含协议，由调用方拼）。
 * 有后端注入时以 CTX_PATH 为准；无注入时按 <base> 标签解析后的目录（document.baseURI）推导。
 */
export function getBaseHost() {
    const config = getAppConfig();
    if (config) {
        return window.location.host + (config.CTX_PATH || '');
    }

    // 无注入（vite dev / 第三方静态托管）：不能用 location.pathname 猜 context-path——
    // 深链刷新（/db/instance 无尾斜杠）会被误当成前缀，接口 base 拼成 host/db/instance/api。
    // <base> 才是资源解析的真源：dev 下 base href="/" 即站点根；托管方改写了 base 则得到其前缀目录。
    const path = new URL(document.baseURI).pathname.replace(/\/$/, '');
    return window.location.host + path;
}

const config = {
    baseApiUrl: `${window.globalConfig?.BaseApiUrl || location.protocol + '//' + getBaseHost()}/api`,
    baseWsUrl: `${window.globalConfig?.BaseWsUrl || `${location.protocol == 'https:' ? 'wss:' : 'ws:'}//${getBaseHost()}`}/api`,
};

export default config;
