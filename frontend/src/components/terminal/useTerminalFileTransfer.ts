import { Msg } from '@/hooks/useI18n';
import { i18n } from '@/i18n';
import { downloadFile } from '@/common/utils/file';
import { buildFileDownloadUrl, machineApi, uploadFile, uploadFolder } from '@/views/ops/machine/api';
import { resolveTerminalDownloadPath } from './common';

export interface TerminalFileTarget {
    machineCode: string;
    authCertName: string;
    fileId: number;
    variant: string;
}

/** 终端文件传输：选中文件下载、文件/文件夹上传与拖拽上传 */
export function useTerminalFileTransfer(target: () => TerminalFileTarget, getCurrentPath: () => Promise<string>) {
    const getCurrentPathOrDefault = async (): Promise<string> => {
        try {
            return await getCurrentPath();
        } catch (e) {
            return '~';
        }
    };

    // 下载选中的文件
    const downloadSelectedFile = async (filePath: string) => {
        if (!target().machineCode || !target().authCertName) {
            Msg.error('components.terminal.downloadFailed', { error: i18n.global.t('components.terminal.missingMachineInfo') });
            return;
        }

        try {
            // 获取当前路径
            const currentPath = await getCurrentPathOrDefault();

            // 绝对路径与 ~ 路径按原值使用，相对路径才基于当前目录解析
            const fullPath = resolveTerminalDownloadPath(filePath, currentPath);

            // 先验证文件是否存在
            try {
                await machineApi.fileStat.request(
                    {
                        machineCode: target().machineCode,
                        variant: target().variant,
                        fileId: target().fileId,
                        authCertName: target().authCertName,
                        path: fullPath,
                    },
                    // 错误文案下方会带上待下载完整路径再提示，避免请求层先弹一条无上下文的 toast
                    { silentError: true }
                );
            } catch (error: unknown) {
                const msg = error instanceof Error ? error.message : String(error);
                Msg.error('components.terminal.downloadFailed', { error: msg });
                return;
            }

            // 下载文件
            downloadFile(
                buildFileDownloadUrl({
                    machineCode: target().machineCode,
                    fileId: target().fileId,
                    path: fullPath,
                    authCertName: target().authCertName,
                    variant: target().variant,
                })
            );

            Msg.success('components.terminal.startDownload', { file: fullPath });
        } catch (error: unknown) {
            const msg = error instanceof Error ? error.message : String(error);
            Msg.error('components.terminal.downloadFailed', { error: msg });
        }
    };

    // 触发文件上传
    const triggerFilesUpload = () => {
        const input = document.createElement('input');
        input.type = 'file';
        input.multiple = true;
        input.style.display = 'none';

        input.addEventListener('change', () => {
            if (input.files && input.files.length > 0) {
                uploadFilesToCurrentPath(input.files);
            }
            input.remove();
        });

        document.body.appendChild(input);
        input.click();
    };

    // 触发文件夹上传
    const triggerFolderUpload = () => {
        const input = document.createElement('input');
        input.type = 'file';
        input.multiple = true;
        const htmlInput = input as HTMLInputElement & { webkitdirectory: boolean; directory: boolean };
        htmlInput.webkitdirectory = true;
        htmlInput.directory = true;
        input.style.display = 'none';

        input.addEventListener('change', () => {
            if (input.files && input.files.length > 0) {
                uploadFolderToCurrentPath(input.files);
            }
            input.remove();
        });

        document.body.appendChild(input);
        input.click();
    };

    // 上传文件到当前路径
    const uploadFilesToCurrentPath = async (files: FileList | File[]) => {
        try {
            // 获取当前路径
            const currentPath = await getCurrentPathOrDefault();

            for (const file of Array.from(files)) {
                uploadFile(
                    file,
                    {
                        machineCode: target().machineCode,
                        authCertName: target().authCertName,
                        variant: target().variant,
                        fileId: target().fileId,
                        path: currentPath,
                        filename: file.name,
                    },
                    {
                        onSuccess: () => {
                            Msg.success('components.terminal.uploadSuccess');
                        },
                        onError: (error) => {
                            Msg.error('components.terminal.uploadFailed', { error: error.message });
                        },
                    }
                );
            }
        } catch (error: unknown) {
            const msg = error instanceof Error ? error.message : String(error);
            Msg.error('components.terminal.uploadFailed', { error: msg });
        }
    };

    // 上传文件夹到当前路径
    const uploadFolderToCurrentPath = async (files: FileList) => {
        try {
            // 获取当前路径
            const currentPath = await getCurrentPathOrDefault();

            uploadFolder(
                files,
                {
                    machineCode: target().machineCode,
                    authCertName: target().authCertName,
                    variant: target().variant,
                    fileId: target().fileId,
                    path: currentPath,
                },
                {
                    onSuccess: () => {
                        Msg.success('components.terminal.uploadSuccess');
                    },
                    onError: (error: Error) => {
                        Msg.error('components.terminal.uploadFailed', { error: error.message });
                    },
                }
            );
        } catch (error: unknown) {
            const msg = error instanceof Error ? error.message : String(error);
            Msg.error('components.terminal.uploadFailed', { error: msg });
        }
    };

    // 处理文件拖拽上传
    const handleFileDrop = async (items: DataTransferItemList) => {
        if (!target().machineCode || !target().authCertName) {
            Msg.error('components.terminal.uploadFailed', { error: i18n.global.t('components.terminal.missingMachineInfo') });
            return;
        }

        const files: File[] = [];
        for (let i = 0; i < items.length; i++) {
            const item = items[i];
            if (item.kind === 'file') {
                const file = item.getAsFile();
                if (file) {
                    files.push(file);
                }
            }
        }

        if (files.length > 0) {
            await uploadFilesToCurrentPath(files);
        }
    };

    return { downloadSelectedFile, triggerFilesUpload, triggerFolderUpload, handleFileDrop };
}
