import type Api from '@/common/Api';
import config from '@/common/config';
import openApi from '@/common/openApi';
import { Result, ResultEnum, WARN_ACK_CODE, EXEC_JUST_FINISHED_CODE, newBizFailureError } from '@/common/request';
import { clearUser, getClientId, getRefreshToken, getToken, saveRefreshToken, saveToken } from '@/common/utils/storage';
import { templateResolve } from '@/common/utils/string';
import { URL_401 } from '@/router/staticRouter';
import { useThemeConfig } from '@/store/themeConfig';
import { createFetch, UseFetchReturn } from '@vueuse/core';
import JSONBig from 'json-bigint';
import { ref, unref, type MaybeRef } from 'vue';
import { Msg } from './useI18n';

const baseUrl: string = config.baseApiUrl;

// 配置 JSONBig：将大数（int64/uint64）转为字符串，避免精度丢失
const JSONBigString = JSONBig({ storeAsString: true });

const useCustomFetch = createFetch({
    baseUrl: baseUrl,
    combination: 'chain',
    options: {
        immediate: false,
        timeout: 600000,
        // beforeFetch in pre-configured instance will only run when the newly spawned instance do not pass beforeFetch
        async beforeFetch({ url, options }: { url: string; options: RequestInit }) {
            const token = getToken();

            const headers = new Headers(options.headers || {});
            if (token) {
                headers.set('Authorization', token);
                headers.set('ClientId', getClientId());
            }

            const themeConfig = useThemeConfig().themeConfig;

            // 如果不是 FormData，才设置 Content-Type
            if (!(options.body instanceof FormData)) {
                headers.set('Content-Type', 'application/json');
            }
            headers.set('Accept-Language', themeConfig?.globalI18n);
            options.headers = headers;

            return { url, options };
        },
        async afterFetch(ctx: { response: Response; data: unknown }) {
            // 使用 json-bigint 解析响应数据，解决 int64/uint64 精度丢失问题
            const responseText = await ctx.response.text();
            try {
                ctx.data = JSONBigString.parse(responseText);
            } catch (err) {
                // 如果解析失败，尝试使用原生 JSON.parse
                try {
                    ctx.data = JSON.parse(responseText);
                } catch {
                    ctx.data = responseText;
                }
            }
            return ctx;
        },
    },
});

interface EsReq {
    esProxyReq?: boolean;
}

export interface RequestOptions extends RequestInit, EsReq {
    /**
     * 失败不弹全局 toast：「尽力而为」的后台取数用它，失败原因由调用方就地呈现
     *
     * 典型代价：提单表单的执行计划快照会随输入防抖重发，一旦库不可达就会叠出一串红色提示，
     * 把一次面板降级说成一场故障（用户看到的「一直提示」多出于此）。
     * 只关掉统一提示：拒绝、错误码、error 状态都照常带回，调用方仍需自行处理失败
     */
    silentError?: boolean;
    /**
     * 跳过 accessToken 失效时的自动刷新（refreshToken 请求自身与刷新链路内的权限重取必须携带，
     * 否则 refresh 接口自身返回 502 时会再次进入刷新流程，造成死锁或递归刷新）
     */
    skipAuthRefresh?: boolean;
}

/**
 * 序列化查询参数：`0` / `false` 都是合法查询值（如 Redis 位图 BITPOS 命中第 0 位），
 * 仅跳过 undefined / null / 空字符串。
 *
 * 数组按逗号拼接成单值：后端查询参数统一经 `rc.Query(key)` 取单值再按逗号拆分
 * （如 `/tag-trees/query` 的 `tagPaths`），重复同名 key 只会被读到第一个，
 * 其余项静默丢失（表现为标签路径除首段外全部退化成 code 显示）。
 */
export function buildQueryParams(params: Record<string, unknown>): string {
    const searchParam = new URLSearchParams();
    Object.keys(params).forEach((key) => {
        const val = params[key];
        if (val === undefined || val === null || val === '') {
            return;
        }
        if (Array.isArray(val)) {
            const joined = val
                .filter((item) => item !== undefined && item !== null && item !== '')
                .map((item) => String(item))
                .join(',');
            if (joined !== '') {
                searchParam.append(key, joined);
            }
            return;
        }
        searchParam.append(key, String(val));
    });
    return searchParam.toString();
}

/**
 * @param params 请求参数，可传 ref：取数时才 unref（`ref()` 对已是 ref 的入参直接返回同一引用），
 *               因此表单边改边提交、防抖重发等场景拿到的是最新值而不是调用当时的快照
 */
export function useApiFetch<T, P = unknown>(api: Api<T, P>, params?: MaybeRef<P>, reqOptions?: RequestOptions) {
    const currentParam = ref(params);
    // 参数形状由各接口自行约定（查询串/路由占位替换/FormData），此处统一按松散记录读取
    const readParam = (): any => unref(currentParam);

    const uaf: any = useCustomFetch<T>(api.url, {
        async beforeFetch({ url, options }: { url: string; options: RequestInit }) {
            options.method = api.method;
            let paramsValue: any = readParam();

            let apiUrl = url;
            // 提取 ac（授权凭证名）参数，始终以查询参数方式传递
            let acValue: string | undefined;
            if (paramsValue && paramsValue.ac) {
                acValue = paramsValue.ac;
                const { ac: _ac, ...restParams } = paramsValue;
                paramsValue = restParams;
            }

            // 简单判断该url是否是restful风格
            if (apiUrl.indexOf('{') != -1 && paramsValue) {
                apiUrl = templateResolve(apiUrl, paramsValue);
            }

            if (api.beforeHandler) {
                paramsValue = await api.beforeHandler(paramsValue);
            }

            // post和put使用json格式传参（如果是FormData则直接使用）
            const method = options.method?.toLowerCase();
            if ((method === 'post' || method === 'put') && paramsValue) {
                if (paramsValue instanceof FormData) {
                    options.body = paramsValue;
                    // 对于 FormData，删除 Content-Type header，让浏览器自动设置 multipart/form-data 和 boundary
                    if (options.headers instanceof Headers) {
                        options.headers.delete('Content-Type');
                    } else if (options.headers && typeof options.headers === 'object') {
                        delete (options.headers as Record<string, string>)['Content-Type'];
                    }
                } else {
                    options.body = JSON.stringify(paramsValue);
                }
            } else if (paramsValue && method !== 'post' && method !== 'put') {
                const qs = buildQueryParams(paramsValue as Record<string, unknown>);
                if (qs) {
                    apiUrl = `${apiUrl}${apiUrl.includes('?') ? '&' : '?'}${qs}`;
                }
            }

            // ac 参数始终以查询参数形式附加到 URL
            if (acValue) {
                const separator = apiUrl.includes('?') ? '&' : '?';
                apiUrl = `${apiUrl}${separator}ac=${encodeURIComponent(acValue)}`;
            }

            // 确保 FormData 的 body 不被 reqOptions 覆盖
            const finalOptions = {
                ...options,
                ...reqOptions,
            };
            // 如果原始 options.body 是 FormData，优先保留
            if (options.body instanceof FormData) {
                finalOptions.body = options.body;
                // 对于 FormData，不要设置 Content-Type，让浏览器自动设置 multipart/form-data 和 boundary
                if (finalOptions.headers instanceof Headers) {
                    finalOptions.headers.delete('Content-Type');
                } else if (finalOptions.headers && typeof finalOptions.headers === 'object') {
                    delete (finalOptions.headers as Record<string, string>)['Content-Type'];
                }
            }

            return {
                url: apiUrl,
                options: finalOptions,
            };
        },
        onFetchError: (ctx: { data: unknown }) => {
            if (reqOptions?.esProxyReq) {
                // 使用 json-bigint 解析错误响应
                try {
                    const errorText = typeof ctx.data === 'string' ? ctx.data : JSON.stringify(ctx.data);
                    uaf.data = { value: JSONBigString.parse(errorText) };
                } catch {
                    uaf.data = { value: ctx.data };
                }
                return Promise.resolve(uaf.data);
            }
            return ctx;
        },
    });

    // 统一处理后的返回结果，如果直接使用uaf.data，则数据会出现由{code: x, data: {}} -> data 的变化导致某些结果绑定报错
    const data = ref<T | null>(null);
    return {
        execute: async function (executeParam?: P) {
            if (executeParam !== undefined) {
                currentParam.value = executeParam;
            }

            await execCustomFetch(uaf, reqOptions);
            data.value = uaf.data.value;
        },
        isFetching: uaf.isFetching,
        data: data,
        abort: uaf.abort,
    };
}

let refreshTokenPromise: Promise<boolean> | null = null;

/**
 * 单飞刷新 accessToken：并发失效请求共用同一次刷新，成功后各自重试一次。
 * refreshToken 请求自身携带 skipAuthRefresh，刷新失败时不会再次进入本流程。
 */
function refreshAccessToken(): Promise<boolean> {
    if (!refreshTokenPromise) {
        refreshTokenPromise = (async () => {
            try {
                const res = await openApi.refreshToken({ refresh_token: getRefreshToken() });
                saveToken(res.token);
                saveRefreshToken(res.refresh_token);
                // 重新缓存后端用户权限code
                await openApi.getPermissions();
                return true;
            } catch (e: unknown) {
                console.error('refreshToken failed:', e);
                clearUser();
                return false;
            } finally {
                refreshTokenPromise = null;
            }
        })();
    }
    return refreshTokenPromise;
}

async function execCustomFetch(uaf: UseFetchReturn<unknown>, reqOptions?: RequestOptions, hasRetried = false) {
    /**
     * 失败是否统一弹提示：silentError 的请求由调用方就地呈现原因，
     * 判据只在这一处定，下面三个失败分支共用，避免新增分支时漏掉一道
     */
    const notify = (key: string) => {
        if (!reqOptions?.silentError) {
            Msg.error(key);
        }
    };
    try {
        await uaf.execute(true);
    } catch (e: unknown) {
        if (!reqOptions?.esProxyReq) {
            const rejectPromise = Promise.reject(e);

            if ((e as Error)?.name == 'AbortError') {
                return rejectPromise;
            }

            const respStatus = uaf.response.value?.status;
            if (respStatus == 404) {
                notify('common.urlNotFoundError');
                return rejectPromise;
            }
            if (respStatus == 500) {
                notify('common.serverError');
                return rejectPromise;
            }

            console.error(e);
            notify('common.networkError');
            return rejectPromise;
        }
    }

    const result = uaf.data.value as (Result & { error: unknown; status: number }) | undefined;
    if (!result) {
        notify('common.requestFailedError');
        // 统一抛出 Error：业务失败时调用方 catch 到的是响应体对象，其 `String(err)` 分支对无原型对象会抛
        // TypeError（面板直接崩），抛 Error 则各调用点的 `instanceof Error ? err.message` 能正常取到文案
        return Promise.reject(new Error('common.requestFailedError'));
    }
    // es代理请求
    if (reqOptions?.esProxyReq) {
        uaf.data.value = result;
        return Promise.resolve(result);
    }

    const resultCode = result.code;

    // 如果返回为成功结果，则将结果的data赋值给响应式data
    if (resultCode === ResultEnum.SUCCESS) {
        uaf.data.value = result.data;
        return;
    }

    // 如果是accessToken失效，则使用refreshToken刷新后重试一次
    if (resultCode == ResultEnum.ACCESS_TOKEN_INVALID) {
        const tokenInvalidError = newBizFailureError(result.msg || 'common.requestFailedError', resultCode);
        if (reqOptions?.skipAuthRefresh) {
            // 刷新请求自身失效：交由 refreshAccessToken 收口（clearUser），不再递归刷新
            return Promise.reject(tokenInvalidError);
        }
        if (!hasRetried) {
            const refreshed = await refreshAccessToken();
            if (refreshed) {
                // 仅重试一次：刷新后仍 502 时不再刷新，避免无限循环
                return execCustomFetch(uaf, reqOptions, true);
            }
            notify(result.msg || 'common.requestFailedError');
            return Promise.reject(tokenInvalidError);
        }
        // 刷新成功但重试仍返回 token 失效：会话不可恢复，清本地登录态
        clearUser();
        notify(result.msg || 'common.requestFailedError');
        return Promise.reject(tokenInvalidError);
    }

    // 如果提示没有权限，则跳转至无权限页面
    if (resultCode === ResultEnum.NO_PERMISSION) {
        // 未登录（无 token）时不跳 401：登录页同样会发起探测类请求（如 AI 可用性），
        // 一旦把「未登录」当成「无权限」，页面会被从登录页踢到 401，用户再也无法登录。
        // 该场景的正确去向由路由守卫处理（无 token → login）
        if (getToken()) {
            // 必须动态取 router：`@/router` 会拉起 syssocket → 系统消息组件 → 业务 api 模块，
            // 而那些模块在模块顶层就调用 `Api.newGet()`。静态 import 会让 common/Api.ts 的求值
            // 绕回自己（class Api 还没初始化），偶发 `Cannot access 'Api' before initialization`，
            // 表现是懒加载出来的整块面板直接空白。
            const { default: router } = await import('@/router');
            await router.push({
                path: URL_401,
            });
        }
        return Promise.reject(new Error(result.msg || ''));
    }

    // 返回码非成功时，错误 msg 已由下方统一 toast（无权限已跳转 401 页面）
    let errMsg = '';
    if (result.msg && resultCode != ResultEnum.NO_PERMISSION) {
        // WARN_ACK_CODE 不弹 toast：同一句话由「直接执行 / 提交工单」确认框呈现，
        // 再叠一条红色报错会让人以为操作失败，而实际上操作只是还没执行。
        // EXEC_JUST_FINISHED_CODE 不弹 toast：「刚刚结束」是事实而非失败，
        // 结果区的状态迁移本身就是反馈，红色报错只会让人以为取消落空。
        // silentError 的请求同理：失败由调用方就地呈现（如计划面板的降级说明）。
        // errMsg 照旧带出去，确认框正文用的就是它
        if (resultCode != WARN_ACK_CODE && resultCode != EXEC_JUST_FINISHED_CODE) {
            notify(result.msg);
        }
        errMsg = result.msg;
        // 业务失败不会进入 fetch 自身的 error 通道，此处手动置位，保证 isError/error 与请求失败一致
        uaf.error.value = new Error(errMsg);
    }

    // 抛 Error 而非响应体（msg 已由中心层 toast 过，此处仅供调用方展示细节）：避免调用点对对象做 String 转换报
    // 「Cannot convert object to primitive value」。
    // code 一并挂在错误上：调用方要按响应码区分「需提单」与其它业务失败（如已被禁止执行），
    // 只看文案会在改提示语或切换语言时判错
    return Promise.reject(newBizFailureError(errMsg, resultCode));
}
