import { describe, expect, it, vi, beforeEach } from 'vitest';

/**
 * 单文件上传进度通知的回归锁
 *
 * 缺陷形态（用户实测）：页面放置很久后再上传，通知里「总大小」「已上传」显示 NaN，
 * 速度恒为 0 B/s，进度永远停在 0%。
 *
 * 两个根因都被本用例覆盖：
 * 1. 创建通知时未初始化 totalSize/uploadedSize（undefined 参与对数运算 → NaN）；
 * 2. 通知只依赖 ws 终态消息收尾，ws 通道不可用时永久悬挂。
 */

/** 捕获注册的 ws 消息处理器 */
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
vi.mock('../MachineFileUploadProgress.vue', () => ({ default: {} }));

const { activeNotifications } = await import('../../global-notification-manager');
const { createUploadFileNotification, finishUploadFileNotification, getFileUploadState, registerMachineFileUploadProgress, updateUploadFileProgress } = await import(
    '../machine-file-upload-progress'
);
const { LOCAL_PROGRESS_TAKEOVER_MS } = await import('../upload-progress-source');

beforeEach(async () => {
    wsHandler = undefined;
    activeNotifications.clear();
    await registerMachineFileUploadProgress();
});

describe('机器单文件上传进度通知', () => {
    it('创建通知时必须带上已知的总大小，首帧不得是 NaN', () => {
        createUploadFileNotification('upload-1', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        const state = getFileUploadState('upload-1');
        expect(state?.totalSize).toBe(2048);
        expect(state?.uploadedSize).toBe(0);
        expect(state?.status).toBe('uploading');
        expect(Number.isNaN(state?.totalSize)).toBe(false);
    });

    it('ws 进度消息推进已上传字节数', () => {
        createUploadFileNotification('upload-2', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        wsHandler?.({
            params: { uploadId: 'upload-2', status: 'uploading', uploadedSize: 1024, totalSize: 2048, timestamp: Date.now() },
        });

        expect(getFileUploadState('upload-2')?.uploadedSize).toBe(1024);
    });

    it('ws 终态消息落地终态并关闭通知', () => {
        createUploadFileNotification('upload-3', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        wsHandler?.({
            params: { uploadId: 'upload-3', status: 'complete', uploadedSize: 2048, totalSize: 2048, timestamp: Date.now() },
        });

        expect(getFileUploadState('upload-3')?.status).toBe('complete');
        expect(getFileUploadState('upload-3')?.uploadedSize).toBe(2048);
    });

    it('http 兜底收尾：ws 终态消息丢失时也能结束通知', () => {
        createUploadFileNotification('upload-4', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        // 模拟 ws 完全不可用：只有 http 回执
        finishUploadFileNotification('upload-4', 'complete', 2048);

        expect(getFileUploadState('upload-4')?.status).toBe('complete');
    });

    it('终态幂等：迟到的终态不得把失败翻转成成功', () => {
        createUploadFileNotification('upload-5', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        finishUploadFileNotification('upload-5', 'error');
        expect(getFileUploadState('upload-5')?.status).toBe('error');

        finishUploadFileNotification('upload-5', 'complete', 2048);
        expect(getFileUploadState('upload-5')?.status).toBe('error');
    });

    it('终态之后到达的中间进度被忽略', () => {
        createUploadFileNotification('upload-6', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        finishUploadFileNotification('upload-6', 'complete', 2048);
        wsHandler?.({
            params: { uploadId: 'upload-6', status: 'uploading', uploadedSize: 512, totalSize: 2048, timestamp: Date.now() },
        });

        expect(getFileUploadState('upload-6')?.uploadedSize).toBe(2048);
    });

    it('后端推送非法字节数（-1 / NaN）时不得污染状态', () => {
        createUploadFileNotification('upload-7', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        wsHandler?.({
            params: { uploadId: 'upload-7', status: 'uploading', uploadedSize: -1, totalSize: -1, timestamp: Date.now() },
        });

        const state = getFileUploadState('upload-7');
        expect(state?.uploadedSize).toBe(0);
        expect(state?.totalSize).toBe(2048);
        expect(Number.isNaN(state?.uploadedSize)).toBe(false);
        expect(Number.isNaN(state?.totalSize)).toBe(false);
    });

    it('本地进度（浏览器上报）也能推进已上传字节数', () => {
        createUploadFileNotification('upload-8', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        // ws 全程不可用：只有 http 上传的本地进度
        updateUploadFileProgress('upload-8', 1024, 2048, { source: 'local' });

        expect(getFileUploadState('upload-8')?.uploadedSize).toBe(1024);
        expect(getFileUploadState('upload-8')?.totalSize).toBe(2048);

        // 服务端进度滞后于本地时不得把进度拉回去（进度必须单调）
        updateUploadFileProgress('upload-8', 512, 2048, { source: 'local' });
        expect(getFileUploadState('upload-8')?.uploadedSize).toBe(1024);
    });

    it('本地进度封顶 99%：完成只能由终态事件宣布', () => {
        createUploadFileNotification('upload-10', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 1000,
            status: 'uploading',
            timestamp: Date.now(),
        });

        updateUploadFileProgress('upload-10', 1000, 1000, { source: 'local' });

        expect(getFileUploadState('upload-10')?.uploadedSize).toBe(990);
    });

    it('服务端进度已就绪后，本地进度让位（避免虚高）', () => {
        createUploadFileNotification('upload-11', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 1000,
            status: 'uploading',
            timestamp: Date.now(),
        });

        updateUploadFileProgress('upload-11', 300, 1000);
        // 浏览器已把整包发出，但服务端只落盘 300 字节：不能因此显示 990
        updateUploadFileProgress('upload-11', 1000, 1000, { source: 'local' });

        expect(getFileUploadState('upload-11')?.uploadedSize).toBe(300);
    });

    it('ws 中途断链：服务端进度静默满阈值后由本地进度接管', () => {
        vi.useFakeTimers();
        try {
            vi.setSystemTime(new Date(2026, 0, 1, 0, 0, 0));
            createUploadFileNotification('upload-12', {
                authCertName: 'ac1',
                path: '/tmp',
                filename: 'a.txt',
                uploadedSize: 0,
                totalSize: 1000,
                status: 'uploading',
                timestamp: Date.now(),
            });

            updateUploadFileProgress('upload-12', 300, 1000);

            // 静默还在阈值内：本地进度仍让位
            vi.setSystemTime(Date.now() + LOCAL_PROGRESS_TAKEOVER_MS - 100);
            updateUploadFileProgress('upload-12', 600, 1000, { source: 'local' });
            expect(getFileUploadState('upload-12')?.uploadedSize).toBe(300);

            // 静默满阈值（边界）：本地接管，进度条不再卡死
            vi.setSystemTime(Date.now() + 100);
            updateUploadFileProgress('upload-12', 800, 1000, { source: 'local' });
            expect(getFileUploadState('upload-12')?.uploadedSize).toBe(800);

            // 服务端恢复推送：立即重新以服务端为真值，本地再次让位
            updateUploadFileProgress('upload-12', 900, 1000);
            expect(getFileUploadState('upload-12')?.uploadedSize).toBe(900);
            updateUploadFileProgress('upload-12', 990, 1000, { source: 'local' });
            expect(getFileUploadState('upload-12')?.uploadedSize).toBe(900);
        } finally {
            vi.useRealTimers();
        }
    });

    it('终态之后本地进度也不得把状态改回去', () => {
        createUploadFileNotification('upload-9', {
            authCertName: 'ac1',
            path: '/tmp',
            filename: 'a.txt',
            uploadedSize: 0,
            totalSize: 2048,
            status: 'uploading',
            timestamp: Date.now(),
        });

        finishUploadFileNotification('upload-9', 'complete', 2048);
        updateUploadFileProgress('upload-9', 512, 2048);

        expect(getFileUploadState('upload-9')?.status).toBe('complete');
        expect(getFileUploadState('upload-9')?.uploadedSize).toBe(2048);
    });
});
