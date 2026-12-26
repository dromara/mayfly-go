import { nextTick, ref, shallowRef } from 'vue';

import { childKeyScope, normalizeNodeData, resolveNodeHasChildren, warnDuplicateNodeKeys } from './nodeNormalize';
import { encodeNodePath } from './nodePath';
import { ERROR_KIND, LOADING_KIND, type LocateChild, type TreeNode, type TreeNodeData } from './types';

/**
 * el-tree-v2 懒加载水合层（TreeV2 无原生 lazy）：
 * - data 为响应式单一事实源，变更后替换根引用触发 TreeV2 watch 重建 flatten（虚拟滚动只渲染可见行）；
 * - 展开态自管：expandedKeys 作为 default-expanded-keys 传回（TreeV2 每次 data 重建后用它恢复展开态）；
 * - 未加载的可展开节点以"加载中"占位子节点呈现（TreeV2 的 isLeaf 纯看 children，占位保证箭头显示）；
 * - 折叠时按 releaseOnCollapse 释放子节点回收内存（等价旧 collapseRemoveChildren）。
 */

export interface LazyTreeOptions {
    /** 按节点 kind 分发的子节点加载器（核心不认识任何具体 kind） */
    loadChildren: (node: TreeNode) => Promise<TreeNodeData[]>;
    /** 根加载器（refresh() 重载根时调用） */
    loadRoot: () => Promise<TreeNodeData[]>;
    /** 大子树折叠自动释放阈值：已加载子节点数达到该值的节点，折叠即释放子树（无视 releaseOnCollapse 声明），缺省 100 */
    autoReleaseThreshold?: number;
}

/** 缺省大子树阈值：DOM 由虚拟滚动约束，释放的是 JS 堆（子树节点对象）；再展开重新拉取，故仅对大子树自动生效 */
const DEFAULT_AUTO_RELEASE_THRESHOLD = 100;

export function useLazyTree(options: LazyTreeOptions) {
    // shallowRef：深层响应式无消费者（所有变更路径最终都经 bump 换根引用驱动 TreeV2 重建），
    // 免去大子树逐节点/params 深代理的内存与 CPU 开销
    const data = shallowRef<TreeNode[]>([]);
    const expandedKeys = ref<Set<string>>(new Set());
    const nodeIndex = new Map<string, TreeNode>();
    const parentIndex = new Map<string, string | undefined>();
    /** in-flight 加载：key → { seq, promise }；seq 与 node.loadSeq 不一致即为作废请求 */
    const loadingKeys = new Map<string, { seq: number; promise: Promise<void> }>();
    const afterHydrateHooks: Array<(node: TreeNode) => void> = [];

    /**
     * 登记一棵子树的索引（不清空旧条目）。
     * 双用途：setRoot 全量重建前先 clear 再调用；hydrate/release 后对受影响子树增量调用
     * （每次展开/释放只触碰该子树，O(子树) 而非 O(全树)，索引其余部分保持有效）
     */
    function indexTree(nodes: TreeNode[], parentKey?: string) {
        for (const n of nodes) {
            nodeIndex.set(n.key, n);
            parentIndex.set(n.key, parentKey);
            if (n.children?.length) {
                indexTree(n.children, n.key);
            }
        }
    }

    /** 摘除子树全部后代索引（子树被释放/替换时；节点自身保留，其 children 即将重建） */
    function unindexSubtree(node: TreeNode) {
        node.children?.forEach((c) => {
            nodeIndex.delete(c.key);
            parentIndex.delete(c.key);
            unindexSubtree(c);
        });
    }

    /**
     * 按资源 path 编码 key 回查：外部事件/页签只知 path 身份 key（无标签作用域前缀）时，
     * 命中该资源在各标签分支下的全部副本；树内查找仍以带作用域的节点 key 为准。
     */
    function findByPathKey(key: string): TreeNode[] {
        if (!key) {
            return [];
        }
        const hits: TreeNode[] = [];
        nodeIndex.forEach((node) => {
            if (node.path.length > 0 && encodeNodePath(node.path) === key) {
                hits.push(node);
            }
        });
        return hits;
    }

    function resolveNodes(key: string): TreeNode[] {
        const direct = nodeIndex.get(key);
        return direct ? [direct] : findByPathKey(key);
    }

    function resolveNode(key: string): TreeNode | undefined {
        const direct = nodeIndex.get(key);
        return direct ?? findByPathKey(key)[0];
    }

    /**
     * 树结构版本号：所有变更路径最终都经 bump 递增。
     *
     * nodeIndex 是裸 Map（深层响应式无消费者），在树外拿着节点引用的调用方光靠 getNode 感知不到
     * 「节点已被刷新换成新对象 / 已被摘除」，需要这个版本依赖才会重算。
     */
    const version = ref(0);

    /** 替换根引用触发 TreeV2 重建（索引由各变更路径增量维护，不在此重建） */
    function bump() {
        version.value++;
        data.value = [...data.value];
    }

    // 占位/重试行的 parentKey 必填：除父链查找外，按类型筛选时占位的可见性「跟随父节点」
    // 判定就靠它（缺了会被当孤立占位滤掉，未展开标签的展开箭头会被 el-tree-v2 强隐）
    function loadingPlaceholder(node: TreeNode): TreeNode {
        return {
            key: `${node.key}__loading`,
            kind: LOADING_KIND,
            label: '',
            labelKey: 'common.processing',
            hasChildren: false,
            parentKey: node.key,
            path: [],
            params: {},
        };
    }

    function errorPlaceholder(node: TreeNode): TreeNode {
        // 携带 retryTarget：容器点击重试时重载该节点子树
        return {
            key: `${node.key}__error`,
            kind: ERROR_KIND,
            label: '',
            labelKey: 'common.retry',
            hasChildren: false,
            parentKey: node.key,
            path: [],
            params: { retryTarget: node.key },
        };
    }

    /** 贡献者产出 → 容器节点：自带 children 视为已加载，否则可展开节点挂加载占位 */
    function normalize(d: TreeNodeData, parentKey?: string, parentPath?: LocateChild[], keyScope?: string): TreeNode {
        const base = normalizeNodeData(d, parentKey, parentPath, keyScope);
        const declaredHasChildren = base.hasChildren;
        const node: TreeNode = { ...base, hasChildren: declaredHasChildren ?? false, children: undefined };
        if (d.children?.length) {
            // 预构子树（如标签骨架）：展开能力直接成立（该 kind 可能无贡献者，如标签节点）
            node.hasChildren = true;
            node.loaded = true;
            const scope = childKeyScope(node);
            node.children = d.children.map((c) => normalize(c, node.key, node.path, scope));
            warnDuplicateNodeKeys(node.children, node.key);
        } else {
            if (declaredHasChildren === undefined) {
                node.hasChildren = resolveNodeHasChildren(base);
            }
            if (node.hasChildren) {
                node.loaded = false;
                node.children = [loadingPlaceholder(node)];
            } else {
                node.loaded = true;
                node.children = [];
            }
        }
        return node;
    }

    /** 懒加载子节点：统一走注入的按 kind 分发器（核心不认识任何具体 kind）；占位/错误行不参与 */
    async function dispatchLoadChildren(node: TreeNode): Promise<TreeNodeData[]> {
        return (await options.loadChildren(node)) ?? [];
    }

    function hydrate(node: TreeNode): Promise<void> {
        if (node.loaded) {
            return Promise.resolve();
        }
        const inflight = loadingKeys.get(node.key);
        if (inflight) {
            // 期间被折叠释放/刷新（loadSeq 递增）则旧请求已作废，重新发起；否则复用去重
            if (inflight.seq === node.loadSeq) {
                return inflight.promise;
            }
            loadingKeys.delete(node.key);
        }
        const seq = (node.loadSeq ?? 0) + 1;
        node.loadSeq = seq;
        const promise = dispatchLoadChildren(node)
            .then((children) => {
                // 只清理本次请求自己的去重条目：旧请求晚到不能把新请求的 in-flight 记录删掉
                if (loadingKeys.get(node.key)?.seq === seq) {
                    loadingKeys.delete(node.key);
                }
                // 迟到响应作废：请求期间节点被折叠释放/刷新，保持占位态，不覆盖不触发钩子
                if (seq !== node.loadSeq) {
                    return;
                }
                // 占位/错误行索引先摘除，再登记真实子树（增量维护，其余索引保持有效）
                unindexSubtree(node);
                const scope = childKeyScope(node);
                node.children = children.map((c) => normalize(c, node.key, node.path, scope));
                warnDuplicateNodeKeys(node.children, node.key);
                indexTree(node.children, node.key);
                node.loaded = true;
                bump();
                afterHydrateHooks.forEach((h) => h(node));
            })
            .catch((e) => {
                if (loadingKeys.get(node.key)?.seq === seq) {
                    loadingKeys.delete(node.key);
                }
                if (seq !== node.loadSeq) {
                    return;
                }
                console.error('[tree] loadChildren failed:', node.key, e);
                unindexSubtree(node);
                node.children = [errorPlaceholder(node)];
                indexTree(node.children, node.key);
                node.loaded = false;
                bump();
                afterHydrateHooks.forEach((h) => h(node));
            });
        loadingKeys.set(node.key, { seq, promise });
        return promise;
    }

    /**
     * 设置根节点（首次加载 / 根刷新）：整树重建才全量重建索引
     *
     * 展开态只保留「仍在新树里且已水合」的节点（预构子树的标签骨架）：根刷新重建后，
     * 懒加载节点都是全新的未水合对象，留着它们的展开态等于留下「显示已展开却永不水合」
     * 的死占位（与 refresh 同一坑）。此处不逐个补水合：根刷新语义是整树重建，
     * 逐层后台补拉会把一次刷新放大成整棵展开树的请求风暴，收起即可——用户再展开就是按需拉取。
     */
    function setRoot(nodes: TreeNodeData[]) {
        data.value = nodes.map((n) => normalize(n));
        warnDuplicateNodeKeys(data.value);
        nodeIndex.clear();
        parentIndex.clear();
        indexTree(data.value);
        // 清理展开态中已不存在或未水合的 key（避免引用旧树索引误判、或卡在加载占位）
        const validKeys = new Set<string>();
        expandedKeys.value.forEach((k) => {
            if (nodeIndex.get(k)?.loaded) {
                validKeys.add(k);
            }
        });
        expandedKeys.value = validKeys;
        bump();
    }

    /** 首次加载根节点（容器 onMounted 调用） */
    async function init() {
        setRoot(await options.loadRoot());
    }

    /** 程序化展开（含水合）：node-expand 事件与定位路径共用 */
    async function expandNode(key: string) {
        const node = resolveNode(key);
        // 占位/错误行不参与展开（事件过滤归位数据层：容器只转发 key，语义在此自治）
        if (!node || node.kind === LOADING_KIND || node.kind === ERROR_KIND) {
            return;
        }
        if (!expandedKeys.value.has(key)) {
            expandedKeys.value = new Set(expandedKeys.value).add(key);
        }
        await hydrate(node);
        await nextTick();
    }

    /** 收集节点全部后代 key（折叠时需一并清除展开态，否则 TreeV2 setExpandedKeys 会经后代链把祖先重新展开） */
    function collectDescendantKeys(node: TreeNode, acc: Set<string>) {
        node.children?.forEach((c) => {
            acc.add(c.key);
            collectDescendantKeys(c, acc);
        });
    }

    /** 折叠：维护展开态（同时收起全部后代展开态），并按声明释放子节点回收内存 */
    function collapseNode(key: string) {
        const node = resolveNode(key);
        // 占位/错误行不参与折叠（与 expandNode 对称）
        if (node && (node.kind === LOADING_KIND || node.kind === ERROR_KIND)) {
            return;
        }
        const doomed = new Set<string>([key]);
        if (node) {
            collectDescendantKeys(node, doomed);
        }
        let changed = false;
        const next = new Set<string>();
        expandedKeys.value.forEach((k) => {
            if (!doomed.has(k)) {
                next.add(k);
            } else {
                changed = true;
            }
        });
        if (changed) {
            expandedKeys.value = next;
        }
        if (node?.releaseOnCollapse) {
            releaseChildren(node);
            return;
        }
        // 大子树自动释放：节点多（如千级表/集合）时折叠即回收 JS 堆，再展开重新懒加载
        const threshold = options.autoReleaseThreshold ?? DEFAULT_AUTO_RELEASE_THRESHOLD;
        if (node?.loaded && (node.children?.length ?? 0) >= threshold) {
            releaseChildren(node);
        }
    }

    /** 释放节点子树：回退到加载占位，再展开时重新懒加载；递增 loadSeq 作废 in-flight 迟到响应 */
    function releaseChildren(node: TreeNode) {
        node.loadSeq = (node.loadSeq ?? 0) + 1;
        unindexSubtree(node);
        node.loaded = false;
        node.children = [loadingPlaceholder(node)];
        indexTree(node.children, node.key);
        bump();
    }

    /**
     * 增量追加子节点（分页「加载更多」）：只归一化新节点并增量登记索引，不重建既有子树、不重拉前缀，
     * 虚拟列表滚动位置与已水合子级状态不受影响（与 refresh 的全量重建语义互补）。
     * replaceKey 先摘除指定直接子节点（如旧的「加载更多」占位行）再追加，保证新节点始终落在尾部；
     * 仅对已水合节点生效（未水合时子级还是加载占位，追加无意义）。
     */
    function appendChildren(key: string, nodes: TreeNodeData[], options?: { replaceKey?: string }) {
        const node = nodeIndex.get(key);
        if (!node?.loaded) {
            return;
        }
        let changed = false;
        if (options?.replaceKey) {
            const idx = node.children?.findIndex((c) => c.key === options.replaceKey) ?? -1;
            if (idx >= 0 && node.children) {
                const removed = node.children[idx];
                // 摘除节点自身及其整棵子树的索引（unindexSubtree 只清后代，不含自身）：
                // 被 replaceKey 移除的节点已从 children  splice 出去，若不删自身索引，getNode 会返回陈旧游离节点
                nodeIndex.delete(removed.key);
                parentIndex.delete(removed.key);
                unindexSubtree(removed);
                node.children.splice(idx, 1);
                changed = true;
            }
        }
        if (nodes.length) {
            const scope = childKeyScope(node);
            const added = nodes.map((c) => normalize(c, node.key, node.path, scope));
            node.children = [...(node.children ?? []), ...added];
            warnDuplicateNodeKeys(node.children ?? [], node.key);
            indexTree(added, node.key);
            changed = true;
        }
        if (changed) {
            bump();
        }
    }

    /**
     * 按展开态递归补水合刚重建的子树。
     *
     * refresh 重建了目标节点的子级，新节点都是未水合的占位，而 expandedKeys 仍带着旧后代的 key
     * （TreeV2 每次 data 重建后照它恢复展开）——这些后代因此「看着是展开态却没人去水合」，
     * 界面永久停在「加载中」且不再发任何请求（手动收起再展开才恢复）。展开态既然被保留，
     * 水合就必须跟着补；各层并发拉取（hydrate 内部按 key 去重且自带失败占位，不会抛穿）。
     */
    async function hydrateExpandedDescendants(node: TreeNode) {
        const pending = (node.children ?? [])
            .filter((child) => child.kind !== LOADING_KIND && child.kind !== ERROR_KIND && expandedKeys.value.has(child.key))
            .map(async (child) => {
                await hydrate(child);
                await hydrateExpandedDescendants(child);
            });
        await Promise.all(pending);
    }

    /** 刷新单个已索引节点子树（保持展开态，含已展开的后代） */
    async function refreshNode(node: TreeNode) {
        // 递增 loadSeq 作废 in-flight 旧数据，防迟到响应覆盖重载后的占位/新子树
        node.loadSeq = (node.loadSeq ?? 0) + 1;
        unindexSubtree(node);
        node.loaded = false;
        node.children = [loadingPlaceholder(node)];
        indexTree(node.children, node.key);
        if (expandedKeys.value.has(node.key)) {
            await hydrate(node);
            await hydrateExpandedDescendants(node);
        } else {
            bump();
        }
    }

    /**
     * 刷新：key 缺省重载根，否则重载该节点子树（保持展开态，含已展开的后代）。
     * key 为资源 path 编码（无标签作用域）时，命中该资源在各标签分支下的全部副本一并重载。
     */
    async function refresh(key?: string) {
        if (!key) {
            const roots = await options.loadRoot();
            setRoot(roots);
            return;
        }
        await Promise.all(resolveNodes(key).map((node) => refreshNode(node)));
    }

    /** 展开祖先路径并水合，使 key 节点可见（供定位/深链展开）；仅展开祖先，不展开目标自身 */
    async function ensureVisible(key: string): Promise<boolean> {
        const target = resolveNode(key);
        if (!target) {
            return false;
        }
        const chain: TreeNode[] = [];
        let current: TreeNode | undefined = target;
        while (current) {
            chain.unshift(current);
            const parentKey = parentIndex.get(current.key);
            current = parentKey ? nodeIndex.get(parentKey) : undefined;
        }
        // 只展开祖先链（chain 末位即目标本身）：定位只需目标可见，是否展开其子级交由用户交互决定，
        // 避免定位即触发目标子节点的懒加载（如库名/ES 实例展开拉表/索引，慢且可能失败冒出错误占位）
        for (let i = 0; i < chain.length - 1; i++) {
            const n = chain[i];
            if (!n.hasChildren) {
                continue;
            }
            if (!expandedKeys.value.has(n.key) || !n.loaded) {
                await expandNode(n.key);
            }
        }
        return nodeIndex.has(target.key);
    }

    /** 水合完成回调（定位重试等） */
    function onAfterHydrate(cb: (node: TreeNode) => void) {
        afterHydrateHooks.push(cb);
    }

    return {
        data,
        version,
        expandedKeys,
        init,
        setRoot,
        hydrate,
        expandNode,
        collapseNode,
        refresh,
        appendChildren,
        ensureVisible,
        getNode: resolveNode,
        onAfterHydrate,
    };
}
