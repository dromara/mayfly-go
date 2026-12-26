import { pathKeyPrefixes } from '../tree/nodePath';
import { waitFor } from './waitFor';

/**
 * 资源选择器下拉的定位展开算法：打开下拉时展开到目标节点（无目标则展开顶层标签）。
 *
 * el-tree-select 是懒加载树：深层节点不随 key 预建，只能按节点 key 的 path 前缀逐层展开，
 * 每层等待该节点加载完成后再找下一段。本模块只消费 el-tree 懒加载节点的最小结构，
 * 不依赖 Vue / DOM / Element Plus 类型，便于单测直接构造假节点。
 */

/** el-tree 懒加载节点的最小结构（定位展开用到的成员） */
export interface RevealTreeNode {
    key?: string | number;
    isLeaf: boolean;
    expanded: boolean;
    loaded: boolean;
    childNodes: RevealTreeNode[];
    parent?: RevealTreeNode | null;
    expand: (callback?: (() => void) | null, expandParent?: boolean) => void;
    /** 仅加载子级而不展开（el-tree 懒加载节点）；探测目标归属标签时静默加载，避免展开无关标签 */
    loadData?: (callback?: (() => void) | null) => void;
    /** el-tree 节点加载中标记（避免对在途加载重复发起） */
    loading?: boolean;
}

/** 定位展开所需的最小树访问能力 */
export interface RevealTreeAccess {
    /** 树根（childNodes 为顶层标签骨架） */
    root: RevealTreeNode;
    /** 按 key 取已加载节点 */
    getNode: (key: string) => RevealTreeNode | null | undefined;
}

export interface RevealOptions {
    /** 整个定位过程的超时总预算（毫秒），覆盖等待树就绪、逐层展开与下钻 */
    timeout?: number;
    /** 中止信号：面板关闭/组件卸载时让在途定位尽快退出 */
    signal?: AbortSignal;
}

const DEFAULT_REVEAL_TIMEOUT = 5000;

/** 一次定位过程的共享预算：各层等待共用同一个截止时间与中止信号 */
interface RevealBudget {
    deadline: number;
    signal?: AbortSignal;
}

const remainingMs = (budget: RevealBudget) => Math.max(0, budget.deadline - Date.now());
const canContinue = (budget: RevealBudget) => !budget.signal?.aborted && remainingMs(budget) > 0;

/** 静默加载节点子级但不展开；返回 false 表示叶子节点、预算耗尽或已中止 */
async function ensureLoaded(node: RevealTreeNode, budget: RevealBudget): Promise<boolean> {
    if (!canContinue(budget) || node.isLeaf) {
        return false;
    }
    if (node.loaded) {
        return true;
    }
    if (!node.loading) {
        if (typeof node.loadData === 'function') {
            node.loadData(() => {});
        } else {
            // 不支持静默加载的宿主退回展开（正常 el-tree 懒加载节点均有 loadData）
            node.expand();
        }
    }
    const settled = await waitFor(() => node.loaded || node.isLeaf, {
        timeout: remainingMs(budget),
        signal: budget.signal,
    });
    if (!settled || budget.signal?.aborted) {
        return false;
    }
    return node.loaded;
}

/** 展开节点并等待其懒加载完成；返回 false 表示叶子节点、预算耗尽或已中止 */
async function ensureExpanded(node: RevealTreeNode, budget: RevealBudget): Promise<boolean> {
    if (!canContinue(budget) || node.isLeaf) {
        return false;
    }
    if (!(node.loaded && node.expanded)) {
        node.expand();
        const settled = await waitFor(() => node.loaded || node.isLeaf, {
            timeout: remainingMs(budget),
            signal: budget.signal,
        });
        if (!settled || budget.signal?.aborted) {
            return false;
        }
        // 静默加载已完成后 expand() 可能因加载在途被 EP 回调跳过（expanded 仍为 false），loaded 后补一次展开
        if (node.loaded && !node.expanded && !node.isLeaf && canContinue(budget)) {
            node.expand();
        }
    }
    return node.loaded && node.expanded;
}

/** 自顶向下展开目标节点的祖先链（目标此前已加载、祖先可能被用户折叠）；返回是否全部展开到位 */
async function expandAncestors(node: RevealTreeNode, budget: RevealBudget): Promise<boolean> {
    const ancestors: RevealTreeNode[] = [];
    let parent = node.parent ?? null;
    // 根节点 parent 为空：沿 parent 上溯到根的直接子级为止（不含根）
    while (parent && parent.parent) {
        ancestors.unshift(parent);
        parent = parent.parent;
    }
    for (const ancestor of ancestors) {
        if (!(await ensureExpanded(ancestor, budget))) {
            return false;
        }
    }
    return true;
}

const findChildByKey = (parent: RevealTreeNode, key: string) => parent.childNodes.find((child) => String(child.key) === key);

/** 标签分支内按前缀找子节点：优先精确 key（scoped key 已带分支前缀），兼容外部无作用域的 path 编码前缀 */
const findChildInScope = (parent: RevealTreeNode, scope: string, prefix: string): RevealTreeNode | undefined => {
    const exact = findChildByKey(parent, prefix);
    if (exact) {
        return exact;
    }
    if (!scope || prefix.startsWith(scope)) {
        return undefined;
    }
    return findChildByKey(parent, `${scope}${prefix}`);
};

/** 目标 key 所属标签分支：scoped key = 标签 codePath + path 编码，取最长前缀匹配的标签节点 */
function findTagByScope(root: RevealTreeNode, key: string): RevealTreeNode | undefined {
    let hit: RevealTreeNode | undefined;
    let hitLen = 0;
    for (const tagNode of root.childNodes) {
        const tagKey = String(tagNode.key ?? '');
        if (tagKey && key.startsWith(tagKey) && tagKey.length > hitLen) {
            hit = tagNode;
            hitLen = tagKey.length;
        }
    }
    return hit;
}

/** scoped key 拆成逐层前缀：标签 codePath 本身 + `标签前缀 + path 逐段前缀` */
function scopedKeyPrefixes(tagKey: string, key: string): string[] {
    const rest = key.slice(tagKey.length);
    if (!rest) {
        return [tagKey];
    }
    return [tagKey, ...pathKeyPrefixes(rest).map((prefix) => `${tagKey}${prefix}`)];
}

/** 在已命中分支内逐层展开并下钻；任一层已加载却不包含该前缀则返回 undefined */
async function drillDown(current: RevealTreeNode, scope: string, rest: string[], budget: RevealBudget): Promise<RevealTreeNode | undefined> {
    for (const prefix of rest) {
        if (!canContinue(budget) || !(await ensureExpanded(current, budget))) {
            return undefined;
        }
        const next = findChildInScope(current, scope, prefix);
        if (!next) {
            return undefined;
        }
        current = next;
    }
    return budget.signal?.aborted ? undefined : current;
}

/** 按 key 前缀逐层下钻到目标节点；任一层已加载却不包含该前缀则返回 undefined */
async function locateByPrefixes(root: RevealTreeNode, prefixes: string[], budget: RevealBudget, scopedTag?: RevealTreeNode): Promise<RevealTreeNode | undefined> {
    const [first, ...rest] = prefixes;
    if (scopedTag) {
        // scoped key 直接归属已知标签分支：无需探测其他标签
        return drillDown(scopedTag, String(scopedTag.key ?? ''), rest, budget);
    }
    // 标签层：目标首段可能是任一标签下的资源，先静默加载探测目标归属哪个标签（不影响展开态），
    // 命中后再由下方逐层展开与 expandAncestors 展开真正命中的标签链，避免无关标签被展开
    for (const tagNode of root.childNodes) {
        if (!canContinue(budget)) {
            return undefined;
        }
        const tagKey = String(tagNode.key ?? '');
        if (tagKey === first) {
            return drillDown(tagNode, tagKey, rest, budget);
        }
        if (!(await ensureLoaded(tagNode, budget))) {
            continue;
        }
        const child = findChildInScope(tagNode, tagKey, first);
        if (child) {
            return drillDown(child, tagKey, rest, budget);
        }
    }
    return undefined;
}

/**
 * 打开下拉时展开到目标节点：命中返回该节点（祖先链已展开、节点可见），
 * 未选中时展开顶层标签；目标不存在、超时或中止返回 undefined。
 */
export async function revealSelectedNode(
    getAccess: () => RevealTreeAccess | undefined,
    targetKey: string,
    options?: RevealOptions
): Promise<RevealTreeNode | undefined> {
    const budget: RevealBudget = {
        deadline: Date.now() + (options?.timeout ?? DEFAULT_REVEAL_TIMEOUT),
        signal: options?.signal,
    };

    await waitFor(() => getAccess() !== undefined, { timeout: remainingMs(budget), signal: budget.signal });
    if (budget.signal?.aborted) {
        return undefined;
    }
    const access = getAccess();
    if (!access) {
        return undefined;
    }

    const { root, getNode } = access;
    if (!(await waitFor(() => root.childNodes.length > 0, { timeout: remainingMs(budget), signal: budget.signal }))) {
        return undefined;
    }

    const key = targetKey.trim();
    if (!key) {
        // 未选中：展开顶层标签，首屏直接看到一级资源而不是折叠的标签
        await Promise.all(root.childNodes.map((tagNode) => ensureExpanded(tagNode, budget)));
        return undefined;
    }

    const existing = getNode(key);
    if (existing) {
        const expanded = await expandAncestors(existing, budget);
        return expanded && !budget.signal?.aborted ? existing : undefined;
    }

    const scopedTag = findTagByScope(root, key);
    const prefixes = scopedTag ? scopedKeyPrefixes(String(scopedTag.key ?? ''), key) : pathKeyPrefixes(key);
    const hit = await locateByPrefixes(root, prefixes, budget, scopedTag);
    if (!hit || budget.signal?.aborted) {
        return undefined;
    }
    // 探测命中的标签可能是静默加载的（未展开），统一补齐祖先链展开后再返回
    const expanded = await expandAncestors(hit, budget);
    return expanded && !budget.signal?.aborted ? hit : undefined;
}
