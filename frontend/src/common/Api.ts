import { templateResolve } from '@/common/utils/string';
import { RequestOptions, useApiFetch } from '@/hooks/useRequest';
import { type MaybeRef } from 'vue';
import config from './config';
import request, { joinClientParams } from './request';

/**
 * 文件上传选项
 */
export interface UploadOptions {
    /** 成功回调 */
    onSuccess?: () => void;
    /** 错误回调 */
    onError?: (error: Error) => void;
    /**
     * 上传进度回调（浏览器本地计数，不依赖服务端推送）
     *
     * 每次上传都会回调，是否采用由消费侧决定：通知里的进度优先用服务端已落盘字节数，
     * 只有这条任务一条服务端进度都没收到时（ws 不可用 / 假连接）才用本地进度兜底，
     * 且本地值封顶 99%——是否完成只由终态事件宣布。
     */
    onProgress?: (loaded: number, total: number) => void;
}

/**
 * 判定一次上传响应是否失败
 *
 * 后端业务失败同样以 HTTP 200 返回（响应体 code != 200，如超出大小限制、无上传权限），
 * 只看 HTTP 状态码会把失败当成成功。无响应体按接口历史契约视为成功；非空且非 JSON 对象
 * 说明请求落到了静态托管/代理回退页等错误出口，必须失败，不能把未上传的文件报成成功。
 */
function getUploadFailure(status: number, responseText: string): Error | undefined {
    if (status < 200 || status >= 300) {
        return new Error(`upload failed: HTTP ${status}`);
    }
    if (!responseText) {
        return undefined;
    }
    let body: unknown;
    try {
        body = JSON.parse(responseText);
    } catch {
        return new Error('upload failed: invalid response');
    }
    if (body === null || typeof body !== 'object' || Array.isArray(body)) {
        return new Error('upload failed: invalid response');
    }
    const result = body as { code?: unknown; msg?: unknown };
    if (typeof result.code === 'number' && result.code !== 200) {
        const msg = typeof result.msg === 'string' && result.msg ? result.msg : `code ${result.code}`;
        return new Error(`upload failed: ${msg}`);
    }
    return undefined;
}

/**
 * 可用于各模块定义各自api请求
 * T 请求返回的数据类型
 * P 请求参数类型
 */
class Api<T = unknown, P = unknown> {
    /**
     * 请求url
     */
    url: string;

    /**
     * 请求方法
     */
    method: string;

    /**
     * 请求前处理函数
     * param1: param请求参数
     */
    beforeHandler?: (param: P) => Promise<P> | P;

    constructor(url: string, method: string) {
        this.url = url;
        this.method = method;
    }

    /**
     * 设置请求前处理回调函数
     * @param func 请求前处理器
     * @returns this
     */
    withBeforeHandler(func: (param: P) => Promise<P> | P) {
        this.beforeHandler = func;
        return this;
    }

    /**
     * 获取权限的完整url
     */
    getUrl() {
        return request.getApiUrl(this.url);
    }

    /**
     * 响应式使用该api
     * @param param 请求参数（可传 ref，执行请求时才取值）
     * @param reqOptions 其他可选值
     */
    useApi(param?: MaybeRef<P>, reqOptions?: RequestOptions) {
        return useApiFetch<T, P>(this, param, reqOptions);
    }

    /**
     * fetch 请求对应的该api
     *
     * 结果回退只能用 ?? 而不能用 ||：接口返回 0 / false / 空字符串也是合法结果（如 Redis 位图的
     * BITPOS 命中第 0 位），用 || 会让这些值被当成「没数据」而回退成 execute 的 undefined
     *
     * @param {Object} param 请求该api的参数
     * @param options options
     */
    async request(param?: MaybeRef<P>, options: RequestOptions = {}): Promise<T> {
        const { execute, data } = this.useApi(param, options);
        const res = await execute();
        return (data.value as T) ?? (res as T);
    }

    /**
     * 文件上传请求
     * @param formData FormData 对象（调用方自行构建，包含文件和其他参数）
     * @param options 上传选项
     * @returns { abort: () => void } 返回中止方法
     */
    upload(formData: FormData, options: UploadOptions = {}): { abort: () => void } {
        return this.sendUpload(`${config.baseApiUrl}${this.url}?${joinClientParams()}`, formData, options);
    }

    /**
     * 统一的 XHR 上传传输层（upload / uploadRaw / uploadWithResult 共用）
     *
     * 用 XHR 而不是 fetch：只有 XHR 能拿到本地上传进度（upload.onprogress），
     * 服务端 ws 进度在通道断开时收不到，本地进度是通知进度条的兜底来源。
     *
     * HTTP 状态与业务 code（后端业务失败也是 HTTP 200）的判定只在这里做一次，
     * 三个入口共用，避免各处复制 `{code,msg,data}` 解包协议。
     * 主动取消以 AbortError 拒绝：它不是业务失败，由调用方按取消语义忽略。
     */
    private postUpload(
        url: string,
        body: XMLHttpRequestBodyInit,
        options: { headers?: Record<string, string>; onProgress?: UploadOptions['onProgress'] } = {}
    ): { abort: () => void; responseText: Promise<string> } {
        const xhr = new XMLHttpRequest();
        const responseText = new Promise<string>((resolve, reject) => {
            xhr.onload = () => {
                const failure = getUploadFailure(xhr.status, xhr.responseText);
                if (failure) {
                    reject(failure);
                    return;
                }
                resolve(xhr.responseText);
            };
            xhr.onerror = () => reject(new Error('upload failed: network error'));
            xhr.onabort = () => reject(new DOMException('Upload aborted', 'AbortError'));
        });

        xhr.open('POST', url, true);
        Object.entries(options.headers ?? {}).forEach(([key, value]) => xhr.setRequestHeader(key, value));
        xhr.upload.onprogress = (event: ProgressEvent) => {
            if (!event.lengthComputable) {
                return;
            }
            options.onProgress?.(event.loaded, event.total);
        };

        xhr.send(body);

        return { abort: () => xhr.abort(), responseText };
    }

    /**
     * 回调式上传（upload 与 uploadRaw 共用）：回调由 postUpload 的结果映射而来
     */
    private sendUpload(
        url: string,
        body: XMLHttpRequestBodyInit,
        options: UploadOptions,
        headers: Record<string, string> = {}
    ): { abort: () => void } {
        const { onSuccess, onError, onProgress } = options;
        const { abort, responseText } = this.postUpload(url, body, { headers, onProgress });

        // 主动取消不是失败：AbortError 不回调 onError（调用方按取消语义自行收尾）
        responseText.then(
            () => onSuccess?.(),
            (error: Error) => {
                if (error.name !== 'AbortError') {
                    onError?.(error);
                }
            }
        );

        return { abort };
    }

    /**
     * 上传并取回解包后的响应数据（如文件服务返回的 fileKey）。
     *
     * 与 upload/uploadRaw 共用同一份传输与响应判定（postUpload），不复制解包协议：
     * 后端调整响应结构时三处一起变，不会出现「上传成功但 key 为空」的静默解包失败。
     * 鉴权同样走查询参数 clientParams，不引入第二套凭据通道。
     */
    async uploadWithResult<R = unknown>(formData: FormData): Promise<R> {
        const { responseText } = this.postUpload(`${config.baseApiUrl}${this.url}?${joinClientParams()}`, formData);
        const text = await responseText;
        if (!text) {
            throw new Error('upload failed: empty response');
        }
        let parsed: unknown;
        try {
            parsed = JSON.parse(text);
        } catch {
            throw new Error('upload failed: invalid response');
        }
        if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
            throw new Error('upload failed: invalid response');
        }
        const result = parsed as { code?: unknown; msg?: unknown; data?: R };
        if (result.code !== 200 || result.data === undefined || result.data === null) {
            const message = typeof result.msg === 'string' && result.msg ? result.msg : 'upload failed';
            throw new Error(message);
        }
        return result.data;
    }

    /**
     * 原始文件流上传请求（直接使用文件流作为 body，参数通过 URL query 传递）
     * @param file 文件对象
     * @param queryParams URL 查询参数对象（可选）
     * @param options 上传选项（可包含自定义 headers）
     * @returns { abort: () => void } 返回中止方法
     */
    uploadRaw(file: File, queryParams?: Record<string, string>, options: UploadOptions & { headers?: Record<string, string> } = {}): { abort: () => void } {
        const { headers = {} } = options;

        // 构建 URL，兼容没有 queryParams 的情况
        let url = `${config.baseApiUrl}${this.url}`;
        // 简单判断该url是否是restful风格
        if (url.indexOf('{') != -1 && queryParams) {
            url = templateResolve(url, queryParams);
        }

        const searchParams = new URLSearchParams();

        // 添加业务参数
        if (queryParams) {
            Object.entries(queryParams).forEach(([key, value]) => {
                searchParams.append(key, value);
            });
        }

        // 添加客户端参数
        const clientParams = joinClientParams();
        if (clientParams) {
            // 将 joinClientParams 返回的字符串追加到 searchParams
            const clientParamsObj = new URLSearchParams(clientParams);
            clientParamsObj.forEach((value, key) => {
                searchParams.append(key, value);
            });
        }

        // 拼接完整的 query string
        const queryString = searchParams.toString();
        if (queryString) {
            url += `?${queryString}`;
        }

        // 构建请求头
        const requestHeaders: Record<string, string> = {
            ...headers,
        };

        // 直接把文件流作为 body（不包 FormData），进度与响应判定见 sendUpload
        return this.sendUpload(url, file, options, requestHeaders);
    }

    /**    静态方法     **/

    /**
     * 静态工厂，返回Api对象，并设置url与method属性
     * @param url url
     * @param method 请求方法(get,post,put,delete...)
     */
    static create<T = unknown, P = unknown>(url: string, method: string): Api<T, P> {
        const api = new Api<T, P>(url, method);
        // 关键：把实例方法绑定为自身属性。模板/配置常以「解绑 this 的方法引用」直传
        //（如 :confirm-api="xxxApi.save.request"，AutoFormDrawer 的 confirmApi 契约），
        // 不绑定则运行时 this 为 undefined，内部 this.url / this.useApi 全部失效
        //（曾致任务/触发器/机器计划任务的表单保存按钮静默失败，且异常被宿主 catch 吞掉无任何提示）
        api.request = api.request.bind(api);
        return api;
    }

    /**
     * 创建get api
     * @param url url
     */
    static newGet<T = unknown, P = unknown>(url: string): Api<T, P> {
        return Api.create<T, P>(url, 'get');
    }

    /**
     * new post api
     * @param url url
     */
    static newPost<T = unknown, P = unknown>(url: string): Api<T, P> {
        return Api.create<T, P>(url, 'post');
    }

    /**
     * new put api
     * @param url url
     */
    static newPut<T = unknown, P = unknown>(url: string): Api<T, P> {
        return Api.create<T, P>(url, 'put');
    }

    /**
     * new delete api
     * @param url url
     */
    static newDelete<T = unknown, P = unknown>(url: string): Api<T, P> {
        return Api.create<T, P>(url, 'delete');
    }

    /**
     * 创建文件上传 api
     * @param url url
     */
    static newUpload<T = unknown, P = unknown>(url: string): Api<T, P> {
        return Api.create<T, P>(url, 'upload');
    }
}

export default Api;

export class PageRes<T = unknown> {
    list: T[] = [];
    total: number = 0;
}
