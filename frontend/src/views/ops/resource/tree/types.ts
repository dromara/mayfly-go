/**
 * 资源树 v2 统一节点协议（核心对具体资产零知识）：
 * 新增资产类型 = 一个 Contributor 模块（tree/registry），核心不 import 任何具体资源。
 */

/** 节点类型标识（协议级，全局唯一字符串） */
export type NodeKind = string;

/** 树节点数据（贡献者产出，容器渲染/水合消费） */
export interface TreeNodeData {
    /** 稳定身份（kind + 业务 code，禁用时间戳/下标） */
    key: string;
    kind: NodeKind;
    /** 节点名称原文（资源名/路径等）；固定文案节点用 labelKey 显式声明翻译 */
    label: string;
    /**
     * 展示文本的 i18n key：菜单/占位等固定文案节点显式声明，行渲染与过滤统一经 `t(labelKey)` 翻译；
     * 缺省则 label 即最终文本（资源名通常带点如 schema.table，不在 label 上猜 key）
     */
    labelKey?: string;
    /**
     * 展示文本覆盖：缺省取 labelKey 译文，无 labelKey 则 label 原文（见 tree/filter.nodeDisplayLabel）。
     *
     * 仅当节点界面看到的文字与 label/labelKey 不同时才需声明：行渲染、搜索过滤、命中高亮、命中计数
     * 四条路径均取同一个值，贡献者自行渲染另一套文本而不声明本字段，就会让「看到的」与「能搜到的」分叉。
     */
    displayLabel?: string;
    icon?: { name: string; color?: string };
    /** 角标（key 数量、表大小等） */
    badge?: string | number;
    /** label 的 title 提示 */
    labelRemark?: string;
    disabled?: boolean;
    /**
     * 随节点透传给子级的数据载体（如 VO 字段、tagPath、库名）。
     * 写入整具名 VO 时需显式字段构造（禁止全量展开复制父参数）：interface / class 无隐式索引签名，
     * 不能直接赋给本类型；子级读取时用 `node.params as XxxNodeParams` 收窄回具体形状。
     */
    params?: Record<string, unknown>;
    /**
     * 节点路径（非标签业务节点的身份真源，自资源根起逐层 {kind, code}）。
     * 非空时节点 key 由 path 派生；标签分支内再叠加标签 codePath 作用域（见 tree/nodePath.encodeScopedNodeKey），
     * 使同一资源挂多个标签时各分支副本 key 唯一。标签骨架与内部占位节点为空/缺省（key 沿用 codePath / 占位规则）。
     */
    path?: LocateChild[];
    /** 内部维护（归一阶段写入）：资源节点 key 的标签分支作用域（标签 codePath）；贡献者不要填写 */
    keyScope?: string;
    /** 展开能力覆盖提示：显式给出时优先生效（如引用面板将库节点叶子化），否则由贡献者判定 */
    hasChildren?: boolean;
    /** 预构子树（如标签骨架，内存中即可构建的层级）；贡献者懒加载产出一般不填 */
    children?: TreeNodeData[];
}

/** 容器内节点（含水合状态）；params 由水合层兜底非空 */
export interface TreeNode extends TreeNodeData {
    params: Record<string, unknown>;
    /** 归一后的节点路径（标签/占位节点为空数组，不参与路径编码） */
    path: LocateChild[];
    /** 是否存在子节点（决定展开箭头） */
    hasChildren: boolean;
    /** 子节点是否已加载（懒加载水合标记） */
    loaded?: boolean;
    /** 折叠时是否释放子节点（等价旧 collapseRemoveChildren） */
    releaseOnCollapse?: boolean;
    children?: TreeNode[];
    /** 内部维护：父节点 key */
    parentKey?: string;
    /** 内部维护：水合序号（折叠释放/刷新时递增，迟到响应经此作废，防旧数据覆盖释放后的占位态） */
    loadSeq?: number;
}

/** 提供给命令/贡献者的树操作 API */
export interface TreeApi {
    /** 定位节点：按需展开祖先路径并滚动选中（未就绪时挂起待水合后自动完成） */
    locate(key: string): Promise<void>;
    /** 重新加载该节点子树（key 传空重载根） */
    refresh(key?: string): void;
    /** 程序化展开节点（含水合）：供节点渲染器在自身出现时自动展开并列子节点（如搜索框自动展开结果容器） */
    expandNode(key: string): Promise<void>;
    getNode(key: string): TreeNode | undefined;
    /**
     * 树结构版本号（每次增删/刷新递增）。
     *
     * 节点索引不是响应式的：在树外靠 getNode 回查的调用方必须把这个值读进自己的依赖，否则节点
     * 被刷新/摘除后仍会持有已游离的旧对象。响应式追踪发生在读取时，因此要求在 computed 体内读。
     */
    readonly version: number;
    /**
     * 增量追加子节点（分页「加载更多」）：不重建既有子树、不重拉前缀，虚拟列表滚动位置不受影响。
     * replaceKey 先摘除指定直接子节点（如旧的「加载更多」占位行）再追加，保证新节点始终落在尾部。
     */
    appendChildren(key: string, nodes: TreeNodeData[], options?: { replaceKey?: string }): void;
}

/**
 * 定位解析结果（三态显式化，避免「重试 / 放弃」靠控制流隐式表达）：
 * - resolved：命中节点 key；
 * - pending：依赖的层级尚未水合，可在水合完成后重试；
 * - missing：目标不存在 / 无权限访问，应放弃并清除挂起态
 */
export type LocateOutcome = { status: 'resolved'; key: string } | { status: 'pending' } | { status: 'missing' };

/** 定位解析器可用的树能力（由容器注入，解析器无需持有树实例） */
export interface LocateAccess {
    getNode(key: string): TreeNode | undefined;
    expandNode(key: string): Promise<void>;
    /** 根是否已加载完成：为 true 时仍缺失层级即可判定 missing，避免永久挂起重试 */
    rootLoaded: boolean;
}

/**
 * 节点路径段，同时也是外部定位段：kind=树节点类型，code=该层稳定业务码。
 * 声明了 locateCode 的 kind，其返回值必须与节点 path 末段的 code 一致（归一阶段 DEV 校验）。
 */
export interface LocateChild {
    kind: string;
    code: string;
}

/**
 * 外部跳转标识：先按标签路径定位到资源节点，再（可选）沿 path 逐段下钻。
 *
 * path 用于非 tag 资源的层级（如 redis 的库号：它不是标签树节点类型，
 * 无法出现在 codePath 里），每段按 `pathEndsWith(节点 path, 段)` 精确匹配节点路径末段。
 */
export interface LocateIdentity {
    codePath: string;
    /** 资源节点之下要逐段下钻的子层（自浅到深） */
    path?: LocateChild[];
}

/**
 * 「后端资源标识 → 树节点 key」解析器契约。
 * 由资产域实现、经 prop 注入容器：容器只负责展开/高亮，不认识任何具体协议（codePath 等），
 * 新增定位协议或新增资产类型均无需改动容器（开闭原则）
 */
export type LocateResolver = (identity: LocateIdentity, access: LocateAccess) => Promise<LocateOutcome>;

export interface TreeCommandCtx {
    node: TreeNode;
    tree: TreeApi;
}

/** 内置占位节点类型（懒加载水合层使用） */
export const LOADING_KIND = '__loading__';
export const ERROR_KIND = '__error__';

/** 标签骨架节点 kind（协议常量与占位 kind 同处，供 childRegistry/nodePath 无环引用） */
export const TAG_NODE_KIND = 'tag';
