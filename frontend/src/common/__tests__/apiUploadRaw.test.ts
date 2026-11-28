import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import Api from '@/common/Api';

/**
 * uploadRaw 的响应判定与本地进度回归锁
 *
 * 两类已实测缺陷：
 * 1. 只以 HTTP 状态判成功——而 mayfly 后端把业务失败也放在 HTTP 200 里（响应体 code != 200，
 *    如「超出上传大小限制」「无上传权限」），失败会被当成成功；
 * 2. 进度只来自服务端 ws 推送——通道断开时通知里的进度条一直是 0%（即用户报的「进度不动」）。
 *    上传走 XHR 后浏览器本地就能给出进度，作为 ws 断开的兜底。
 */

const uploadApi = Api.newUpload('/machines/1/files/1/upload');

/** 可编程的 XHR 替身 */
class FakeXhr {
    static instances: FakeXhr[] = [];

    method = '';
    url = '';
    headers: Record<string, string> = {};
    sentBody: unknown = null;
    status = 200;
    responseText = '';
    aborted = false;
    upload: { onprogress?: (event: { lengthComputable: boolean; loaded: number; total: number }) => void } = {};
    onload?: () => void;
    onerror?: () => void;
    onabort?: () => void;

    constructor() {
        FakeXhr.instances.push(this);
    }

    open(method: string, url: string) {
        this.method = method;
        this.url = url;
    }

    setRequestHeader(key: string, value: string) {
        this.headers[key] = value;
    }

    send(body: unknown) {
        this.sentBody = body;
    }

    abort() {
        this.aborted = true;
        this.onabort?.();
    }

    /** 模拟浏览器上报本地上传进度 */
    emitProgress(loaded: number, total: number) {
        this.upload.onprogress?.({ lengthComputable: true, loaded, total });
    }

    /** 模拟服务端响应 */
    respond(status: number, body: string) {
        this.status = status;
        this.responseText = body;
        this.onload?.();
    }
}

function lastXhr(): FakeXhr {
    const xhr = FakeXhr.instances[FakeXhr.instances.length - 1];
    expect(xhr).toBeDefined();
    return xhr;
}

const file = new File([new Uint8Array(8)], 'a.bin');

beforeEach(() => {
    FakeXhr.instances = [];
    vi.stubGlobal('XMLHttpRequest', FakeXhr);
});

afterEach(() => {
    vi.unstubAllGlobals();
});

describe('uploadRaw 的响应判定', () => {
    it('HTTP 200 且 code=200 时才触发 onSuccess', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        lastXhr().respond(200, JSON.stringify({ code: 200, msg: 'success' }));
        // 回调由响应 Promise 映射而来（真实 XHR 事件本就是异步的），等一个微任务
        await Promise.resolve();

        expect(onSuccess).toHaveBeenCalledTimes(1);
        expect(onError).not.toHaveBeenCalled();
    });

    it('HTTP 200 但业务失败（code != 200）必须走 onError', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        lastXhr().respond(200, JSON.stringify({ code: 403, msg: '超过上传大小限制' }));
        await Promise.resolve();

        expect(onSuccess).not.toHaveBeenCalled();
        expect(onError).toHaveBeenCalledTimes(1);
        expect((onError.mock.calls[0][0] as Error).message).toContain('超过上传大小限制');
    });

    it('HTTP 非 2xx 走 onError', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        lastXhr().respond(502, '');
        await Promise.resolve();

        expect(onSuccess).not.toHaveBeenCalled();
        expect(onError).toHaveBeenCalledTimes(1);
    });

    it('非 JSON 响应（静态托管/代理回退页）必须失败', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        lastXhr().respond(200, '<!doctype html><html></html>');
        await Promise.resolve();

        expect(onSuccess).not.toHaveBeenCalled();
        expect(onError).toHaveBeenCalledTimes(1);
        expect((onError.mock.calls[0][0] as Error).message).toContain('invalid response');
    });

    it('JSON null 响应必须走 onError，不能悬挂', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        lastXhr().respond(200, 'null');
        await Promise.resolve();

        expect(onSuccess).not.toHaveBeenCalled();
        expect(onError).toHaveBeenCalledTimes(1);
        expect((onError.mock.calls[0][0] as Error).message).toContain('invalid response');
    });

    it('网络错误走 onError', async () => {
        const onError = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onError });
        lastXhr().onerror?.();
        await Promise.resolve();

        expect(onError).toHaveBeenCalledTimes(1);
    });

    it('主动取消不触发 onError', () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        const { abort } = uploadApi.uploadRaw(file, undefined, { onSuccess, onError });
        abort();

        expect(lastXhr().aborted).toBe(true);
        expect(onError).not.toHaveBeenCalled();
        expect(onSuccess).not.toHaveBeenCalled();
    });
});

describe('FormData 上传（upload）', () => {
    it('与 uploadRaw 共用同一套响应判定与取消语义', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();
        const form = new FormData();

        uploadApi.upload(form, { onSuccess, onError });
        const xhr = lastXhr();
        expect(xhr.sentBody).toBe(form);

        xhr.respond(200, JSON.stringify({ code: 500, msg: '内部错误' }));
        await Promise.resolve();

        expect(onSuccess).not.toHaveBeenCalled();
        expect((onError.mock.calls[0][0] as Error).message).toContain('内部错误');
    });
});

describe('uploadWithResult（文件服务附件）', () => {
    it('走同一套 XHR 传输与业务码判定，返回 data', async () => {
        const fetchSpy = vi.fn(() => {
            throw new Error('不应使用 fetch');
        });
        vi.stubGlobal('fetch', fetchSpy);

        const pending = uploadApi.uploadWithResult<string>(new FormData());
        const xhr = lastXhr();
        expect(xhr.sentBody).toBeInstanceOf(FormData);
        xhr.respond(200, JSON.stringify({ code: 200, msg: 'success', data: 'file-key-1' }));

        await expect(pending).resolves.toBe('file-key-1');
        expect(fetchSpy).not.toHaveBeenCalled();
    });

    it('业务失败（code != 200）必须 reject，不能当成上传成功', async () => {
        const pending = uploadApi.uploadWithResult<string>(new FormData());
        lastXhr().respond(200, JSON.stringify({ code: 500, msg: '文件服务不可用' }));

        await expect(pending).rejects.toThrow('文件服务不可用');
    });

    it('data 为空同样是失败（防止「上传成功但 fileKey 为空」）', async () => {
        const pending = uploadApi.uploadWithResult<string>(new FormData());
        lastXhr().respond(200, JSON.stringify({ code: 200, msg: 'ok', data: null }));

        await expect(pending).rejects.toThrow();
    });

    it('HTTP 非 2xx 直接 reject', async () => {
        const pending = uploadApi.uploadWithResult<string>(new FormData());
        lastXhr().respond(500, '');

        await expect(pending).rejects.toThrow('HTTP 500');
    });

    it('JSON null 直接 reject，不能悬挂', async () => {
        const pending = uploadApi.uploadWithResult<string>(new FormData());
        lastXhr().respond(200, 'null');

        await expect(pending).rejects.toThrow('invalid response');
    });
});

describe('uploadRaw 的本地进度', () => {
    it('浏览器上报的进度通过 onProgress 回传，是 ws 断开时的兜底进度源', () => {
        const onProgress = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onProgress });
        lastXhr().emitProgress(4, 8);

        expect(onProgress).toHaveBeenCalledWith(4, 8);
    });

    it('长度不可计算的进度事件不上报（避免出现无意义的 NaN 百分比）', () => {
        const onProgress = vi.fn();

        uploadApi.uploadRaw(file, undefined, { onProgress });
        lastXhr().upload.onprogress?.({ lengthComputable: false, loaded: 0, total: 0 });

        expect(onProgress).not.toHaveBeenCalled();
    });
});