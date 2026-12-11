import EnumValue from '@/common/Enum';

export enum TerminalStatus {
    Error = -1,
    NoConnected = 0,
    Connected = 1,
    Disconnected = 2,
}

export const TerminalStatusEnum = {
    Error: EnumValue.of(TerminalStatus.Error, 'components.terminal.connError').setExtra({ iconColor: 'var(--el-color-error)' }),
    NoConnected: EnumValue.of(TerminalStatus.NoConnected, 'components.terminal.notConn').setExtra({ iconColor: 'var(--el-color-primary)' }),
    Connected: EnumValue.of(TerminalStatus.Connected, 'components.terminal.connSuccess').setExtra({ iconColor: 'var(--el-color-success)' }),
    Disconnected: EnumValue.of(TerminalStatus.Disconnected, 'components.terminal.connFail').setExtra({ iconColor: 'var(--el-color-error)' }),
};

/**
 * 终端元数据，由各调用方自行填充（如机器信息）。
 * TerminalDialog 仅读取 id/protocol/selectAuthCert.name，其余字段通过索引签名透传给插槽。
 * 调用方传入整具名 VO 时需展开（`meta: { ...vo }`）：interface 无隐式索引签名，不能直接赋给本类型。
 */
export interface TerminalMeta {
    id?: number;
    protocol?: number;
    /** 仅读取 name 展示标题，故不要求调用方的凭证 VO 具备索引签名 */
    selectAuthCert?: { name?: string };
    [key: string]: unknown;
}

export interface TerminalCharsetOption {
    value: string;
    label: string;
}

/** 与后端 mcm.resolveTerminalCharset 的支持集保持一致 */
export const TerminalCharsetOptions: TerminalCharsetOption[] = [
    { value: 'utf-8', label: 'UTF-8' },
    { value: 'gbk', label: 'GBK' },
    { value: 'gb18030', label: 'GB18030' },
    { value: 'big5', label: 'Big5' },
    { value: 'shift-jis', label: 'Shift-JIS' },
    { value: 'latin-1', label: 'Latin-1' },
    { value: 'windows-1252', label: 'Windows-1252' },
];

export const DefaultTerminalCharset = 'utf-8';

/** 字符集在 SSH 会话创建时确定，必须随 WebSocket 连接参数一起下发 */
export const buildTerminalSocketUrl = (baseUrl: string, rows: number, cols: number, charset: string): string => {
    const separator = baseUrl.includes('?') ? '&' : '?';
    return `${baseUrl}${separator}rows=${rows}&cols=${cols}&charset=${encodeURIComponent(charset || DefaultTerminalCharset)}`;
};

/** 字符集重连不重复执行已发送过的初始命令；首次握手失败时仍需补发 */
export const shouldSendInitialCommand = (cmd: string | undefined, skipInitialCmd: boolean, initialCmdSent: boolean): boolean =>
    Boolean(cmd) && (!skipInitialCmd || !initialCmdSent);

/** 终端选中的绝对路径或 ~ 路径必须保留，相对路径才基于当前目录解析。 */
export const resolveTerminalDownloadPath = (selectedPath: string, currentPath: string): string => {
    const selected = selectedPath.trim();
    if (!selected) return currentPath;
    if (selected.startsWith('/') || selected.startsWith('~')) return selected;
    const base = currentPath.endsWith('/') ? currentPath : `${currentPath}/`;
    return `${base}${selected}`;
};

/** WebSocket 握手乱序返回时，只有代际与终端实例都仍有效才能激活连接。 */
export const shouldActivateTerminalConnection = (generation: number, currentGeneration: number, term: unknown, currentTerm: unknown): boolean =>
    generation === currentGeneration && term === currentTerm;
