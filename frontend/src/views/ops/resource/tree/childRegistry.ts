import { reportDuplicateRegistration } from '@/common/utils/devRegistration';
import { getContributor } from './registry';
import {
    ERROR_KIND,
    LOADING_KIND,
    TAG_NODE_KIND,
    type LocateChild,
    type NodeKind,
    type TreeNode,
    type TreeNodeData,
} from './types';

/**
 * 资源树子节点挂载注册表：父节点下的子级不再硬编码进父贡献者，
 * 而是由各子域独立注册 ChildProvider，按 (order, id) 稳定聚合。
 *
 * 新增一类子节点/子配置 = 在子域新增 provider 文件（由 resourceModules 独立 glob 自动加载），
 * 父模块与资源底座零改动（开闭原则）。
 */

export type ChildNodeData = Omit<TreeNodeData, 'key' | 'path' | 'children'> & { path: LocateChild[] };

export interface ChildProvider {
    /** 稳定唯一标识：HMR 重放幂等键；重复注册按 id 替换并在 DEV 告警 */
    id: string;
    /** 挂载的父节点 kind（禁止 LOADING_KIND / ERROR_KIND / TAG_NODE_KIND；运行时父节点 path 为空时 childLoader 跳过 provider） */
    parentKinds: NodeKind[];
    /** 子级合并顺序（必填正整数；同父唯一，自检拦截重复） */
    order: number;
    /** 本 provider 可能产出的子节点 kind（必填，静态自检：每个 kind 必须有贡献者且非伪节点） */
    childKinds: NodeKind[];
    /** 可选：按节点动态收窄「是否有子级」（缺省=true，即存在此 provider 即可能有子级） */
    hasChildren?: (node: TreeNode) => boolean;
    /** 返回子节点（必须带 path；key 由 childLoader 统一派生，不接受调用方自拼 key） */
    loadChildren: (node: TreeNode) => Promise<ChildNodeData[]>;
}

const providers = new Map<string, ChildProvider>();

const isPseudoKind = (kind: string) => kind === LOADING_KIND || kind === ERROR_KIND;

const assertKindList = (value: unknown, field: string, id: string): void => {
    if (!Array.isArray(value) || value.length === 0) {
        throw new Error(`[child-provider] provider ${id} 缺少 ${field}：必须声明非空的节点 kind 清单`);
    }
    for (const kind of value) {
        if (typeof kind !== 'string' || !kind.trim()) {
            throw new Error(`[child-provider] provider ${id} 的 ${field} 含空 kind`);
        }
        if (isPseudoKind(kind)) {
            throw new Error(`[child-provider] provider ${id} 的 ${field} 不得包含内部占位 kind「${kind}」`);
        }
    }
};

export function registerChildProvider(provider: ChildProvider): void {
    const id = typeof provider?.id === 'string' ? provider.id.trim() : '';
    if (!id) {
        throw new Error('[child-provider] registerChildProvider 缺少 id：必须声明稳定唯一标识');
    }
    assertKindList(provider.parentKinds, 'parentKinds', id);
    assertKindList(provider.childKinds, 'childKinds', id);
    if (!Number.isInteger(provider.order) || provider.order <= 0) {
        throw new Error(`[child-provider] provider ${id} 的 order 必须为正整数（当前 ${String(provider.order)}）`);
    }
    if (typeof provider.loadChildren !== 'function') {
        throw new Error(`[child-provider] provider ${id} 缺少 loadChildren`);
    }
    const normalized: ChildProvider = {
        ...provider,
        id,
        parentKinds: [...new Set(provider.parentKinds)],
        childKinds: [...new Set(provider.childKinds)],
    };
    if (providers.has(id)) {
        reportDuplicateRegistration('child-provider', id);
    }
    providers.set(id, normalized);
}

/** 某父 kind 下的 provider（按 (order, id 字典序) 稳定排序，不依赖异步加载完成顺序） */
export function getChildProviders(parentKind: NodeKind): ChildProvider[] {
    const hit: ChildProvider[] = [];
    for (const provider of providers.values()) {
        if (provider.parentKinds.includes(parentKind)) {
            hit.push(provider);
        }
    }
    return hit.sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
}

export function hasChildProvider(parentKind: NodeKind): boolean {
    return providers.size > 0 && getChildProviders(parentKind).length > 0;
}

/** 该父节点是否可能挂出子级（父节点无 path 时 childLoader 会跳过 provider，不能声称可展开） */
export function providerHasChildren(parentKind: NodeKind, node: TreeNode): boolean {
    if (!Array.isArray(node.path) || node.path.length === 0) {
        return false;
    }
    return getChildProviders(parentKind).some((provider) => (provider.hasChildren ? provider.hasChildren(node) : true));
}

/** 全部 provider（自检/调试用，副本） */
export function listChildProviders(): ChildProvider[] {
    return Array.from(providers.values());
}

/** 启动期自检：返回问题列表（空数组表示通过） */
export function validateChildProviders(): string[] {
    const problems: string[] = [];
    const list = listChildProviders();

    for (const provider of list) {
        for (const parentKind of provider.parentKinds) {
            if (parentKind === TAG_NODE_KIND || isPseudoKind(parentKind)) {
                problems.push(`child provider ${provider.id} 的 parentKind「${parentKind}」不允许挂载子级（标签/占位节点不走 provider）`);
            } else if (!getContributor(parentKind)) {
                problems.push(`child provider ${provider.id} 的 parentKind「${parentKind}」无对应树贡献者`);
            }
        }
        for (const childKind of provider.childKinds) {
            if (isPseudoKind(childKind)) {
                problems.push(`child provider ${provider.id} 的 childKind「${childKind}」不得为内部占位节点`);
            } else if (!getContributor(childKind)) {
                problems.push(`child provider ${provider.id} 的 childKind「${childKind}」无对应树贡献者`);
            }
        }
        if (!Number.isInteger(provider.order) || provider.order <= 0) {
            problems.push(`child provider ${provider.id} 的 order 必须为正整数（当前 ${String(provider.order)}）`);
        }
    }

    const byParent = new Map<string, ChildProvider[]>();
    for (const provider of list) {
        for (const parentKind of provider.parentKinds) {
            const group = byParent.get(parentKind) ?? [];
            group.push(provider);
            byParent.set(parentKind, group);
        }
    }
    for (const [parentKind, group] of byParent) {
        if (group.length < 2) {
            continue;
        }
        const byOrder = new Map<number, string[]>();
        for (const provider of group) {
            const ids = byOrder.get(provider.order) ?? [];
            ids.push(provider.id);
            byOrder.set(provider.order, ids);
        }
        for (const [order, ids] of byOrder) {
            if (ids.length > 1) {
                problems.push(`父 kind「${parentKind}」下多个 child provider 共用 order=${order}：${ids.join(', ')}（同父 order 必须唯一）`);
            }
        }
    }
    return problems;
}

/** 测试辅助：清空 provider 注册表（与 resetContributorsForTest 同一惯用法） */
export function resetChildProvidersForTest(): void {
    providers.clear();
}
