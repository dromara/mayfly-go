import { reportDuplicateRegistration } from '@/common/utils/devRegistration';
import { getContributor, getRootContributor } from './tree/registry';
import type { TreeNodeData } from './tree/types';

/**
 * 资源引用叶子注册表（「选到叶子即完整引用」场景的统一契约）
 *
 * 引用面板（如 AI 的 `@` 资源引用）需要知道两件事：树里哪些叶子可以引用、
 * 选中后如何把节点 params 摊平成可下发的定位信息。这些都是资源类型语义，
 * 因此由各资源模块在自己的 `resource/index.ts` / 贡献者文件里登记，
 * 引用面板只按 kind 查表，不写任何资源类型分支（与树贡献者、命令、菜单同一装配哲学）。
 */

/** 引用叶子载荷：随引用（芯片/链接）下发的定位信息 */
export interface ResourceRefLeaf {
    /** 资源类型键（后端 consts 键名，如 machine / db），与引用消费方的资源类型口径一致 */
    resourceType: string;
    label: string;
    description?: string;
    /** 完整定位标识（code / 端点 / 凭证 / 库名等） */
    extra: Record<string, string>;
}

export interface ResourceRefLeafDef<P extends object = Record<string, any>> {
    /** 可引用叶子的节点 kind（须由贡献者声明 selectable） */
    kind: string;
    /** 该叶子所属资源类型数值列表（跨域挂载的引用可声明多个根类型）：引用面板据此加载标签树根 */
    rootResourceTypes: number[];
    /** 节点装饰（如把物理库节点叶子化，不展开下层） */
    transformNode?: (node: TreeNodeData) => TreeNodeData;
    /**
     * 节点 params → 引用载荷。
     *
     * 泛型 P 让模块声明自己节点的 params 形状（如 `registerRefLeaf<MachineNodeParams>({ build: (m) => ... })`），
     * 在模块侧获得字段级类型检查；注册表存储端按类型擦除处理（调用方传的是节点 params）。
     */
    build: (params: P) => ResourceRefLeaf;
}

// 存储端按参数类型擦除（各模块的 P 互不相同，入参逆变使具体形状不能直接归入 Record<string, any> 形状）；
// 模块侧声明的 P 仍在自己文件里受字段级检查，只有注册表这一层是异构容器
const defs = new Map<string, ResourceRefLeafDef<any>>();

/** 登记一类可引用叶子（重复登记覆盖并在开发期告警；缺 kind/build 直接抛错，避免静默失效） */
export function registerRefLeaf<P extends object = Record<string, any>>(def: ResourceRefLeafDef<P>) {
    if (!def?.kind) {
        throw new Error('[ref-leaf] registerRefLeaf 缺少 kind：引用叶子必须声明对应的树节点类型');
    }
    if (typeof def.build !== 'function') {
        throw new Error(`[ref-leaf] registerRefLeaf(${def.kind}) 缺少 build：必须声明节点 params → 引用载荷的转换函数`);
    }
    if (!Array.isArray(def.rootResourceTypes) || def.rootResourceTypes.length === 0) {
        throw new Error(`[ref-leaf] registerRefLeaf(${def.kind}) 缺少 rootResourceTypes：必须声明非空资源类型数组`);
    }
    const normalized: ResourceRefLeafDef<any> = { ...def, rootResourceTypes: [...new Set(def.rootResourceTypes)] };
    if (defs.has(def.kind)) {
        reportDuplicateRegistration('resource-ref-leaf', def.kind);
    }
    defs.set(def.kind, normalized);
}

/** 按 kind 取引用叶子定义；未登记返回 undefined（调用方必须显式拒绝，不得兜底成别的类型） */
export function getRefLeaf(kind?: string): ResourceRefLeafDef<any> | undefined {
    return kind ? defs.get(kind) : undefined;
}

/** 测试辅助：清空引用叶子注册表（与 resetCommandsForTest / resetContributorsForTest 同一惯用法） */
export function resetRefLeavesForTest() {
    defs.clear();
}

/**
 * 引用面板要加载的资源类型（去重，按类型数值升序）。
 *
 * 升序即后端类型登记序，保证同一标签下多类资源的合并顺序稳定，
 * 不随模块 import 先后（glob 收集顺序）漂移。
 */
export function refLeafRootTypes(): number[] {
    return [...new Set(Array.from(defs.values()).flatMap((d) => d.rootResourceTypes))].sort((a, b) => a - b);
}

/** 按 kind 应用节点装饰（未登记 kind 原样返回） */
export function transformRefNode(node: TreeNodeData): TreeNodeData {
    return defs.get(node.kind)?.transformNode?.(node) ?? node;
}

/**
 * 引用叶子声明自检（DEV 启动期调用，与 validateResourceTreeLinks / validateMenuCommands 同一套路）：
 * 引用面板按 kind 查表、按 rootResourceTypes 加载标签树根——任一处对不上，
 * 该资源在引用面板里会静默消失或选了无法引用，必须在启动期显式暴露。
 *
 * @returns 问题描述列表（空数组表示声明完整）
 */
export function validateRefLeaves(): string[] {
    const problems: string[] = [];
    for (const def of defs.values()) {
        const contributor = getContributor(def.kind);
        if (!contributor) {
            problems.push(`引用叶子 kind ${def.kind} 无对应树贡献者（registerContributor 未声明该 kind）`);
        } else if (!contributor.selectable) {
            problems.push(`引用叶子 kind ${def.kind} 的贡献者未声明 selectable，选择场景选不到该节点`);
        }
        if (!Array.isArray(def.rootResourceTypes) || def.rootResourceTypes.length === 0) {
            problems.push(`引用叶子 kind ${def.kind} 的 rootResourceTypes 为空，引用面板加载不到该类型的树`);
            continue;
        }
        for (const type of def.rootResourceTypes) {
            if (!getRootContributor(type)) {
                problems.push(`引用叶子 kind ${def.kind} 的 rootResourceTypes 中 ${type} 无根贡献者，引用面板加载不到该类型的树`);
            }
        }
    }
    return problems;
}
