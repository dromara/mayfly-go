import { getChildProviders, type ChildNodeData, type ChildProvider } from './childRegistry';
import { encodeNodePath, pathEndsWith } from './nodePath';
import { getContributor } from './registry';
import { ERROR_KIND, LOADING_KIND, TAG_NODE_KIND, type LocateChild, type TreeNode, type TreeNodeData } from './types';

/**
 * 节点子级聚合加载：贡献者固有 loadChildren（native）∪ 所有 ChildProvider（按 (order,id) 顺序）。
 *
 * - 并发取源、按声明序合并（结果顺序与异步完成顺序无关）；
 * - 失败隔离：单源失败只记日志，末尾追加一条统一重试行（多条失败也只一条）；
 * - provider 结果 fail-closed 校验路径连续性并派生 key（不接受调用方自拼 key）。
 */

interface ChildSource {
    id: string;
    run: () => Promise<TreeNodeData[]>;
}

const isLocateChild = (value: unknown): value is LocateChild => {
    if (!value || typeof value !== 'object') {
        return false;
    }
    const seg = value as { kind?: unknown; code?: unknown };
    return typeof seg.kind === 'string' && seg.kind.length > 0 && typeof seg.code === 'string';
};

/** 路径非空时统一按 path 派生 key（与 normalizeNodeData 同源；无 path 的节点保留原 key） */
function withPathKey(node: TreeNodeData): TreeNodeData {
    if (!Array.isArray(node.path) || node.path.length === 0) {
        return node;
    }
    return { ...node, key: encodeNodePath(node.path) };
}

function toProviderChild(node: TreeNode, provider: ChildProvider, raw: ChildNodeData): TreeNodeData | null {
    const parentPath = node.path ?? [];
    const path: unknown = raw?.path;
    if (!Array.isArray(path) || path.length !== parentPath.length + 1 || !path.every(isLocateChild)) {
        console.error('[tree] child provider invalid path:', provider.id, node.key, raw);
        return null;
    }
    const prefixOk = parentPath.every((seg, i) => path[i].kind === seg.kind && path[i].code === seg.code);
    if (!prefixOk) {
        console.error('[tree] child provider path prefix mismatch:', provider.id, node.key, path);
        return null;
    }
    const last = path[path.length - 1];
    if (!pathEndsWith(path, { kind: raw.kind, code: last.code }) || last.kind !== raw.kind) {
        console.error('[tree] child provider path kind mismatch:', provider.id, node.key, raw);
        return null;
    }
    if (import.meta.env.DEV && !provider.childKinds.includes(raw.kind)) {
        console.warn(`[tree] child provider ${provider.id} 产出了未在 childKinds 声明的 kind「${raw.kind}」（node=${node.key}）`);
    }
    const childPath = path.map((seg) => ({ kind: seg.kind, code: seg.code }));
    return { ...raw, path: childPath, key: encodeNodePath(childPath) };
}

export async function loadNodeChildren(node: TreeNode): Promise<TreeNodeData[]> {
    const sources: ChildSource[] = [];

    const native = getContributor(node.kind)?.loadChildren;
    if (native) {
        sources.push({
            id: 'native',
            run: async () => (await native(node))?.map(withPathKey) ?? [],
        });
    }

    const parentPath = node.path ?? [];
    const providers = getChildProviders(node.kind);
    if (providers.length > 0) {
        if (parentPath.length > 0) {
            for (const provider of providers) {
                sources.push({
                    id: provider.id,
                    run: async () => {
                        const rows = await provider.loadChildren(node);
                        if (!Array.isArray(rows)) {
                            throw new Error(`child provider ${provider.id} 返回值不是数组`);
                        }
                        const out: TreeNodeData[] = [];
                        for (const row of rows) {
                            const child = toProviderChild(node, provider, row);
                            if (child) {
                                out.push(child);
                            }
                        }
                        return out;
                    },
                });
            }
        } else if (import.meta.env.DEV && node.kind !== TAG_NODE_KIND && node.kind !== LOADING_KIND && node.kind !== ERROR_KIND) {
            console.warn(`[tree] 父节点缺少 path，已跳过 child provider：kind=${node.kind} key=${node.key}`);
        }
    }

    if (!sources.length) {
        return [];
    }

    const settled = await Promise.allSettled(sources.map((source) => source.run()));
    const rows: TreeNodeData[] = [];
    let failed = false;
    settled.forEach((result, index) => {
        if (result.status === 'fulfilled') {
            rows.push(...result.value);
            return;
        }
        failed = true;
        console.error('[tree] child source failed:', node.key, sources[index].id, result.reason);
    });

    if (failed) {
        rows.push({
            key: `${node.key}__error`,
            kind: ERROR_KIND,
            label: '',
            labelKey: 'common.retry',
            hasChildren: false,
            path: [],
            params: { retryTarget: node.key },
        });
    }
    return rows;
}
