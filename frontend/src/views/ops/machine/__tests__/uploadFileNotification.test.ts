import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * uploadFile 的「通知 ↔ 上传请求」接线回归锁
 *
 * 缺陷形态（用户实测）：页面放置很久后再上传，通知显示 NaN 并永远停在 0%，
 * 而文件其实已经上传成功——因为收尾完全依赖 ws 终态消息，ws 通道失效时无人兜底。
 *
 * 本用例锁住修复后的接线契约：
 * 1. 通知必须先于上传请求创建（否则快速返回的终态消息会先于通知注册到达而被丢弃）；
 * 2. http 成功回执必须作为终态兜底，并带上浏览器已知的文件大小；
 * 3. http 失败回执必须落 error，不得显示成功；
 * 4. 显式关闭通知（createProgressNotify=false）时不做任何通知动作。
 */

type RawOptions = {
    onSuccess?: () => void;
    onError?: (error: Error) => void;
    onProgress?: (loaded: number, total: number) => void;
};

const mocks = vi.hoisted(() => ({
    createUploadFileNotification: vi.fn(),
    finishUploadFileNotification: vi.fn(),
    registerUploadFileAborter: vi.fn(),
    updateUploadFileProgress: vi.fn(),
    createUploadFolderNotification: vi.fn(),
    markFolderFileFinished: vi.fn(),
    markFolderFileProgress: vi.fn(),
    registerUploadFolderAborter: vi.fn(),
    syssocketInit: vi.fn(async () => undefined),
    callOrder: [] as string[],
}));

vi.mock('@/common/syssocket', () => ({
    default: {
        init: mocks.syssocketInit,
        registerMsgHandler: vi.fn(async () => undefined),
    },
}));

vi.mock('@/components/system-message/machine/machine-file-upload-progress', () => ({
    createUploadFileNotification: mocks.createUploadFileNotification,
    finishUploadFileNotification: mocks.finishUploadFileNotification,
    registerUploadFileAborter: mocks.registerUploadFileAborter,
    updateUploadFileProgress: mocks.updateUploadFileProgress,
}));

vi.mock('@/components/system-message/machine/machine-folder-upload-progress', () => ({
    createUploadFolderNotification: mocks.createUploadFolderNotification,
    markFolderFileFinished: mocks.markFolderFileFinished,
    markFolderFileProgress: mocks.markFolderFileProgress,
    registerUploadFolderAborter: mocks.registerUploadFolderAborter,
}));

const { machineApi, uploadFile, uploadFolder } = await import('../api');

const UPLOAD_PARAMS = {
    machineCode: 'machine_1',
    authCertName: 'ac1',
    variant: 'ssh',
    fileId: 1,
    path: '/tmp',
    filename: 'a.txt',
};

/** 拦截 uploadRaw，并把回调暴露给用例模拟服务端返回 */
function stubUploadRaw() {
    let captured: RawOptions = {};
    const abort = vi.fn();
    const spy = vi.spyOn(machineApi.uploadFile, 'uploadRaw').mockImplementation((_file, _query, options) => {
        mocks.callOrder.push('uploadRaw');
        captured = options as RawOptions;
        return { abort };
    });
    return { spy, abort, callbacks: () => captured };
}

/** 拦截 uploadRaw，保留每一次调用的回调（文件夹上传会并发多个请求） */
function stubUploadRawMulti() {
    const calls: { options: RawOptions; abort: ReturnType<typeof vi.fn> }[] = [];
    vi.spyOn(machineApi.uploadFile, 'uploadRaw').mockImplementation((_file, _query, options) => {
        const abort = vi.fn();
        calls.push({ options: options as RawOptions, abort });
        return { abort };
    });
    return calls;
}

beforeEach(() => {
    vi.restoreAllMocks();
    mocks.callOrder.length = 0;
    mocks.createUploadFileNotification.mockReset().mockImplementation(() => {
        mocks.callOrder.push('createNotification');
    });
    mocks.finishUploadFileNotification.mockReset();
    mocks.registerUploadFileAborter.mockReset();
    mocks.updateUploadFileProgress.mockReset();
    mocks.createUploadFolderNotification.mockReset();
    mocks.markFolderFileFinished.mockReset();
    mocks.markFolderFileProgress.mockReset();
    mocks.syssocketInit.mockReset();
});

describe('uploadFile 的通知接线', () => {
    it('通知必须先于上传请求创建', () => {
        stubUploadRaw();
        uploadFile(new File([new Uint8Array(10)], 'a.txt'), UPLOAD_PARAMS);

        expect(mocks.createUploadFileNotification).toHaveBeenCalledTimes(1);
        expect(mocks.callOrder).toEqual(['createNotification', 'uploadRaw']);
    });

    it('http 成功回执作为终态兜底，并带上浏览器已知的文件大小', () => {
        const raw = stubUploadRaw();
        const onSuccess = vi.fn();
        const { uploadId } = uploadFile(new File([new Uint8Array(10)], 'a.txt'), UPLOAD_PARAMS, { onSuccess });

        raw.callbacks().onSuccess?.();

        expect(mocks.finishUploadFileNotification).toHaveBeenCalledWith(uploadId, 'complete', 10);
        expect(onSuccess).toHaveBeenCalledTimes(1);
    });

    it('http 失败回执落 error，不得显示成功', () => {
        const raw = stubUploadRaw();
        const onError = vi.fn();
        const { uploadId } = uploadFile(new File([new Uint8Array(10)], 'a.txt'), UPLOAD_PARAMS, { onError });

        raw.callbacks().onError?.(new Error('boom'));

        expect(mocks.finishUploadFileNotification).toHaveBeenCalledWith(uploadId, 'error');
        expect(onError).toHaveBeenCalledTimes(1);
    });

    it('createProgressNotify=false 时不创建通知，也不做终态兜底', () => {
        const raw = stubUploadRaw();
        uploadFile(new File([new Uint8Array(10)], 'a.txt'), { ...UPLOAD_PARAMS, createProgressNotify: false });

        expect(mocks.createUploadFileNotification).not.toHaveBeenCalled();
        raw.callbacks().onSuccess?.();
        expect(mocks.finishUploadFileNotification).not.toHaveBeenCalled();
    });

    it('上传前确保系统消息通道在线，并注册取消方法', () => {
        const raw = stubUploadRaw();
        uploadFile(new File([new Uint8Array(10)], 'a.txt'), UPLOAD_PARAMS);

        expect(mocks.syssocketInit).toHaveBeenCalled();
        expect(mocks.registerUploadFileAborter).toHaveBeenCalledWith(expect.any(String), raw.abort);
    });

    it('本地进度接入通知：ws 断开时进度条仍能前进', () => {
        const raw = stubUploadRaw();
        const { uploadId } = uploadFile(new File([new Uint8Array(10)], 'a.txt'), UPLOAD_PARAMS);

        raw.callbacks().onProgress?.(4, 10);

        expect(mocks.updateUploadFileProgress).toHaveBeenCalledWith(uploadId, 4, 10, { source: 'local' });
    });

    it('createProgressNotify=false 时不推进通知进度，但仍透传给调用方', () => {
        const raw = stubUploadRaw();
        const onProgress = vi.fn();
        uploadFile(new File([new Uint8Array(10)], 'a.txt'), { ...UPLOAD_PARAMS, createProgressNotify: false }, { onProgress });

        raw.callbacks().onProgress?.(4, 10);

        expect(mocks.updateUploadFileProgress).not.toHaveBeenCalled();
        expect(onProgress).toHaveBeenCalledWith(4, 10);
    });
});

describe('uploadFolder 的通知接线', () => {
    const FOLDER_PARAMS = { machineCode: 'machine_1', authCertName: 'ac1', variant: 'ssh', fileId: 1, path: '/tmp' };

    it('每个文件的本地进度与终态都接到通知上', () => {
        const calls = stubUploadRawMulti();
        const files = [new File([new Uint8Array(10)], 'a.txt'), new File([new Uint8Array(20)], 'b.txt')];

        uploadFolder(files, FOLDER_PARAMS);

        expect(mocks.createUploadFolderNotification).toHaveBeenCalledTimes(1);
        // 并发上限 3，两个文件应都发起请求
        expect(calls).toHaveLength(2);

        calls[0].options.onProgress?.(4, 10);
        expect(mocks.markFolderFileProgress).toHaveBeenCalledWith(expect.any(String), '/tmp/a.txt', 4, 10);

        calls[0].options.onSuccess?.();
        expect(mocks.markFolderFileFinished).toHaveBeenCalledWith(expect.any(String), '/tmp/a.txt', 'complete', 10);
    });

    it('部分文件失败不得报告整体成功', async () => {
        const calls = stubUploadRawMulti();
        const onSuccess = vi.fn();
        const onError = vi.fn();
        const files = [new File([new Uint8Array(10)], 'a.txt'), new File([new Uint8Array(20)], 'b.txt')];
        const { done } = uploadFolder(files, FOLDER_PARAMS, { onSuccess, onError });

        calls[0].options.onError?.(new Error('boom'));
        calls[1].options.onSuccess?.();
        await done;

        expect(onError).toHaveBeenCalledTimes(1);
        expect(onSuccess).not.toHaveBeenCalled();
    });

    it('三个在途文件取消也必须全部结算', async () => {
        const calls = stubUploadRawMulti();
        const files = [new File(['a'], 'a.txt'), new File(['b'], 'b.txt'), new File(['c'], 'c.txt')];
        const { abort, done } = uploadFolder(files, FOLDER_PARAMS);

        abort();
        const settled = await Promise.race([
            done.then(() => 'done' as const),
            new Promise<'timeout'>((resolve) => setTimeout(() => resolve('timeout'), 1000)),
        ]);
        expect(settled).toBe('done');
        expect(calls.every((call) => call.abort.mock.calls.length === 1)).toBe(true);
    });

    it('取消会中断在途请求并结算流程，且不再报告整体成功', async () => {
        const calls = stubUploadRawMulti();
        const onSuccess = vi.fn();
        const { abort, done } = uploadFolder([new File([new Uint8Array(10)], 'a.txt')], FOLDER_PARAMS, { onSuccess });

        abort();

        expect(calls[0].abort).toHaveBeenCalledTimes(1);

        // 被 abort 的请求不会再回调，必须靠 pendingSettlers 结算：done 不 resolve 就是悬挂
        const settled = await Promise.race([
            done.then(() => 'done' as const),
            new Promise<'timeout'>((resolve) => setTimeout(() => resolve('timeout'), 1000)),
        ]);
        expect(settled).toBe('done');
        expect(onSuccess).not.toHaveBeenCalled();
    });
});