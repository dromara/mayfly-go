import Api from '@/common/Api';
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import { i18n } from '@/i18n';
import type { EsExportProgress, EsProxyRes } from './types';

/**
 * 从 ES 代理回包中取错误信息：ES 业务错误在 error/failures 里，
 * 网关/权限层错误在 msg 里；两处（proxyReq 与搜索直连）必须同一口径，
 * 否则直连路径会把业务错误当成成功响应继续解包
 */
export function getEsProxyError(res: EsProxyRes | null | undefined): unknown {
    if (!res) {
        return '';
    }
    return res.error || (Array.isArray(res.failures) && res.failures.length > 0 && res.failures[0]) || res.msg || '';
}

/** ES 模块 API（统一资源模型：实例身份统一使用 code） */
export const esApi = {
    /** 导出索引数据（POST 二进制流，getUrl 供 fetch 直传） */
    exportData: Api.newPost<string>('/es/instance/export/{code}'),
    /** 导出进度 */
    exportProgress: Api.newGet<EsExportProgress, { exportId: string }>('/es/instance/export/progress/{exportId}'),

    proxyReq: async function <T = EsProxyRes>(method: string, code: string, path: string, param?: Record<string, unknown>): Promise<T> {
        if (path.startsWith('/')) {
            path = path.substring(1);
        }
        let res: EsProxyRes = {};
        const t = i18n.global.t;
        // 统一小写：调用方传 GET/POST 等大写时同样命中分支（曾因 'POST' 未命中导致请求未发出）
        switch (method.toLowerCase()) {
            case 'get':
                res = await Api.newGet<EsProxyRes>(`/es/instance/proxy/${code}/${path}`).request(param, { esProxyReq: true });
                break;
            case 'post':
                res = await Api.newPost<EsProxyRes>(`/es/instance/proxy/${code}/${path}`).request(param, { esProxyReq: true });
                break;
            case 'put':
                res = await Api.newPut<EsProxyRes>(`/es/instance/proxy/${code}/${path}`).request(param, { esProxyReq: true });
                break;
            case 'delete':
                res = await Api.newDelete<EsProxyRes>(`/es/instance/proxy/${code}/${path}`).request(param, { esProxyReq: true });
                break;
        }
        const error = getEsProxyError(res);
        if (error) {
            return await esApi.alertError(error, t('es.execError'));
        }
        return res as T;
    },

    alertError: async (errData: unknown, title: string) => {
        // 裸字符串 stringify 后会过不了 JSON 对象校验，点「确定」被误判为非法 JSON 关不掉，故包成对象展示
        const payload = typeof errData === 'string' ? { error: errData } : errData;
        MonacoEditorBox({
            content: JSON.stringify(payload, null, 2),
            title,
            language: 'json',
            width: '600px',
            canChangeLang: false,
            options: { wordWrap: 'on', tabSize: 2, readOnly: true }, // 自动换行
        });

        return await Promise.reject(errData);
    },
};
