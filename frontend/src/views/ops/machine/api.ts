import Api, { UploadOptions } from '@/common/Api';
import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import { templateResolve } from '@/common/utils/string';
import type { PageParam, PageResult } from '@/types/common';
import {
    createUploadFileNotification,
    finishUploadFileNotification,
    registerUploadFileAborter,
    updateUploadFileProgress,
} from '@/components/system-message/machine/machine-file-upload-progress';
import {
    createUploadFolderNotification,
    markFolderFileFinished,
    markFolderFileProgress,
    registerUploadFolderAborter,
} from '@/components/system-message/machine/machine-folder-upload-progress';
import syssocket from '@/common/syssocket';
import type {
    BatchCmdResult,
    BatchFileResult,
    DiskAnalysisResult,
    MachineCronJobExec,
    MachineCronJobVO,
    MachineExecTask,
    MachineExecTaskForm,
    MachineFileInfo,
    MachineFileVO,
    MachineGroupInfo,
    MachineHealth,
    MachineHostKeyVO,
    MachineListParam,
    MachineMetric,
    MachineProbe,
    MachineProbeCheck,
    MachineProbeForm,
    MachineProbeType,
    MachineScriptForm,
    MachineScriptVO,
    MachineServiceInfo,
    MachineStats,
    MachineUserInfo,
    MachineTermOp,
    MachineVO,
    SimpleMachineVO,
} from './types';

export const machineApi = {
    // 简单机器信息（按 code 列表）
    getByCodes: Api.newGet<SimpleMachineVO[], { codes: string }>('/machines/simple'),
    stats: Api.newGet<MachineStats, { machineCode: string }>('/machines/{machineCode}/stats'),
    process: Api.newGet<string, { machineCode: string }>('/machines/{machineCode}/process'),
    // 终止进程
    killProcess: Api.newDelete<void, { machineCode: string; pid: string }>('/machines/{machineCode}/process'),
    users: Api.newGet<MachineUserInfo[], { machineCode: string }>('/machines/{machineCode}/users'),
    groups: Api.newGet<MachineGroupInfo[], { machineCode: string }>('/machines/{machineCode}/groups'),
    scripts: Api.newGet<PageResult<MachineScriptVO>, { machineCode: string; category?: string; pageNum?: number; pageSize?: number }>(
        '/machines/{machineCode}/scripts'
    ),
    // 无脚本时后端返回 nil slice（序列化为 null），故可为空
    scriptCategorys: Api.newGet<string[] | null>('/machines/scripts/categorys'),
    runScript: Api.newGet<string, { scriptId: number; acCode: string; params?: string }>('/machines/scripts/{scriptId}/{acCode}/run'),
    saveScript: Api.newPost<void, MachineScriptForm>('/machines/scripts'),
    deleteScript: Api.newDelete<void, { scriptId: string }>('/machines/scripts/{scriptId}'),
    // 获取配置文件列表
    files: Api.newGet<PageResult<MachineFileVO>, { machineCode: string; pageNum?: number; pageSize?: number }>('/machines/{machineCode}/files'),
    lsFile: Api.newGet<MachineFileInfo[], MachineFileOpParam>('/machines/{machineCode}/files/{fileId}/read-dir'),
    dirSize: Api.newGet<string, MachineFileOpParam>('/machines/{machineCode}/files/{fileId}/dir-size'),
    fileStat: Api.newGet<string, MachineFileOpParam>('/machines/{machineCode}/files/{fileId}/file-stat'),
    rmFile: Api.newPost<void, MachineFileOpParam & { paths: string[] }>('/machines/{machineCode}/files/{fileId}/remove'),
    cpFile: Api.newPost<void, MachineFileOpParam & { paths: string[]; toPath: string }>('/machines/{machineCode}/files/{fileId}/cp'),
    renameFile: Api.newPost<void, MachineFileOpParam & { newname: string }>('/machines/{machineCode}/files/{fileId}/rename'),
    mvFile: Api.newPost<void, MachineFileOpParam & { paths: string[]; toPath: string }>('/machines/{machineCode}/files/{fileId}/mv'),
    uploadFile: Api.newUpload<void, MachineFileOpParam & { uploadId?: string; filename?: string; isFolderUpload?: boolean }>(
        '/machines/{machineCode}/files/{fileId}/upload'
    ),
    fileContent: Api.newGet<string, MachineFileOpParam>('/machines/{machineCode}/files/{fileId}/read'),
    createFile: Api.newPost<void, MachineFileOpParam & { type: string }>('/machines/{machineCode}/files/{fileId}/create-file'),
    // 修改文件内容
    updateFileContent: Api.newPost<void, MachineFileOpParam & { content: string }>('/machines/{machineCode}/files/{fileId}/write'),
    // 添加文件or目录
    addConf: Api.newPost<void, { id?: number; name: string; machineCode: string; type: number; path: string }>('/machines/{machineCode}/files'),
    // 删除配置的文件or目录
    delConf: Api.newDelete<void, { machineCode: string; fileId: number }>('/machines/{machineCode}/files/{fileId}'),
    // 机器终端操作记录列表
    termOpRecs: Api.newGet<PageResult<MachineTermOp>, { machineCode: string; pageNum?: number; pageSize?: number }>('/machines/{machineCode}/term-recs'),
};

/** 机器文件操作通用入参（对应后端 dto.MachineFileOp：machineCode + variant + authCertCode + path） */
export interface MachineFileOpParam {
    machineCode: string;
    /** 机器协议/方言标识：ssh / rdp / vnc */
    variant: string;
    authCertCode: string;
    path?: string;
    fileId?: number;
}

export const cronJobApi = {
    list: Api.newGet<PageResult<MachineCronJobVO>, PageParam>('/machine-cronjobs'),
    save: Api.newPost<void>('/machine-cronjobs'),
    delete: Api.newDelete<void>('/machine-cronjobs/{id}'),
    run: Api.newPost<void>('/machine-cronjobs/run/{key}'),
    execList: Api.newGet<PageResult<MachineCronJobExec>, PageParam>('/machine-cronjobs/execs'),
};

export const hostKeyApi = {
    list: Api.newGet<PageResult<MachineHostKeyVO>, PageParam & { hostAddr?: string }>('/machines/host-keys'),
    // 撤销信任后下次连接重新走首次信任流程（用于主机重装/换钥后的指纹更新）
    del: Api.newDelete<void>('/machines/host-keys/{ids}'),
};

export const batchExecApi = {
    // 多机批量命令执行：单台失败/超时不影响他台，逐台结果聚合返回
    run: Api.newPost<BatchCmdResult[], { machineCodes: string[]; cmd: string }>('/machines/batch-run-cmd'),
};

export const batchFileApi = {
    // 多机批量文件分发：文件先上传至平台文件服务得到 fileKey，再分发到各机目标目录
    dispatch: Api.newPost<BatchFileResult[], { machineCodes: string[]; fileKey: string; remotePath: string }>('/machines/batch-file'),
};

/**
 * 将本地文件上传至平台文件服务，返回 fileKey。
 *
 * 批量分发需先把文件落库再逐台重开读流（io.Reader 单次消费），故与分发解耦；
 * 走 /sys/files/upload（token 经 query 传递，与其他上传一致）
 */
const fileUploadApi = Api.newUpload<string>('/sys/files/upload');

export async function uploadFileToStore(file: File): Promise<string> {
    const formData = new FormData();
    formData.append('file', file);
    // 走统一上传入口：鉴权参数与响应解包只有一处实现
    return fileUploadApi.uploadWithResult<string>(formData);
}

export const metricApi = {
    // 单机指标趋势点：start/end 为 unix 毫秒，缺省后端取最近 24 小时
    range: Api.newGet<MachineMetric[], { machineCode: string; start?: number; end?: number }>('/machines/{machineCode}/metrics'),
    // 全机器最新健康态（按登录账号可访问范围）
    healthOverview: Api.newGet<MachineHealth[]>('/machines/health-overview'),
};

export const diskApi = {
    // 分析指定机器某路径下的目录占用（深度受限、超时兜底）
    analyze: Api.newPost<DiskAnalysisResult, { machineCode: string; path: string; depth: number }>('/machines/{machineCode}/disk-analyze'),
};

export const serviceApi = {
    list: Api.newGet<MachineServiceInfo[], { machineCode: string }>('/machines/{machineCode}/services'),
    action: Api.newPost<MachineServiceInfo, { machineCode: string; serviceName: string; action: string }>(
        '/machines/{machineCode}/services/{serviceName}/{action}'
    ),
};

export const probeApi = {
    types: Api.newGet<MachineProbeType[]>('/machine-probes/types'),
    list: Api.newGet<PageResult<MachineProbe>, { machineCode: string; pageNum?: number; pageSize?: number; name?: string }>('/machine-probes'),
    save: Api.newPost<void, MachineProbeForm>('/machine-probes'),
    delete: Api.newDelete<void, { ids: string }>('/machine-probes/{ids}'),
    run: Api.newPost<MachineProbeCheck, { id: number }>('/machine-probes/{id}/run'),
    checks: Api.newGet<PageResult<MachineProbeCheck>, { id: number; pageNum?: number; pageSize?: number }>('/machine-probes/{id}/checks'),
};

export const execTaskApi = {
    list: Api.newGet<PageResult<MachineExecTask>, { machineCode: string; pageNum?: number; pageSize?: number; name?: string; status?: number }>(
        '/machine-exec-tasks'
    ),
    detail: Api.newGet<MachineExecTask, { id: number }>('/machine-exec-tasks/{id}'),
    create: Api.newPost<MachineExecTask, MachineExecTaskForm>('/machine-exec-tasks'),
    delete: Api.newDelete<void, { id: number }>('/machine-exec-tasks/{id}'),
    cancel: Api.newPost<void, { id: number }>('/machine-exec-tasks/{id}/cancel'),
    retry: Api.newPost<MachineExecTask, { id: number }>('/machine-exec-tasks/{id}/retry'),
};

/**
 * 获取终端 WebSocket URL
 */
export function getMachineTerminalSocketUrl(authCertCode: string) {
    return `/machines/terminal/${authCertCode}`;
}

/**
 * 获取 RDP WebSocket URL
 *
 * 必须走 `baseWsUrl`：它带了 ws/wss 协议与 context-path。guacamole 的 WebSocketTunnel 拿的是原始
 * 地址、不经 axios baseURL，这里若写成 `/api/machines/rdp/...`，配置了 context-path 的部署会直接丢掉
 * 前缀（握手 404），而无 context-path 的部署看不出差别。
 */
export function getMachineRdpSocketUrl(authCertCode: string) {
    return `${config.baseWsUrl}/machines/rdp/${authCertCode}`;
}

/** 文件下载端点路径模板，占位由 templateResolve 填充 */
const FILE_DOWNLOAD_PATH = '/machines/{machineCode}/files/{fileId}/download';

/**
 * 构造由浏览器直接导航触发的文件下载地址。
 *
 * 下载需要走「另存为」而非 XHR，因此端点路径与查询参数在此集中拼装，
 * 调用方不再手写 URL；参数经 URLSearchParams 编码，含空格或中文的路径不会被截断。
 */
export function buildFileDownloadUrl(params: { machineCode: string; fileId: number; path: string; authCertCode?: string; variant: string }): string {
    const query = new URLSearchParams({
        path: params.path,
        machineCode: params.machineCode,
        authCertCode: params.authCertCode ?? '',
        fileId: String(params.fileId),
        variant: params.variant,
    });
    return `${config.baseApiUrl}${templateResolve(FILE_DOWNLOAD_PATH, params)}?${query.toString()}&${joinClientParams()}`;
}

/**
 * 文件/文件夹上传公共参数
 */
export interface UploadBaseParams {
    /** 上传ID（可选，不传则内部自动生成） */
    uploadId?: string;
    /** 机器 code */
    machineCode: string;
    /** 认证证书名称 */
    authCertCode: string;
    /** 机器协议/方言标识（ssh/rdp/vnc） */
    variant: string;
    /** 文件ID */
    fileId: number;
    /** 目标路径 */
    path: string;
}

/**
 * 文件上传参数
 */
export interface UploadParams extends UploadBaseParams {
    /** 文件名 */
    filename: string;

    /** 是否创建进度通知 */
    createProgressNotify?: boolean;
    /** 是否是文件夹上传的一部分 */
    isFolderUpload?: boolean;
}

/**
 * 上传单个文件
 * @param file 文件对象
 * @param params 上传参数
 * @param options 上传选项
 * @returns { uploadId: string; abort: () => void } 返回包含 uploadId 和中止方法的对象
 */
export function uploadFile(file: File, params: UploadParams, options: UploadOptions = {}): { uploadId: string; abort: () => void } {
    // 业务层生成 uploadId
    const uploadId = params.uploadId || `upload_${Date.now()}_${Math.random().toString(36).substring(2, 11)}`;

    // 构建查询参数对象
    const queryParams: Record<string, string> = {
        machineCode: params.machineCode,
        authCertCode: params.authCertCode,
        variant: params.variant,
        fileId: String(params.fileId),
        path: params.path,
        uploadId: uploadId,
        filename: file.name,
    };

    // 如果是文件夹上传，添加标识参数
    if (params.isFolderUpload) {
        queryParams['isFolderUpload'] = 'true';
    }

    const createNotify = params.createProgressNotify !== false;

    // 先建通知再发请求：请求可能瞬间完成，若先发请求再建通知，
    // 快速返回的终态消息会先于通知注册到达而被丢弃。
    if (createNotify) {
        createUploadFileNotification(uploadId, {
            authCertCode: params.authCertCode,
            path: params.path,
            filename: file.name,
            uploadedSize: 0,
            // 浏览器已知文件大小，首帧就能显示真实总量，不会渲染成 NaN
            totalSize: file.size,
            status: 'uploading',
            timestamp: Date.now(),
        });
    }

    // 确保系统消息通道在线：进度经 ws 回传，通道断开时上传仍能完成，
    // 但通知收不到终态消息（此时靠下面的 http 兜底收尾）
    void syssocket.init();

    // 直接使用文件流作为 body，不包装为 FormData
    const { abort } = machineApi.uploadFile.uploadRaw(file, queryParams, {
        ...options,
        // 本地进度：ws 通道断开时通知里的进度条也能动；
        // 服务端一旦发过进度就以服务端为准（method 内按 source 让位）
        onProgress: (loaded: number, total: number) => {
            if (createNotify) {
                updateUploadFileProgress(uploadId, loaded, total, { source: 'local' });
            }
            options.onProgress?.(loaded, total);
        },
        onSuccess: () => {
            // http 成功即上传完成：作为 ws 终态消息丢失时的兜底
            if (createNotify) {
                finishUploadFileNotification(uploadId, 'complete', file.size);
            }
            options.onSuccess?.();
        },
        onError: (error: Error) => {
            if (createNotify) {
                finishUploadFileNotification(uploadId, 'error');
            }
            options.onError?.(error);
        },
    });

    if (createNotify) {
        // 注册取消方法
        registerUploadFileAborter(uploadId, abort);
    }

    return { uploadId, abort };
}

/**
 * 文件夹上传参数（与单文件上传共用机器/凭证/路径定位字段）
 */
export type FolderUploadParams = UploadBaseParams;

/**
 * 上传文件夹（逐个文件流式上传，保持目录结构）
 */
export function uploadFolder(
    files: FileList | File[],
    params: FolderUploadParams,
    options: UploadOptions = {}
): { uploadId: string; abort: () => void; done: Promise<void> } {
    const uploadId = params.uploadId || `folder_${params.fileId}_${Date.now()}`;
    const fileArray = Array.from(files);
    const totalFiles = fileArray.length;
    const totalSize = fileArray.reduce((sum, file) => sum + file.size, 0);
    let isAborted = false;
    let hadError = false;
    const abortControllers: (() => void)[] = []; // 存储所有正在进行的上传的取消方法
    // 取消时用于结算在途 Promise 的回调：
    // fetch 被 abort 后不会触发 uploadRaw 的任何回调，不主动结算会让上传流程永久悬挂
    const pendingSettlers: (() => void)[] = [];

    const filepaths: string[] = [];
    // 每个文件的相对路径 → 字节数（浏览器已知，首帧就能显示真实总量）
    const fileSizeMap = new Map<string, number>();
    // 创建上传任务
    const uploadTasks = fileArray.map((file, index) => {
        const relativePath = (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name;
        const fullPath = `${params.path}/${relativePath}`;
        const dirPath = fullPath.substring(0, fullPath.lastIndexOf('/'));

        filepaths.push(fullPath);
        fileSizeMap.set(fullPath, file.size);

        return () =>
            new Promise<void>((resolve, reject) => {
                let settled = false;
                // 结算时把自己从待取消列表里摘掉：否则大文件夹会把每个已结束任务的闭包一直留在内存里
                function settleViaAbort() {
                    settle(new DOMException('Upload aborted', 'AbortError'));
                }
                const settle = (err?: Error) => {
                    if (settled) return;
                    settled = true;
                    const index = pendingSettlers.indexOf(settleViaAbort);
                    if (index >= 0) {
                        pendingSettlers.splice(index, 1);
                    }
                    if (err) {
                        reject(err);
                    } else {
                        resolve();
                    }
                };
                pendingSettlers.push(settleViaAbort);

                const { abort } = uploadFile(
                    file,
                    {
                        uploadId,
                        machineCode: params.machineCode,
                        authCertCode: params.authCertCode,
                        variant: params.variant,
                        fileId: params.fileId,
                        path: dirPath,
                        filename: file.name,
                        isFolderUpload: true,
                        createProgressNotify: false,
                    },
                    {
                        onProgress: (loaded: number, total: number) => {
                            // 文件夹里每个文件的本地进度（ws 断开时的唯一进度来源）
                            markFolderFileProgress(uploadId, fullPath, loaded, total);
                        },
                        onSuccess: () => {
                            // http 回执兜底：ws 通道不可用时，文件仍能标记为完成
                            markFolderFileFinished(uploadId, fullPath, 'complete', file.size);
                            settle();
                        },
                        onError: (error) => {
                            if (error.name === 'AbortError' || isAborted) {
                                settle(error);
                            } else {
                                hadError = true;
                                markFolderFileFinished(uploadId, fullPath, 'error');
                                options.onError?.(error);
                                settle();
                            }
                        },
                    }
                );

                // 将当前文件的取消方法添加到列表中
                abortControllers.push(abort);
            });
    });

    // 初始化进度通知
    const folderName = fileArray[0]?.webkitRelativePath?.split('/')[0] || 'folder';
    createUploadFolderNotification(uploadId, {
        authCertCode: params.authCertCode,
        path: params.path,
        folderName,
        totalFiles,
        totalSize,
        uploadedSize: 0,
        uploadedFiles: 0,
        finishedFiles: 0,
        status: 'uploading',
        files: new Map(
            filepaths.map((filepath) => [
                filepath,
                {
                    path: filepath,
                    status: 'waiting' as const,
                    progress: 0,
                    currentSize: 0,
                    // 浏览器已知每个文件的大小，首帧就能显示真实总量
                    totalSize: fileSizeMap.get(filepath) ?? 0,
                    timestamp: 0,
                },
            ])
        ),
    });

    // 并发执行
    const executeUploads = async () => {
        const maxConcurrent = 3;
        const running = new Set<Promise<void>>();
        let index = 0;

        const launchNext = () => {
            if (index >= uploadTasks.length || isAborted) return;

            const task = uploadTasks[index++]();
            running.add(task);

            // 用 then 而非 finally：任务被取消时 Promise 是 rejected 状态，
            // finally 回调里再抛错会变成未处理的 rejection
            task.then(
                () => {
                    running.delete(task);
                    if (!isAborted) launchNext();
                },
                () => {
                    running.delete(task);
                    if (!isAborted) launchNext();
                }
            );
        };

        // 启动初始并发
        for (let i = 0; i < maxConcurrent && i < uploadTasks.length; i++) {
            launchNext();
        }

        // 等待所有完成
        while (running.size > 0) {
            await Promise.race(running).catch(() => undefined);
        }

        if (!isAborted && !hadError) {
            options.onSuccess?.();
        }
    };

    // done 在所有文件结束（成功/失败/取消）后 resolve：调用方与测试据此判定流程不会悬挂
    const done = executeUploads();

    const res = {
        uploadId,
        abort: () => {
            isAborted = true;
            // 取消所有正在进行的上传请求
            abortControllers.forEach((abort) => abort());
            // 主动结算在途 Promise：fetch 被 abort 后不会回调，流程否则永久挂起
            for (const settle of [...pendingSettlers]) {
                settle();
            }
            pendingSettlers.length = 0;
        },
        done,
    };

    registerUploadFolderAborter(uploadId, res.abort);
    return res;
}
