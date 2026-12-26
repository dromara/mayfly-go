import { matchPrefixSubsequence } from '@/common/utils/string';
import { i18n } from '@/i18n';

import { ERROR_KIND, LOADING_KIND, type LocateChild, type TreeNode } from './types';

/** 标签的高亮片段：text 为原文切片，hit 表示该片段是否由查询词命中 */
export interface LabelSegment {
    text: string;
    hit: boolean;
}

/** 懒加载骨架的 UI 伪节点（占位/错误行）：不是资源，永不参与命中 */
const isPseudoNode = (node: { kind?: unknown }): boolean => node.kind === LOADING_KIND || node.kind === ERROR_KIND;

/**
 * 节点展示文本：`displayLabel` 覆盖 > `labelKey` 译文 > `label` 原文。
 *
 * 固定文案节点显式声明 `labelKey`，不靠 label 里有没有 '.' 猜 i18n key：
 * label 是资源原文（表名、实例名），可能天然带点（如 schema.table），猜法会把真实名称误丢进 i18n 查询，
 * 漏标 key 的菜单节点也会以裸 key 参与匹配（搜中文搜不到、key 里的字母反而命中）。
 *
 * 行渲染、搜索过滤、命中高亮、命中计数四条路径全调本函数取同一个值，且核心依旧零 kind 知识。
 */
export function nodeDisplayLabel(node: { label?: unknown; labelKey?: unknown; displayLabel?: unknown }): string {
    const override = node.displayLabel;
    if (typeof override === 'string' && override) return override;

    const key = node.labelKey;
    if (typeof key === 'string' && key) return i18n.global.t(key);

    return String(node.label ?? '');
}

/**
 * 查询词在展示文本上的命中下标（未命中返回 null）。
 *
 * 空查询返回 null 而非「全命中」：本函数只服务高亮与计数（「没有词就没有命中可言」），
 * 引擎过滤谓词对空查询必须放行所有节点，见 nodeMatchesQuery。
 */
export function matchQueryOnText(query: string, text: string): number[] | null {
    return query ? matchPrefixSubsequence(query, text, true) : null;
}

/**
 * 资源树搜索谓词（前缀子序列匹配展示文本，与树库无关，由容器接线到引擎 filter）。
 *
 * 占位/错误行是懒加载水合层的 UI 伪节点，其 labelKey 是固定文案 key（如 'common.processing'），
 * 必须先于文本匹配排除：搜索词恰为该 key 的子序列时（如 'org' ⊆ 'common.processing'），
 * el-tree-v2 的 doFilter 会把命中的占位节点整条父链标记为展开，使未水合的节点在搜索时
 * 集体停在「加载中」且不发任何请求（引擎内部展开态不回传业务层，无人 hydrate）。
 * 伪节点非真实资源，本就不该被搜到。
 *
 * 空查询放行所有节点：语义是「不过滤」，其展开副作用由 VirtualTree 清空过滤后复位受控展开态抵消。
 */
export function nodeMatchesQuery(query: string, node: { kind?: unknown; label?: unknown; labelKey?: unknown; displayLabel?: unknown }): boolean {
    if (!query) return true;
    if (isPseudoNode(node)) return false;
    return matchQueryOnText(query, nodeDisplayLabel(node)) !== null;
}

/**
 * 命中片段切分（供行内标色）：无查询词或未命中返回 null，调用方据此回落纯文本渲染。
 *
 * 与 nodeMatchesQuery 共用 matchQueryOnText，保证「被标色的字」就是「让这个节点留下的字」。
 */
export function labelHitSegments(query: string, text: string): LabelSegment[] | null {
    const hits = matchQueryOnText(query, text);
    if (!hits?.length) return null;

    const segments: LabelSegment[] = [];
    let cursor = 0;
    for (const index of hits) {
        if (index > cursor) {
            segments.push({ text: text.slice(cursor, index), hit: false });
        }
        // 相邻命中字符合并进同一片段，少切几段 DOM
        const last = segments[segments.length - 1];
        if (last?.hit) {
            last.text += text[index];
        } else {
            segments.push({ text: text[index], hit: true });
        }
        cursor = index + 1;
    }
    if (cursor < text.length) {
        segments.push({ text: text.slice(cursor), hit: false });
    }
    return segments;
}

/**
 * 视图级附加可见性判定（如「按资源类型筛选」）：与文本命中 AND 组合。
 *
 * 谓词由宿主页面注入（容器与 filter 都不认识具体资产语义）；计数、行序、引擎过滤三处必须
 * 用同一个组合判定，否则会出现「计数说 N 个，Enter 只能跳 M 个」。
 */
export type NodeVisibilityFilter = (node: {
    kind?: unknown;
    label?: unknown;
    labelKey?: unknown;
    displayLabel?: unknown;
    parentKey?: unknown;
    params?: unknown;
    path?: LocateChild[];
}) => boolean;

/**
 * 节点在引擎过滤下的可见性（文本命中 + 视图级筛选的组合）：引擎的 filterMethod 与业务侧的
 * 命中计数/行序共用同一份，三处不合一就会出现「计数说 N 个、实际只渲染 M 行」的分叉。
 *
 * 伪节点（懒加载占位/重试行）不走「文本命中」也不内置放行：文本查询时被 nodeMatchesQuery
 * 排除（防占位被搜到）；仅视图级筛选时由 `withPlaceholderFollow` 包装后的谓词决定。
 */
export function isNodeVisible(query: string, node: Parameters<NodeVisibilityFilter>[0], extra?: NodeVisibilityFilter): boolean {
    return nodeMatchesQuery(query, node) && (extra?.(node) ?? true);
}

/** 占位/重试行沿 parentKey 上溯的步数护栏：占位正常只挂一层，异常父子环不应把过滤变成死循环 */
const MAX_PLACEHOLDER_HOPS = 12;

/**
 * 把宿主的视图级判定包成引擎可用的完整谓词：懒加载占位/重试行的可见性跟随父节点。
 *
 * 为什么必须由树容器统一处理，而不是让每个视图谓词自己判断：占位行（LOADING_KIND/ERROR_KIND）
 * 是懒加载水合层的内部产物，挂在所有未水合节点下、本身不是资产。若把它当普通节点交给宿主谓词，
 * 会被判不匹配而隐藏，el-tree-v2 的 doFilter 随即认为该节点的子项全被隐藏、把它的展开箭头
 * 强隐（树看着永远点不开）；若一律放行，不匹配父节点的子树又会顺带漏出来。正确规则是跟随父：
 * 父节点通过则占位通过（保住箭头），父不通过则占位照常隐藏。
 *
 * 无宿主谓词时返回 undefined（等价「不过滤」）。视图谓词保持纯业务语义，不感知伪节点。
 */
export function withPlaceholderFollow(
    extra: NodeVisibilityFilter | undefined,
    lookupNode: (key: string) => Parameters<NodeVisibilityFilter>[0] | undefined
): NodeVisibilityFilter | undefined {
    if (!extra) return undefined;
    const pass = (node: Parameters<NodeVisibilityFilter>[0], hops: number): boolean => {
        if (!isPseudoNode(node)) return extra(node);
        if (hops >= MAX_PLACEHOLDER_HOPS) return false;
        const parent = typeof node.parentKey === 'string' ? lookupNode(node.parentKey) : undefined;
        return !!parent && pass(parent, hops + 1);
    };
    return (node) => pass(node, 0);
}

/** 文本命中 + 视图级过滤的组合判定 */
function hitOf(query: string, extra?: NodeVisibilityFilter): (node: Parameters<NodeVisibilityFilter>[0]) => boolean {
    return (node) => isNodeVisible(query, node, extra);
}

/**
 * 收集「业务展开链上可见」且命中查询词的节点 key，按文档序（即界面自上而下的顺序）。
 *
 * 为何只沿展开集下钻（而不是数整棵已水合树）：引擎的 flattenTree 只包含「祖先都已在
 * expandedKeySet 里」的节点，而 doFilter 替命中节点强开的那份展开态活不过下一次 data 变化
 * （useTree  watch data 会 `setExpandedKeys(defaultExpandedKeys)` 把受控集刷回去）。
 * 把收起分支的命中也计进来，会得到一个数不上、也跳不到的虚高计数：
 * 实测「Enter 逐跳」走到这类命中时 `flattenTree.indexOf(node)` 返回 -1，
 * `scrollToItem(-1)` 不仅静默跳空，还会把列表 scrollTop 复位成 0（把用户看的位置也弄丢）。
 *
 * 未水合（收起即释放子树）的节点不在 data 里，同样算不到——这就是「只能搜已加载资源」的边界，
 * 靠计数而非 placeholder 文案说清楚。
 */
export function collectMatchKeys(
    query: string,
    nodes: TreeNode[],
    expandedKeys: Set<string>,
    extra?: NodeVisibilityFilter,
    acc: string[] = [],
): string[] {
    const hit = hitOf(query, extra);
    if (!query) return acc;
    for (const node of nodes) {
        if (isPseudoNode(node)) continue;
        if (hit(node)) {
            acc.push(node.key);
        }
        // 只有父节点在展开集里，它的子级才在 flattenTree 里（才看得到、才跳得到）
        if (node.children?.length && expandedKeys.has(node.key)) {
            collectMatchKeys(query, node.children, expandedKeys, extra, acc);
        }
    }
    return acc;
}

/**
 * 收集引擎在该查询词下真的会渲染的行 key（文档序），与 el-tree-v2 的 flattenTree 等价。
 *
 * 规则抄自 useFilter.doFilter + useTree 的 flattenTree，以及 VirtualTree.applyFilter 的受控展开复位：
 * - 无过滤：沿业务展开集收集展开链上每一行（含占位/错误行，它们本来就是界面上看得见的一行）；
 * - 有过滤：doFilter 对全树（含未展开子树）求值，自身与后代都无命中的节点进 hiddenKeys；命中节点的
 *   祖先即使自身不命中、且未展开，也仍在 flattenTree 里占一行（引擎展开集随后被业务 expandedKeys
 *   覆盖，未展开子树是否下钻仍看业务展开集）——因此先算全树 matched（自身命中或后代命中），
 *   再按文档序输出 matched 节点，已展开的继续下钻其 matched 子级。
 *
 * 为何业务层要自己再算一份行序：定位跳转需要「目标行是第几行」，而引擎的 scrollToItem
 * 在过滤态下对合法下标也会返回错位偏移（实测 32 行列表 idx=26 → scrollTop 0，
 * 同公式无过滤的 113 行列表 idx=69 → 1502 正确），偏移只能由持有行序与行高的一侧自己算。
 */
export function collectVisibleRowKeys(
    query: string,
    nodes: TreeNode[],
    expandedKeys: Set<string>,
    extra?: NodeVisibilityFilter,
    acc: string[] = [],
): string[] {
    // 完全无过滤时引擎渲染展开链上的每一行（含占位/错误行）
    if (!query && !extra) {
        const walkAll = (list: TreeNode[]) => {
            for (const node of list) {
                acc.push(node.key);
                if (node.children?.length && expandedKeys.has(node.key)) {
                    walkAll(node.children);
                }
            }
        };
        walkAll(nodes);
        return acc;
    }

    // 「有过滤」= 有查询词 **或** 有视图级判定：引擎两者都会隐藏行，行序必须同样两者都算，
    // 否则只选类型不搜字时 visibleRowKeys 会多算被隐藏的行，scrollToIndex 落到错行
    const hit = hitOf(query, extra);
    const matchedMemo = new Map<string, boolean>();
    // doFilter 的命中判定不依赖展开态：节点自身命中或任一后代命中即留在 flattenTree 中
    const matched = (node: TreeNode): boolean => {
        const cached = matchedMemo.get(node.key);
        if (cached !== undefined) {
            return cached;
        }
        const ok = hit(node) || !!node.children?.some(matched);
        matchedMemo.set(node.key, ok);
        return ok;
    };
    const walkMatched = (list: TreeNode[]) => {
        for (const node of list) {
            if (!matched(node)) {
                continue;
            }
            acc.push(node.key);
            if (node.children?.length && expandedKeys.has(node.key)) {
                walkMatched(node.children);
            }
        }
    };
    walkMatched(nodes);
    return acc;
}

/**
 * 下一个跳转位序（纯函数，供查找条 n/N 与循环跳转共用）。
 *
 * cursor 为 -1 表示「还没跳过，位置在第 1 个之前」：此时向前应绕到最后一个，
 * 而不是按 (cursor + delta) 的算式落在倒数第二个。total 为 0 时回 -1（无可跳转）。
 */
export function nextMatchIndex(cursor: number, total: number, delta: number): number {
    if (total <= 0) return -1;
    const from = cursor >= 0 ? Math.min(cursor, total - 1) : delta > 0 ? -1 : total;
    return (from + delta + total) % total;
}
