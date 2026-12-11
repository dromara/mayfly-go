<template>
    <div class="h-full w-full flex">
        <div ref="terminalRef" class="h-full w-full terminal-container" :style="terminalContainerStyle" />

        <TerminalSearch ref="terminalSearchRef" :search-addon="state.addon.search" @close="focus" />

        <!-- 右键菜单 -->
        <Contextmenu ref="contextmenuRef" :dropdown="state.contextmenu.dropdown" :items="state.contextmenu.items" />
    </div>
</template>

<script lang="ts" setup>
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { FontWeight, ITheme, Terminal } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';

import { createWebSocket } from '@/common/request';
import { downloadFile } from '@/common/utils/file';
import { copyToClipboard, pasteFromClipboard } from '@/common/utils/string';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { useThemeConfig } from '@/store/themeConfig';
import { buildFileDownloadUrl, machineApi, uploadFile, uploadFolder } from '@/views/ops/machine/api';
import { useDebounceFn, useEventListener } from '@vueuse/core';
import { ElMessageBox } from 'element-plus';
import { storeToRefs } from 'pinia';
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import TerminalSearch from './TerminalSearch.vue';
import {
    buildTerminalSocketUrl,
    DefaultTerminalCharset,
    resolveTerminalDownloadPath,
    shouldActivateTerminalConnection,
    shouldSendInitialCommand,
    TerminalCharsetOptions,
    TerminalStatus,
} from './common';
import themes from './themes';

const { t } = useI18n();

const props = withDefaults(
    defineProps<{
        /** mounted时，是否执行init方法 */
        mountInit?: boolean;
        /** 初始化执行命令 */
        cmd?: string;
        /** 连接url */
        socketUrl?: string;
        /** 机器ID（用于文件传输） */
        machineId?: number;
        /** 授权凭证名（用于文件传输） */
        authCertName?: string;
        /** 文件ID（用于文件传输） */
        fileId?: number;
        /** 协议类型（用于文件传输） */
        protocol?: number;
        /** 追加到右键菜单的自定义菜单项（供容器层注入拆分等能力，本组件不感知具体业务，开闭原则扩展点） */
        extraMenuItems?: ContextmenuItem[];
    }>(),
    { mountInit: true, machineId: 0, authCertName: '', fileId: 0, protocol: 1 }
);

const emit = defineEmits(['statusChange']);

const terminalRef = ref<HTMLElement | null>(null);
const terminalSearchRef = ref<InstanceType<typeof TerminalSearch> | null>(null);
const contextmenuRef = ref<InstanceType<typeof Contextmenu> | null>(null);

const { themeConfig } = storeToRefs(useThemeConfig());

// 终端容器样式：玻璃模式下走 content 材质档(薄白底直透壁纸, 默认零磨砂;
// 磨砂程度由设置滑杆驱动 --glass-fx-content, 见 themeConfig._applyGlassFrostVariables)
const terminalContainerStyle = computed(() => {
    if (themeConfig.value.isGlassMode) {
        return {
            background: 'var(--glass-bg-content)',
            backdropFilter: 'var(--glass-fx-content)',
            WebkitBackdropFilter: 'var(--glass-fx-content)',
        };
    }
    return { background: getTerminalTheme().background };
});

// 终端实例
let term: Terminal;
let socket: WebSocket;
let heartbeatTimer: ReturnType<typeof setInterval> | null = null;
// 资源释放守卫：close 可能被调用多次（容器显式关闭 + 组件卸载），避免重复 dispose
let disposed = false;

// 静默模式标志：用于发送不显示的命令（如 pwd）
let silentMode = false;
let silentResolve: ((value: string) => void) | null = null;
let silentBuffer = '';
let initialCmdSent = false;
let connectionGeneration = 0;

const state = reactive({
    // 插件
    addon: {
        fit: null as FitAddon | null,
        search: null as SearchAddon | null,
        weblinks: null as WebLinksAddon | null,
    },
    status: -11,
    charset: themeConfig.value.terminalCharset || DefaultTerminalCharset,
    nextCharset: themeConfig.value.terminalCharset || DefaultTerminalCharset,
    // 右键菜单
    contextmenu: {
        dropdown: {
            x: 0,
            y: 0,
        },
        items: [] as ContextmenuItem[],
        selectedItem: '',
    },
});

onMounted(() => {
    if (props.mountInit) {
        init();
    }
});

watch(
    () => state.status,
    () => {
        emit('statusChange', state.status);
    }
);

// 监听 themeConfig terminalTheme配置的变化
watch(
    () => themeConfig.value.terminalTheme,
    () => {
        if (term) {
            term.options.theme = getTerminalTheme();
        }
    }
);

// 监听玻璃模式切换，动态更新终端主题
watch(
    () => themeConfig.value.isGlassMode,
    () => {
        if (term) {
            term.options.theme = getTerminalTheme();
        }
    }
);

// 全局默认值只影响下次连接；当前会话实际使用的字符集独立维护，避免菜单勾选与解码状态分叉
watch(
    () => themeConfig.value.terminalCharset,
    (charset) => {
        state.nextCharset = charset || DefaultTerminalCharset;
    }
);

watch(
    () => props.cmd,
    () => {
        initialCmdSent = false;
    }
);

onBeforeUnmount(() => {
    close();
});

const init = (skipInitialCmd = false) => {
    if (term) {
        close();
    }
    const generation = ++connectionGeneration;
    state.status = TerminalStatus.NoConnected;
    nextTick(() => {
        if (generation !== connectionGeneration) return;
        initTerm(skipInitialCmd, generation);
    });
};

const initTerm = async (skipInitialCmd = false, generation = connectionGeneration) => {
    disposed = false;
    const currentTerm = new Terminal({
        fontSize: themeConfig.value.terminalFontSize || 15,
        fontWeight: (themeConfig.value.terminalFontWeight || 'normal') as FontWeight,
        fontFamily: 'JetBrainsMono, monaco, Consolas, Lucida Console, monospace',
        cursorBlink: true,
        disableStdin: false,
        allowProposedApi: true,
        theme: getTerminalTheme(),
    });
    term = currentTerm;

    if (terminalRef.value) {
        currentTerm.open(terminalRef.value);
    }

    // 注册自适应组件
    const fitAddon = new FitAddon();
    state.addon.fit = fitAddon;
    currentTerm.loadAddon(fitAddon);
    fitTerminal();
    // 注册窗口大小监听器
    useEventListener('resize', useDebounceFn(fitTerminal, 400));

    if (!shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
        if (term === currentTerm && !disposed) currentTerm.dispose();
        return;
    }
    const connected = await initSocket(skipInitialCmd, generation, currentTerm);
    if (!connected) return;
    if (!shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
        if (term === currentTerm && !disposed) currentTerm.dispose();
        return;
    }

    // 注册其他插件
    loadAddon();

    // 注册自定义快捷键
    currentTerm.attachCustomKeyEventHandler((event: KeyboardEvent) => {
        // 注册搜索键 ctrl + f
        if (event.key === 'f' && (event.ctrlKey || event.metaKey) && event.type === 'keydown') {
            event.preventDefault();
            terminalSearchRef.value?.open();
        }

        return true;
    });
};

const initSocket = async (skipInitialCmd = false, generation = connectionGeneration, currentTerm = term): Promise<boolean> => {
    if (!props.socketUrl) {
        return false;
    }
    const charset = state.nextCharset;
    try {
        const connectedSocket = await createWebSocket(buildTerminalSocketUrl(props.socketUrl, currentTerm?.rows ?? 80, currentTerm?.cols ?? 80, charset));
        if (!shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
            connectedSocket.close();
            return false;
        }
        socket = connectedSocket;
    } catch {
        if (shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
            currentTerm?.writeln(`\r\n\x1b[31m${t('components.terminal.connErrMsg')}`);
            state.status = TerminalStatus.Error;
        }
        return false;
    }
    const currentSocket = socket;

    // 注册心跳
    startHeartbeat();

    state.status = TerminalStatus.Connected;
    state.charset = charset;

    focus();
    fitTerminal();

    // 字符集重连不重复执行已发送过的初始命令；首次握手失败时仍需补发
    if (props.cmd && shouldSendInitialCommand(props.cmd, skipInitialCmd, initialCmdSent)) {
        sendData(props.cmd + ' \r');
        initialCmdSent = true;
    }

    currentSocket.onclose = (e: CloseEvent) => {
        // 旧连接关闭事件可能晚于新连接到达，不能把新会话状态改成 Disconnected
        if (socket !== currentSocket) {
            return;
        }
        if (!shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
            return;
        }
        state.status = TerminalStatus.Disconnected;
    };

    // 监听 WebSocket 消息，将服务器输出写入终端
    currentSocket.onmessage = (e: MessageEvent) => {
        if (socket !== currentSocket) {
            return;
        }
        if (!shouldActivateTerminalConnection(generation, connectionGeneration, term, currentTerm)) {
            return;
        }
        // 如果是静默模式，捕获输出但不显示
        if (silentMode && silentResolve) {
            silentBuffer += e.data;

            // 使用正则表达式匹配绝对路径
            // 匹配以 / 开头，不包含空格、换行符的连续字符
            const pathMatch = silentBuffer.match(/(\/[\w\-\./_]*)/);

            if (pathMatch && pathMatch[1]) {
                const path = pathMatch[1];
                silentResolve(path);
                silentMode = false;
                silentResolve = null;
                silentBuffer = '';
                return; // 不写入终端
            }

            // 如果缓冲区太大，超时处理
            if (silentBuffer.length > 500) {
                silentResolve('~');
                silentMode = false;
                silentResolve = null;
                silentBuffer = '';
            }

            return; // 不写入终端
        }

        // 正常模式，写入终端显示
        term.write(e.data);
    };
    return true;
};

const startHeartbeat = () => {
    stopHeartbeat();
    heartbeatTimer = setInterval(() => {
        sendPing();
    }, 10000);
};

const stopHeartbeat = () => {
    if (heartbeatTimer) {
        clearInterval(heartbeatTimer);
        heartbeatTimer = null;
    }
};

const loadAddon = () => {
    // 注册搜索组件
    const searchAddon = new SearchAddon();
    state.addon.search = searchAddon;
    term.loadAddon(searchAddon);

    // 注册 url link组件
    const weblinks = new WebLinksAddon();
    state.addon.weblinks = weblinks;
    term.loadAddon(weblinks);

    // 注册终端输入事件监听（将用户输入发送到 socket）
    term.onData((data: string) => sendData(data));
    term.onBinary((data: string) => sendData(data));

    // 注册终端大小变化事件
    term.onResize((size: { cols: number; rows: number }) => {
        sendResize(size.cols, size.rows);
    });

    // enable drag files or directories to upload
    terminalRef.value?.addEventListener('dragover', (event: Event) => event.preventDefault());
    terminalRef.value?.addEventListener('drop', (event: DragEvent) => {
        event.preventDefault();
        if (event.dataTransfer) {
            handleFileDrop(event.dataTransfer.items);
        }
    });

    // 添加右键菜单支持文件下载和上传
    setupContextMenu();
};

// 写入内容至终端
const write2Term = (data: string | Uint8Array) => {
    term.write(data);
};

const writeln2Term = (data: string | Uint8Array) => {
    term.writeln(data);
};

const getTerminalTheme = (): ITheme => {
    const terminalTheme = themeConfig.value.terminalTheme;
    let theme: ITheme;
    // 如果不是自定义主题，则返回内置主题
    if (terminalTheme != 'custom') {
        theme = { ...(themes as Record<string, ITheme>)[terminalTheme] };
    } else {
        // 自定义主题
        theme = {
            foreground: themeConfig.value.terminalForeground || '#7e9192', //字体
            background: themeConfig.value.terminalBackground || '#002833', //背景色
            cursor: themeConfig.value.terminalCursor || '#268F81', //设置光标
        } as ITheme;
    }

    // 玻璃模式：背景透明，让容器 CSS 的半透明+模糊效果透出
    if (themeConfig.value.isGlassMode) {
        theme.background = 'rgba(0, 0, 0, 0)';
    }

    return theme;
};

// 自适应终端
const fitTerminal = () => {
    state.addon.fit?.fit();
};

const focus = () => {
    setTimeout(() => term.focus(), 300);
};

const clear = () => {
    term.clear();
    term.clearSelection();
    term.focus();
};

enum MsgType {
    Resize = 1,
    Data = 2,
    Ping = 3,
}

const send2Socket = (data: string | ArrayBuffer) => {
    state.status == TerminalStatus.Connected && socket?.send(data);
};

const sendResize = (cols: number, rows: number) => {
    send2Socket(`${MsgType.Resize}|${rows}|${cols}`);
};

const sendPing = () => {
    send2Socket(`${MsgType.Ping}|ping`);
};

const sendData = (key: string) => {
    send2Socket(`${MsgType.Data}|${key}`);
};

const closeSocket = () => {
    stopHeartbeat();
    // 关闭 websocket
    socket && socket.readyState === 1 && socket.close();
};

const changeCharset = async (charset: string) => {
    if (charset === state.charset) {
        state.nextCharset = charset;
        themeConfig.value.terminalCharset = charset;
        return;
    }
    if (state.status === TerminalStatus.Connected) {
        if (!(await useI18nConfirm('components.terminal.charsetChangeConfirm'))) {
            return;
        }
    }
    state.nextCharset = charset;
    themeConfig.value.terminalCharset = charset;
    init(true);
};

const buildCharsetMenuItems = (): ContextmenuItem[] =>
    TerminalCharsetOptions.map((option) => {
        const item = new ContextmenuItem(`charset-${option.value}`, option.label).withOnClick(() => changeCharset(option.value));
        if (state.charset === option.value) {
            item.withIcon('Check');
        }
        return item;
    });

// 设置右键菜单
const setupContextMenu = () => {
    terminalRef.value?.addEventListener('contextmenu', async (event: MouseEvent) => {
        event.preventDefault();

        showContextMenu(event, term.getSelection());
    });
};

// 显示组合右键菜单
const showContextMenu = (event: MouseEvent, selectedText: string) => {
    state.contextmenu.selectedItem = selectedText;
    state.contextmenu.dropdown = {
        x: event.clientX,
        y: event.clientY,
    };

    // 始终添加上传文件和上传文件夹按钮
    state.contextmenu.items = [
        new ContextmenuItem('copy', 'common.copy')
            .withIcon('CopyDocument')
            .withHideFunc(() => !selectedText)
            .withOnClick(() => {
                copyToClipboard(selectedText);
            }),
        new ContextmenuItem('paste', 'common.paste').withIcon('Document').withOnClick(async () => {
            let text = '';
            try {
                // 尝试从剪贴板读取
                text = await pasteFromClipboard();
            } catch (error) {
                // 读取失败（非 HTTPS 环境），弹出输入框让用户手动粘贴
                try {
                    const { value: manualText } = await ElMessageBox.prompt(t('components.terminal.pasteManualHint'), t('components.terminal.manualPaste'), {
                        confirmButtonText: t('common.confirm'),
                        cancelButtonText: t('common.cancel'),
                        inputType: 'textarea',
                        inputPlaceholder: t('components.terminal.pasteHere'),
                    });
                    text = manualText;
                } catch {
                    // 用户取消
                }
            }
            if (text) {
                term.paste(text);
                focus();
            }
        }),
        new ContextmenuItem('charset', 'components.terminal.charset').withIcon('Setting').withChildren(buildCharsetMenuItems()),
        new ContextmenuItem('download', 'components.terminal.downloadSelectedFile')
            .withIcon('Download')
            .withHideFunc(() => !selectedText)
            .withOnClick(() => {
                downloadSelectedFile(state.contextmenu.selectedItem);
            })
            .withPermission('machine:file'),
        new ContextmenuItem('uploadFile', 'components.terminal.uploadFileToCurrentDir')
            .withIcon('Upload')
            .withHideFunc(() => !props.machineId || !props.authCertName)
            .withOnClick(() => {
                triggerFilesUpload();
            })
            .withPermission('machine:file:upload'),
        new ContextmenuItem('uploadFolder', 'components.terminal.uploadFolderToCurrentDir')
            .withIcon('Upload')
            .withHideFunc(() => !props.machineId || !props.authCertName)
            .withOnClick(() => {
                triggerFolderUpload();
            })
            .withPermission('machine:file:upload'),
    ];

    // 追加容器层注入的自定义菜单项（如多窗格拆分/关闭），本组件不感知具体业务
    if (props.extraMenuItems?.length) {
        state.contextmenu.items.push(...props.extraMenuItems);
    }

    // 打开右键菜单
    contextmenuRef.value?.openContextmenu({});
};

// 下载选中的文件
const downloadSelectedFile = async (filePath: string) => {
    if (!props.machineId || !props.authCertName) {
        Msg.error('components.terminal.downloadFailed', { error: '缺少机器信息' });
        return;
    }

    try {
        // 获取当前路径
        const currentPath = await getCurrentPathOrDefault();

        // 绝对路径与 ~ 路径按原值使用，相对路径才基于当前目录解析
        const fullPath = resolveTerminalDownloadPath(filePath, currentPath);

        // 先验证文件是否存在
        try {
            await machineApi.fileStat.request({
                machineId: props.machineId,
                protocol: props.protocol,
                fileId: props.fileId,
                authCertName: props.authCertName,
                path: fullPath,
            });
        } catch (error: unknown) {
            const msg = error instanceof Error ? error.message : String(error);
            Msg.error('components.terminal.downloadFailed', { error: msg });
            return;
        }

        // 下载文件
        downloadFile(
            buildFileDownloadUrl({
                machineId: props.machineId,
                fileId: props.fileId,
                path: fullPath,
                authCertName: props.authCertName,
                protocol: props.protocol,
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
        document.body.removeChild(input);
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
        document.body.removeChild(input);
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
                    machineId: props.machineId as number,
                    authCertName: props.authCertName as string,
                    protocol: props.protocol,
                    fileId: props.fileId as number,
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
                machineId: props.machineId as number,
                authCertName: props.authCertName as string,
                protocol: props.protocol,
                fileId: props.fileId as number,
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

// 获取当前路径（静默模式，失败返回默认值）
const getCurrentPathOrDefault = async (): Promise<string> => {
    try {
        return await getCurrentPath();
    } catch (e) {
        return '~';
    }
};

// 获取当前路径（静默模式，不在终端显示）
const getCurrentPath = (): Promise<string> => {
    return new Promise((resolve, reject) => {
        if (!socket || socket.readyState !== WebSocket.OPEN) {
            reject('WebSocket 未连接');
            return;
        }

        // 设置静默模式
        silentMode = true;
        silentResolve = resolve;
        silentBuffer = '';

        // 发送 pwd 命令（使用 \r 模拟回车）
        sendData('pwd\r');

        // 设置超时，防止永远等待
        setTimeout(() => {
            if (silentMode) {
                silentMode = false;
                silentResolve = null;
                silentBuffer = '';
                resolve('~'); // 超时返回默认路径
            }
        }, 2000); // 2秒超时
    });
};

// 处理文件拖拽上传
const handleFileDrop = async (items: DataTransferItemList) => {
    if (!props.machineId || !props.authCertName) {
        Msg.error('components.terminal.uploadFailed', { error: '缺少机器信息' });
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

const close = () => {
    if (disposed) {
        return;
    }
    connectionGeneration++;
    disposed = true;
    closeSocket();
    if (term) {
        state.addon.search?.dispose();
        state.addon.fit?.dispose();
        state.addon.weblinks?.dispose();
        term.dispose();
    }
};

const getStatus = (): TerminalStatus => {
    return state.status;
};

defineExpose({ init, fitTerminal, focus, clear, close, getStatus, sendResize, write2Term, writeln2Term });
</script>
<style scoped></style>
