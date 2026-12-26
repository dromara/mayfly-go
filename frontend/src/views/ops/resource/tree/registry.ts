import type { Component } from 'vue';

import { reportDuplicateRegistration } from '@/common/utils/devRegistration';
import type { NodeKind, TreeNode, TreeNodeData } from './types';

/**
 * 贡献者注册表：每类节点资产一个 Contributor，声明 kind/层级/加载/渲染/选择能力。
 * 核心容器对具体资产零知识，新增资产类型 = 新增一个 Contributor 模块。
 */

export interface TreeContributor {
    kind: NodeKind;
    /**
     * 后端资源类型（TagResourceTypeEnum/ResourceTypeEnum 值）：资源根贡献者声明，
     * 注册时自动登记「资源类型 → 根节点 kind」映射（标签节点展开时按类型路由到对应贡献者），
     * 贡献者自身即根类型唯一事实源，无需在 ResourceConfig 重复声明
     */
    resourceType?: number | string;
    icon?: { name: string; color?: string };
    /** 默认 false；函数形态可按节点动态判定 */
    hasChildren?: boolean | ((node: TreeNode) => boolean);
    loadChildren?: (node: TreeNode) => Promise<TreeNodeData[]>;
    /**
     * 某标签下的根资源节点列表（仅资源根 kind 声明，由标签节点展开时调用）。
     *
     * 入参是标签 codePath 本身（而不是一个中间节点）：树里没有「机器/数据库」类型分组层，
     * 标签节点直接平铺各类型的根资源，取数上下文只需知道「哪个标签」。
     */
    loadRoots?: (tagPath: string) => Promise<TreeNodeData[]>;
    /** 可选自定义节点渲染器，缺省用容器通用渲染器 */
    renderer?: Component;
    /**
     * 可选行内 label 渲染器（覆盖默认 i18n 文本，行组件的图标/操作按钮/角标不变）。
     * 标签路径等特殊 label 呈现用——kind 专属渲染知识归贡献者，通用行组件保持零知识
     */
    labelRenderer?: Component;
    /**
     * 选择目标：该节点是否携带完整可选的业务实体（如物理库/凭证，选中即终态）。
     * 选择器（ResourceSelect）与引用面板（ai）的统一判定依据；函数形态可按节点参数动态判定
     */
    selectable?: boolean | ((node: TreeNode) => boolean);
    /** 折叠时释放子节点（大子树内存回收） */
    releaseOnCollapse?: boolean;
    /**
     * 标签资源 code 提取器（定位用）：返回该节点自身对应的后端标签资源 code（即 codePath 资源段 `type|code` 的 code）。
     * 仅服务 codePath 段定位（容忍省略层）；节点路径身份以 `node.path` 末段为准，声明 locateCode 时必须与
     * path 末段 code 一致（由 nodeNormalize 在 DEV 校验）。
     * ⚠️ 必须返回「本节点自身」的资源 code：凭证类节点仍带父资源字段，直接取 params.code 会拿错 code
     */
    locateCode?: (node: TreeNode) => string | undefined;
}

const contributors = new Map<NodeKind, TreeContributor>();
/** 后端资源类型 → 根节点 kind（标签展开时按类型路由到根贡献者的依据） */
const resourceTypeIndex = new Map<string, NodeKind>();
/**
 * 资源类型 → 声明过该类型的全部 kind（冲突诊断用）。
 * 不能只靠 resourceTypeIndex 反查：两个贡献者声明同一 resourceType 时后者会覆盖前者，
 * 只留索引的话前者会静默失去根身份，启动自检也看不出来。
 */
const resourceTypeOwners = new Map<string, Set<NodeKind>>();

export function registerContributor(contributor: TreeContributor) {
    if (!contributor?.kind) {
        throw new Error('[tree] registerContributor 缺少 kind：贡献者必须声明唯一的节点类型');
    }
    if (contributors.has(contributor.kind)) {
        reportDuplicateRegistration('tree-contributor', contributor.kind);
    }
    // 资源根贡献者声明 resourceType 即自动登记类型映射（根 kind 单一事实源在贡献者）
    if (contributor.resourceType !== undefined) {
        const key = String(contributor.resourceType);
        const owners = resourceTypeOwners.get(key) ?? new Set<NodeKind>();
        owners.add(contributor.kind);
        resourceTypeOwners.set(key, owners);
        if (owners.size > 1) {
            reportDuplicateRegistration('tree-contributor-resource-type', key);
        }
        resourceTypeIndex.set(key, contributor.kind);
    }
    contributors.set(contributor.kind, contributor);
}

export function getContributor(kind: NodeKind): TreeContributor | undefined {
    return contributors.get(kind);
}

/** 全部贡献者（自检/调试用，副本） */
export function listContributors(): TreeContributor[] {
    return Array.from(contributors.values());
}

/** 测试辅助：清空注册表（与 commands.resetCommandsForTest 同一惯用法，避免夹具重复注册触发 dev 告警） */
export function resetContributorsForTest() {
    contributors.clear();
    resourceTypeIndex.clear();
    resourceTypeOwners.clear();
}

/** 自检：同一资源类型被多个贡献者声明为根（后者覆盖前者，前者静默失效） */
export function validateContributorResourceTypes(): string[] {
    const problems: string[] = [];
    for (const [type, owners] of resourceTypeOwners) {
        if (owners.size > 1) {
            problems.push(`资源类型 ${type} 被多个贡献者声明为根：${Array.from(owners).join(', ')}（仅最后注册者生效）`);
        }
    }
    return problems;
}

export function getRootContributor(resourceType: number | string): TreeContributor | undefined {
    const kind = resourceTypeIndex.get(String(resourceType));
    return kind ? contributors.get(kind) : undefined;
}

export function resolveHasChildren(contributor: TreeContributor, node: TreeNode): boolean {
    if (typeof contributor.hasChildren === 'function') {
        return contributor.hasChildren(node);
    }
    return !!contributor.hasChildren;
}

/**
 * 按「贡献者声明的 locateCode」在父节点已加载的子节点中解析目标资源节点。
 * 通用能力：只依赖 locateCode 契约，不认识任何具体资源的 key 规则；
 * 未声明 locateCode 的 kind（占位行、表/索引等非标签资源）天然不参与匹配
 *
 * `expectedKind` 可选：传了则只在该 kind 的子节点里比。codePath 段自带资源类型，解析时应拿它收窄——
 * 不同资产的 code 各自一套命名空间，同一父节点下跨类型重名时光靠 code 会选错节点。
 */
export function findChildByLocateCode(parent: TreeNode | undefined, code: string, expectedKind?: NodeKind): TreeNode | undefined {
    if (!parent?.children) {
        return undefined;
    }
    return parent.children.find(
        (child) => (!expectedKind || child.kind === expectedKind) && contributors.get(child.kind)?.locateCode?.(child) === code,
    );
}

/**
 * 节点是否为有效的选择目标（禁用节点不可选；未注册贡献者的 kind 不可选）。
 * 选择器 change 守卫与引用面板共用的单源判定
 */
export function isNodeSelectable(node: TreeNodeData): boolean {
    if (node.disabled) {
        return false;
    }
    const contributor = contributors.get(node.kind);
    if (!contributor?.selectable) {
        return false;
    }
    return typeof contributor.selectable === 'function' ? contributor.selectable(node as TreeNode) : true;
}

/** 选择粒度声明形态：kind 清单或自定义谓词（选择器的 selectable prop） */
export type NodeMatcher = string[] | ((node: TreeNodeData) => boolean);

/** 匹配器解析：kind 清单数组转为判定函数，函数形态原样透传 */
export function toNodeMatcher(matcher: NodeMatcher): (node: TreeNodeData) => boolean {
    return Array.isArray(matcher) ? (node) => matcher.includes(node.kind) : matcher;
}
