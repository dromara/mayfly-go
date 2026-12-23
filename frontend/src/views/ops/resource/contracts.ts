import type { Component } from 'vue';
import type { LocateChild } from './tree/types';
import type { ResourceVO } from './types';

/**
 * 资源声明式扩展契约（纯类型，零运行时依赖）。
 *
 * 单独成文件的原因：注册中心（resourceRegistry）、列表装配（manage/*）、凭证扩展（model/authCert）
 * 都只需要这些形状，不应为了类型去 import 启动引导层 resource.ts——那会让底座内部模块在依赖图
 * 上反向依赖 glob 引导模块（甚至把整个资源模块图拖进单测）。resource.ts 与 base.ts 均转出本文件。
 */

/** 声明式动作上下文（行内动作带 row，工具栏动作带勾选 rows） */
export interface ResourceActionContext {
    type: number;
    row?: ResourceVO;
    rows?: ResourceVO[];
    /** 动作执行后刷新当前列表 */
    reload: () => void;
    /** 声明了 needs 的动作：仅当候选唯一时给出目标（有歧义时 undefined，workspace 动作只定位不执行） */
    target?: ResourceTarget;
}

/**
 * 动作的操作目标（一个资源可能挂多个授权凭证 / 多个库号）。
 *
 * 由模块用 `needs` 报候选，公共装配层按「恰好 1 个直用，其余不替用户选」决定：
 * 0 个 / 多个 / 候选取不到时只跳转定位到资源节点（由用户在工作区树上选），
 * 模块自己不再 `authCerts[0]` 静默取第一个——那会让用户用错账号还以为是对的。
 */
export interface ResourceTarget {
    /** 传给 handler 的标识（凭证 name、redis 库号等） */
    value: string;
    /** 精确定位用的完整标签路径（授权凭证是 tag 资源，后端有 codePath） */
    codePath?: string;
    /**
     * 非 tag 资源子层的下钻路径（自浅到深，如 redis 的库号、mongo 的库、es 的索引）。
     *
     * 每一段按 `kind + 该 kind 声明的 locateCode` 命中树节点，支持任意层数：
     * 新增资源只要给子层贡献者声明 locateCode 就能被定位，公共层无需改动。
     */
    path?: LocateChild[];
}

/** 声明式资源动作（工具栏 / 行内）：handler 直接打开已有运行期弹窗或页签组件 */
export interface ResourceAction {
    key: string;
    labelKey: string;
    icon?: string;
    type?: 'primary' | 'success' | 'warning' | 'danger' | 'info' | 'default';
    /** 按钮权限码（缺省不校验） */
    perm?: string;
    /** 是否展示（行内动作按行判定） */
    show?: (row?: ResourceVO) => boolean;
    /** 是否禁用（行内动作按行判定） */
    disabled?: (row?: ResourceVO) => boolean;
    /**
     * 动作落点：
     * - `overlay`（默认）：浮层由全局浮层宿主（layout 根挂载）渲染，原地打开，不跳页
     * - `workspace`：打开资源工作区页签，由公共层负责「先跳转 + 定位到目标节点，再执行」
     */
    scope?: 'overlay' | 'workspace';
    /**
     * 执行前必须确定的操作目标（仅 `scope: 'workspace'` 动作可声明）：
     * 候选由模块给，选择规则由公共层给（单一真源）；非 workspace 动作没有定位兜底，不应声明。
     */
    needs?: (row: ResourceVO) => ResourceTarget[] | Promise<ResourceTarget[]>;
    /**
     * 工具条分组：声明后该动作收进同名分组下拉，不占工具条一行。
     *
     * 分组由模块自己命名（带文字的标题，不是无内容的通用「更多」），公共层不认识任何资源类型；
     * 同一 id 的动作按声明序落进同一个下拉。不声明就是常驻按钮。
     */
    group?: { id: string; labelKey: string; icon?: string };
    /** 执行动作；只声明 scope/needs 而不写 handler 时，动作就只是「跳转到该资源节点」 */
    handler?: (ctx: ResourceActionContext) => void | Promise<void>;
}

/** 运行态列（非持久化实时数据）：统一按 code 批量取数 + 可选单元格组件 */
export interface ResourceLiveColumn {
    key: string;
    labelKey: string;
    width?: number;
    minWidth?: number;
    /** 批量取数：入参为当前页资源行，返回 code → 单元格值的映射 */
    loader: (rows: ResourceVO[]) => Promise<Record<string, unknown>>;
    /** 自定义单元格渲染组件（props: row / value / loading / failed） */
    component?: Component;
}

export interface ResourceListConfig {
    liveColumns?: ResourceLiveColumn[];
    toolbarActions?: ResourceAction[];
    rowActions?: ResourceAction[];
}

/** 资源配置（资源管理列表声明式扩展；类型名/图标/权限码/表单 schema 统一来自 /resources/types） */
export interface ResourceConfig {
    order?: number;
    resourceType: number | string; // 资源类型
    list?: ResourceListConfig;
}
