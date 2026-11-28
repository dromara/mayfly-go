import syssocket from '@/common/syssocket';
import { reactive } from 'vue';
import { i18n } from '@/i18n';
import { completeNotification, createOrUpdateNotification } from '../global-notification-manager';
import MachineFileUploadProgress from './MachineFileUploadProgress.vue';
import { shouldApplyLocalProgress } from './upload-progress-source';

/**
 * 单文件上传进度（前端唯一真源）
 *
 * 字段语义：
 * - totalSize：发起上传时浏览器就知道文件大小，前端先落上这个值，
 *   不依赖 ws 消息；ws 消息缺失时也不会渲染成 NaN。
 * - uploadedSize：已上传字节数，0 表示尚未收到任何进度。
 * - status：uploading / complete / error，complete 与 error 为终态。
 * - timestamp：最近一次更新的毫秒时间戳，用于计算瞬时速度。
 * - serverProgressAt：最近一次收到服务端进度的时间戳，用于判断本地进度是否可以让位/接管。
 */
export interface FileUploadProgress {
    authCertName: string; // 授权凭证名
    path: string; // 目标目录
    filename: string; // 文件名
    uploadedSize: number;
    totalSize: number;
    status: 'uploading' | 'complete' | 'error';
    timestamp: number;
    /** 最近一次收到服务端进度的时间戳（毫秒）；未收到过则为空 */
    serverProgressAt?: number;
}

/** 通知关闭延迟（毫秒）：先让用户看到终态再收起 */
const CLOSE_DELAY = 1000;

/** 上传任务状态表（key: uploadId） */
const fileStates = reactive<Map<string, FileUploadProgress>>(new Map());

/** 上传任务取消器 */
const uploadAborters = new Map<string, () => void>();

/**
 * 把 ws 消息里的数值字段收敛成「有限且非负」的字节数。
 * 非法值（undefined / NaN / 负数，如 HTTP 未知长度的 -1）一律视为无值，
 * 不能直接写进进度状态，否则界面会渲染出 NaN。
 */
function toByteSize(value: unknown): number | undefined {
    const num = typeof value === 'number' ? value : Number(value);
    if (!Number.isFinite(num) || num < 0) {
        return undefined;
    }
    return num;
}

/** 取任务状态（测试与调用方读取用） */
export function getFileUploadState(uploadId: string): FileUploadProgress | undefined {
    return fileStates.get(uploadId);
}

/**
 * 结束上传任务：写入终态 → 延迟关闭通知 → 清理状态。
 *
 * 终态有三个来源（ws 终态消息、http 请求收尾、用户取消），必须幂等：
 * 谁先到谁生效，后到的直接忽略，避免「已失败又被改成成功」这类翻转。
 */
export function finishUploadFileNotification(
    uploadId: string,
    status: 'complete' | 'error',
    uploadedSize?: number
): void {
    const progress = fileStates.get(uploadId);
    if (!progress) {
        return;
    }
    if (progress.status !== 'uploading') {
        // 已进入终态，忽略迟到的终态/进度
        return;
    }

    const size = toByteSize(uploadedSize);
    if (size !== undefined) {
        progress.uploadedSize = size;
    }
    if (status === 'complete') {
        // 完成时已上传量等于总量（总量未知时以已上传量兜底）
        if (progress.totalSize <= 0) {
            progress.totalSize = progress.uploadedSize;
        }
        progress.uploadedSize = progress.totalSize;
    }
    progress.status = status;
    progress.timestamp = Date.now();

    uploadAborters.delete(uploadId);

    // 延迟清理状态表：期间迟到的 ws 消息会被终态判定忽略
    setTimeout(() => {
        fileStates.delete(uploadId);
    }, CLOSE_DELAY);
    completeNotification(uploadId, CLOSE_DELAY);
}

/**
 * 推进上传进度（ws 推送与浏览器本地进度共用）
 *
 * 两个来源语义不同，不能简单叠加：
 * - ws：服务端已落盘字节数，是真实进度；
 * - local：浏览器已发出字节数。到本机后端是秒级的，服务端进度正常上报时本地生效
 *   就会把进度条拉到虚高（比如秒到 100% 后长时间停留），所以本地让位；
 *   但 ws 中途断掉后服务端不再有进度，静默超过阈值就由本地接管，否则进度条卡死。
 * 两个来源都要求进度单调递增；终态之后到达的进度一律丢弃。
 */
export function updateUploadFileProgress(
    uploadId: string,
    uploadedSize?: number,
    totalSize?: number,
    options: { timestamp?: number; source?: 'ws' | 'local' } = {}
): void {
    const progress = fileStates.get(uploadId);
    if (!progress || progress.status !== 'uploading') {
        return;
    }

    const source = options.source ?? 'ws';
    const now = Date.now();
    if (source === 'ws') {
        progress.serverProgressAt = now;
    } else if (!shouldApplyLocalProgress(progress.serverProgressAt, now)) {
        // 服务端进度仍在正常上报：本地让位，避免「秒到 100% 后长时间停留」
        return;
    }

    const total = toByteSize(totalSize);
    if (total !== undefined && total > 0) {
        progress.totalSize = total;
    }

    let uploaded = toByteSize(uploadedSize);
    if (uploaded !== undefined) {
        // 本地进度封顶 99%：是否完成只由终态事件决定，避免长时间显示 100% 却未完成
        if (source === 'local' && progress.totalSize > 0) {
            uploaded = Math.min(uploaded, Math.floor(progress.totalSize * 0.99));
        }
        progress.uploadedSize = Math.max(progress.uploadedSize, uploaded);
    }
    progress.timestamp = toByteSize(options.timestamp) ?? Date.now();
}

/**
 * 注册机器文件上传进度消息处理
 */
export async function registerMachineFileUploadProgress() {
    await syssocket.registerMsgHandler('machineFileUploadProgress', function (message: Record<string, unknown>) {
        const content = message.params as Record<string, unknown> | undefined;
        if (!content || typeof content !== 'object') {
            return;
        }
        const uploadId = typeof content.uploadId === 'string' ? content.uploadId : '';
        if (!uploadId) {
            return;
        }

        const progress = fileStates.get(uploadId);
        if (!progress) {
            return;
        }

        const status = typeof content.status === 'string' ? content.status : '';

        // 终态消息：先应用终态快照，再关闭通知
        if (status === 'complete' || status === 'error') {
            finishUploadFileNotification(uploadId, status, toByteSize(content.uploadedSize));
            return;
        }

        updateUploadFileProgress(uploadId, toByteSize(content.uploadedSize), toByteSize(content.totalSize), {
            timestamp: toByteSize(content.timestamp),
        });
    });
}

/**
 * 创建（或更新）单文件上传通知。
 *
 * 注意：调用方必须先给出 totalSize（浏览器已知文件大小），
 * 否则首帧会退化成 0 大小 / NaN。
 */
export function createUploadFileNotification(uploadId: string, data: FileUploadProgress) {
    const props = {
        progress: data,
        onCancel: () => {
            const aborter = uploadAborters.get(uploadId);
            if (!aborter) {
                return;
            }
            // 取消是一次性动作：先注销再断链，重复点击不会二次 abort
            uploadAborters.delete(uploadId);
            aborter();

            data.filename = `${i18n.global.t('machine.uploadCancelled')}: ${data.filename || ''}`;
            finishUploadFileNotification(uploadId, 'error');
        },
    };

    createOrUpdateNotification(uploadId, 'machineFileUpload', data, MachineFileUploadProgress, props, {
        title: 'machine.fileUpload',
    });

    fileStates.set(uploadId, data);
}

/**
 * 注册上传任务的取消方法（通知创建后同步调用；取消动作在用户点击时才按 id 取用）
 */
export function registerUploadFileAborter(uploadId: string, abort: () => void) {
    uploadAborters.set(uploadId, abort);
}
