import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FolderUploadProgress } from '../machine-folder-upload-progress';

/**
 * 文件夹上传进度通知的回归锁
 *
 * 覆盖三类真实缺陷：
 * 1. 同一次上传里 ws 终态与 http 回执先后到达，同一文件被计两次 → 完成数超过总文件数；
 * 2. 速度单位重复拼接，界面上出现 `1.5KB/s/s`；
 * 3. 终态之后迟到的中间进度把已完成的文件改回上传中。
 */

let wsHandler: ((message: Record<string, unknown>) => void) | undefined;

vi.mock('@/common/syssocket', () => ({
    default: {
        registerMsgHandler: vi.fn(async (_category: string, handler: (m: Record<string, unknown>) => void) => {
            wsHandler = handler;
        }),
        init: vi.fn(async () => undefined),
    },
}));

// 组件是 .vue 文件，测试里只需类型，不需要真实渲染
vi.mock('../MachineFolderUploadProgress.vue', () => ({ default: {} }));

const { activeNotifications } = await import('../../global-notification-manager');
const { createUploadFolderNotification, markFolderFileFinished, markFolderFileProgress, registerFolderUploadProgressHandler } = await import(
    '../machine-folder-upload-progress'
);
const { LOCAL_PROGRESS_TAKEOVER_MS } = await import('../upload-progress-source');

/** 构造一个文件夹上传任务；返回的对象就是通知组件持有的响应式进度 */
function createTask(uploadId: string, files: { path: string; size: number }[]): FolderUploadProgress {
    const task: FolderUploadProgress = {
        authCertName: 'ac1',
        path: '/tmp',
        folderName: 'dir',
        totalFiles: files.length,
        uploadedFiles: 0,
        finishedFiles: 0,
        totalSize: files.reduce((sum, file) => sum + file.size, 0),
        uploadedSize: 0,
        status: 'uploading',
        files: new Map(
            files.map((file) => [
                file.path,
                { path: file.path, status: 'waiting' as const, progress: 0, currentSize: 0, totalSize: file.size, timestamp: 0 },
            ])
        ),
    };
    createUploadFolderNotification(uploadId, task);
    return task;
}

/** 构造一条后端单文件进度事件 */
function wsProgress(uploadId: string, filename: string, uploadedSize: number, totalSize: number, timestamp: number) {
    wsHandler?.({
        params: { uploadId, path: '/tmp', filename, status: 'uploading', uploadedSize, totalSize, timestamp },
    });
}

beforeEach(async () => {
    wsHandler = undefined;
    activeNotifications.clear();
    await registerFolderUploadProgressHandler();
});

describe('文件夹上传进度通知', () => {
    it('同一文件的 ws 终态与 http 回执只计一次', () => {
        const task = createTask('folder-1', [
            { path: '/tmp/a.txt', size: 10 },
            { path: '/tmp/b.txt', size: 20 },
        ]);

        // http 回执先到，随后 ws 终态迟到
        markFolderFileFinished('folder-1', '/tmp/a.txt', 'complete', 10);
        markFolderFileFinished('folder-1', '/tmp/a.txt', 'complete', 10);

        expect(task.uploadedFiles).toBe(1);
        expect(task.finishedFiles).toBe(1);
        expect(task.uploadedSize).toBe(10);
        expect(task.files.get('/tmp/a.txt')?.status).toBe('complete');
        // 还有文件没结束，整体不得提前收尾
        expect(task.status).toBe('uploading');

        markFolderFileFinished('folder-1', '/tmp/b.txt', 'complete', 20);

        expect(task.finishedFiles).toBe(2);
        expect(task.uploadedSize).toBe(30);
        expect(task.status).toBe('complete');
    });

    it('存在失败文件时整体终态为 error', () => {
        const task = createTask('folder-2', [{ path: '/tmp/a.txt', size: 10 }]);

        markFolderFileFinished('folder-2', '/tmp/a.txt', 'error');

        expect(task.status).toBe('error');
    });

    it('ws 进度推进速度与百分比，速度单位不得重复拼接', () => {
        const task = createTask('folder-3', [{ path: '/tmp/a.txt', size: 4096 }]);

        wsProgress('folder-3', 'a.txt', 1024, 4096, 1_000);
        wsProgress('folder-3', 'a.txt', 3072, 4096, 2_000);

        const file = task.files.get('/tmp/a.txt');
        expect(file?.status).toBe('uploading');
        expect(file?.currentSize).toBe(3072);
        expect(file?.progress).toBe(75);
        // 两条消息相隔 1s，前进 2048 字节 → 2KB/s
        expect(file?.speed).toBe('2KB/s');
        expect(file?.speed).not.toContain('/s/s');
    });

    it('终态之后迟到的中间进度不得把文件改回上传中', () => {
        const task = createTask('folder-4', [{ path: '/tmp/a.txt', size: 10 }]);

        wsProgress('folder-4', 'a.txt', 5, 10, 1_000);
        markFolderFileFinished('folder-4', '/tmp/a.txt', 'complete', 10);
        wsProgress('folder-4', 'a.txt', 6, 10, 2_000);

        const file = task.files.get('/tmp/a.txt');
        expect(file?.status).toBe('complete');
        expect(file?.progress).toBe(100);
        expect(file?.currentSize).toBe(10);
    });

    it('本地进度（浏览器上报）也能推进单文件进度', () => {
        const task = createTask('folder-5', [{ path: '/tmp/a.txt', size: 4096 }]);

        // ws 全程不可用：只有本地进度
        markFolderFileProgress('folder-5', '/tmp/a.txt', 2048, 4096);

        const file = task.files.get('/tmp/a.txt');
        expect(file?.status).toBe('uploading');
        expect(file?.currentSize).toBe(2048);
        expect(file?.progress).toBe(50);

        // 服务端 ws 进度滞后于本地时不得把进度拉回去（进度必须单调）
        wsProgress('folder-5', 'a.txt', 1024, 4096, Date.now());
        expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(2048);
        expect(task.files.get('/tmp/a.txt')?.progress).toBe(50);
    });

    it('服务端进度已就绪后，本地进度让位', () => {
        const task = createTask('folder-6', [{ path: '/tmp/a.txt', size: 1000 }]);

        wsProgress('folder-6', 'a.txt', 300, 1000, 1_000);
        // 浏览器已把整包发出，但服务端只落盘 300 字节：不能因此显示 99%
        markFolderFileProgress('folder-6', '/tmp/a.txt', 1000, 1000);

        expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(300);
        expect(task.files.get('/tmp/a.txt')?.progress).toBe(30);
    });

    it('ws 中途断链：服务端进度静默满阈值后由本地进度接管', () => {
        vi.useFakeTimers();
        try {
            vi.setSystemTime(new Date(2026, 0, 1, 0, 0, 0));
            const task = createTask('folder-7', [{ path: '/tmp/a.txt', size: 1000 }]);

            wsProgress('folder-7', 'a.txt', 300, 1000, Date.now());

            // 静默还在阈值内：本地进度仍让位
            vi.setSystemTime(Date.now() + LOCAL_PROGRESS_TAKEOVER_MS - 100);
            markFolderFileProgress('folder-7', '/tmp/a.txt', 600, 1000);
            expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(300);

            // 静默满阈值（边界）：本地接管，进度条不再卡死
            vi.setSystemTime(Date.now() + 100);
            markFolderFileProgress('folder-7', '/tmp/a.txt', 800, 1000);
            expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(800);

            // 服务端恢复推送：立即重新以服务端为真值，本地再次让位
            wsProgress('folder-7', 'a.txt', 900, 1000, Date.now());
            expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(900);
            markFolderFileProgress('folder-7', '/tmp/a.txt', 990, 1000);
            expect(task.files.get('/tmp/a.txt')?.currentSize).toBe(900);
        } finally {
            vi.useRealTimers();
        }
    });
});