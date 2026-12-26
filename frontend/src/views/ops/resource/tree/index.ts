/**
 * 资源树 v2 核心统一出口：新增资产类型只需在各资源模块（ops 下各自 resource 模块）注册 Contributor。
 */
export {
    registerContributor,
    getContributor,
    getRootContributor,
    listContributors,
    resolveHasChildren,
    findChildByLocateCode,
    isNodeSelectable,
    toNodeMatcher,
    validateContributorResourceTypes,
    type NodeMatcher,
    type TreeContributor,
} from './registry';
export {
    encodeNodePath,
    encodeScopedNodeKey,
    decodeNodePath,
    appendNodePathKey,
    pathRootKind,
    pathEndsWith,
} from './nodePath';
export { childKeyScope, normalizeNodeData, resolveNodeHasChildren, warnDuplicateNodeKeys } from './nodeNormalize';
export {
    registerChildProvider,
    getChildProviders,
    hasChildProvider,
    providerHasChildren,
    listChildProviders,
    validateChildProviders,
    resetChildProvidersForTest,
    type ChildProvider,
    type ChildNodeData,
} from './childRegistry';
export { loadNodeChildren } from './childLoader';
export {
    createPagedChildrenKit,
    type PagedChildrenKinds,
    type PagedChildrenSpec,
    type PagedChildrenKit,
} from './pagedChildren';
export {
    registerCommand,
    registerMenu,
    registerNodeAction,
    resolveNodeMenu,
    resolveNodeActions,
    resetCommandsForTest,
    findTriggerCommand,
    runTreeCommand,
    validateMenuCommands,
    type TreeCommand,
    type MenuEntry,
    type NodeActionEntry,
    type CommandTrigger,
} from './commands';
export { treeEvents, DEFAULT_TREE_SCOPE } from './events';
export { TreeApiKey, TreeFilterQueryKey } from './context';
export {
    nodeMatchesQuery,
    nodeDisplayLabel,
    labelHitSegments,
    collectMatchKeys,
    collectVisibleRowKeys,
    nextMatchIndex,
    type LabelSegment,
    type NodeVisibilityFilter,
} from './filter';
export { useLazyTree } from './useLazyTree';
// 树外宿主（资源空态）声明 ref 类型时需要，实现侧的直接从模块引入
export { type NodeActionHost } from './useNodeActions';
export {
    LOADING_KIND,
    ERROR_KIND,
    TAG_NODE_KIND,
    type NodeKind,
    type TreeNode,
    type TreeNodeData,
    type TreeApi,
    type TreeCommandCtx,
    type LocateOutcome,
    type LocateAccess,
    type LocateChild,
    type LocateIdentity,
    type LocateResolver,
} from './types';
