# 新增资源类型接入清单（Resource Type Onboarding）

资源类型的所有跨端元数据以 **`server/internal/pkg/consts/resource_type_manifest.go`** 为单一真源：

```
consts manifest ──┬─→ KnownResourceTypes / resourceTypeKeys / 权限种子 / TypeDef 缺省值
                  └─→ go run ./cmd/contractgen ─→ frontend/src/common/resourceTypes.generated.ts
                                                    └─→ ResourceTypeEnum / TagResourceTypeEnum / 按需加载映射
```

新增一类资源不再需要手工同步 `consts.go + commonEnum.ts + 权限种子 + 菜单 i18n` 多处：

## 0. 生成骨架

```bash
cd server
go run ./cmd/resourcegen -value <类型码> -key <key> -name <展示名> -module <前端模块目录>          # 预览
go run ./cmd/resourcegen -value <类型码> -key <key> -name <展示名> -module <前端模块目录> -write  # 写入骨架（不覆盖已有文件）
```

## 1. 中心元数据（类型常量 / 键名 / 权限码 / 菜单标识）

- 在 `server/internal/pkg/consts/consts.go` 声明类型常量（如 `ResourceTypeK8s int8 = 10`）。
- 在 `server/internal/pkg/consts/resource_type_manifest.go` 的 `resourceTypeMetas` 登记一行：
  - `Value` 唯一、`Key` 稳定小写键、`EnumName` 前端枚举键名
  - `LabelKey`、`Icon`、`IconColor`、`TagType`、`Category`、`CodePrefix`
  - `PermSave` / `PermDelete` 固定为 `resource:<key>:save` / `resource:<key>:del`
  - `Module` 前端模块目录、`Subject: true`（可观测/可匹配主体）
- `KnownResourceTypes`、`resourceTypeKeys`、权限按钮种子、`TypeDef` 未声明的静态字段都自动从 manifest 派生，**不需要再改别处**。

## 2. 后端类型声明

- 新建 `server/internal/<module>/application/resource_type.go`（模板已生成）：
  - 只需声明 `Type`、`ModelVersion`、类型专属 `AttrSets / Variants / Attrs / IdentityAttrs / Capabilities`；
  - 能力接口按需注册：`WithConnTester` / `WithDeleteGuard` / `WithValidator` / `WithNormalizer` /
    `WithChangeListener` / `WithPoolEvictListener` / `WithResourceDescriber` / `WithOperationTargetProvider` /
    `WithFormHydrator` / `WithTagNodeProvider(key, order, factory)`；
  - 指标接入使用 `WithMetricProvider`（未注册则批量采样报 `ErrMetricProviderNotRegistered`）；
  - 特殊表单控件只认平台级白名单 `sharedControls`（`password` / `tlsMaterial` / `machineSelector`），
    前端同名白名单在 `edit/controls/registry.ts`；新控件两边各加一行即可，没有模块级控件注册通道；
  - 新增 `With*` 钩子必须至少有一个生产调用（`hook_usage_test.go` 会扫零消费者钩子并报红），
    确需预留必须在 `hookAllowlist` 写明理由。

### 2.1 扩展资源子配置 / 子节点（三档接入）

给已有资源类型挂载新的子节点或子配置时，先回答「是否需要独立权限 / 独立访问策略 / 进 `codePath`」
「是否需要独立列表 / 独立权限码 / AI `@` 引用」，再按下表选档（完整步骤与示例见
`docs/design/resource-tree-subnode-architecture-plan.md` §3、§4、§6）：

| 档位 | 适用场景 | 核心做法 |
| --- | --- | --- |
| A 从属节点（借父权限） | 只在前端资源树展示，操作 API 按父资源可达校验（运行期节点，`path` 仅内存态，不进 `codePath`） | 在**子域**新建 `*/resource/childProviders.ts`，注册节点 contributor 与 `registerChildProvider({ id, parentKinds: [父 kind], order, childKinds, loadChildren })`（`loadChildren` 返回带完整 `path` 的节点，禁止自拼 key）；父模块与 `resourceModules.ts` 零改动。高基数节点用 `createPagedChildrenKit`；需要被选择器选到时在 provider 内声明 `selectable`。 |
| B 授权对象型子资源 | 需要独立授权 / 访问策略 / 出现在 `codePath`（如 db 库配置 `22`） | 在 A 的基础上：`consts/resource_type_manifest.go` 登记非 Subject 类型并 `go run ./cmd/contractgen`；子域在 `RegisterType` 时挂 `WithTagNodeProvider(key, order, factory)`，provider 在 `BuildNodes` 中只读地组织 `TreeNodeDescriptor`（层级不限，`Children` 递归任意层：可在 `host.Root` 下追加，或用 `host.FindChild(tagType, code)` / `host.Root.FindDescendant(tagType, code)` 定位任意层父节点后追加；凭证节点由核心 `BuildCertNodeDescriptors` 预填）。节点必须满足投影守卫：`Type` 为 manifest 已登记类型且 `> 0`、`Code` 非空且不含 `/` `\|` 且 ≤ 50 字符、`Name`（空回落 `Code`）≤ 50 字符、同级 `(Type, Code)` 唯一、同一节点不得复用或成环（递归安全上限 256 层，仅防异常深链，不是业务层级限制）、最长父标签路径下 `codePath` ≤ 700 Unicode 字符。 |
| C 受管资源 | 需要统一资源列表、独立权限码 `resource:<key>:save/del`、AI `@` 引用 | 在 B 的基础上：manifest 登记 Subject + Module + 权限码；子域注册 `TypeDef` + `RegisterType`（按需挂 `WithTagNodeProvider`）；新增前端 `ResourceConfig`（列表/表单/动作）并 `registerRefLeaf({ kind, rootResourceTypes: [...] })`；AI 工具面接入资源类型目录。 |

> 标签树不设固定资源层数：权限判定按 `codePath` 前缀继承（祖先覆盖后代），新增更深层授权对象型节点即自动纳入权限模型；真实深度由 `code_path` 列宽（`TagTreeCodePathMaxLen = 700`，资源段最短 `1|a/` 4 字符）自然约束。若某层细粒度已由 access 策略承载（如 `db.table` / `db.column` / `db.row`），不要再重复投影进标签树。

### 2.2 资源标签子树的单写者规则（强制）

- **唯一写者**：`internal/resource/application/tag_projector.go` 的 `ResourceTagProjector`（`ReconcileResource` / `RemoveResource`），内部只经 `tag/application` 的 `ResourceTagWriter.SaveResourceTag` 做整树对账（补缺量、删多量、同步既有节点改名）；`TagTree` / `TagTreeManager` / `TagTreeService` 不再暴露任何资源标签写方法。旧入口 `RelateTagsByCodeAndType` / `UpdateTagName` / `ChangeParentTag` / `DeleteTagByParam` 已删除（`archguard.TestResourceTagTreeSingleWriter` 守卫）。
- **只表达事实**：资源保存/删除由资源应用层投影；从属对象（凭证、库配置、`TagNodeProvider` 子节点等）在**同一事务**内先写/删自己的事实行，再经消费方窄端口 `tag/application.ResourceTagProjector.ReconcileResource(ctx, hostResourceType, hostResourceCode)`（实现为资源应用层 `*resourceAppImpl`）触发宿主整树重算。禁止自拼 `dto.ResourceTag` 或直调 `SaveResourceTag`。
- **事务一致读**：投影重建路径上的读（`ListResourceAuthCerts(ctx,...)`、`TagTreeReader.ListTagPathByTypeAndCode(ctx,...)`、`TagNodeProvider.BuildNodes(ctx,...)` 内的 `SelectByCond` 等）必须使用传入 ctx，否则事务内读不到未提交的变更（SQLite 单连接会直接挂死）。
- **标签管理边界**：`SaveTag` / `Delete` 只允许操作普通标签（`Type == TagTypeTag`）；挂到资源节点下、编辑或删除资源节点一律返回 `ErrResourceTagProtected`（资源节点只能由投影器整树对账维护）。
- **改名/换挂**：资源名、凭证 `username`、库名等显示名变化随整树对账原地同步（`codePath` 与节点 id 稳定），不再有独立的改名/换挂写入口。

## 3. 前端模块入口

- 新建 `frontend/src/views/ops/<module>/resource/index.ts`（模板已生成）：
  - `resourceType: ResourceTypeEnum.<EnumName>.value`（与 manifest 一致）；
  - 通过 `list.rowActions / liveColumns / toolbarActions` 声明类型专属能力，公共列表/抽屉零类型分支；
  - 工作区类动作（打开页签）必须声明 `scope: 'workspace'`，多目标资源提供 `needs` 返回候选；
  - 需要新贡献者/树命令/引用叶子时在模块内自注册，不改公共层。

## 4. i18n 文案（中英成对）

- `frontend/src/i18n/{zh-cn,en}/tag.ts`：增加 `LabelKey`（如 `tag.k8s`）。
- `frontend/src/i18n/{zh-cn,en}/menu.ts`：`menu.resource.<key>.save` / `menu.resource.<key>.del`。
- 守卫：`resourceTypeManifest.test.ts`（manifest ↔ 枚举 ↔ i18n ↔ 菜单权限 ↔ 模块入口）。

## 5. 菜单与权限种子

- 新版本迁移中调用：

```go
saveId, delId, err := migrationx.EnsureResourceTypePermissions(tx, "<key>")
```

  幂等补齐 `resource:<key>:save/del` 按钮（挂在 `/my-resource` 下，缺失回落根节点）；写权限需显式授予角色。
- 如需独立菜单/路由，在迁移中登记 `ui_path` 与 `component`（路由标识从 manifest 的 `Module` 约定）。

## 6. 契约与前端清单生成

```bash
cd server && go run ./cmd/contractgen
```

生成：`frontend/src/views/ops/resource/generated/api-types.ts`、`docs/api/resource-openapi.json`、
`frontend/src/common/resourceTypes.generated.ts`（`ResourceTypeEnum` 与按需加载映射的唯一来源）。

## 7. 测试与自检

```bash
cd server && go test ./internal/resource/... ./internal/pkg/consts/... ./migration/...
cd frontend && pnpm type-check && pnpm vitest run
```

自动守卫覆盖清单各项：

| 检查项 | 守卫位置 |
| --- | --- |
| manifest 自洽（唯一值/键/前缀/权限码/模块） | `server/internal/resource/contractgen/contractgen_test.go` |
| 真实模块 TypeDef 与 manifest 一致、全部主体已注册 | `server/internal/resource/init/onboarding_test.go` |
| 生成物与 manifest 一致 | `contractgen_test.go`（`TestGeneratedResourceTypesIsUpToDate`） |
| 前端枚举/菜单权限 i18n/模块入口 | `frontend/src/views/ops/resource/__tests__/resourceTypeManifest.test.ts` |
| 后端下发 i18n key 中英覆盖 | `frontend/src/views/ops/resource/__tests__/backendLabelKeys.test.ts` |
| 公共层零具体类型分支 | `noTypeBranch.test.ts` / `baseLayerContracts.test.ts` |
| 工作区动作接入契约 | `workspaceContract.test.ts` / `workspaceJump.test.ts` |

## 8. 规模增长时的加载策略

前端 `resource.ts` 不再 eager glob 全部模块：模块入口由 `resourceModules.ts` 按 manifest 的 `Module`
映射按类型/按需动态加载（`ensureResourceModulesLoaded(types?)` / `ensureAllResourceModules()`）。
新增模块只要在 manifest 登记 `Module`，无需改加载器。
