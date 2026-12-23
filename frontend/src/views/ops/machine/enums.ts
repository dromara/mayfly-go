import { EnumValue } from '@/common/Enum';

/** 机器默认端口（SSH）：新建态表单初值与协议默认端口的同源起点 */
export const MACHINE_DEFAULT_PORT = 22;

export const MachineProtocolEnum = {
    Ssh: EnumValue.of('ssh', 'SSH').setExtra({ defaultPort: MACHINE_DEFAULT_PORT }),
    Rdp: EnumValue.of('rdp', 'RDP').setExtra({ defaultPort: 3389 }),
    Vnc: EnumValue.of('vnc', 'VNC').setExtra({ defaultPort: 5901 }),
};

/** 机器出网代理类型（extra.proxyType）：默认直连，socks5 时使用同一 extra 中的代理配置 */
export const MachineProxyTypeEnum = {
    None: EnumValue.of('none', 'machine.proxyTypeNone'),
    Socks5: EnumValue.of('socks5', 'machine.proxyTypeSocks5'),
};

// 探测内置类型；后端类型注册表仍负责下发可扩展类型清单，这里只描述内置类型的表单行为。
export const MachineProbeTypeEnum = {
    Tcp: EnumValue.of(1, 'machine.probeTypeTcp'),
    Http: EnumValue.of(2, 'machine.probeTypeHttp'),
    Tls: EnumValue.of(3, 'machine.probeTypeTls'),
};

export const MachineProbeStatusEnum = {
    Unknown: EnumValue.of(-1, 'machine.probeStatusUnknown').tagTypeInfo(),
    Up: EnumValue.of(1, 'machine.probeStatusUp').tagTypeSuccess(),
    Down: EnumValue.of(0, 'machine.probeStatusDown').tagTypeDanger(),
};

export const MachineExecTaskStatusEnum = {
    Canceled: EnumValue.of(0, 'machine.taskStatusCanceled').tagTypeInfo(),
    Pending: EnumValue.of(1, 'machine.taskStatusPending').tagTypeWarning(),
    Running: EnumValue.of(2, 'machine.taskStatusRunning').setTagType('primary'),
    Success: EnumValue.of(3, 'machine.taskStatusSuccess').tagTypeSuccess(),
    Failed: EnumValue.of(-1, 'machine.taskStatusFailed').tagTypeDanger(),
};

/** 切换探测类型时使用协议默认端口；HTTP 端口由完整 URL 承载。 */
export const getProbeDefaultPort = (type: unknown): number | undefined => {
    switch (Number(type)) {
        case MachineProbeTypeEnum.Tcp.value:
            return 22;
        case MachineProbeTypeEnum.Tls.value:
            return 443;
        default:
            return undefined;
    }
};

/**
 * 取协议对应的默认端口（端口属协议知识，与协议枚举同源维护，不得在各视图重复硬编码）
 *
 * 入参为 AutoForm 联动回调给出的原始值；非协议枚举值返回 undefined，由调用方保持当前端口。
 */
export const getProtocolDefaultPort = (variant: unknown): number | undefined => {
    const matched = Object.values(MachineProtocolEnum).find((item) => item.value === String(variant));
    return matched?.extra?.defaultPort;
};

/**
 * 公共脚本归属的虚拟机器 code（对应后端 application.Common_Script_Machine_Code）
 *
 * 公共脚本不挂在某台真实机器下，列表筛选与保存均用空串表达“全局可见”。
 */
export const COMMON_SCRIPT_MACHINE_CODE = '';

/**
 * 公共脚本列表查询的路径占位 token（后端 :machineCode 路由段不允许为空）。
 * 真实机器 code 均带 machine_ 前缀，不会与该占位冲突；后端映射回空串。
 */
export const COMMON_SCRIPT_PATH_TOKEN = 'common';

// 脚本执行结果类型
export const ScriptResultEnum = {
    Result: EnumValue.of(1, 'machine.scriptResultEnumResult').tagTypeSuccess(),
    NoResult: EnumValue.of(2, 'machine.scriptResultEnumNoResult').tagTypeDanger(),
    RealTime: EnumValue.of(3, 'machine.scriptResultEnumRealTime').tagTypeInfo(),
};

// 脚本类型
export const ScriptTypeEnum = {
    Private: EnumValue.of(1, 'machine.scriptTypeEnumPrivate'),
    Public: EnumValue.of(2, 'machine.scriptTypeEnumPublic'),
};

// 文件类型枚举
export const FileTypeEnum = {
    Directory: EnumValue.of(1, 'machine.directory'),
    File: EnumValue.of(2, 'machine.file'),
};

// 计划任务状态
export const CronJobStatusEnum = {
    Enable: EnumValue.of(1, 'common.enable').tagTypeSuccess(),
    Disable: EnumValue.of(-1, 'common.disable').tagTypeDanger(),
};

// 计划任务保存执行结果类型
export const CronJobSaveExecResTypeEnum = {
    No: EnumValue.of(-1, 'machine.noRecord').tagTypeDanger(),
    OnError: EnumValue.of(1, 'machine.onErrorRecord').tagTypeWarning(),
    Yes: EnumValue.of(2, 'machine.record').tagTypeSuccess(),
};

// 计划任务执行记录状态
export const CronJobExecStatusEnum = {
    Error: EnumValue.of(-1, 'machine.cronJobExecStatusEnumFail').tagTypeDanger(),
    Success: EnumValue.of(1, 'machine.cronJobExecStatusEnumSuccess').tagTypeSuccess(),
};

// 计划任务结果通知方式
export const CronJobNotifyTypeEnum = {
    None: EnumValue.of(0, 'machine.cronJobNotifyNone'),
    Fail: EnumValue.of(1, 'machine.cronJobNotifyFail').tagTypeWarning(),
    Always: EnumValue.of(2, 'machine.cronJobNotifyAlways').tagTypeSuccess(),
};
