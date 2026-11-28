import syssocket from '@/common/syssocket';
import { reactive } from 'vue';
import { i18n } from '@/i18n';
import { completeNotification, createOrUpdateNotification } from '../global-notification-manager';
import MachineFolderUploadProgress from './MachineFolderUploadProgress.vue';
import { formatByteSize } from '@/common/utils/format';
import { shouldApplyLocalProgress } from './upload-progress-source';

/** 单个文件的上传状态 */
export interface FolderFileProgress {
    path: string;
    status: 'waiting' | 'uploading' | 'complete' | 'error';
    progress: number;
    currentSize: number; // 当前已上传大小
    totalSize: number; // 文件总大小
    timestamp: number; // 最近一次进度时间戳（用于前端计算速度）
    speed?: string;
    /** 最近一次收到服务端进度的时间戳（毫秒）；未收到过则为空 */
    serverProgressAt?: number;
}

/** 单文件进度/终态事件（用对象传参，避免位置参数错配） */
interface FileOutcome {
    status: 'uploading' | 'complete' | 'error';
    uploadedSize?: number;
    totalSize?: number;
    timestamp?: number;
    /** 进度来源：ws 为服务端已落盘字节数，local 为浏览器已发出字节数 */
    source?: 'ws' | 'local';
}

/** 文件夹上传整体状态 */
export interface FolderUploadProgress {
    authCertName: string;
    path: string;
    folderName: string;
    totalFiles: number; // 文件夹总文件数
    uploadedFiles: number; // 已上传文件数
    finishedFiles: number; // 已完成（成功或失败）的文件数
    totalSize: number; // 文件夹总大小
    uploadedSize: number; // 已上传大小
    status: 'uploading' | 'complete' | 'error';
    files: Map<string, FolderFileProgress>;
}

/** 通知关闭延迟（毫秒） */
const CLOSE_DELAY = 1000;

/** 存储上传任务的取消方法 */
const folderUploadAborters = new Map<string, () => void>();

/** 文件夹上传状态表 */
const folderStates = reactive<Map<string, FolderUploadProgress>>(new Map());

/**
 * 把数值字段收敛成「有限且非负」的字节数。
 * 非法值（undefined / NaN / 负数）一律视为无值，避免界面渲染出 NaN。
 */
function toByteSize(value: unknown): number | undefined {
    const num = typeof value === 'number' ? value : Number(value);
    if (!Number.isFinite(num) || num < 0) {
        return undefined;
    }
    return num;
}

/**
 * 结束文件夹上传任务：写入终态 → 延迟关闭通知 → 清理状态（幂等）
 */
export function finishUploadFolderNotification(uploadId: string, status: 'complete' | 'error'): void {
    const state = folderStates.get(uploadId);
    if (!state) {
        return;
    }
    if (state.status !== 'uploading') {
        return;
    }
    state.status = status;
    folderUploadAborters.delete(uploadId);

    setTimeout(() => {
        folderStates.delete(uploadId);
    }, CLOSE_DELAY);
    completeNotification(uploadId, CLOSE_DELAY);
}

/**
 * 标记文件夹中单个文件的终态（http 收尾兜底用）
 *
 * 与 ws 消息走同一个应用函数，保证「同一个文件只被计一次」：
 * ws 的 complete 与 http 的成功回调可能先后到达，重复计数会让完成数超过总文件数。
 */
export function markFolderFileFinished(
    uploadId: string,
    filePath: string,
    status: 'complete' | 'error',
    uploadedSize?: number
): void {
    const state = folderStates.get(uploadId);
    if (!state || state.status !== 'uploading') {
        return;
    }
    applyFileOutcome(state, filePath, { status, uploadedSize });
    maybeFinishFolder(uploadId);
}

/**
 * 应用浏览器本地的单文件上传进度
 *
 * ws 通道断开时服务端进度收不到，本地进度是通知里进度条的唯一来源；
 * 服务端进度正常上报时本地让位（浏览器发出的字节远早于服务端落盘），
 * 但服务端静默超过阈值（ws 中途断链）后由本地接管，否则进度条会卡死。
 */
export function markFolderFileProgress(uploadId: string, filePath: string, uploadedSize: number, totalSize: number): void {
    const state = folderStates.get(uploadId);
    if (!state || state.status !== 'uploading') {
        return;
    }
    applyFileOutcome(state, filePath, { status: 'uploading', uploadedSize, totalSize, timestamp: Date.now(), source: 'local' });
}

/**
 * 所有文件都已结束时关闭文件夹通知
 *
 * ws 消息与 http 回执两条路径都要走这里，否则只有一条路径到达时通知会永久悬挂。
 */
function maybeFinishFolder(uploadId: string) {
    const state = folderStates.get(uploadId);
    if (!state || state.status !== 'uploading') {
        return;
    }
    if (state.finishedFiles < state.totalFiles) {
        return;
    }
    const hasError = Array.from(state.files.values()).some((f) => f.status === 'error');
    finishUploadFolderNotification(uploadId, hasError ? 'error' : 'complete');
}

/**
 * 把单文件的进度/终态应用到文件夹状态上（幂等：终态文件不再被改写）
 *
 * 进度必须单调递增（本地进度可能领先服务端落盘量，ws 事件不能把进度拉回去）；
 * 但两者不能简单叠加：服务端进度正常上报时，本地进度让位并封顶 99%，
 * 否则秒级完成的本地进度会让进度条虚高到 100% 后长时间停留；
 * 服务端静默超过阈值（ws 中途断链）则允许本地接管。
 */
function applyFileOutcome(state: FolderUploadProgress, filePath: string, outcome: FileOutcome): void {
    const matchedFile = state.files.get(filePath);
    if (!matchedFile) {
        return;
    }
    // 已完成的文件不再被后续消息改写（避免完成数重复累加）
    if (matchedFile.status === 'complete' || matchedFile.status === 'error') {
        return;
    }

    const isLocal = outcome.source === 'local';

    if (outcome.status === 'uploading') {
        const { uploadedSize, totalSize, timestamp } = outcome;
        if (uploadedSize === undefined || totalSize === undefined || totalSize <= 0) {
            return;
        }
        if (isLocal && !shouldApplyLocalProgress(matchedFile.serverProgressAt)) {
            return;
        }
        if (!isLocal) {
            matchedFile.serverProgressAt = Date.now();
        }

        let currentSize = Math.max(matchedFile.currentSize, uploadedSize);
        if (isLocal) {
            // 本地进度封顶 99%：完成与否只由终态（ws / http 回执）决定
            currentSize = Math.min(currentSize, Math.floor(totalSize * 0.99));
        }
        const sizeDiff = currentSize - matchedFile.currentSize;
        matchedFile.status = 'uploading';
        matchedFile.totalSize = totalSize;
        // 速度用「更新前」的 currentSize 计算，否则差值恒为 0
        if (timestamp !== undefined) {
            if (!matchedFile.timestamp) {
                matchedFile.timestamp = timestamp;
            } else {
                const timeDiff = (timestamp - matchedFile.timestamp) / 1000;
                matchedFile.timestamp = timestamp;
                if (timeDiff > 0 && sizeDiff > 0) {
                    matchedFile.speed = `${formatByteSize(sizeDiff / timeDiff)}/s`;
                }
            }
        }
        matchedFile.currentSize = currentSize;
        matchedFile.progress = Math.min(100, Math.floor((currentSize / totalSize) * 100));
        return;
    }

    const { uploadedSize, totalSize } = outcome;

    if (outcome.status === 'complete') {
        matchedFile.status = 'complete';
        matchedFile.progress = 100;
        if (totalSize !== undefined && totalSize > 0) {
            matchedFile.totalSize = totalSize;
        }
        // 已上传字节数：ws 终态带后端统计值，http 回执带浏览器已知的 file.size
        if (uploadedSize !== undefined && uploadedSize > 0) {
            matchedFile.currentSize = uploadedSize;
        }
        if (matchedFile.currentSize === 0) {
            matchedFile.currentSize = matchedFile.totalSize;
        }
        state.uploadedFiles = (state.uploadedFiles || 0) + 1;
        state.finishedFiles = (state.finishedFiles || 0) + 1;
        state.uploadedSize += matchedFile.currentSize;
        return;
    }

    matchedFile.status = 'error';
    matchedFile.progress = 0;
    state.finishedFiles = (state.finishedFiles || 0) + 1;
}

/**
 * 更新文件夹上传进度（处理后端推送的单文件进度消息）
 */
export function handleUploadFolderProgress(content: Record<string, unknown>) {
    const uploadId = content.uploadId as string;
    const filename = content.filename as string;
    const path = content.path as string;

    if (!uploadId || !filename) {
        return;
    }

    const folderState = folderStates.get(uploadId);
    if (!folderState) {
        return;
    }
    // 整体已终态，迟到的单文件消息直接丢弃
    if (folderState.status !== 'uploading') {
        return;
    }

    // 构建文件完整路径（后端推送的 path + filename）
    const backendFilePath = path ? `${path}/${filename}` : filename;
    const status = content.status as string;
    const uploadedSize = toByteSize(content.uploadedSize);
    const totalSize = toByteSize(content.totalSize);
    const timestamp = toByteSize(content.timestamp);

    if (status === 'uploading') {
        applyFileOutcome(folderState, backendFilePath, { status: 'uploading', uploadedSize, totalSize, timestamp });
    } else if (status === 'complete' || status === 'error') {
        applyFileOutcome(folderState, backendFilePath, { status, uploadedSize, totalSize, timestamp });
    }

    // 全部文件都已结束 → 关闭文件夹通知
    maybeFinishFolder(uploadId);
}

/**
 * 创建文件夹上传通知
 */
export function createUploadFolderNotification(uploadId: string, data: FolderUploadProgress) {
    const props = {
        progress: data,
        onCancel: () => {
            const aborter = folderUploadAborters.get(uploadId);
            if (!aborter) {
                return;
            }
            // 取消是一次性动作：先注销再断链
            folderUploadAborters.delete(uploadId);
            aborter();

            data.folderName = `${i18n.global.t('machine.uploadCancelled')}: ${data.folderName || ''}`;
            finishUploadFolderNotification(uploadId, 'error');
        },
    };

    createOrUpdateNotification(uploadId, 'machineFolderUpload', data, MachineFolderUploadProgress, props, {
        title: 'machine.folderUpload',
    });

    folderStates.set(uploadId, data);
}

/**
 * 注册文件夹上传进度消息处理
 */
export async function registerFolderUploadProgressHandler() {
    await syssocket.registerMsgHandler('machineFolderUploadProgress', function (message: Record<string, unknown>) {
        const content = message.params as Record<string, unknown>;
        const uploadId = content.uploadId;

        if (!uploadId) {
            return;
        }

        // 文件夹上传：处理单文件进度和完成消息
        // 注意：文件夹上传时，单个文件的 complete/error 不关闭通知，只标记文件状态
        handleUploadFolderProgress(content);
    });
}

/**
 * 注册文件夹上传任务的取消方法（通知创建后同步调用；取消动作在用户点击时才按 id 取用）
 */
export function registerUploadFolderAborter(uploadId: string, abort: () => void) {
    folderUploadAborters.set(uploadId, abort);
}
