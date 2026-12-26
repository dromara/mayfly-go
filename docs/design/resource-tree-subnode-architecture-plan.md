# 资源树子节点挂载与路径化协议实施方案

> 范围：把前端资源树「资源下挂子节点」从父贡献者硬编码升级为**可注册的 ChildProvider 聚合**、把节点身份升级为**路径化协议**；把后端 `TagSubtreeBuilder` 单槽升级为**多提供者聚合（TagNodeProvider）**并保持既有 `codePath` 逐字不变；迁移 db / machine 现有子树与其余 6 类资源的节点路径；补齐筛选、定位、引用、分页子层与启动守卫。
>
> 本文是实施蓝本：给出目标契约、接口草案、文件级改动清单、分阶段顺序、测试与验收口径。文件路径均以仓库根目录为基准。
>
> 方案原则：**零兼容过渡**——新协议落地时同批删除被取代的旧机制（父贡献者硬编码跨域子级、父链上溯筛选、单槽 `WithTagSubtreeBuilder`），不保留双轨与别名；确需保守降级的分支（fail-closed 丢弃非法节点）按「为什么这样才正确」注释。

---

## 0. 结论速览

| 项 | 决定 |
|---|---|
| 挂载扩展点 | 前端新增 `registerChildProvider`（按父 kind 聚合多个 provider，provider 文件由独立的非 eager glob 统一加载）；后端新增 `WithTagNodeProvider`（同一资源类型可挂多个 provider，声明期 key/order、按 `(order, key)` 升序聚合）；删除父贡献者里的跨域子级硬编码与单槽 `WithTagSubtreeBuilder` |
| 节点身份 | 非标签业务节点统一 `path: LocateChild[]`（复用既有唯一段类型 `{kind, code}`），`key = encodeNodePath(path)`；标签节点维持 `key = codePath`（`path = []`） |
| 权限层边界 | 后端 `t_tag_tree` 只投影授权对象型节点（资源根、授权凭证、授权对象型子资源，由各类型 provider 产出，层级不设固定上限）；运行期节点（物理库/schema/表/脚本版本等，除非显式登记为授权对象型子资源）只存在于前端树，永不进 codePath |
| 既有 codePath | db `实例 → 凭证 → 库`、machine `机器 → 凭证` 的 `codePath` 输出逐字不变，由 golden 对照测试锁定 |
| 类型筛选 | `createTypeFilter(rootKind)` 改按 `node.path[0].kind` 判定；删除 `MAX_ANCESTOR_DEPTH = 12` 的 parentKey 上溯 |
| 定位 | `LocateIdentity.path` 与 `node.path` 同构：按最后一段 `{kind, code}` 精确匹配子节点；`code` 语义 = 该层稳定业务码（若 kind 声明 `locateCode` 则必须与其返回值一致）；`codePath` 段仍走 `locateCode`（容忍省略层，如 db 的凭证段） |
| 选择器 | `ResourceSelect` 接入同一 `loadNodeChildren` / `nodeNormalize`（含 `props.load` 归一与 provider 判叶）：provider 子节点自动可见，按贡献者 `selectable` 或调用方 `:selectable` / `:leaf-kinds` / `transformNode` 控制粒度；`TagTreeCheck`/`ScopeTreeSelect` 读后端标签树，行为不变 |
| 引用 | `ResourceRefLeafDef.rootResourceType: number` → `rootResourceTypes: number[]`；`refLeafRootTypes()` 取并集升序 |
| 分页/搜索子层 | 从 db 表菜单的「搜索框节点 + 结果容器 + 加载更多伪节点」抽取通用工厂 `tree/pagedChildren.ts`；db 表菜单迁移复用，后续脚本/文件等高基数子层直接复用 |
| 既有模块迁移 | db 库配置改由 provider 产出并用 `fetchAllPages` 取全（修复 100 条截断）；machine 凭证由核心内置节点构建（`BuildCertNodeDescriptors`）产出；db/machine 显式字段化 params 去全量 spread；其余 6 类资源根/子节点补齐 `path` |
| 不做 | 运行期用户自定义节点/插件挂载点（只做代码声明的 provider）；多标签挂载同一资源的跨分支 key 区分（存量 el-tree-v2 nodeMap 边界，见 §2.3 I1）；不改 `t_tag_tree` 表结构、`TagType` 枚举与 `SaveResourceTag` 语义 |
| 数据迁移 | 无（存储结构不变，`t_tag_tree` 写入内容保持原样）；回滚只需回退代码 |

---

## 1. 现状取证

### 1.1 当前两棵树与接线

**后端：标签 / 权限路径树**

- `t_tag_tree` + `codePath` 协议：`tagA/tagB/2|instCode/5|certName/22|dbCode/`（`server/internal/tag/domain/entity/tag_tree.go` 的 `TagTree` / `TagType` / `CodePath`）。
- `code_path` 列 `size:700`、索引 `length:255`（同文件字段定义）。
- 资源保存时 `syncTags()` 调 `TagSubtreeBuilder.BuildChildren()` 生成子标签树，再经 `SaveResourceTag` 做**整树 diff**（`server/internal/resource/application/resource_support.go`、`server/internal/tag/application/tag_tree.go`）。
- `TagSubtreeBuilder` 是单槽（`typeRuntime.subtreeBuilder lazy[TagSubtreeBuilder]`，`WithTagSubtreeBuilder` 后注册覆盖前）；签名把 `certs` 钉死进所有 builder（`server/internal/resource/application/registry.go`、`registry_types.go`）。
- db 的 builder 为「实例 → 凭证 → 库」（`server/internal/db/application/resource_type.go` 的 `dbTagSubtreeBuilder`）；machine 为「机器 → 凭证」（`server/internal/machine/application/resource_type.go`）；其余类型在 `syncTags` 回落 `BuildCertTags(certs)`。

**前端：运行时资源树**

- 核心对具体资产零知识：`TreeNodeData`/`TreeContributor`/命令菜单注册表（`frontend/src/views/ops/resource/tree/{types,registry,commands}.ts`）、懒加载水合层 `useLazyTree.ts`、通用 `TreeContainer.vue`、可注入定位 `op/locateResource.ts`、引用叶子 `refLeaves.ts`、启动自检 `selfCheck.ts`。
- 标签骨架 `tagResources.ts` 把标签树拍平，展开标签时并行调各类型根贡献者的 `loadRoots` 平铺；再往下统一走 `getContributor(node.kind)?.loadChildren(node)`（`TreeContainer.vue` 的 `useLazyTree` 接线处）。
- db 链路：`db-inst`（`DbInstKind`）的 `loadChildren` 拿 `tagPath` 调分页接口 `/dbs` 产出 `db-dbs` 节点，再向下是物理库 `db` → schema → 菜单/表/SQL/对象（`frontend/src/views/ops/db/resource/contributors.ts`）。

### 1.2 缺口清单（现状 → 目标）

| 编号 | 缺口 | 证据 | 目标态 |
|---|---|---|---|
| G1 | 挂载关系无独立扩展点，子节点形态写死在父贡献者 `loadChildren`；后端单槽 `TagSubtreeBuilder` | `db/resource/contributors.ts` 的 `DbInstKind.loadChildren`；`resource/application/registry.go` 的 `subtreeBuilder lazy[TagSubtreeBuilder]` | 前端 `ChildProvider` 注册表 + 后端 `TagNodeProvider` 聚合；父模块零改动即可挂新子域节点 |
| G2 | 前后端两棵树层级不对齐（后端有凭证层/无物理库，前端反之），三处表达同一关系 | `op/locateResource.ts` 注释「codePath 段数可能多于树层级…未命中的段跳过」；`db/api/db.go` 的 `Dbs` 按 `TypePaths` 查 tag 再取库配置 | 路径化节点身份 + 后端 provider 权限投影（前端零权限知识）；codePath 只是权限投影，经单点适配 |
| G3 | `params` 弱类型 + 全量 `...params` 继承造成字段耦合、别名重复（`code/dbCode/instCode/instanceCode`），`locateCode` 需专门防父字段污染 | `tree/types.ts` 的 `params?: Record<string, unknown>`；`db/resource/helpers.ts` 两个收窄器；`tree/registry.ts` 的 `locateCode` 注释 | provider 产出 `path` 为身份真源；db/machine 显式字段化 params；禁止新增全量 spread |
| G4 | 无统一节点路径：key 各模块手拼，定位分 `codePath` 与 `LocateIdentity.path` 双轨；筛选靠 parentKey 上溯且有 12 层上限 | `db/resource/helpers.ts` 的 `buildDbResourceNodeKey/buildDbNodeKey/tableResultsKey`；`tagResources.ts` 的 `MAX_ANCESTOR_DEPTH = 12` | `nodePath.ts` 统一编码；`createTypeFilter` 走 `path`；`LocateIdentity.path` 按最后一段匹配 `node.path` |
| G5 | 跨域挂载的引用缺多根加载路径 | `refLeaves.ts` 的 `rootResourceType: number` 单值 | `rootResourceTypes: number[]` |
| G6 | 高基数子层的搜索/分页模式为 db 手搓，其他层级会重造 | `db/resource/contributors.ts` 的表搜索框/结果容器/加载更多三伪节点；`NodeDbTableSearch.vue`；`commands.ts` 的 loadMore 命令 | 抽取 `tree/pagedChildren.ts` 通用工厂，db 迁移复用 |
| G7 | db 库配置取数不翻页，超 100 条静默截断 | `db/resource/contributors.ts` 直接 `dbApi.dbs.request({tagPath})`；`server/pkg/model/page.go` 默认 `DefaultPageSize = 100` | provider 用 `fetchAllPages`（pageSize 200）取全 |
| G8 | 后端 tag 侧无层级/长度保护：codePath 超 700 / 层级变深只能在 DB 落库时才报错或截断 | `tag_tree.go` 的 `CodePath size:700` | 标签投影层在保存前 fail-fast（类型/编码非空、深度上限、codePath 估算长度 ≤ 700） |

---

## 2. 目标架构与不变量

### 2.1 三层模型

```
┌────────────── 实体层（不变）──────────────┐
│ 各模块自有表（t_resource / t_db / t_db_instance / t_machine …） │
└──────────────────────────────────────────┘
                     ↓ 投影
┌────────────── 节点协议层（前端树 + 后端投影）──────────────┐
│ 节点类型 kind = Contributor（行为：加载/渲染/菜单/选择/定位）        │
│ 挂载关系    = ChildProvider①│Provider②│…（按 order 聚合到父 kind）  │
│ 节点身份    = path: LocateChild[] → key = encodeNodePath(path)       │
│ 节点分层    = 权限节点(概念) / 运行期节点 / 伪节点 / 标签节点        │
└──────────────────────────────────────────────────────────┘
                     ↓ 仅后端 provider 产出的权限节点投影（前端零感知）
┌────────────── 权限投影层（不变）──────────────┐
│ t_tag_tree + codePath（资源子树不限层，前缀继承授权） + access 策略     │
└──────────────────────────────────────────┘
```

### 2.2 节点分类

| 分类 | 定义 | 例 | 是否进后端 tag 树 | key 来源 |
|---|---|---|---|---|
| 标签节点 | 标签骨架（`TAG_NODE_KIND`） | 标签路径节点 | 是（标签本身） | `codePath`（不变，`path = []`） |
| 权限节点（概念分类） | 资源对象 / 授权凭证 / 授权对象型子资源 | db 实例、物理凭证、db 库配置（TagType 22） | 是（由后端 provider + 投影守卫决定，前端零权限知识） | `encodeNodePath(path)` |
| 运行期节点 | 仅前端视图发现的层级 | 物理库、schema、表/SQL、对象、redis db、脚本、版本 | 否 | `encodeNodePath(path)` |
| 业务伪节点 | 搜索框 / 结果容器 / 加载更多 / 空提示 | `db-table-search` 等 | 否 | `encodeNodePath(path)`（综合段码 `search`/`results`/`more`/`empty`） |
| 内部占位节点 | 加载中 / 错误重试行 | `__loading__` / `__error__` | 否 | 沿用 `${parentKey}__loading` / `${parentKey}__error`（`path = []`，不进路径编码） |

> 说明：`permissionNode` 不是前端协议字段——前端对「是否进 tag 树」零知识，权威判定在后端 provider + 投影守卫；概念分类仅用于文档与评审。

### 2.3 不变量（实施与测试必须锁定）

- **I1 路径唯一（限定在同一标签分支内）**：每个非标签业务节点携带 `path`（段 `{kind, code}` 自资源根起）；`key = encodeNodePath(path)` 在同一标签分支内唯一、跨刷新稳定；`path[0]` 是资源根段；`path` 末段 `code` 等于该 kind `locateCode` 返回值（若声明）。标签节点 `path=[]` 且 `key=codePath`；内部占位 `path=[]`。
  - 边界：同一资源挂多个标签时，各分支行共享同一 `path/key`（`el-tree-v2` 的 `nodeMap` 以 key 为键，会合并展开/定位状态）——这是现有实现的存量边界，本方案不改（外部 key helper 如 `buildDbNodeKey` 不带标签路径，改分支级 key 需同步改标签/库记录 API 与全部回填点，另立项；见 §9 不做）。
- **I2 单源聚合**：父节点子级 = 贡献者固有 `loadChildren`（native） ∪ 所有 `ChildProvider`（按 `order` 升序、`id` 字典序决胜，确定性不依赖异步加载顺序）；全部经 `nodeNormalize` 统一补 `parentKey/path`、派生 key、判定 `hasChildren`；主树 `useLazyTree` 与选择器 `ResourceSelect` 共用同一套归一与聚合。
- **I3 provider 幂等与确定性**：以 `id` upsert（HMR 重放不累加）；`id/parentKinds/order/childKinds/loadChildren` 必填，同父多 provider 必须 `order` 唯一（自检报错）；子级合并顺序按 `(order, id)`。
- **I4 失败隔离**：单个 provider 失败不拖垮同父其他 provider 与整树；失败输出一条 `ERROR_KIND` 重试行（`params.retryTarget = 父 key`），DEV 控制台指明 provider id。
- **I5 权限层窄而灵活**：仅后端各类型 provider 产出的节点进入标签投影；资源子树不设固定层级上限（`TreeNodeDescriptor.Children` 递归任意层，授权按 `codePath` 前缀继承：祖先覆盖后代）；节点 Type 必须为 manifest 已登记资源类型、Code/Name 长度与字符集受限（见 §4.2），同一节点不得复用或成环（递归安全上限 256 层只防异常深链），组装前按最长父标签路径估算 codePath ≤ 700 字符（真实深度由列宽自然约束），否则保存期业务报错 fail-closed。
- **I6 既有 codePath 逐字不变**：db 与 machine 的标签子树在迁移前后输出集合完全一致（golden 对照测试）；`SaveResourceTag` 整树 diff 不产生任何节点增删。
- **I7 查找四源一致**：引擎谓词、命中计数 `matchedKeys`、行序 `visibleRowKeys`、高亮片段继续共用 `filter.ts` 同一组合判定；新 provider 子级经 `normalize` 后自动纳入。

---

## 3. 前端实施设计

### 3.1 新增 / 修改文件总表

**新增**

| 文件 | 职责 |
|---|---|
| `frontend/src/views/ops/resource/tree/nodePath.ts` | `encodeNodePath` / `appendNodePathKey` / `decodeNodePath` / `pathRootKind` / `pathEndsWith` 纯函数（唯一编码真源） |
| `frontend/src/views/ops/resource/tree/nodeNormalize.ts` | 节点归一纯函数：`normalizeNodeData`（path 前缀校验、key 由 path 派生、`params` 兜底、`locateCode` 一致性校验）、`resolveNodeHasChildren`（显式声明 ∨ 贡献者 ∨ provider）；`useLazyTree` 与 `ResourceSelect` 共用，保证主树与选择器的 key/hasChildren 同源 |
| `frontend/src/views/ops/resource/tree/childRegistry.ts` | `ChildProvider` 契约（含必填 `order`、`childKinds`）、`registerChildProvider`（按 id upsert + 必填校验）、`getChildProviders`（`(order, id)` 稳定排序）、`hasChildProvider`、`providerHasChildren`、`validateChildProviders`、`resetChildProvidersForTest` |
| `frontend/src/views/ops/resource/tree/childLoader.ts` | `loadNodeChildren`：native + provider 并发聚合、顺序合并、失败隔离、provider 结果 `path` 校验与 key 派生 |
| `frontend/src/views/ops/resource/tree/pagedChildren.ts` | 高基数子层通用工厂：搜索框/结果容器/加载更多/空提示伪节点构建 + `loadResults` + `loadMore` 命令 handler |
| `frontend/src/views/ops/resource/tree/__tests__/nodePath.test.ts` | 编码/转义/往返/前缀/稳定性 |
| `frontend/src/views/ops/resource/tree/__tests__/childRegistry.test.ts` | 注册/覆盖/排序/自检/HMR/reset |
| `frontend/src/views/ops/resource/tree/__tests__/childLoader.test.ts` | 聚合顺序、失败隔离、path 校验、key 派生、hasChildren 联动 |
| `frontend/src/views/ops/resource/tree/__tests__/pagedChildren.test.ts` | 阈值切换、分页、续载 append/replaceKey、空提示 |

**修改（核心）**

| 文件 | 改动 |
|---|---|
| `tree/types.ts` | `TreeNodeData` 增加 `path?: LocateChild[]`；`TreeNode` 增加 `path: LocateChild[]`（标签/占位节点为 `[]`）；`LocateChild` 注释更新为「节点路径段也是外部定位段，`code` = 该层稳定业务码，声明 `locateCode` 的 kind 必须与其返回值一致」；`TAG_NODE_KIND = 'tag'` 常量从 `tagResources.ts` 移入本文件（协议常量与 LOADING/ERROR_KIND 同处，供 `childRegistry`/`nodePath` 无环引用；`tagResources.ts` 更新引用，不留重新导出别名）；`LocateChild` 保持唯一定义 |
| `tree/registry.ts` | 不新增权限层字段（前端对后端标签投影零知识）；`resolveHasChildren` 保留纯贡献者判定，provider 联动收口在 `nodeNormalize.resolveNodeHasChildren` |
| `tree/useLazyTree.ts` | `normalize(d, parentKey, parentPath)` 委托 `normalizeNodeData`；`setRoot/hydrate/appendChildren/预构子树递归` 全部正确传递 `parentPath`（`appendChildren` 补齐父 path）；加载/错误占位节点 `path: []` |
| `tree/TreeContainer.vue` | 仅把 `loadChildren` 接线换成 `loadNodeChildren`（不新增业务逻辑，保持文件 ≤ 600 非空行）；其余定位/过滤/菜单/键盘逻辑零改动 |
| `op/ResourceSelect.vue` | `loadNode` 改走 `loadNodeChildren`（`props.load` 自定义加载保留最高优先级，但其返回同样过归一）；加载结果经 `normalizeNodeData` 派生 path key/params；`isLeafNode` 改为 `!resolveNodeHasChildren(...)`（显式/贡献者 ∨ provider）；`leafKinds` / `selectable` / `transformNode` 语义不变 |
| `resourceModules.ts` | 新增**独立的非 eager provider 入口 glob**（`../**/resource/childProviders.ts`）与 `ensureChildProvidersLoaded()`；在 `ensureResourceModulesLoaded(types?)` 的每个分支内都先/后确保 provider 已加载，使工作区树、AI 引用、`ResourceSelect`、`useResourceTypes` 任意入口都不可能缺 provider；`ensureAllResourceModules` 在两者完成后跑自检；`resetResourceModulesForTest` 同时清 provider 加载缓存（独立入口 `resourceBootstrap.ts` 经 `ensureAllResourceModules` 自动覆盖 provider 入口，无需改动） |
| `tree/filter.ts` | `NodeVisibilityFilter` 入参结构增加 `path?: LocateChild[]`（从 `tree/types` 引入，调用方无需 downcast）；其余谓词/计数/行序函数不动 |
| `tree/index.ts` | 转出 `nodePath` / `nodeNormalize` / `childRegistry` / `childLoader` / `pagedChildren` 公共面（外部只能经 barrel 导入） |
| `op/locateResource.ts` | `resolveLocateIdentity` 的 `identity.path` 段改为按子节点 `path` 最后一段 `{kind, code}` 精确匹配；`resolveCodePathLocate` 保持 `locateCode` 匹配（容忍省略层）；同步注释与 `contracts.ts` 的 `ResourceTarget.path` 注释 |
| `tagResources.ts` | `createTypeFilter(rootKind)` 改为：标签节点看 `params.resourceTypes`；其余节点看 `node.path[0]?.kind === rootKind`；**删除** `MAX_ANCESTOR_DEPTH` 与 parentKey 上溯；调用方 `op/ResourceOp.vue` 同步去掉 `lookupNode` 实参 |
| `refLeaves.ts` | `ResourceRefLeafDef.rootResourceType` → `rootResourceTypes: number[]`（非空数组）；`refLeafRootTypes()` 取并集升序；`validateRefLeaves` 逐项校验；调用方（machine/db）与测试同步 |
| `selfCheck.ts` | 新增自检项：`child-providers`（`validateChildProviders`）；`ref-leaves` 沿用新字段；自检清单顺序更新 |
| `tree/__tests__/TreeContainer.test.ts` 等既有树测试 | 适配 `path` 规则与 provider 聚合；新增「不改父贡献者即可挂 provider」用例；setup 加 `resetChildProvidersForTest()` |
| `op/__tests__/ResourceSelect.test.ts` | 新增 provider 子节点经选择器可见/可选、`isLeafNode` 识别 provider 子级、外部 nodeKey（path 编码）回填命中、`leafKinds`/`selectable`/`transformNode` 优先级不回归；`resourceModules` mock 仍只需 `ensureResourceModulesLoaded`（provider 加载内聚在其中） |

**守卫同步**

- `frontend/src/views/ops/resource/__tests__/baseLayerContracts.test.ts`：`deepBaseImport` 黑名单加入 `nodePath|nodeNormalize|childRegistry|childLoader|pagedChildren`（强制外部只走 barrel）；`LocateChild` 单一定义断言保持通过（段类型仍是 `tree/types.ts` 的 `interface LocateChild`）；增加「`ensureResourceModulesLoaded` 加载 provider 入口」静态断言（或由 `resourceModules.test.ts` 行为用例锁定）。
- `frontend/src/views/ops/resource/__tests__/treeSubnodeContracts.test.ts`（新增）：扫描 `registerChildProvider` 调用点与 `*/resource/childProviders.ts` 不得出现 `...node.params` / `...params,` 全量 spread；断言 `validateAllResourceRegistrations()` 返回空；断言 provider 调用点声明的 `parentKinds`/`childKinds` 均为合法 kind 字面量/常量（非临时拼接）。

### 3.2 路径化节点身份（`tree/nodePath.ts`）

**段类型**：直接复用 `LocateChild`（`{ kind: string; code: string }`，`tree/types.ts` 唯一定义），不引入同形第二类型；`LocateIdentity.path` 与节点 `path` 同构。

**编码规则**（唯一真源）：

```ts
// 段内：`${kind}:${encodeURIComponent(code)}`；段间：`/`
export function encodeNodePath(path: readonly LocateChild[]): string;
export function decodeNodePath(key: string): LocateChild[];
export function appendNodePathKey(parentKey: string, seg: LocateChild): string;
export function pathRootKind(path: readonly LocateChild[]): string | undefined; // path[0]?.kind
export function pathEndsWith(path: readonly LocateChild[], seg: LocateChild): boolean;
```

- `code` 内的 `/`、`:`、`%` 经 `encodeURIComponent` 转义，解码可逆；`kind` 受 `NodeKind` 约束（非空、kebab-case，不含 `/` 与 `:`；`selfCheck` 增加 contributor kind 字符集校验）。
- **段码语义（单源）**：`path` 末段 `code` 是该层的稳定业务码，而不是内部随机 key；若该 kind 贡献者声明了 `locateCode`，则必须满足 `locateCode(node) === path[path.length-1].code`（`normalizeNodeData` 在 DEV 校验并告警）。现有外部 path 生产者（redis 库号、mongo 库名、es 索引名）直接沿用该值，语义不破。
- 标签节点 `path = []`、`key = codePath`（不参与 `encodeNodePath`）；内部占位节点（`${key}__loading` / `${key}__error`）`path = []` 且不参与 `decodeNodePath`。`appendNodePathKey` 仅用于非标签业务节点（避免与以 `/` 结尾的标签 codePath 拼出双斜杠）。
- 约定路径构成：资源根节点 `path = [{ kind: 根 kind, code: 资源 code }]`；子节点 `path = 父 path + [{ kind: 子 kind, code: 子稳定业务码 }]`。业务伪节点（搜索/结果/更多/空提示）用稳定综合码（`search` / `results` / `more` / `empty`）。

**派生规则**（`nodeNormalize`，`useLazyTree` 与 `ResourceSelect` 共用）：

1. `d.path` 非空 ⇒ `key = encodeNodePath(d.path)`（`d.key` 若不一致忽略并在 DEV `console.warn`，保证单源）。
2. `d.path` 为空/缺省 ⇒ 沿用 `d.key`（仅允许标签骨架与内部占位；Phase 结束后的守卫对非标签业务节点缺 `path` 给 DEV 告警）。
3. `parentPath` 非空且 `d.path` 非空 ⇒ DEV 断言 `d.path` 前缀等于 `parentPath` 且长度 = 父长度 + 1（防止子节点挂错层级或复制父段），不一致 `console.warn` 并保留数据（provider 结果在 `childLoader` 已有生产侧 fail-closed 拦截）。
4. 单个父节点的归一结果若出现重复 `key`，DEV `console.warn` 报出重复 key 与 kind（定位/选中冲突早暴露）。

**key 迁移影响点（必须同步）**：见 §5.4。

### 3.3 子节点挂载注册表（`childRegistry.ts`）

```ts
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
  /** 可选：按节点动态收窄「是否有子级」（缺省=true，即该父 kind 下存在此 provider 即可能有子级） */
  hasChildren?: (node: TreeNode) => boolean;
  /** 返回子节点（必须带 path；key 由 childLoader 统一派生，不接受调用方自拼 key） */
  loadChildren: (node: TreeNode) => Promise<ChildNodeData[]>;
}

export function registerChildProvider(provider: ChildProvider): void;
export function getChildProviders(parentKind: NodeKind): ChildProvider[]; // 按 (order, id 字典序) 稳定排序
export function hasChildProvider(parentKind: NodeKind): boolean;
export function providerHasChildren(parentKind: NodeKind, node: TreeNode): boolean;
export function validateChildProviders(): string[];
export function resetChildProvidersForTest(): void;
```

- 注册期必填校验（抛错 fail-fast）：`id` 非空、`parentKinds` 非空且不含伪节点、`order` 为正整数、`childKinds` 非空且不含伪节点、`loadChildren` 为函数。
- 排序键 `(order, id)` 不依赖模块异步加载次序（`Promise.all` 完成顺序不稳定）；`id` 字典序仅作兜底，自检会把同父重复 `order` 报为错误。
- `validateChildProviders()` 检查（DEV 启动期经 `selfCheck` 调用，返回问题列表）：
  1. 每个 `parentKind` 存在已注册 contributor，且不是 `TAG_NODE_KIND`（标签节点子级由 `loadRoots` 产出，不走 provider）；
  2. 每个 `childKinds` 项存在已注册 contributor，且非伪节点；
  3. 同父存在 ≥ 2 个 provider 时 `order` 必须互不相同；
  4. 同父 provider `id` 不重复（upsert 已保证，留作回归断言）；
  5. `order` 必须为正整数。

### 3.4 聚合加载（`childLoader.ts`）与容器接线

```ts
export async function loadNodeChildren(node: TreeNode): Promise<TreeNodeData[]>;
```

流程：

1. **并发取源**：`native = contributor?.loadChildren?.(node)`；仅当 `node.path.length > 0`（非标签、非内部占位的业务节点）时再加入所有 `getChildProviders(node.kind).map(p => p.loadChildren(node))`（无 path 的父节点调 provider 会生成无法校验的错层路径，统一跳过并 DEV 告警）；所有源 `Promise.allSettled`。
2. **顺序合并**：先 native 子节点，再按 `(order, id)` 排序依次拼接（与异步完成顺序无关）。
3. **失败隔离**：任一源 rejected ⇒ `console.error('[tree] child source failed:', node.key, sourceId, err)`（`sourceId` 为 `'native'` 或 provider.id）；最终拼接完成后若存在失败源，末尾追加**一条**统一重试行（`path = []`；多条失败也只追加一条，点击重试刷新父节点重新触发全部源）：

   ```ts
   { key: `${node.key}__error`, kind: ERROR_KIND, label: 'common.retry', hasChildren: false, path: [], params: { retryTarget: node.key } }
   ```
4. **provider 结果校验与派生**（fail-closed）：缺 `path` / `path` 为空 / `path` 长度 ≠ 父 `path` 长度 + 1 / 前缀不等于父 `path` / 末段 `kind` ≠ 节点 `kind` ⇒ 该节点不返回并 `console.error`；`node.kind` 不在 provider 声明的 `childKinds` 中 ⇒ DEV `console.warn`（静态自检已提前拦）。
5. **key 派生**：`key = encodeNodePath(child.path)`；`params` 原样保留。

**provider 入口加载（跨域挂载的关键）**：

- 约定新文件 `views/ops/**/resource/childProviders.ts`（侧效应注册本域子节点 kind 的 contributor 与 `registerChildProvider`）；`resourceModules.ts` 用独立非 eager glob `../**/resource/childProviders.ts` 收集并导出 `ensureChildProvidersLoaded()`，在 `ensureResourceModulesLoaded(types?)` 两个分支都 await 它。
- 为什么必须独立于资源类型模块：资源模块按 manifest `Module` 加载，`ResourceSelect(机器)` 只预热机器模块；若「脚本配置」provider 放在 `script/resource/index.ts`，选择机器时脚本 chunk 不会加载 → provider 静默缺失。独立 glob + 入口内统一 ensure 保证任何入口都拿到全部 provider，新增 provider 无需改父模块/引导层（开闭原则）。
- 约束：`childProviders.ts` 可注册自己的子节点 contributor/provider，但不得再默认导出 `ResourceConfig`（避免注册主体类型）；引用父域 kind 常量时直引纯常量文件（如 `machineNodeModel.ts`/`helpers.ts`），不 import 父域 `resource/index.ts`（避免拖入父模块副作用与循环依赖）。
- 测试夹具可直接 import 对应 `childProviders.ts`（或调 `ensureChildProvidersLoaded()`），setup 调 `resetChildProvidersForTest()` 防跨用例泄漏。

`TreeContainer.vue` 接线：`useLazyTree({ loadChildren: async (node) => decorate(await loadNodeChildren(node)), loadRoot: ... })`；`decorate`（引用面板 `transformNode`）继续套在聚合结果外层，语义不变。

**选择器同源接线（`op/ResourceSelect.vue`，必改，否则选择器与主树分裂）**：

- 现状取证：`loadNode` 只调 `getContributor(node.data.kind)?.loadChildren?.(node.data)`（不经 provider 聚合、不归一），`isLeafNode` 只查 `resolveHasChildren(contributor, node)`；`ResourceSelect` 又不走 `useLazyTree.normalize`，因此存在两个后果：① db 库配置迁为 `db.dbs` provider 后，`DbSelectTree` 将看不到库配置层、整条「实例 → 库配置 → 物理库 → schema」懒加载断链；后续任何 provider 子配置（机器脚本/文件配置）在 `MachineSelectTree` 等选择器里也不会出现。② 选择器节点 key 未按 path 派生，会与 `buildDbNodeKey` 等外部重建 key 对不上，回填/选中失配。
- 改造：`loadNode` 统一走 `loadNodeChildren`（`props.load` 保留最高优先级，返回结果与聚合结果都过 `normalizeNodeData`）；`isLeafNode` 用 `resolveNodeHasChildren`；`leafKinds` / `selectable` / `transformNode` / `change` 守卫语义保持。改造后选择器与主树共用同一套聚合、key、hasChildren 逻辑，provider 子节点自动可见、可按粒度选择。
- `nodeNormalize` 需同步改掉 `useLazyTree` 里的私有 `normalize`：`normalize` 只保留「占位/预构子树/releaseOnCollapse」等水合层责任，节点身份（path/key/params/locateCode 校验）与 `hasChildren` 判定统一调 `nodeNormalize`。

`useLazyTree` 的 `hasChildren` 判定（`normalize` 内，仅当 `d.hasChildren === undefined`）：

```ts
node.hasChildren =
  resolveNodeHasChildren(node); // 显式 d.hasChildren 优先；否则贡献者判定 ∨ providerHasChildren
```

显式 `hasChildren: false`（如引用面板叶子化）继续优先；该判定也供 `ResourceSelect` 的 `isLeafNode` 使用（`leafKinds` 优先级在其外层保持）。

### 3.5 类型筛选、定位、选择与引用

**类型筛选**（`tagResources.ts`）：

```ts
export function createTypeFilter(rootKind: string): NodeVisibilityFilter {
  return (node) => {
    const params = node.params;
    if (isRecord(params) && Array.isArray(params.resourceTypes)) {
      return params.resourceTypes.some((type) => getRootContributor(type)?.kind === rootKind);
    }
    const path = node.path;
    return Array.isArray(path) && path.length > 0 && path[0]?.kind === rootKind;
  };
}
```

- 删除 `MAX_ANCESTOR_DEPTH` 与 `lookupNode` 入参；`ResourceOp.vue` 改为 `createTypeFilter(kind)`；`tagResources.test.ts` 与 `TreeTypeFilter` 相关断言同步更新（覆盖「第 13 层子节点仍随根类型可见」）。
- 占位行可见性仍由容器 `withPlaceholderFollow` 统一跟随父节点，不经本工厂。

**定位**（`op/locateResource.ts`）：

- `resolveCodePathLocate`：不变（按 `codePath` 资源段的 `type → getRootContributor(type)?.kind` 收窄首段，后续段按 `locateCode` 匹配，容忍省略层如 db 凭证）。
- `resolveLocateIdentity`：`identity.path` 每段按 `pathEndsWith(child.path, seg)` 精确匹配（取代 `findChildByLocateCode`），未命中 DEV 告警并返回 `missing`；语义：**节点路径段必须与树层级一一对应**。
- 段码口径：`LocateIdentity.path` 与 `node.path` 共用 `LocateChild`；外部生产者（`ResourceTarget.path`：redis 库号 / mongo 库名 / es 索引名）传入的值就是节点 `path` 末段 `code`（同时也是该 kind `locateCode` 返回值，由 `normalizeNodeData` DEV 校验锁定）。`contracts.ts`、`types.ts` 中「按 locateCode 命中」的旧描述同步改为按 `path` 末段匹配。
- `resolveCodePathLocate` 的 `warnUnmatchedSection` 保留（诊断新权限 kind 漏 `locateCode`）。

**选择器契约（`ResourceSelect` 族 + 标签树选择器边界）**：

- `ResourceSelect` 族（`MachineSelectTree`、`DbSelectTree`、redis 流程表单等）：
  - 粒度判定：调用方 `:selectable`（kind[] 或谓词）优先，缺省用贡献者 `selectable` 声明（`isNodeSelectable` 不变）；`:leaf-kinds` 截断下钻；`transformNode` 动态改叶（如 `DbSelectTree` 对无 schema 方言把 `DbKind` 标叶）；仅命中 `selectable` 的节点外抛 `change`，载荷为含 `path` 与显式 `params` 的节点。
  - 现有可选目标不变：机器凭证（`MachineAuthCertKind` 声明 `selectable: true`）、物理库/ Schema（`DbKind` / `DbSchemaKind` 声明 `selectable: true`，`DbSelectTree` 用 `leafKinds` 控制同步/迁移选到库或 schema）、redis 库等。
  - 选「库配置」节点本身（`DbDbsKind`）：当前未声明 `selectable`；若业务需要选它，在其贡献者补 `selectable: true`，或调用方传 `:selectable="[DbDbsKind]"` + `:leaf-kinds="[DbDbsKind]"` 即可，加载/编码无须改动。
  - 新 provider 子配置：贡献者声明 `selectable`（或调用方 `:selectable` 指定其 kind）即可被选择器选到，无需新包装组件；包装组件仅在需要把 `params` 映射为业务表单字段时编写（沿用 `MachineSelectTree`/`DbSelectTree` 模式）。
  - 外部回填：`modelValue` 必须是节点 key（= `encodeNodePath(node.path)`），由模块 key helper / `encodeNodePath` 构造；不得再手拼旧格式字符串（见 §5.4）。
- 标签树选择器（`TagTreeCheck` / `ScopeTreeSelect`）：数据源是后端 `/tag-trees`（`codePath`），不是前端资源树。
  - 现有节点完全不受方案影响（后端 codePath 逐字不变）：`ScopeTreeSelect` 对机器类型已用 `<Machine>/<AuthCert>` 联合树（`scopeTreeType`），可选到机器或凭证节点；`TagTreeCheck` 以 `tag-type` 决定可选层，`CronJobEdit` 当前传 `Machine`（1）只显示机器节点，要选到凭证节点需改传 `1/5`（`TagResourceTypeEnum.MachineAuthCert`）。
  - 边界：选到凭证级 `codePath` 后，业务后端是否认取决于其消费口径（如 `machine_cronjob.go` 目前按 `Types=[Machine]` + `CodePathLikes` 解析机器，凭证级路径需对应业务模块适配）；运行期节点（物理库/Schema/表/脚本，A 档）永远不出现在标签树选择器；子配置只有升 B 档写入 tag 树后才会出现。
  - 多选：`ResourceSelect` 为单选（`el-tree-select`）；`TagTreeCheck` 多选但仅限标签树。本方案不提供「资源树多选选择器」；若业务需要跨节点多选资源树节点，另行新增组件（可复用 `TreeContainer` + `selectable`）。

**引用**（`refLeaves.ts`）：

- `rootResourceTypes: number[]`（≥ 1）；`refLeafRootTypes()` 合并所有数组去重升序；`validateRefLeaves()` 校验数组非空且每一项有根贡献者。
- 同步改：`machine/resource/index.ts`（`rootResourceTypes: [ResourceTypeEnum.Machine.value]`）、`db/resource/contributors.ts`（`[ResourceTypeEnum.Db.value]`）；测试 `refLeaves.test.ts` / `refLeavesValidation.test.ts` / `selfCheck.test.ts` 同步。

### 3.6 高基数子层通用工厂（`tree/pagedChildren.ts`）

目标：把 db 表菜单已验证的「阈值探测 → 搜索框 + 结果容器 → 分页 + 加载更多 + 空提示」**状态机**收敛为通用工厂；节点构造与 params 投影仍归模块（保证类型化字段、显式字段、不把父 params 全量复制进工厂）。

```ts
export interface PagedChildrenKinds {
  search: NodeKind;
  results: NodeKind;
  more: NodeKind;
  empty: NodeKind;
}

/** 模块注入的节点构造/取数回调：节点 shape 与 params 投影权留在模块，工厂只管编排 */
export interface PagedChildrenSpec<T> {
  kinds: PagedChildrenKinds;
  pageSize: number;
  /** 探测结果 ≤ 阈值直接渲染叶子；否则返回 [search, results] 两节点 */
  searchThreshold: number;
  /** 菜单节点探测：limit = searchThreshold + 1 */
  probe: (menu: TreeNode) => Promise<T[]>;
  /** 少量：直接渲染完整叶子（须带 path） */
  leafNodes: (menu: TreeNode, rows: T[]) => ChildNodeData[];
  /** 超阈值：构造并列的搜索框/结果容器节点（params 必须显式字段，禁全量 spread；结果容器 params 含 tableFilter 初始值） */
  compositeNodes: (menu: TreeNode) => { search: TreeNodeData; results: TreeNodeData };
  /** 结果容器首屏/续载取页（服务端 like + offset/limit） */
  fetchPage: (results: TreeNode, like: string, offset: number) => Promise<T[]>;
  /** 行 → 叶子节点（须带 path：基于 results.path 追加子段） */
  resultLeafNodes: (results: TreeNode, rows: T[]) => ChildNodeData[];
  /** 满页时的「加载更多」伪节点（path 基于 results.path 追加 more 段；params 带 like/loaded，不冗余存 resultsKey） */
  moreNode: (results: TreeNode, like: string, loaded: number) => TreeNodeData;
  /** 读加载更多节点上的 like/loaded（模块自身类型化访问器） */
  readMore: (more: TreeNode) => { like: string; loaded: number };
  /** 首屏搜索零命中提示（path 基于 results.path 追加 empty 段） */
  emptyNode: (results: TreeNode) => TreeNodeData;
}

export interface PagedChildrenKit<T> {
  /** 菜单展开入口：probe 后按阈值返回 leafNodes 或 compositeNodes */
  loadMenuChildren(menu: TreeNode): Promise<TreeNodeData[]>;
  /** 结果容器 loadChildren：首屏取页 + 满页附加 more + 首屏零命中附加 empty */
  loadResults(results: TreeNode): Promise<TreeNodeData[]>;
  /** 「加载更多」命令 handler：取下一页 → appendChildren(parentKey, nodes, { replaceKey })；尾页无数据只摘占位 */
  loadMore(ctx: TreeCommandCtx): Promise<void>;
}

export function createPagedChildrenKit<T>(spec: PagedChildrenSpec<T>): PagedChildrenKit<T>;
```

- **伪节点 key 规则**：全部由 `path` 派生（`appendNodePathKey` / `encodeNodePath`）——搜索框 `[...menu.path, {kind: search, code: 'search'}]`；结果容器 `[...menu.path, {kind: results, code: 'results'}]`；加载更多 `[...results.path, {kind: more, code: 'more'}]`；空提示 `[...results.path, {kind: empty, code: 'empty'}]`。
- 不再在 params 里冗余存储 `menuKey` / `resultsKey`：搜索框渲染器（`NodeDbTableSearch.vue`）用 `props.data.parentKey`（由 `normalize` 维护）定位 sibling 结果容器（`appendNodePathKey(parentKey, { kind: DbTableResultsKind, code: 'results' })`）；`loadMore` 用 `ctx.node.parentKey` 定位结果容器。模块导出对应 key helper（`tableResultsKey` 改为基于 `appendNodePathKey`，不手拼后缀）。
- 工厂只负责阈值切换/分页/续载/空提示/`appendChildren(replaceKey)` 编排与前缀参数（pageSize/offset），不持有具体资源字段；`resultLeafNodes` / `moreNode` 由模块用显式字段构造 params（不再 `{ ...params }` 复制）。`loadMore` 必须保留现有 `commands.ts` 的并发保护：in-flight 锁键含 `loaded`（防同页连点重复追加、异页互不阻塞）与结果节点 `loadSeq` 比对（返回后已被刷新/释放则丢弃，防旧页追加进已重置的结果集）。
- db 表菜单迁移：`DbTableMenuKind.loadChildren` 改为 `kit.loadMenuChildren(node)`；`DbTableResultsKind.loadChildren` 改为 `kit.loadResults(node)`；`commands.ts` 的 `db.table.loadMore` 委托 `kit.loadMore(ctx)`；行为、阈值（`DB_TABLE_SEARCH_THRESHOLD=500`）、页宽（`DB_TABLE_PAGE_SIZE=200`）保持不变。

### 3.7 启动自检与守卫

- `selfCheck.ts` 清单新增：`{ name: 'child-providers', run: validateChildProviders }`；另新增 `kind-format` 自检：所有 contributor kind 与 provider 的 `parentKinds`/`childKinds` 必须非空且不含 `/`、`:`（路径编码与定位协议前提）；`resourceRegistryDigest` 增加 provider 计数（便于启动日志观测）。
- `treeSubnodeContracts.test.ts`（新增）：
  - provider 源文件（`*/resource/childProviders.ts` 与 `registerChildProvider` 调用点所在文件）不出现 `...node.params` / `...params,` 全量展开；
  - provider 源文件不得默认导出 `ResourceConfig`（避免静默注册主体类型）、不得 import 父域 `resource/index.ts`（仅允许纯常量文件）；
  - 扫描 `views/ops/resource` 核心目录不出现具体 kind 字面量（沿用 `baseLayerContracts` 既有规则）；
  - 断言 `validateAllResourceRegistrations()` 为空（加载全部资源模块**与全部 provider 入口**后；测试须先 `ensureChildProvidersLoaded()`）。
- 既有守卫同步：
  - `baseLayerContracts.test.ts` 的 deep import 黑名单（见 3.1）。
  - `noTypeBranch.test.ts` 无需放宽（新增逻辑仍在底座/模块声明面）。
  - `resourceModules.test.ts` 增加「provider glob 非 eager 且 `ensureResourceModulesLoaded` 两分支均加载 provider 入口」用例。
  - `workspaceContract.test.ts`：原规则 1「模块用 `path: [{ kind: X, code }]` 声明下钻 ⇒ X 贡献者必须声明 `locateCode`」在新协议下不再成立（`LocateIdentity.path` 改按节点 `path` 末段精确匹配，所有节点都带 `path`，不能再用 `path: [` 字面量推断外部跳转目标）。改为：① 扫描 `ResourceTarget.path` / `LocateIdentity.path` 的外部跳转声明，其 kind 必须有已注册贡献者（`ResourceTarget.path` 不再依赖 `locateCode`；`locateCode` 仅服务 `codePath` 段定位，声明者由 `nodeNormalize` DEV 校验与 path 末段一致）；② 保留「禁止手写 `${type}|${code}` codePath 模板串」与「浮层宿主全站唯一」两条规则。
  - 新增静态守卫（放 `treeSubnodeContracts.test.ts`）：资源模块源码（`views/ops/*/resource/**`，含 `childProviders.ts`）禁止手拼节点 key 后缀（`key: \`${node.key}.\``、`key: \`${node.key}/\``），统一走 `encodeNodePath` / `appendNodePathKey`；水合层内部占位 `${key}__loading` / `${key}__error` 不在扫描范围。

---

## 4. 后端实施设计

### 4.1 `TagNodeProvider`：替换单槽 `TagSubtreeBuilder`

**类型（`server/internal/resource/application/registry_types.go`）**

```go
// TreeNodeDescriptor 资源下挂的标签节点描述（与 tag dto 解耦；投影层统一转 ResourceTag）
type TreeNodeDescriptor struct {
	Type     int8 // consts 资源类型（必须是 manifest 已登记类型；普通标签不使用、不可为 <=0）
	Code     string
	Name     string
	Children []*TreeNodeDescriptor
}

// TagNodeHost provider 可用的宿主上下文（只保留 Root 单一可变真源）。
// Root.Children 已由核心预填内置的授权凭证节点（BuildCertNodeDescriptors，按 UsesAuthCert 能力位与有效凭证生成）；
// provider 可向 Root 下追加节点，或用 FindChild 按凭证 Code 定位后组织下级（如 db 把库挂到对应凭证下）。
// 不再冗余传入 Certs 原始实体：凭证名/显示名已以 Code/Name 在树中，避免第二份真源与过滤口径漂移。
type TagNodeHost struct {
	Root *TreeNodeDescriptor
}

// FindChild 在 host.Root 直接子节点中按 (tagType, code) 命中（零命中返回 nil）。
func (h *TagNodeHost) FindChild(tagType int8, code string) *TreeNodeDescriptor

// TagNodeProvider 资源标签子树的节点提供者：同一资源类型可注册多个，按 (order, key) 升序依次执行。
// 契约：只允许在 host.Root 下追加/组织节点，不得修改 Root 自身；实现只做读库取数与纯描述符组装，不得写库。
// 任一 provider 报错整体回滚（与原 TagSubtreeBuilder 语义一致，错误会包装 provider key）。
type TagNodeProvider interface {
	BuildNodes(ctx context.Context, r *entity.Resource, host *TagNodeHost) error
}

// 静态元数据（key/order）在声明期给出：注册期即可校验而无需实例化 factory（避免 init 期触发 IOC 依赖）。
func WithTagNodeProvider(key string, order int, f func() TagNodeProvider) TypeOption
```

**删除**：`TagSubtreeBuilder` 接口与 `WithTagSubtreeBuilder` 选项（同批删除调用点：db/machine 与测试夹具；不保留别名）。

**`registry.go` 改动**：

- `typeRuntime.subtreeBuilder lazy[TagSubtreeBuilder]` → `tagNodeProviders []tagNodeProviderReg`（元素 `{key string; order int; provider lazy[TagNodeProvider]}`）；`WithTagNodeProvider` 追加（支持多次调用，factory 在首次 `syncTags` 时懒实例化）。
- `registerType` 在 options 应用后仅校验静态元数据（不调 factory）：`key` 去空白后非空、`order > 0`、同类型下 `key` 唯一且 `order` 唯一、factory 非 nil；违反即返回 error（`RegisterType` panic，fail-fast）。无 provider 的类型跳过。
- `registry_summary.go`：`hooksOf` 把 `tagSubtree` 替换为 `tagNodes`（有 provider 时输出 `tagNodes` 并在括号内列出排序后的 `key@order`，无 provider 不列）；`onboarding_test.go` 的 `TestRegistrySummaryReflectsHooks` 补充断言 db 类型摘要含 `tagNodes`。

**`syncTags` 新流程**（`resource_support.go`，拆 helper 到新文件 `tag_projection.go`，不增长冻结文件）：

1. 早退条件与 `parentTagPaths(tagPaths)` 收敛保持原样；`root := &TreeNodeDescriptor{Type: r.Type, Code: r.Code, Name: r.Name}`。
2. `root.Children = BuildCertNodeDescriptors(certs)`（原 `BuildCertTags` 的内部实现外移；删除旧导出 `BuildCertTags`，db/machine 迁移后无外部调用）。
3. `host := &TagNodeHost{Root: root}`；遍历按 `(order, key)` 排序的 provider：`p.BuildNodes(ctx, r, host)`；错误包装 `fmt.Errorf("tag node provider %q: %w", key, err)` 直接返回（事务回滚）。
4. 描述符 → 资源标签投影（`projectResourceTags(root, parentPaths)`，`parentPaths := parentTagPaths(tagPaths)`）：递归转换 `{Code, Type: tagentity.TagType(Type), Name, Children}`，并执行 §4.2 投影守卫（同时校验根节点未被篡改；空 children 投影为 nil 与旧输出逐字一致）；同一函数可被测试直接调用。
5. 改名为整树对账的一部分：资源根/凭证/库节点显示名变化都随期望子树下发，由 `SaveResourceTag` 对既有 `codePath` 节点原地改名（`codePath` 与节点 id 稳定），不再有独立改名入口；投影守卫先于写者，校验失败无任何副作用。
6. 唯一投影写者：`resource/application` 的 `ResourceTagProjector` 经 `tag/application.ResourceTagWriter.SaveResourceTag(...)` 做整树对账（补缺量、删多量、同步既有节点改名）；`TagTree`/`TagTreeManager` 不再暴露资源标签写入口，资源保存、资源删除、凭证增删改、库配置增删改都只表达事实并触发宿主重投影。

### 4.2 标签投影守卫（fail-closed）

列限常量放入 `server/internal/tag/domain/entity/tag_tree.go`（紧邻 `TagTree` 字段，供投影层直接引用，避免 50/700 等魔法数字散落）：`TagTreeCodeMaxLen = 50`、`TagTreeNameMaxLen = 50`、`TagTreeCodePathMaxLen = 700`（对应 `code` / `name` / `code_path` 列宽）。

`projectResourceTags` 递归校验（`server/internal/resource/application/tag_projection.go`，失败均返回业务错误 `errorx.NewBiz`，资源保存事务回滚）：

| 校验 | 规则 | 失败行为 |
|---|---|---|
| 根身份不可篡改 | `root.Type == r.Type && root.Code == r.Code && root.Name == r.Name`（provider 不得改根） | 返回业务错误，保存事务回滚 |
| 节点类型 | `Type > 0` 且 `consts.IsResourceType(int8(Type))`（manifest 已登记，含非 Subject 的 AuthCert/DbName；禁止 -1 普通标签与未登记类型） | 同上 |
| 节点编码 | `Code != ""`、不得含 `"/"` 与 `"\|"`（会破坏 codePath 分段协议）、`utf8.RuneCountInString(Code) <= TagTreeCodeMaxLen(50)` | 同上 |
| 节点显示名 | 有效名（`Name` 空则回落 `Code`，与 `SaveResourceTag.toTags` 口径一致）`utf8.RuneCountInString <= TagTreeNameMaxLen(50)` | 同上 |
| 同级唯一 | 同一父节点下 `(Type, Code)` 不得重复（否则同一 codePath 重复展开、diff 静默去重掩盖 provider bug） | 同上 |
| 结构安全（防复用/成环） | 同一节点指针不得在树中多处复用或指回祖先（否则无限递归并把同一 codePath 分支重复展开）；递归深度 ≤ 256 仅兜底异常深链，不是业务层级限制——资源子树层级不限，真实深度由 `codePath ≤ 700` 自然约束 | 同上 |
| codePath 长度 | 对每个 `parentTagCodePath`（收敛后列表，可能多个标签）用 `entity.CodePath(parent).AppendResource(Type, Code)` 协议逐层累加，取全树最大值的 **Unicode 字符数**（`utf8.RuneCountInString`，对齐 MySQL/PostgreSQL `varchar` 按字符计数）`<= TagTreeCodePathMaxLen(700)`；收敛后父标签路径列表为空（本次是清除标签关联，`SaveResourceTag` 只删除）时跳过长度判断 | 同上（替代落库时 DB 截断/报错） |

### 4.3 现有模块迁移（后端）

**db（`server/internal/db/application/resource_type.go`）**

- 删除 `dbTagSubtreeBuilder` 与 `WithTagSubtreeBuilder` 注册。
- 新增 `dbDbNodeProvider`（`key = "db.dbs"`，`order = 10`）实现 `TagNodeProvider`：
  - 调用 `dbRepo().SelectByCondCtx(ctx, model.NewCond().Eq("instance_code", r.Code))` 取库记录（走 ctx 事务连接，投影在保存事务内能读到未提交的库记录；查询与遍历顺序与旧 builder 完全一致，保证 golden 逐字相等）；
  - 对每条库记录：`cert := host.FindChild(consts.ResourceTypeAuthCert, db.AuthCertName)`；命中则将 `{Type: consts.ResourceTypeDbName, Code: db.Code, Name: db.Name}` 追加到 `cert.Children`；未命中（凭证不在当前有效集合/为空）保持不挂载（与旧 builder 仅给匹配 cert 赋 Children 等价）；
  - 保持原注释语义：每次保存都按最新凭证集合 + 当前库列表重建，整树 diff 不误删。
- 注册改为 `resourceapp.WithTagNodeProvider("db.dbs", 10, func() resourceapp.TagNodeProvider { return dbDbNodeProvider{} })`。

**machine（`server/internal/machine/application/resource_type.go`）**

- 删除 `machineTagSubtreeBuilder` 与 `WithTagSubtreeBuilder` 注册；机器子树 = 核心内置凭证节点（`BuildCertNodeDescriptors`），与现行为逐字等价（不再需要空壳 provider，清除未用 import）。

**单写者投影器（落地后的实际语义）**

- `SaveResourceTag` 已升级为整树对账：按 `codePath` 集合做增/删 diff 之外，还同步既有 `codePath` 节点的 `Name`（改名原地收敛）；换父标签（分组）时旧根与新根配对，分支内按相对路径后缀复用既有行原地改写 `code_path`（不软删旧子树再重插，避免伪删除行与自增 id 堆积）；迁移节点复用旧行 id，原有关联继续指向同一节点而保留，仅被删除的节点清理关联。期望子树来自类型运行时（内置凭证 + `TagNodeProvider`）与从库中读取的现状；空 `ParentTagCodePaths` 表示整棵子树移除。
- 旧写入口已全部删除：`RelateTagsByCodeAndType`、`UpdateTagName`、`ChangeParentTag`、`DeleteTagByParam` 不再存在（`archguard.TestResourceTagTreeSingleWriter` 守卫）。资源保存/删除、凭证增删改、库配置增删改统一经资源应用层 `ResourceTagProjector.ReconcileResource` / `RemoveResource` 在业务事务内重投影；`dbDbNodeProvider.BuildNodes` 等投影读入口一律走 ctx 事务连接。
- 标签管理只维护普通标签：`SaveTag` 不得挂到资源节点下或编辑资源节点，`Delete` 拒绝删除资源节点（返回 `ErrResourceTagProtected`）。

**测试夹具同步**

- `server/internal/resource/application/resource_test.go` 的 `fakeSubtreeBuilder` → fake `TagNodeProvider`（测试里原本 builder 直接替换 children 的fixture 改为在 `host.Root.Children` 下追加，语义变为「内置凭证 + provider 追加」）；补「多 provider 按 order 聚合顺序」「provider 报错整体回滚」「重复 key/重复 order/order<=0/空 key 注册 panic 原因子串」「factory 不在 RegisterType 时被调用」用例。
- `server/internal/resource/application/virtual_type_acceptance_test.go` 的 `vtSubtree` → `vtTagNodeProvider`（`calls` 断言保留）。
- `hook_usage_test.go`：`WithTagNodeProvider` 在 db 模块有真实调用（满足「钩子不得零消费」）；`WithTagSubtreeBuilder` 删除后无需进 allowlist。
- 新增 golden 对照测试（`server/internal/db/application/resource_subtree_test.go`、`server/internal/machine/application/resource_subtree_test.go` 或 core 夹具）：对同一资源+凭证+库数据，迁移前采集的 `SaveResourceTag` 入参树（`ResourceTag` 结构含顺序）与迁移后逐字 `assert.Equal`；并断言对既有 `t_tag_tree` 夹具执行 diff 的增删集合为空。
- 投影守卫单测：空/`/`/`|` Code、>50 字符 Code/Name、未登记 Type/Type<=0、同级重复、depth=3、最长父标签下 codePath >700（含均衡中文/ASCII 字符计数）逐一报错；空父标签路径列表跳过长度检查。

---

## 5. 存量模块迁移清单（前端）

### 5.1 db

| 文件 | 改动 |
|---|---|
| `frontend/src/views/ops/db/resource/childProviders.ts`（新） | 由独立 provider glob 自动加载（无需改 `resourceModules.ts` / `db/resource/index.ts`）；只可 import 纯模块（`./helpers` 的 kind/key/访问器、`../api`、`../types`、`fetchAllPages`、`@/common/commonEnum`），不得 import `db/resource/index.ts` 或 `contributors.ts`（避免拖入模块副作用/循环依赖）。注册 `registerChildProvider({ id: 'db.dbs', parentKinds: [DbInstKind], order: 10, childKinds: [DbDbsKind], loadChildren })`：从父节点 `dbNodeParams(node)` 取 `instCode`（回落 `code`）、`tagPath`、`authCerts`（构造 `authCertName → username` 映射，保持 `NodeDb` 的账号后缀）；`fetchAllPages` 逐页调 `dbApi.dbs.request`（pageSize 200；请求体传 `tagPath` 为标签路径 + `TagResourceTypeEnum.DbInstance.value` 与实例 code 拼接的路径 + `pageNum`/`pageSize`）取全（修复 >100 截断；`fetchAllPages` 按 total/空页收口）；产出 `ChildNodeData`：`path: [...node.path, { kind: DbDbsKind, code: x.code }]`，显式字段化 `DbDbsNodeParams`（类型声明在 `db/types/vo.ts`；`instCode` / `instanceCode` / `dbCode` / `name` / `type` / `host` / `port` / `authCertName` / `username` / `tagPath` / `database` / `getDatabaseMode` / `remark`；不再 `...x`） |
| `db/resource/contributors.ts` | 删除 `DbInstKind.loadChildren`（由 `db.dbs` provider 接管；`hasChildren: true`、`locateCode` 保留）；`DbInstKind.loadRoots` 节点 `path: [{ kind: DbInstKind, code: x.code }]`，params 按 `ResourceVO` 显式字段构造（去 `...x`：至少 `code/instCode/name/type/variant/host/port/remark/status/tagPath/authCerts/extra`，其中 `authCerts` 供 `db.dbs` provider 映射 `username`）；`DbDbsKind.loadChildren` 产出物理库 `DbKind`：`path: [...node.path, { kind: DbKind, code: x }]`，显式 `DbNodeParams`（`instCode/instanceCode/dbCode/type/version/host/dbs/db/authCertName/username/name/tagPath`）；`DbKind.loadChildren` 的 schema 节点 `path: [...node.path, { kind: DbSchemaKind, code: sn }]`，显式字段（含 `schema`、`db` 为 `${db}/${sn}`、`capsFeatures`）；`DbTableMenuKind`/`DbObjectMenuKind`/`DbSqlMenuKind`/表/对象/SQL 叶子全部走 `path + key 派生`（`appendNodePathKey`/`encodeNodePath`），删除手拼 `${node.key}.xxx` 与 `${node.key}/${sn}`；`buildMenuChildren` 菜单节点用 `appendNodePathKey` 构造（稳定段码 `table-menu` / `obj-${obj.kind}` / `sql-menu`），params 显式字段（删除 `params.parentKey`/`params.key` 影子字段）；`registerRefLeaf` 改 `rootResourceTypes: [ResourceTypeEnum.Db.value]` |
| `db/resource/helpers.ts` | key 构造全部改为 path 编码：`buildDbInstNodeKey(code) = encodeNodePath([{ kind: DbInstKind, code }])`；`buildDbResourceNodeKey(instCode, dbCode) = encodeNodePath([{ kind: DbInstKind, code: instCode }, { kind: DbDbsKind, code: dbCode }])`；`buildDbNodeKey(instCode, dbCode, dbName)` 追加 `{ kind: DbKind, code: dbName }`；新增 `buildDbSchemaNodeKey(instCode, dbCode, dbName, schema)`；新增 `buildDbSqlMenuNodeKey({ instCode, dbCode, db, schema? })`（按 `dbOpTabKey` 同规则从 `db` 剥出库名，拼 `[DbInst, DbDbs, Db, (DbSchema), SqlMenu]`，menu 段码 `sql-menu`）；`tableResultsKey(menuKey) = appendNodePathKey(menuKey, { kind: DbTableResultsKind, code: 'results' })`；`toTableCallbackData(node)` 补 `parentKey: node.parentKey`；`getDbOpTab` 的 `dbInfo` 补 `schema: params.schema`（`DbTreeNodeData` 增 `schema?: string`），供 `DbDataOp` 重建 sql-menu key；`dbNodeParams`/`dbTableNodeParams` 访问器保留 |
| `db/resource/DbDataOp.vue` | `getSqlMenuNodeKey(db)` 改调 `buildDbSqlMenuNodeKey({ instCode: props.dbInfo.instCode, dbCode: props.dbInfo.dbCode, db: db, schema: props.dbInfo.schema })`（不再手拼 `${instCode}.${dbCode}.${db}.sql-menu`） |
| `db/resource/composables/useTableOperations.ts` | `TreeNodeCallbackData` 的 `parentKey`/`key` 改为顶层字段读取（`data.parentKey`、`data.key`），不再读 `data.params.parentKey`/`data.params.key`；`data.params` 只读业务字段（`db/dbCode/type/version/tableName/tableComment`） |
| `db/resource/NodeDbTableSearch.vue` | 搜索框父节点即表菜单：`const menuKey = props.data.parentKey`（缺省直接 return 并 DEV 告警）；`resultsKey = tableResultsKey(menuKey)`；不再读 `params.menuKey` |
| `db/resource/contributors.ts` + `db/resource/commands.ts` | 表菜单迁移到 `createPagedChildrenKit`（见 §3.6）：`DbTableMenuKind`/`DbTableResultsKind` 改调 kit，`db.table.loadMore` 委托 `kit.loadMore(ctx)`（用 `ctx.node.parentKey` 定位结果容器，不再读 `params.resultsKey`）；表级命令的 `toTableCallbackData(ctx.node)` 自动带上 `parentKey`；`db.record.delete` 改为 `ctx.tree.refresh(ctx.node.parentKey)`（父节点即 `DbInstKind` 根；不能再用 `params.instCode` 当根 key） |
| `db/mask/MaskColumnTagEdit.vue`、`db/widgets/DbSelectTree.vue`、`db/mask/MaskRuleList.vue`、`db/resource/dbManage.ts` | 调用点已走 `buildDbNodeKey`/`buildDbResourceNodeKey`，无需改逻辑；核对所有字符串字面量/手工重建 nodeKey 的地方改走 helper |
| db 测试 | `db/resource/__tests__/treeContract.test.ts`：`buildDbResourceNodeKey` 断言改为 `encodeNodePath` 新编码；`DbDbsKind` 加载用例改为加载 `childProviders.ts` 调 provider（或 `ensureChildProvidersLoaded()` 后经 `loadNodeChildren`）；fixture 节点补 `path`/`parentKey`；`toTableCallbackData` 断言补 `parentKey`；新增「>100 条库配置取全（mock `dbApi.dbs` 两页 total=250）」「username 映射」「显式 params 无全量 spread」用例；`DbSelectTree.test.ts`/`MaskColumnTagEdit.test.ts`/`MaskRuleList.test.ts` 的字面量 key 改为 helper 生成（含 schema 节点用 `buildDbSchemaNodeKey`）；`useTableOperations.test.ts` 的 `parentKey`/`key` fixture 从 `params` 挪到 `TreeNodeCallbackData` 顶层；`db/__tests__/dbPagesReachable.test.ts` 源码扫描锚点按新 `contributors.ts` 核对（`kind: DbDbsKind` 仍保留） |

### 5.2 machine

- `machine/resource/machineNodeModel.ts`：`toNodeParams(x)` 去 `...x`，按 `MachineNodeParams` 显式字段构造（`code/name/host/port/variant/status/enableRecorder/username/tagPath/authCerts/extra/selectAuthCert`）；凭证节点的显式字段映射/纯构造也放本文件（`machine/resource/index.ts` 当前约 644 行，须守 `fileSizeGovernance` 600 非空行上限：`index.ts` 只保留注册与命令，不把字段展开堆在这里）；`MachineNodeParams` 字段不增不减，`nodeParamsFields.test.ts` 继续锁渲染器只读契约字段。
- `machine/resource/index.ts`：`MachineKind.loadRoots` 节点 `path: [{ kind: MachineKind, code: x.code }]`；`MachineKind.loadChildren` 凭证节点 `path: [...node.path, { kind: MachineAuthCertKind, code: x.name }]`（`x.name` 即后端凭证 Code，与 `locateCode` 返回值一致），params 去 `...machine` 改为显式字段（`code/name/host/port/variant/status/enableRecorder/username/tagPath` + `selectAuthCert: x`）；`registerRefLeaf` 改 `rootResourceTypes: [ResourceTypeEnum.Machine.value]`。
- 本方案不新增 `machine/resource/childProviders.ts` 空壳（凭证节点是 `MachineKind` 固有子级，与后端核心内置凭证节点 `BuildCertNodeDescriptors` 对应）；后续挂「脚本配置/文件配置」等子配置时由子域新增 `*/resource/childProviders.ts` 注册 provider，由 glob 自动发现，本文件与 `resourceModules.ts` 零改动（验收用测试夹具验证，见 §6/§8）。
- `machine/__tests__/resourceMenu.test.ts`：`ctx.node`/`loadRoots` 夹具补 `path`/`parentKey`，`nodeKey` 断言随 path 编码更新。

### 5.3 其余资源模块路径化（redis / mongo / es / docker / milvus / kafka）

- 各模块 `resource/index.ts`（或 contributors 文件）的 `loadRoots` / `loadChildren` 产出节点全部补 `path`：根 `[{ kind: 根 kind, code: 资源 code }]`；子级 `[...parent.path, { kind: 子 kind, code: 稳定码 }]`（redis 库号 `String(db)`、mongo db 名、es 索引名、容器、milvus、kafka 主题等），key 由 path 派生；`...node.params` 拼接子节点 key 的写法一并替换为 path 构造。
- 模块导出节点 key 构造 helper（供 map/事件/测试复用）：如 `redis/resource/helpers` 的 `redisNodeKey(code)`（根节点）与 `redisDbNodeKey(instCode, db)`（db 段 code 为 `String(db)`，与外部 `ResourceTarget.path` 的生产值一致）。
- `redis/resource/RedisDataOp.vue` 的 `treeEvents.emit('node:invalidate', { key: String(code) })` 改为 `redisNodeKey(props.redisInfo.code)`（根 key 变为 `redis:<code>` 后旧写法会静默失效）。
- 外部跳转生产者（`redis/mongo/es` 的 `ResourceTarget.path`）无需改值：`path` 段 `code` 与节点 `path` 末段 `code` 同源（`locateCode` 声明者由 `nodeNormalize` DEV 校验一致）；`locateResource` 按 `pathEndsWith` 命中。

### 5.4 外部 nodeKey 重建点（必须逐一改，禁止留着旧格式）

当前全仓已核对的重建点（实施时以 `grep buildDbResourceNodeKey|buildDbNodeKey|buildDbSchemaNodeKey|tableResultsKey|node:invalidate|node:locate|params\.parentKey|params\.menuKey|params\.resultsKey|toTableCallbackData` 复核）：

| 位置 | 处理 |
|---|---|
| `db/resource/helpers.ts`（key 构造真源） | 改 path 编码实现（见 5.1） |
| `db/resource/DbDataOp.vue` 的 `getSqlMenuNodeKey` | 走 `buildDbSqlMenuNodeKey`（依赖 `dbInfo.schema`） |
| `db/resource/contributors.ts` / `NodeDbTableSearch.vue` / `useTableOperations.ts` / `commands.ts` | 清理 `params.parentKey`/`params.key`/`menuKey`/`resultsKey` 影子字段，改用节点协议字段 `node.parentKey`/`node.key` 与 `TreeNodeCallbackData.parentKey/key`（见 5.1） |
| `db/resource/commands.ts` 的 `db.record.delete` 刷新 | `ctx.tree.refresh(ctx.node.parentKey)`（原 `params.instCode` 不再是根 key） |
| `db/mask/MaskColumnTagEdit.vue`、`db/widgets/DbSelectTree.vue`、`db/mask/MaskRuleList.vue` | 已走 helper；测试字面量同步新编码 |
| `redis/resource/RedisDataOp.vue` 的 invalidate key | 走 `redisNodeKey` helper |
| `db/resource/contributors.ts` 及 redis/mongo/es 等模块的 `${node.key}` 拼接 | 全部改 path 构造（`encodeNodePath`/`appendNodePathKey`） |
| 树内部伪节点 key（`useLazyTree` 的 `__loading`/`__error`、标签错误行 `${tagPath}__load_error`） | 保持原规则不变（非业务节点，`path = []`） |
| 页签 `nodeKey`（`createResourceOpTab({nodeKey: ctx.node.key})`、`rememberNodeKey`） | 存的是活节点 key，无需改格式；只改手工重建的字符串 |
| 选择/定位入参（`LocateIdentity.codePath` + `path`） | `path` 段类型不变，语义改为按 `node.path` 末尾段精确匹配（见 3.5）；`ResourceTarget.path` 值不换口径 |
| 选择器包装组件（`machine/component/MachineSelectTree.vue`、`db/widgets/DbSelectTree.vue`、`flow/flowbiz/redis/RedisRunCmdFlowBizForm.vue`） | 逻辑不改，随 `ResourceSelect` 接线；核对各自 `selectable`/`leafKinds`/`modelValue` 与节点 key 语义（`DbSelectTree` 回填 key 已走 helper，节点 key 由 path 派生与选择器一致） |

---

## 6. 扩展手册：新增一类子配置的三档做法

判定规则：先回答「它需不需要独立权限 / 独立访问策略 / 进 `codePath`」「需不需要独立列表 / 独立权限码 / AI `@` 引用」「是否需要出现在后端标签树选择器 `TagTreeCheck` / `ScopeTreeSelect`」，再选档。

| 档位 | 定义 | 落地步骤 |
|---|---|---|
| A 从属节点（借父权限） | 只在前端树展示，操作 API 按父资源可达校验（运行期节点，`path` 仅内存态） | ① 在**子域** `*/resource/childProviders.ts` 定义 kind 常量与子节点 contributor（icon/renderer/selectable/locateCode 按需），并 `registerChildProvider({ id, parentKinds: [父 kind], order, childKinds, loadChildren })`：`loadChildren` 返回带完整 `path` 的 `ChildNodeData`（`[...node.path, { kind: 子 kind, code: 稳定业务码 }]`，禁止自拼 key）；**不改父模块任何文件、不改 `resourceModules.ts`**（独立 `childProviders.ts` glob 自动加载，`ensureResourceModulesLoaded` 内统一 ensure）；② `registerCommand` + `registerMenu({ kinds: [子 kind] })`；③ 后端子配置 API 校验父资源可达（`CanAccessByCode(父类型, 父 Code)`）；④ 若高基数，用 `createPagedChildrenKit`（见 §3.6）；⑤ 选择器接入：子节点 contributor 必须也在同一 `childProviders.ts` 注册（不能只放在子域 `resource/index.ts`，否则选择父类型时子域模块不会被加载），声明 `selectable` 即可被 `ResourceSelect` 族选到，需收窄时调用方传 `:selectable` / `:leaf-kinds`；需被 `TagTreeCheck`/`ScopeTreeSelect` 或授权策略（`RegisterAccessKinds`）选到时必须升 B 档 |
| B 授权对象型子资源 | 需要独立授权/访问策略/可出现在 `codePath`（如 db 库配置 22） | 在 A 的基础上：① `consts/resource_type_manifest.go` 登记非 Subject 类型并 `go run ./cmd/contractgen`；② 子域在资源保存时经 `WithTagNodeProvider(key, order, factory)` 产出该标签节点（只可在 `host.Root` 下追加或经 `host.FindChild(tagType, code)` 组织下级，挂到对应凭证节点下；只读不写库）；③ 必须满足 §4.2 投影守卫：`Type` 为 manifest 已登记类型且 `> 0`、`Code` 非空且不含 `/` `\|` 且 ≤ 50 字符、`Name`（空回落 `Code`）≤ 50 字符、同级 `(Type, Code)` 唯一、层级不限（递归安全上限 256 层仅防异常深链，真实深度由 `codePath ≤ 700` 约束）、最长父标签路径下 `codePath` ≤ 700 Unicode 字符；④ 若需被 `TagTreeCheck`/`ScopeTreeSelect` 选到：前端补 `TagResourceTypeEnum` 组合类型与文案，并确认业务后端按新类型解析 `codePath`；⑤ 若需对象级策略：在子域 `RegisterAccessKinds` 注册 `accessentity.ObjectKind{Parent: [新类型]}`；⑥ 从属对象（凭证/库配置等）变更后在同一事务内写自己的事实行，再经资源应用层 `ResourceTagProjector.ReconcileResource(ctx, hostType, hostCode)` 触发宿主整树重算（改名/换挂都随整树对账收敛）；禁止直调 `SaveResourceTag` 或自拼标签树（`archguard.TestResourceTagTreeSingleWriter`） |
| C 受管资源 | 需要统一资源列表、独立权限码 `resource:<key>:save/del`、AI `@` 引用 | 在 B 的基础上：manifest 登记 Subject + Module + 权限码；子域注册 `TypeDef` + `RegisterType`（按需挂 `WithTagNodeProvider`）；新增 `ResourceConfig`（列表/表单/动作）；`registerRefLeaf({ kind, rootResourceTypes: [...] })`；AI 工具面接资源类型目录 |

**示例（机器下挂脚本配置 / 文件配置）**：选 A 档时 —— `script` 模块新增 `script/resource/childProviders.ts`：注册 `machine-script-config` / `machine-script` 两个 kind 的 contributor 与 `registerChildProvider({ id: 'machine.scripts', parentKinds: [MachineKind], order: 20, childKinds: ['machine-script-config'], loadChildren })`（或挂在凭证节点 kind 下视权限粒度），节点路径如 `machine:<code>/machine-script-config:self/machine-script:<scriptCode>`；`machine/resource/*` 与 `resourceModules.ts` 零改动；选择器可选中脚本节点（贡献者 `selectable: true`）。若脚本需要单独授权/出现在 `codePath`，升 B 档（manifest 非 Subject 类型 + 后端 `WithTagNodeProvider`，受投影守卫约束）。

---

## 7. 分阶段实施顺序与验收门禁

> 批次划分保证每批**自身可交付、门禁全绿、不残留双轨**。

### Phase 0：基线对照夹具（不改产品代码）

- 后端：为 db（含实例+凭证+库）与 machine（含凭证）采集当前 `SaveResourceTag` 入参树快照作为 golden 断言（可用 fake TagTree 捕获）。
- 前端：`pnpm test:run` 记录基线；确认 `TreeContainer.vue` 等目标文件行数现状（文件规模守卫预算）。
- 门禁：`cd server && go test ./internal/db/... ./internal/machine/... ./internal/resource/...`；`cd frontend && pnpm test:run`。

### Phase 1：前端路径化 + ChildProvider 聚合（含全量模块迁移）

实施顺序（同批交付）：

1. `nodePath.ts` + 测试；`types.ts`（`path`、`TAG_NODE_KIND` 移入）/ `filter.ts`（`NodeVisibilityFilter.path`）。
2. `nodeNormalize.ts` / `childRegistry.ts` / `childLoader.ts` / `useLazyTree.ts`（path 派生 key、`appendChildren` 传 parentPath、placeholder path=[]、provider hasChildren）/ `TreeContainer.vue` 与 `op/ResourceSelect.vue` 同源接线（`loadNodeChildren` + `normalizeNodeData` + `resolveNodeHasChildren`）+ 测试。
3. `resourceModules.ts` 新增独立 provider 入口 glob 与 `ensureChildProvidersLoaded()`（两分支均 await；测试锁定）；`selfCheck` 加 `child-providers` / `kind-format`；`tree/index.ts` 转出新公共面。
4. 全量模块补 `path` 与 key helper：db（新 `childProviders.ts` + `fetchAllPages` 取全 + 显式 params + 清理 `params.parentKey/key/menuKey/resultsKey` 与 `toTableCallbackData`/`useTableOperations`/`NodeDbTableSearch`/`DbDataOp`/`db.record.delete` 刷新）→ machine（显式 params）→ redis → mongo → es → docker/milvus/kafka；同步改外部重建点（§5.4）与模块测试。
5. `createTypeFilter` 改 path 判定并删除 parentKey 上溯；`locateResource` 的 `identity.path` 改 `pathEndsWith` 匹配；`refLeaves` 改 `rootResourceTypes[]`。
6. `pagedChildren.ts` 抽取 + db 表菜单迁移（去 `params.menuKey/resultsKey`，用 `parentKey`）。
7. 守卫同步（`baseLayerContracts` 黑名单、`workspaceContract` 规则替换、`treeSubnodeContracts` 新增含禁手拼 key 后缀）；清理被取代的旧写法（`...params` 展开、手拼 key、旧筛选参数）。

门禁：`cd frontend && pnpm test:run && pnpm lint && pnpm build`（含 `fileSizeGovernance`、`noTypeBranch`、`baseLayerContracts`、`workspaceContract`、`selfCheck`）。

### Phase 2：后端 `TagNodeProvider` 聚合 + db/machine 迁移

1. 新增 `TreeNodeDescriptor` / `TagNodeHost`（仅 `Root` + `FindChild`）/ `TagNodeProvider`（仅 `BuildNodes`）/ `WithTagNodeProvider(key, order, f)`；新增 `tag_projection.go`（`BuildCertNodeDescriptors`、按 `(order, key)` 排序聚合、provider 错误包装 key、描述符 → ResourceTag 转换、§4.2 投影守卫 7 项）。
2. 改造投影流程（投影守卫先于写者；改名收敛进整树对账，删除 `UpdateTagName` 等旧写入口）；删除 `TagSubtreeBuilder` / `WithTagSubtreeBuilder` / `BuildCertTags` 旧导出；`registry.go` 仅做静态元数据校验（注册期不实例化 factory：key 非空、order>0、同类型 key/order 唯一、factory 非 nil）；`registry_summary.go` 改为 `tagNodes(key@order)`。
3. `server/internal/tag/domain/entity/tag_tree.go` 增加列限常量 `TagTreeCodeMaxLen = 50` / `TagTreeNameMaxLen = 50` / `TagTreeCodePathMaxLen = 700`（不改表结构、不增长冻结的 `tag/application/tag_tree.go`）。
4. db `dbDbNodeProvider`（key=`db.dbs`, order=10）、machine 删除 builder（凭证由核心内置产出）；更新测试夹具（fake provider / vt provider / `resource_test` / `virtual_type_acceptance_test` / `onboarding_test` / `hook_usage_test`）；新增 golden 逐字对照与投影守卫用例（根篡改、未登记 Type/Type<=0、空/含 `/` `\|` Code、>50 rune Code/Name、同级重复、节点复用/成环、递归安全上限（>256 层）、多层合法树（如 6 层）投影成功、最长父标签下 codePath >700 rune（含中文/ASCII 计数）、空 `parentTagPaths` 跳过长度、多 provider 排序、重复 key/重复 order/order<=0/空 key 注册报错原因子串、factory 注册期不被调用）。

门禁：`cd server && go test ./...`（至少覆盖 `./internal/resource/... ./internal/db/... ./internal/machine/... ./internal/tag/... ./internal/guard/...`）。

### Phase 3：端到端验收与文档

- 后端：启动 dev 服务，保存/编辑一个 db 实例（含凭证与库配置），核对 `t_tag_tree` 行与升级前一致（无整树 diff 变更）、`machine` 同；新增/删除库配置后树与 `t_tag_tree` 同步变化；同一资源挂多个标签保存不产生重复节点；超长 codePath/非法字符 Code 保存被业务错误拒绝且不产生部分写入（事务回滚）。
- 前端（agent 自行用本地服务 + 浏览器实测，保留截图/日志，见项目 UI 验收约定）：
  1. `/tag/tag-trees` 标签展开 → 资源根平铺稳定、无 console 错误/自检告警；
  2. 我的资源（`ResourceOp`）：db 实例 → 库配置 → 物理库 → schema/表/SQL 全链路展开/收起/刷新/定位（含标签页切回定位、脱敏标签页跳树）；库配置 >100 条场景不再截断；表新建/编辑/重命名/复制/删除后的局部刷新（`parentKey` 链路）与 SQL 保存后 SQL 菜单刷新正常；
  3. 查找（⌘F）计数/跳转/高亮与类型筛选（含深层子节点随根类型显示）；查找展开时筛选 chip 让位不变；
  4. 右键/悬浮菜单、常驻动作、选择器（`ResourceSelect` / `DbSelectTree`）、AI `@` 引用面板（`ResourceTreePanel`）选子节点定位；选择器专测：db 同步/迁移表单的 `DbSelectTree` 可展开「实例 → 库配置 → 物理库/Schema」并选中库节点（`databaseOnly` 时只能选到库），编辑回填 key 命中；`MachineSelectTree` / `ResourceSelect(resourceType=机器)` 可选中凭证节点；`CronJobEdit` 的 `TagTreeCheck` 现有机器级选择不回归（若要选到凭证节点，按 §3.5 改 tag-type 为 `1/5` 并确认业务后端消费）；
  5. Redis 等其它类型展开与 `RedisDataOp` invalidate 刷新定位不回归；
  6. 同一资源挂多标签时展开/定位表现与升级前一致（已知跨分支共享 key 边界，不当作新缺陷修）；
  7. 控制台 DEV 自检输出（`[resource] registry: ...` 与无问题行，含 provider 计数）。
- 跨域 provider（不改父模块挂到机器/其它资源下）以测试夹具验证：在单测中模拟 `script/resource/childProviders.ts` 注册到 `MachineKind`，确认主树与 `ResourceSelect` 均可加载/选中；浏览器验收覆盖当前真实 provider（`db.dbs`）。
- `cd frontend && pnpm smoke:resource`（资源冒烟）作为回归。
- 文档：把「扩展新子配置」三档步骤补进 `docs/server/resource-type-onboarding.md` 的引用/说明（或链接到本节）。

---

## 8. 测试计划（汇总）

**前端单测（vitest）**

| 文件 | 断言 |
|---|---|
| `tree/__tests__/nodePath.test.ts` | 编码可逆（含 `/`、`:`、`%`、中文）；`appendNodePathKey` 与 `encodeNodePath` 一致；`pathRootKind`/`pathEndsWith` |
| `tree/__tests__/nodeNormalize.test.ts`（新增） | path 非空派生 key 并忽略不一致 `d.key`（DEV 告警）；path 为空保留 key；parentPath 前缀/长度校验 DEV 告警；声明 `locateCode` 时返回值必须等于 path 末段 code（DEV 告警）；同父重复 key DEV 告警；显式 `hasChildren: false` 优先，否则贡献者 ∨ provider |
| `tree/__tests__/childRegistry.test.ts` | 按 id 覆盖不累加；同父按 `(order, id)` 稳定排序；必填校验（空 id/空 parentKinds/非法 order/空 childKinds/伪节点）失败；自检：parentKinds 为 `TAG_NODE_KIND` 或无 contributor、childKinds 无 contributor/伪节点、同父重复 order；reset |
| `tree/__tests__/childLoader.test.ts` | native + 多 provider 并发聚合、完成顺序不影响结果顺序；单 provider 失败只出一条错误行且不影响其它源（错误日志含 sourceId）；provider 缺/空/错前缀/错长度/末段 kind 错 path fail-closed 且 `console.error`；key 由 path 派生；`childKinds` 外 kind DEV 告警；父 path 为空跳过 provider 并 DEV 告警 |
| `tree/__tests__/useLazyTree.test.ts`（扩展） | path 派生 key 覆盖旧 key 并告警；parentPath 前缀校验；预构子树 path 传递；`appendChildren` 传父 path；占位 `path=[]`；provider hasChildren 联动刷新 |
| `tree/__tests__/TreeContainer.test.ts`（扩展） | provider 子级可展开/水合/刷新/定位；不改父贡献者即可挂载；`loadNodeChildren` 接线（native+provider 聚合） |
| `resourceModules.test.ts`（新增/扩展） | provider glob 非 eager；`ensureResourceModulesLoaded(types)` 与无参分支均 await `ensureChildProvidersLoaded`；`ensureAllResourceModules` 在两者完成后跑自检；`resetResourceModulesForTest` 清 provider 加载缓存 |
| `tagResources.test.ts`（更新） | `createTypeFilter` 按 `path[0].kind`；第 13 层子节点仍随根类型可见；标签层 `params.resourceTypes` 规则不变；去掉 `lookupNode` 后签名更新 |
| `locateResource.test.ts`（更新） | `identity.path` 按 `pathEndsWith` 精确匹配（即使贡献者无 `locateCode`）；codePath 段省略容忍与 `locateCode` 命中不变；未命中返回 missing 并 DEV 告警 |
| `refLeaves.test.ts` / `refLeavesValidation.test.ts`（更新） | `rootResourceTypes[]` 并集/排序/非空校验/每项有根贡献者 |
| `pagedChildren.test.ts` | 阈值切换、首屏取页、续载 `appendChildren+replaceKey`、首屏零命中空态；伪节点 path/key 按约定段码；`loadMore` 用 `node.parentKey` 定位结果容器 |
| `op/__tests__/ResourceSelect.test.ts`（扩展） | provider 子节点经 `loadNodeChildren` 可见/可选；`isLeaf` 由 `resolveNodeHasChildren` 判定；外部 nodeKey（path 编码）回填命中；`leafKinds`/`selectable`/`transformNode`/`props.load` 优先级不回归；`resourceModules` mock 仍只需 `ensureResourceModulesLoaded` |
| `db/resource/__tests__/treeContract.test.ts`（更新） | 新 key 编码、provider 产出 `DbDbsKind`、>100 条库配置取全、username 映射、显式 params 无全量 spread、`toTableCallbackData` 含 `parentKey`、`useTableOperations` 读顶层 `parentKey`/`key` |
| `db/resource/__tests__/*`、`db/widgets/__tests__/DbSelectTree.test.ts`、`db/mask/__tests__/*`（更新） | 表菜单搜索/分页/中文标记/加载更多不回归；`NodeDbTableSearch`/`loadMore` 用 `parentKey`；key 字面量改 helper 生成 |
| `machine/__tests__/resourceMenu.test.ts`（更新） | 节点 `path` 派生 key、凭证节点显式 params、`nodeKey` 断言新编码 |
| `workspaceContract.test.ts`（更新） | 外部跳转 `ResourceTarget.path` 引用 kind 有已注册贡献者；禁手写 codePath 模板串；浮层宿主唯一 |
| `treeSubnodeContracts.test.ts`（新增） | provider 无 `...params` 展开、无默认导出 `ResourceConfig`、不 import 父域 `resource/index.ts`；资源模块无手拼 key 后缀；`ensureChildProvidersLoaded()` 后 `validateAllResourceRegistrations()` 为空 |
| `selfCheck.test.ts`（扩展） | 新增 `child-providers` / `kind-format` 问题被报出；`resourceRegistryDigest` 含 provider 计数 |

**后端单测（go test）**

| 范围 | 断言 |
|---|---|
| `resource/application/registry` | `WithTagNodeProvider(key, order, f)` 可多次注册；按 `(order, key)` 排序；注册期静态校验（空 key/order<=0/重复 key/重复 order/factory nil）报错原因子串；factory 在 `RegisterType` 时不被调用；零调用钩子守卫通过；`RegistrySummary` 输出 `tagNodes(key@order)` |
| `resource/application` syncTags / 投影 | 内置凭证 + 多 provider 聚合；provider 报错整树回滚且错误含 provider key；投影守卫先于写者（失败不改名、不落标签）；投影守卫逐项报错（根篡改、未登记 Type/Type<=0、空/含 `/` `\|` Code、>50 rune Code/Name、同级重复、节点复用/成环、递归安全上限（>256 层）、多层合法树投影成功、最长父标签路径 codePath >700 rune（中文/ASCII 计数）、父标签路径列表为空跳过长度）；`SaveResourceTag` 入参形状与空 children 为 nil 逐字一致；`ResourceTagProjector.ReconcileResource` 不存在资源时收敛为移除子树 |
| db / machine golden | 迁移前后 codePath 输出逐字一致（实例/凭证/库、机器/凭证）；保存对既有 `t_tag_tree` 夹具 diff 增删为空 |
| `virtual_type_acceptance_test` / `resource_test` | fake provider 适配（向 `host.Root.Children` 追加）；`calls` 计数有效 |
| `onboarding_test` / `hook_usage_test` | 摘要反映 `tagNodes`；manifest 一致性不变；`WithTagNodeProvider` 在 db 有真实消费 |

---

## 9. 风险、回滚与不做清单

**风险**

1. **key 格式变化影响手工重建点**：已枚举 §5.4；遗漏表现为 `node:invalidate`/`locate` 静默无响应（树不刷新/不定位）。缓解：守卫测试 + 浏览器验收逐项覆盖（含改表后局部刷新、删库记录刷实例、SQL 保存刷新 SQL 菜单）。
2. **后端 codePath 漂移导致整树 diff 删授权节点**：由 golden 逐字对照 + 「保存前后 `t_tag_tree` 无 diff」验收锁定；provider 迁移与测试同批。
3. **跨域 provider 入口漏加载**：provider 与仅跨域使用的 contributor 必须放 `*/resource/childProviders.ts`；任何新入口必须经 `ensureResourceModulesLoaded`（内聚 ensure provider）；`resourceModules.test` 锁定两分支行为 + `treeSubnodeContracts` 约束 provider 文件。
4. **params 影子字段清理回归**：`toTableCallbackData`/`useTableOperations`/`NodeDbTableSearch`/`loadMore`/`db.record.delete` 改为节点协议字段；单测 + 浏览器验收覆盖表新建/编辑/删除/重命名/复制与搜索分页。
5. **投影守卫误拒存量数据**：`Code` 含 `/` `|` 或超 50 字符、最长父标签下 `codePath` 超 700 字符的存量凭证/库记录会在保存时报业务错误（fail-closed 设计目标）；上线前用现有数据跑守卫扫描（或 golden 夹具覆盖真实命名样例），超限数据先治理或按列宽规则修正代码后再迁移。
6. **前端文件规模守卫**：`TreeContainer.vue` 等新增逻辑必须放新模块（`childLoader.ts`/`childRegistry.ts`/`nodePath.ts`/`nodeNormalize.ts`/`pagedChildren.ts`），不得把 `TreeContainer.vue` 推过 600 非空行；后端不增长冻结的 `tag/application/tag_tree.go`（718 行；列限常量放 `tag/domain/entity/tag_tree.go`）。
7. **异步模块加载顺序**：provider 排序显式 `(order, id)`，不依赖异步完成顺序；同父 order 重复自检报错。
8. **性能**：provider 并发聚合（native + N provider）；展开延迟取决于最慢源；沿用现有占位/失败重试/大子树折叠释放（阈值 100）。深层高基数子层走 `pagedChildren` 阈值+分页；db 库配置取全用 `fetchAllPages` 分页（200/页）。

**回滚**

- 无数据库迁移：`t_tag_tree` 表结构、`SaveResourceTag` 语义、`TagType` 枚举均不变；投影守卫仅在保存路径上校验，不改变已有数据；回滚只需回退代码版本。前端 key 仅内存态（`useResourceOpTabs` 的 tab→nodeKey 映射为模块级内存，不持久化），无本地缓存兼容问题。

**不做（明确边界）**

- 运行期用户自定义节点 / 插件挂载点（可在父节点下由用户自建文件夹/便签）：需要持久化通用节点表 + 模板注册，当前无真实诉求，不预做；若将来要做，单独立项并复用本方案的 `ChildProvider`/`nodePath` 协议。
- 运行期视图节点不进 tag 树：资源节点只来自后端 provider 静态声明（层级不限，可按需挂到任意层；未登记为授权对象型子资源的运行期层级仍只存在于前端树）。
- 多标签挂载同一资源的跨分支 key 区分：同一资源挂多个标签时各分支共享同一 `path/key`（`el-tree-v2` 的 `nodeMap` 以 key 为键，展开/定位/选中状态会合并），本方案沿用现状不改；如需分支级隔离需在 key 中编码挂载前缀并同步改全部外部 key helper/回填/持久化 API，另立项。
- 同 `resourceType` 多根节点形态（`resourceTypeIndex` 1:1）：不在本方案范围；「同一 kind 既作根又被 provider 当子节点产出」天然支持。
- 不向前端引入/暴露权限投影字段（无 `permissionNode`）：权威判定在后端 provider + 投影守卫，前端对标签投影零知识。
- 不改 `TagType` 枚举与 access 策略模型；不改内容路由/页签 key 体系（`dbOpTabKey` 等与节点 key 无关）。
- 不改业务消费语义：本方案只保证选择器能按声明展示/选中节点并回传节点与 `path`；某业务需要选中新粒度后如何解析、校验、执行（如机器计划任务按凭证级 `codePath` 调度，需改 `machine_cronjob.go` 的解析口径）由对应业务模块另改，不在本方案范围。

---

## 10. 关键接口与约定速查（附录）

**前端新增导出（经 `tree/index.ts` → `resource/base.ts` → `resource/index.ts` 公共 barrel）**

- `nodePath.ts`：`encodeNodePath`、`decodeNodePath`、`appendNodePathKey`、`pathRootKind`、`pathEndsWith`
- `nodeNormalize.ts`：`normalizeNodeData`、`resolveNodeHasChildren`
- `childRegistry.ts`：`registerChildProvider`、`getChildProviders`、`hasChildProvider`、`providerHasChildren`、`validateChildProviders`、`resetChildProvidersForTest`、类型 `ChildProvider` / `ChildNodeData`
- `childLoader.ts`：`loadNodeChildren`
- `pagedChildren.ts`：`createPagedChildrenKit`、类型 `PagedChildrenSpec` / `PagedChildrenKit` / `PagedChildrenKinds`
- `types.ts`：`TreeNodeData.path?: LocateChild[]`、`TreeNode.path: LocateChild[]`、`TAG_NODE_KIND`（自 `tagResources.ts` 移入；`LocateChild` 仍是唯一定义）
- `registry.ts`：`TreeContributor.locateCode`（仅服务 `codePath` 定位；与 path 末段一致性由 `nodeNormalize` DEV 校验），不新增权限层字段
- `resourceModules.ts`：`ensureChildProvidersLoaded`（`ensureResourceModulesLoaded` 两分支内已 await；独立非 eager glob `../**/resource/childProviders.ts`）
- `refLeaves.ts`：`ResourceRefLeafDef.rootResourceTypes: number[]`
- 模块 key helper 示例：`db/resource/helpers.ts` 的 `buildDbInstNodeKey` / `buildDbResourceNodeKey` / `buildDbNodeKey` / `buildDbSchemaNodeKey` / `buildDbSqlMenuNodeKey` / `tableResultsKey`（全部 path 编码）；`redis/resource/helpers.ts` 的 `redisNodeKey` / `redisDbNodeKey`

**后端新增导出（`server/internal/resource/application`）**

- `TreeNodeDescriptor{Type, Code, Name, Children}` + `FindChild/FindDescendant(tagType int8, code string)`、`TagNodeHost{Root}` + `FindChild(tagType int8, code string)`、`TagNodeProvider{BuildNodes(ctx, r, host) error}`、`WithTagNodeProvider(key string, order int, f func() TagNodeProvider) TypeOption`
- `BuildCertNodeDescriptors`（核心内置凭证节点构建；替代旧 `BuildCertTags` 导出）
- `tag_projection.go`：描述符 → `*tagdto.ResourceTag` 转换与投影守卫（根不可篡改、Type>0 且 manifest 已登记、Code 非空无 `/` `|` 且 ≤ 50 rune、Name（回落 Code）≤ 50 rune、同级 `(Type,Code)` 唯一、节点不可复用/成环（递归安全上限 256 层，非业务层级限制）、最长父标签路径 codePath ≤ 700 rune）
- `server/internal/tag/domain/entity`：`TagTreeCodeMaxLen = 50`、`TagTreeNameMaxLen = 50`、`TagTreeCodePathMaxLen = 700`

**命令速查**

```bash
# 前端
cd frontend && pnpm test:run && pnpm lint && pnpm type-check && pnpm build
cd frontend && pnpm smoke:resource

# 后端
cd server && go test ./...
cd server && go test ./internal/resource/... ./internal/db/... ./internal/machine/... ./internal/tag/... ./internal/guard/...
```
