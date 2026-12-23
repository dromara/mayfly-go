import { TagResourceTypeEnum } from '@/common/commonEnum';
import { tagApi } from '@/views/ops/tag/api';
import type { TagTreeNode } from '@/views/ops/tag/types';

/** 资源树节点（/tag-trees 的返回节点）：作用域选择、名称展示与候选解析都以它的 codePath 为准 */
export type ScopeTreeNode = Pick<TagTreeNode, 'id' | 'type' | 'code' | 'codePath' | 'name'> & { children?: ScopeTreeNode[] | null };

/**
 * 作用域选择/名称展示/候选解析实际要拉的标签树类型。
 *
 * 机器资源（type=1）自身在树里只有机器节点，而命令策略的管控粒度要下到凭证（账号）：
 * 勾机器 = 其下所有账号，勾凭证 = 单个账号。因此机器类型统一用「机器/凭证」联合树，
 * 与旧命令配置的关联机器树同一口径；其它类型直接用自身。
 */
export function scopeTreeType(scopeType?: number | string): number | string | undefined {
    if (scopeType === undefined || scopeType === null || scopeType === '') {
        return undefined;
    }
    return String(scopeType) === String(TagResourceTypeEnum.Machine.value)
        ? `${TagResourceTypeEnum.Machine.value}/${TagResourceTypeEnum.AuthCert.value}`
        : scopeType;
}

// 资源树按类型在会话内复用：作用域选择、名称展示与候选解析都要用，标签树是低频变更数据。
// 缓存失败结果（空键）会掩盖恢复后的数据，因此只缓存成功且非空的树。
const scopeTreeCache = new Map<number | string, ScopeTreeNode[]>();
// 同类型在途请求合流：编辑抽屉与诊断弹窗同时挂载时不该各发一份全树
const scopeTreePending = new Map<number | string, Promise<ScopeTreeNode[]>>();

export function clearScopeTreeCache() {
    scopeTreeCache.clear();
    scopeTreePending.clear();
}

/** 拉取某资源类型的标签树（含标签/实例/资源全层级）；失败返回空树，调用方按「解析不到候选」降级到手输 */
export async function fetchScopeTree(type?: number | string): Promise<ScopeTreeNode[]> {
    if (!type) {
        return [];
    }
    const cached = scopeTreeCache.get(type);
    if (cached) {
        return cached;
    }
    const pending = scopeTreePending.get(type);
    if (pending) {
        return pending;
    }
    let task: Promise<ScopeTreeNode[]>;
    task = (async () => {
        try {
            const nodes = (await tagApi.getTagTrees.request({ type })) as ScopeTreeNode[];
            if (nodes?.length) {
                scopeTreeCache.set(type, nodes);
            }
            return nodes || [];
        } catch {
            return [];
        }
    })().finally(() => {
        // clearScopeTreeCache 后同类型可能已发起新请求：只清自己的 pending，避免旧请求把新请求的占位删掉
        if (scopeTreePending.get(type) === task) {
            scopeTreePending.delete(type);
        }
    });
    scopeTreePending.set(type, task);
    return task;
}
