import { providerHasChildren } from './childRegistry';
import { encodeNodePath, encodeScopedNodeKey } from './nodePath';
import { getContributor, resolveHasChildren } from './registry';
import { TAG_NODE_KIND, type LocateChild, type TreeNode, type TreeNodeData } from './types';

/**
 * 归一后的节点数据：path/key/params 必填，仍保留可选的 hasChildren/children 语义（水合层与选择器各自决定挂占位或标记叶子）。
 */
export type NormalizedNode = TreeNodeData & {
    key: string;
    path: LocateChild[];
    params: Record<string, unknown>;
    parentKey?: string;
    releaseOnCollapse?: boolean;
};

/**
 * 节点归一纯函数（水合层与选择器共用）：
 * - path 非空 ⇒ key 由 path 派生（唯一身份真源）；标签分支内额外叠加标签 codePath 作用域（同一资源挂多个标签仍各分支唯一）；
 *   path 为空 ⇒ 沿用 d.key（仅标签/占位/伪节点）；
 * - params 兜底非空；
 * - locateCode 声明者与 path 末段 code 一致性校验（DEV）；
 * - 子节点 path 必须与父 path 连续（DEV）；
 * - hasChildren 判定：显式声明优先，否则贡献者判定 ∨ provider 声明。
 */

const sameSeg = (a: LocateChild | undefined, b: LocateChild | undefined): boolean => !!a && !!b && a.kind === b.kind && a.code === b.code;

/** 子节点 key 的作用域：标签节点的子级以标签 codePath 为作用域，资源节点的后代继承同一作用域 */
export function childKeyScope(parent: Pick<TreeNodeData, 'kind' | 'key' | 'keyScope'>): string | undefined {
    if (parent.kind === TAG_NODE_KIND) {
        return String(parent.key);
    }
    return parent.keyScope;
}

export function normalizeNodeData(d: TreeNodeData, parentKey?: string, parentPath?: LocateChild[], keyScope?: string): NormalizedNode {
    const path: LocateChild[] = Array.isArray(d.path) && d.path.length > 0 ? d.path.map((seg) => ({ kind: seg.kind, code: seg.code })) : [];
    const contributor = getContributor(d.kind);
    const scope = keyScope ?? d.keyScope;

    let key = d.key;
    if (path.length > 0) {
        const pathKey = encodeNodePath(path);
        key = encodeScopedNodeKey(scope, path);
        if (import.meta.env.DEV && d.key !== pathKey && d.key !== key) {
            console.warn(`[tree] 节点 key 与 path 不一致，已按 path 派生：kind=${d.kind} 传入 key=${d.key} 派生 key=${key}`);
        }
    }

    if (import.meta.env.DEV && parentPath && parentPath.length > 0 && path.length > 0) {
        const prefixOk = path.length === parentPath.length + 1 && parentPath.every((seg, i) => sameSeg(path[i], seg));
        if (!prefixOk) {
            console.warn(`[tree] 子节点 path 与父 path 不连续：parent=${encodeNodePath(parentPath)} child=${encodeNodePath(path)}`);
        }
    }

    const params = d.params ?? {};
    if (import.meta.env.DEV && path.length > 0 && contributor?.locateCode) {
        const lastCode = path[path.length - 1].code;
        try {
            const locate = contributor.locateCode({ key, kind: d.kind, label: d.label, path, params, parentKey, hasChildren: d.hasChildren ?? false });
            if (locate !== undefined && locate !== lastCode) {
                console.warn(`[tree] locateCode 与 path 末段不一致：kind=${d.kind} locateCode=${locate} pathCode=${lastCode}`);
            }
        } catch (e) {
            console.warn(`[tree] locateCode 校验失败：kind=${d.kind}`, e);
        }
    }

    const node: NormalizedNode = { ...d, key, path, params, parentKey };
    if (scope && path.length > 0) {
        node.keyScope = scope;
    }
    if (node.releaseOnCollapse === undefined && contributor?.releaseOnCollapse) {
        node.releaseOnCollapse = true;
    }
    return node;
}

/** 是否存在子节点：显式 hasChildren 优先；否则贡献者判定 ∨ provider 声明 */
export function resolveNodeHasChildren(node: TreeNodeData): boolean {
    if (node.hasChildren !== undefined) {
        return node.hasChildren;
    }
    const candidate: TreeNode = {
        key: String(node.key),
        kind: node.kind,
        label: node.label,
        path: node.path ?? [],
        params: node.params ?? {},
        hasChildren: false,
    };
    const contributor = getContributor(node.kind);
    if (contributor && resolveHasChildren(contributor, candidate)) {
        return true;
    }
    return providerHasChildren(node.kind, candidate);
}

/** DEV 诊断：同一父节点下出现重复 key（定位/选中冲突早暴露） */
export function warnDuplicateNodeKeys(nodes: readonly { key: string; kind: string }[], parentKey?: string): void {
    if (!import.meta.env.DEV) {
        return;
    }
    const seen = new Map<string, string>();
    for (const n of nodes) {
        const prev = seen.get(n.key);
        if (prev !== undefined) {
            console.warn(`[tree] 同父节点出现重复 key：parent=${parentKey ?? '-'} key=${n.key} kinds=${prev},${n.kind}`);
        } else {
            seen.set(n.key, n.kind);
        }
    }
}
