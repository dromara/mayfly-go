import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * SQL 文件上传（uploadSqlFile）的失败接线回归锁
 *
 * 缺陷形态：上传阶段的服务端业务失败（HTTP 200 + code != 200，如库不存在 / 无权限）
 * 若不走 onError，进度通知会永久停在「上传中」，用户也看不到任何失败提示。
 * 这里同时钉住「无论成败都要关闭进度通知」这一点：执行终态本应由 ws 回传，
 * 一旦那条消息丢失，http 收尾是唯一的兜底。
 */

const mocks = vi.hoisted(() => ({
    createSqlExecNotification: vi.fn(),
    finishSqlExecNotification: vi.fn(),
    registerSqlExecAborter: vi.fn(),
}));

vi.mock('@/components/system-message/db/db-sql-exec-progress', () => mocks);

/** 可编程的 XHR 替身（与 apiUploadRaw 用例同形态，仅保留本用例需要的部分） */
class FakeXhr {
    static instances: FakeXhr[] = [];

    status = 200;
    responseText = '';
    aborted = false;
    sentBody: unknown = null;
    upload: { onprogress?: (event: { lengthComputable: boolean; loaded: number; total: number }) => void } = {};
    onload?: () => void;
    onerror?: () => void;
    onabort?: () => void;

    constructor() {
        FakeXhr.instances.push(this);
    }

    open() {}
    setRequestHeader() {}
    send(body: unknown) {
        this.sentBody = body;
    }
    abort() {
        this.aborted = true;
        this.onabort?.();
    }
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

const { uploadSqlFile } = await import('../api');

beforeEach(() => {
    FakeXhr.instances = [];
    vi.stubGlobal('XMLHttpRequest', FakeXhr);
    mocks.createSqlExecNotification.mockReset();
    mocks.finishSqlExecNotification.mockReset();
    mocks.registerSqlExecAborter.mockReset();
});

afterEach(() => {
    vi.unstubAllGlobals();
});

describe('SQL 文件上传的上传阶段失败', () => {
    it('业务失败（code != 200）必须关闭进度通知并把服务端错误透给调用方', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        const { uploadId } = uploadSqlFile(new File(['select 1'], 'a.sql'), { dbCode: 'db_6', dbName: 'test' }, { onSuccess, onError });
        expect(mocks.createSqlExecNotification).toHaveBeenCalledTimes(1);
        expect(mocks.registerSqlExecAborter).toHaveBeenCalledWith(uploadId, expect.any(Function));

        lastXhr().respond(200, JSON.stringify({ code: 500, msg: 'db not found' }));
        await Promise.resolve();

        expect(mocks.finishSqlExecNotification).toHaveBeenCalledWith(uploadId);
        expect(onSuccess).not.toHaveBeenCalled();
        expect(onError).toHaveBeenCalledTimes(1);
        expect((onError.mock.calls[0][0] as Error).message).toContain('db not found');
    });

    it('上传成功也关闭进度通知（ws 终态丢失时的兜底）', async () => {
        const onSuccess = vi.fn();
        const onError = vi.fn();

        const { uploadId } = uploadSqlFile(new File(['select 1'], 'a.sql'), { dbCode: 'db_6', dbName: 'test' }, { onSuccess, onError });
        lastXhr().respond(200, JSON.stringify({ code: 200, msg: 'ok' }));
        await Promise.resolve();

        expect(mocks.finishSqlExecNotification).toHaveBeenCalledWith(uploadId);
        expect(onSuccess).toHaveBeenCalledTimes(1);
        expect(onError).not.toHaveBeenCalled();
    });

    it('主动取消不报错，也不得把通知当成失败收尾', async () => {
        const onError = vi.fn();
        const onSuccess = vi.fn();

        const { abort } = uploadSqlFile(new File(['select 1'], 'a.sql'), { dbCode: 'db_6', dbName: 'test' }, { onSuccess, onError });
        abort();
        await Promise.resolve();

        expect(lastXhr().aborted).toBe(true);
        expect(onError).not.toHaveBeenCalled();
        expect(onSuccess).not.toHaveBeenCalled();
    });
});