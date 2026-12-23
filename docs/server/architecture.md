---
trigger: always_on
---

# Go 分层架构与目录规范

## 分层目录

```
internal/{module}/
├── api/              # HTTP请求处理、参数绑定、响应返回
│   ├── form/         # 请求表单结构体
│   └── vo/           # 响应视图对象
├── application/      # 业务逻辑编排、事务控制
│   └── dto/          # 数据传输对象
├── domain/           # 核心业务逻辑、实体定义
│   ├── entity/       # 领域实体
│   └── repository/   # 仓储接口定义
├── infra/            # 数据持久化、外部服务调用
│   └── persistence/  # 仓储实现
├── imsg/             # 国际化消息定义
└── init/             # 模块初始化（依赖注册、路由注册）
```

## 命名规范

- **模块/包名**: 小写无分隔符（`machine`, `dbinstance`）
- **文件名**: 小写+下划线（`db.go`, `db_sql_exec.go`）
- **结构体/常量**: PascalCase
- **接口**: 以 `er` 结尾或名词（`Reader`, `Repository`）
- **变量/函数**: camelCase

## IOC 依赖注入

```go
// 1. 定义接口
type Db interface {
    base.App[*entity.Db]
    GetPageList(condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error)
}

// 2. 实现接口并注入依赖
type dbAppImpl struct {
    base.AppImpl[*entity.Db, repository.Db]
    dbInstanceApp Instance       `inject:"T"`  // T=按类型注入
    tagApp        tagapp.TagTree `inject:"T"`
}
var _ Db = (*dbAppImpl)(nil)

// 3. 模块初始化时注册
func init() {
    ioc.Register(&dbAppImpl{})
}
```

## 边界

- ✅ **Always**: 依赖单向流动，上层依赖下层接口，禁止反向依赖
- 🚫 **Never**: 跨层直接调用具体实现，必须通过接口

## 5.9 新增一类资源的接入清单（开闭性）

统一资源模型下，新增第 9、10 类资源（如 consul、etcd、git 仓库等）**不修改** `internal/resource`
核心与已有类型代码，按以下清单作业：

1. **中心元数据 manifest（单一真源）**：在 `server/internal/pkg/consts/resource_type_manifest.go`
   登记一条 `ResourceTypeMeta`（`Value` / `Key` / `EnumName` / `LabelKey` / `Icon` / `IconColor` /
   `TagType` / `Category` / `CodePrefix` / `PermSave` / `PermDelete` / `Module` / `Subject`）。
   `KnownResourceTypes`、`ResourceTypeWithKey()`、权限码 `resource:<key>:<action>`、菜单名称键
   `menu.resource.<key>.<action>`、迁移权限种子与前端类型枚举全部由它派生，不再手工多点同步。
2. **后端类型注册**：在业务模块定义领域投影（`ResourceSnapshot` + `Spec`）与 `TypeDef`（含
   `ModelVersion`、`Attrs`、`Variants`、`Capabilities`）；`init` 中调用
   `resourceapp.RegisterType(def, opts...)`。`Label` / `Icon` / `Category` / `CodePrefix` / `Perm`
   由 manifest 自动补齐（`applyManifestDefaults`），模块只声明类型差异。按需实现并注册：
   `SaveNormalizer` / `SaveValidator` / `DeleteGuard` / `ConnTester` / `ChangeListener` /
   `TagSubtreeBuilder` / `ResourceDescriber` / `OperationTargetProvider` / `MetricProvider`。
   有特殊身份串时在 `internal/pkg/resmodel` 注册命名归一化器，并通过 `IdentityNormalizer` +
   `IdentityVersion` 引用（迁移与运行时共用同一实现）。
3. **表结构与契约生成**：不需要新建表；新增可选属性只改 TypeDef，不走迁移。执行
   `go run ./cmd/contractgen` 同步生成前端契约（`views/ops/resource/generated/api-types.ts`）、
   OpenAPI（`docs/api/resource-openapi.json`）与前端类型清单
   （`common/resourceTypes.generated.ts`，含 `RESOURCE_TYPE_META` / 按值索引表）；漂移由后端
   `contractgen` 测试守卫。
4. **权限与菜单**：权限种子与菜单类型清单从 manifest 派生，仅需在 i18n 补
   `menu.resource.<key>.save/del` 等文案；可通过脚手架生成片段与检查清单：
   `go run ./cmd/resourcegen -value 10 -key k8s -name Kubernetes -module k8s`
   （输出 manifest 片段、i18n 片段与 7 步 checklist，模板位于
   `server/internal/resource/scaffold/templates/`，详细步骤见 `docs/server/resource-type-onboarding.md`）。
5. **前端**：
   - 树侧沿用现有登记（root contributor / 运行期命令）；
   - 新增模块入口 `views/ops/<module>/resource/index.ts`（`defineResourceConfig`），由
     `resourceModules.ts` 的 `import.meta.glob` **按需加载**：列表/编辑按 `/resources/types`
     返回的类型调用 `ensureResourceModulesLoaded(types)`，工作区树等全量场景调用
     `ensureAllResourceModules()`；类型到模块路径的映射来自 manifest 的 `Module` 字段；
   - 管理面板只需在 `ResourceConfig` 声明类型扩展：`list.liveColumns`（运行态列）、
     `list.toolbarActions`、`list.rowActions`（打开已有的终端/文件/SQL/脚本/批处理等运行期组件）；
   - 类型切换列表由 `/resources/types` 的 `viewable` 决定（单一真源在服务端，前端不重复声明
     权限码）；不写列表页、不写编辑组件、不设 SpecSection，类型切换、公共列、筛选、新增/编辑
     抽屉、授权凭证、自定义属性全由通用页与 schema 自动渲染。
6. **测试**：注册表完整性断言自动覆盖新类型；补该类型的保存校验、连接测试、删除守卫单测；若声明
   了 `ResourceDescriber` / `OperationTargetProvider` / `MetricProvider` 补对应断言，并纳入架构
   验收（含测试专用虚拟类型）。

### 前端扩展边界（三级）

1. **普通字段**：直接由 `AttrDef` / `FormSchema` 驱动 `AutoForm` 渲染，不写组件。
2. **共享复合控件**：`AttrDef.Control` 声明控件 key（如 `tlsMaterial`、`password`、
   `machineSelector`），前端在 `edit/controls` 注册一次、全类型复用。
3. **受控业务扩展**：仅在确需类型专属业务交互时，经评审注册可复用扩展组件；禁止在通用页面或
   抽屉里按 `resourceType` 写分支。

### 前端公共层约定

- **契约自动生成**：请求/响应 DTO 与类型元数据（`ResourceTypeDesc` / `ResourceSchemaField` /
  `AttrDefSpec` / `AttrDataTypeCaps` 等）统一由 `server/cmd/contractgen` 从 Go 结构体反射生成
  （`frontend/src/views/ops/resource/generated/api-types.ts` + `docs/api/resource-openapi.json` +
  `frontend/src/common/resourceTypes.generated.ts`），支持匿名嵌入结构体展平（如 `SchemaField`
  嵌入 `formschema.FormField`）与嵌套 `$ref`；前端不得再手写这些接口副本，改后端结构体或
  `consts` manifest 后执行 `go run ./cmd/contractgen`，CI 守卫漂移。前端 `ResourceTypeEnum` /
  `TagResourceTypeEnum` 与类型模块路径映射均由生成清单派生。
- **逻辑与组件分入口**：纯逻辑/类型从 `views/ops/resource`（`index.ts` → `base.ts`）导入，
  SFC 公共组件（`ResourceSelect` / `TreeNodeRow` / `TreeContainer` / `ResourceListPage` /
  `ResourceOpOverlays` / `ResourceEditDrawer`）统一从 `views/ops/resource/ui` 导入，不并入纯逻辑
  barrel，避免把 SFC 依赖图拖进所有逻辑消费者与单测；含 SFC 的控件注册表独立为
  `views/ops/resource/controls.ts`。ops 公共组件同样分入口：纯逻辑从 `views/ops/component`
  （`index.ts`），SFC（`ResourceAuthCertEdit` / `ResourceAuthCertTableEdit` / `TagCodePath` /
  `TagPathItem` / `TagTreeCheck`）统一从 `views/ops/component/ui` 导入。
- **底座零副作用与零具体类型知识**：纯逻辑底座不静态依赖 `@/router`（`resourceOp` 调用时动态
  import，避免 router → 消息组件 → 公共组件 → 资源引导层的初始化环）；`ResourceAuthCertEdit`
  在挂载时动态调用 `ensureAllResourceModules()` 加载资源模块自注册链，避免 ui 入口聚合把整棵
  资源模块树拖给轻量组件消费者；自带键盘语义的面板在根元素标注通用属性 `data-shortcut-local`，
  公共层不识别具体面板类名。
- **按需加载与 composable 拆分**：资源模块入口不再 eager glob，改由 `resourceModules.ts` 按类型
  加载（失败不标记已加载、并发共享在途 Promise、按需加载完成后发布类型缓存，保证动作/运行态列/
  子类型图标解析器先注册再渲染）；大编排组件按职责拆为 composable——列表
  `manage/useResourceList{Columns,Live,Crud,Actions}.ts`、编辑
  `edit/useResourceEditForm.ts` + 纯函数 `edit/resourceForm.ts`、工作区
  `useResourceOpTabs.ts`，SFC 只做组合与模板渲染。
- **派生读数自动失效**：资源增删改/启停成功后发布 `treeEvents` 的 `resource:changed`，
  `model/typeCounts` 订阅后自动失效（活跃作用域静默重取、非活跃作用域清缓存），列表页不再手动
  强制刷新计数。

### 防回退测试

- **注册完整性**：`consts` 元数据派生的可管理类型集合中，每个类型有且仅有一个 TypeDef 且无重复
  注册（放外部测试包/独立包，避免导入环）；`internal/resource/init/onboarding_test.go` 导入全部
  模块后断言启动校验通过且 TypeDef 默认字段与 manifest 一致。
- **无类型硬编码**：对 `internal/resource` 做 AST/grep 检查，出现具体类型常量或 `"machine"`/
  `"db"` 等类型键字面量分支即失败（属性集常量除外）。
- **迁移隔离**：对历史迁移做类型级 AST 检查，引用本次被删除/改字段的实体类型或字段即失败
  （`v1_13` 与 `migrationx` 除外）。
- **前端注册完整性**：vitest 断言 `/resources/types` 返回的每个类型在 `resourceRegistry` 中都有
  配置，且都能在统一管理页与抽屉渲染；`ResourceListPage` / `ResourceEditDrawer` 内无
  `resourceType === 具体类型` 分支。`resourceTypeManifest.test.ts` 校验生成 manifest ↔
  `ResourceTypeEnum` / `TagResourceTypeEnum` / i18n 菜单权限键 / 模块入口 `resourceType` / 注册表
  全等；`baseLayerContracts.test.ts` 守卫资源模块入口保持按需加载（禁止 eager glob）。
