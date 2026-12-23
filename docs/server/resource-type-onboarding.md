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
    `WithFormHydrator` / `WithTagSubtreeBuilder`；
  - 指标接入使用 `WithMetricProvider`（未注册则批量采样报 `ErrMetricProviderNotRegistered`）；
  - 特殊表单控件只认平台级白名单 `sharedControls`（`password` / `tlsMaterial` / `machineSelector`），
    前端同名白名单在 `edit/controls/registry.ts`；新控件两边各加一行即可，没有模块级控件注册通道；
  - 新增 `With*` 钩子必须至少有一个生产调用（`hook_usage_test.go` 会扫零消费者钩子并报红），
    确需预留必须在 `hookAllowlist` 写明理由。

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
