# 运维资源统一建模实施方案

> 范围：把 8 类运维资源（机器、数据库实例、Redis、Mongo、ES、容器、Kafka、Milvus）收敛到一张资源主表，并引入「模型驱动的属性定义」，用一份定义统一驱动表单、校验、敏感字段处理、可检索属性与变更记录。
>
> 本文是实施蓝本：给出现状取证、目标模型、表结构、后端接缝、数据迁移、前端改造、分阶段任务、测试与验收口径。所有文件路径均以仓库根目录为基准。
>
> **实施偏差以第 13 节为准**：前文部分早期设计（如手写列清单 `ResourcePublicColumns`、`ExtraMap` 等）已在落地与复审中调整，凡与第 13 节冲突处均按第 13 节执行。

---

## 0. 结论速览

| 项 | 决定 |
|---|---|
| 存储形态 | `t_resource` 一张主表 = 公共物理列 + `extra`（类型专属配置与自定义属性） |
| 敏感数据 | 不新建密文表：登录账号类（含 kafka、mongo 的账号口令）统一进现有授权凭证表 `t_resource_auth_cert`；代理口令、TLS 证书这类连接配置敏感项进主表的 `secret_attrs` 密文列；`extra` 中永不出现敏感值 |
| 类型定义 | 内置类型的属性定义**只写在代码里**（启动时注册）；数据库只存用户的**自定义属性**定义 |
| 模型组合 | 不用继承树：公共属性按「属性集」组合（`AttrSets`），类型差异用 variant 与条件属性表达；存储不分表 |
| 扩展机制 | 能力用「可选接口 + 注册选项」挂到类型上，未实现即关闭；新增类型只注册不改核心（开闭原则，见 5.3、5.9） |
| 命名空间 | `extra` 顶层只放内置属性；用户自定义属性一律放在 `extra.custom` 下，两类键永不相交 |
| 可检索属性 | 写入时展开到 `t_resource_attr_index`，筛选与唯一约束只走普通索引，不依赖任何 JSON 函数（MySQL 与 SQLite 行为一致） |
| 并发控制 | 不引入数据库行锁与单行乐观锁（SQLite 默认方言会静默丢弃 `FOR UPDATE`；资源平台是 ToB 低频并发场景，不会多人同时编辑同一资源）：创建去重靠 `(type, identity_key, alive_token)` 唯一索引兜底；编辑在保存事务内读旧行合并后写回（读-改-写），极端并发以后提交为准，属可接受口径 |
| 索引维护 | 可检索/唯一属性写入时重建 `t_resource_attr_index`；定义变更的「重建中」状态落库（`t_resource_type_state`），多实例保存与筛选 fail-closed |
| 动态权限 | 资源 API 的权限码按请求解析（新增取请求 type；修改/删除/启停/详情/已有资源 test-conn 取库中旧行 type），通过请求级权限字段校验，不修改路由级共享 `Conf`；统一权限码 `resource:<type>:save/del` |
| 身份与主键 | **code 是资源唯一业务身份**：所有持久化关联（含新表与现有表）、外部 API 路径与契约、跨模块调用统一用 code；自增 `id` 仅是 `t_resource` 的内部代理主键，不出现在接口与关联表中；资源管理身份（`t_resource.code`）与业务操作目标（如 `t_db.code`、物理库名）分层，不强行合并 |
| 版本与演进 | 模型结构用 `ModelVersion`；表单/属性用 `schemaVersion`；身份算法用 `IdentityVersion`（`resmodel` 按版本冻结）；连接池按连接配置指纹失效（见 2.3） |
| 迁移策略 | 保留 8 类资源的原 code 不变；引用表改为 code 列并按旧资源表回填，不再做新旧 id 映射 |
| 前端形态 | **资源维护入口保持在「资源-资源树」（`/tag/tag-trees`）**：左侧标签树 + 右侧**单一统一资源列表**（跨类型混排，不再按类型拆页签；类型在筛选条中选择，默认全部类型）+ 单一编辑抽屉（**新增时在表单内选择资源类型**）；取消每类一套列表页/编辑组件，类型差异全部由 TypeDef/schema 与 ResourceConfig 声明驱动（见第 7 节）；「我的资源」（`ResourceOp`）保持原有左树 + 运行期操作页签职责，不承载资源管理 |
| 兼容策略 | 零兼容：旧表、旧实体、旧仓储、旧 CRUD 路由、旧编辑组件同批删除 |
| 本期不做 | 资源关系/拓扑、用户自定义资源类型（只预留表结构与编号区间，见第 11 节） |

---

## 1. 现状取证

### 1.1 八张资源表

| 类型（consts） | 表 | 实体 | 公共字段之外的专属字段 | 嵌入 ExtraData | 现有去重条件 |
|---|---|---|---|---|---|
| Machine=1 | t_machine | `server/internal/machine/domain/entity/machine.go` | protocol、ip、port、status、enable_recorder | ✓（ciphers、keyExchanges、proxy*） | ip+port+隧道 |
| DbInstance=2 | t_db_instance | `server/internal/db/domain/entity/db_instance.go` | type、host、port、network、params、tls_material | ✓（tls*、sid、serviceName…） | host+port+隧道 |
| Redis=3 | t_redis | `server/internal/redis/domain/entity/redis.go` | host（可为地址列表或 `master=地址`）、mode、db | ✗ | host+隧道 |
| Mongo=4 | t_mongo | `server/internal/mongo/domain/entity/mongo.go` | uri（可能含明文口令） | ✗ | uri+隧道 |
| EsInstance=6 | t_es_instance | `server/internal/es/domain/entity/es_instance.go` | protocol、host、port、network、version | ✗ | host+port+隧道 |
| Container=7 | t_container | `server/internal/docker/domain/entity/contrainer.go` | addr | ✓ | addr |
| MqKafka=8 | t_kafka | `server/internal/mq/kafka/domain/entity/kafka.go` | hosts、username、password（**明文**）、sasl_mechanism | ✗ | hosts+隧道 |
| Milvus=9 | t_milvus | `server/internal/milvus/domain/entity/milvus.go` | host、database | ✗ | host+隧道 |

除容器外，其余 7 类都有 `ssh_tunnel_machine_id`，且都指向机器。

### 1.2 已经按 code 统一的部分（迁移不受影响）

- 标签树 `t_tag_tree`：codePath 形如 `标签/类型|code/`（`server/internal/tag/domain/entity/tag_tree.go`）。
- 授权凭证 `t_resource_auth_cert`：按 `resource_code + resource_type` 关联。
- 对象级授权策略 `t_resource_policy`（实体 `PolicyRecord`，`server/internal/access/domain/entity/policy_record.go`）：`scope_ref` 存资源 code 或标签路径。
- 资源操作日志 `t_resource_op_log`、计划任务执行记录 `t_machine_cron_job_exec.machine_code`：都存 code。

### 1.3 现状按 id 引用资源的位置（迁移统一改为 code）

现有 8 类资源表都有 `code` 列（机器为 `stringx.Rand(12)` 含大写，其余 7 类为 `stringx.RandLower(10)`，均进入标签树 code_path），只是大部分关联表仍存数字 id。本次全部改为 code，并把 `t_resource.code` 约束为**跨类型全局唯一**（迁移前按大小写不敏感校验 8 张旧表 code 非空且全局无重复，否则 fail-closed；生成 code 撞唯一冲突时重试）。这样 access_policy、告警事件、API 路径等只持有 code 的位置也不会因跨类型碰撞而歧义：

| 引用方 | 旧字段 | 指向 | 改为 |
|---|---|---|---|
| 7 类资源 | ssh_tunnel_machine_id | 机器 | `ssh_tunnel_machine_code`（旧值 ≤0（0 或 -1）表示不走隧道，迁移统一为空串） |
| t_machine_file / t_machine_script / t_machine_term_op / t_machine_metric / t_machine_probe / t_machine_exec_task | machine_id | 机器 | `machine_code varchar(32) not null default ''`（脚本公共值 0 → 空串；查询统一 `machine_code = '' OR machine_code = ?`） |
| t_db | instance_id | 数据库实例 | `instance_code` |
| t_db_mask_column | instance_id（已有 db_code） | 数据库实例 | `instance_code`，保留 `db_code` |
| t_db_metric_sample | instance_id | 数据库实例 | `instance_code` |
| t_db_schema_baseline | instance_id、db_id | 数据库实例、t_db 库 | `instance_code`、`db_code` |
| t_db_ai_term / t_db_sql / t_db_sql_exec | db_id | t_db 库 | `db_code` |
| t_db_transfer_task | src_db_id / target_db_id（已有 src_db_code / target_db_code；迁到文件 mode=2 时 target 可为空） | t_db 库 | 删除 id 列，以已有 code 为唯一关联（空值按 t_db 回填；target_db_type 保留用于导出 SQL） |
| t_db_data_sync_task | src_db_id / target_db_id（已有 src_db_code / target_db_code） | t_db 库 | 删除 id 列，以已有 code 为唯一关联（空值按 t_db 回填） |
| t_alert_event | resource_type + resource_id | 任意类型 | `resource_type + resource_code` |
| t_alert_rule | scope_type=1 时 scope_value=资源数字 id | 任意类型 | scope_value 存资源 code |
| t_label_binding | target_type + target_id | 资源/非资源多态目标 | `target_type + target_code varchar(64)`；运维资源统一 `target_type='resource'` + `target_code=资源 code`（code 全局唯一），非资源目标（告警规则等）保留原 `target_type`、`target_code` 存十进制 id 字符串 |
| t_aiops_trigger.match_cond（JSON） | resourceType + resourceIds（数字） | 任意类型 | `resourceType + resourceCodes`（字符串数组） |
| t_flow_procinst.biz_form（JSON） | `redis_run_cmd_flow` 的 `id`（Redis）；`db_sql_exec_flow` / `db_export_flow` 的 `dbId`（t_db 库） | Redis、t_db 库 | 改写为 `code` / `dbCode`（保留其余键，在途审批工单同样生效；无法解析则 fail-closed 列出工单 id） |
| t_aiops_task.extra.instructionSegments[].extra、t_aiops_trigger 内联配置（JSON） | resourceType + `id` | 任意类型 | 改写为 `code`（保留其余键）；新写入只带 `code` |
| t_ai_turn_item.payload（JSON） | ContentSegment.extra 中的 `id` | 任意类型 | 历史快照仅展示：保留原样并补写 `code`；新写入只带 `code` |
| t_aiops_proposal.params（JSON） | 工具参数中的 `machineId` / `dbId` | 机器、t_db 库 | 待审批提案改写为 `machineCode` / `dbCode`；无法解析则 fail-closed 列出提案 id |
| 运行期连接池 | redis/mongo/kafka 按资源 id 组键 | — | 改为按资源 code 组键，且缓存键包含连接配置指纹，防止配置变更后命中旧连接 |
| 前端本地缓存 | 按实例 id 组键的缓存 | — | 改用 code 组键并升级/废弃旧缓存键（见 7.6） |

> **迁移前必须做全仓持久化 id 引用穷举**：上表是当前已核对的清单，实施时以「全仓 grep 所有 JSON/Extra 列中的 `machineId`/`dbId`/`resourceId`/`instanceId`/`id`」再复核一遍，新增命中项按同口径处理，避免遗漏在途业务数据（如审批单、AI 任务/会话/提案）。

> 补充核对结论：① `t_alert_silence` / `t_alert_inhibition` / `t_alert_escalation` 不含资源数字 id 引用（告警侧只有 `t_alert_rule.scope_value` 与 `t_alert_event.resource_id`），不在改造范围；② `machine/domain/entity/machine_monitor.go` 无 `TableName`、无引用，属死代码，随旧实体一并删除；③ 非表引用点同样纳入改造：AI 工具入参 schema（`ai/tools/monitor/monitor.go` 的 `ResourceId`、`ai/tools/dbtool/*.go` 的 `DbId`、`ai/tools/machinetool/command_exec.go` 的 `MachineId`）、`db/api/form/{db_column_acl,db_table_acl,db_sql_draft}.go` 与 `db/application/dto/acl.go` 的 `DbId`、`machine/api/form` 的批量 `MachineIds`、`db/domain/entity/query.go` 的 `AccessibleInstanceIds/AccessibleDbIds/ScopeDbIds`。

`t_db` 库表保留为独立表（不并入 t_resource），但它的 `id` 同样只是内部主键、`code` 是稳定业务身份：上表所有引用 `t_db.id` 的表一律改存 `db_code` 并删除旧 `*_db_id` 列；db 模块的 API/VO/查询条件中对外使用的 `dbId` 也同步改为 `dbCode`（内部分页排序仍可用内部 id，不对外暴露）。

**数据库三层身份必须分开**：`instanceCode`（`t_resource.code`，type=2 的数据库实例，用于实例管理、健康检查、指标、连接配置）、`dbCode`（`t_db.code`，数据库资源，用于 SQL 执行、同步/迁移、脱敏、基线、AI 数据库工具）、`dbName`（物理数据库名）。统一资源模块只管理第一种；后两种仍归 db 模块。告警评估对象是数据库实例（`instanceCode`），AI 数据库资源目录与 SQL 工具目标是数据库资源（`dbCode`），不得混用同一标识。

> `t_db.code` **不建数据库唯一索引**：沿用业务层查重口径——生成后 `Exists` 查重、撞则重试；`RandLower(10)` 随机串冲突概率极低且库数量有限，不为它增加索引写放大。但 `dbCode` 是 SQL/同步/迁移/脱敏/基线的唯一定位依据，**迁移前必须校验存量 `t_db.code` 非空且唯一，存在空值或重复时 fail-closed 并列出待消歧记录**（不自动改 code，也不允许带着重复升级）；运行时按 code 定位命中多条时返回业务错误并记录告警，**不得取首条**。`t_resource.code` 的跨类型全局唯一仍由数据库唯一索引兜底（见 3.1、4.5）。`t_machine_cron_job` / `t_machine_cron_job_exec` 既有 `machine_code` 已经是 code 关联，无需改造；同步日志/迁移文件表只引用任务 id，不直接引用资源。

其他未统一的新表也直接按 code 引用：`t_resource_attr_index.resource_code`、`t_resource_change.resource_code`、`t_resource.ssh_tunnel_machine_code`。

### 1.4 各模块重复实现的部分

- 8 个 application 都实现了相同的 `Save → 去重 → 生成 code → Insert/Update → RelateAuthCert → SaveResourceTag` 和 `Delete → 解绑凭证 → 删标签 → 关连接池`。
- 8 个 api 层都是「列表按 `GetAccountTags` 收敛 code → 分页查询 → 转换 VO」。
- 权限码不一致：机器保存用 `machine:update`，db 实例用 `db:save`，mongo 用 `mongo:save/del`；**redis、es、kafka、milvus 的保存和删除路由没有权限码**（`server/internal/{redis,es,mq/kafka,milvus}/api/*.go`）。
- 两处安全缺口：kafka 密码明文落库，且列表 VO（`server/internal/mq/kafka/api/vo/kafka.go`）把 `password` 回给前端；mongo 连接串明文落库。
- 授权凭证接入不一致：机器、db、redis、es、milvus 走 `t_resource_auth_cert`；kafka 把账号口令存在自己的表里，mongo 把账号口令嵌在连接串里，容器没有凭证。这也是上面两处明文问题的根源。

---

## 2. 目标模型

### 2.1 三层结构

```
┌──────────────────────── 模型层（代码注册 + 自定义属性表）────────────────────────┐
│ 公共属性集 common  ：name / remark / status / 标签 / 自定义属性(extra.custom)       │
│ 公共属性集（可自由组合）：地址(host/port)、子类型(variant)、隧道(sshTunnelMachineCode)…   │
│ 具体类型（各自声明「组合哪些属性集」+ 自身属性，无继承关系）：                      │
│   machine  db  redis  mongo  es  container  kafka  milvus                         │
└──────────────────────────────────────────────────────────────────────────────────┘
┌──────────────────────── 存储层（与模型组合方式无关）────────────────────────────┐
│ t_resource（主表，含 secret_attrs 密文列） + t_resource_attr_index（检索）         │
│ + t_resource_attr_def（自定义属性定义） + t_resource_change（变更记录）            │
│ 登录账号复用现有 t_resource_auth_cert，不新建                                     │
└──────────────────────────────────────────────────────────────────────────────────┘
┌──────────────────────── 行为层（仍在各业务模块）─────────────────────────────────┐
│ 连接测试、保存前校验、删除守卫、连接池释放、终端/SQL/Redis 控制台等               │
│ 以「可选接口 + 注册选项」注册到资源类型上，资源模块按注册结果判空调用               │
└──────────────────────────────────────────────────────────────────────────────────┘
```

### 2.2 设计原则

1. **单一真源**
   - 内置属性定义只在代码里；自定义属性定义只在 `t_resource_attr_def`。
   - 属性值只在 `extra`（非敏感）或 `secret_attrs`（敏感）；登录账号只在授权凭证表。
   - 检索索引只是派生数据，随写入重建，不作为真源。
2. **敏感值不进 extra**。这样 `extra` 可以原样随 VO 和审计日志输出，不再需要每个模块各自写剔除逻辑。
3. **只有查询维度才是物理列**。判据沿用项目约定：出现在 WHERE / ORDER BY / 聚合里的字段才建列。
4. **行为仍归各业务模块**。资源模块不 import 任何业务模块，由业务模块在初始化时注册自身类型（依赖方向：machine → resource）。
5. **fail-closed**：属性定义缺失、密文解不开、未知取值一律报错，不静默降级。
6. **稳定身份是 code，id 只是内部代理键**。持久化关联（新老表、指针列、JSON 字段）、对外 API 契约、跨模块调用一律用 code；`t_resource.id` 只给 ORM 与分页排序用，不出现在任何接口响应/请求与关联表中。code 由服务端生成、只读不可修改。**资源管理身份与业务操作目标分层**：`t_resource.code` 只标识统一管理的资源对象；数据库实例（`instanceCode`）、数据库资源（`dbCode`）、物理库（`dbName`）等业务目标由所属业务模块定义，不强行压成一个身份。
7. **对扩展开放、对修改关闭**：新增一类资源 = 注册一个 TypeDef + 按需实现若干可选接口；资源核心（表、保存流程、列表、表单编译、树计数、AI 目录、告警取数）不需要为某个类型写分支。每出现一个 `type == X` 分支都视为设计回退。能力扩展优先新增可选接口；复杂业务交互走受控业务扩展，不把通用 Schema 演变成通用编程语言。
8. **身份派生与迁移算法单源**：身份归一化、`identity_key`/`uniq_hash` 哈希、变体默认值、code 前缀与密文格式放在与业务无关的 `internal/pkg/resmodel` 中，运行时与迁移共用；`migrationx` 只冻结数据表（旧表快照、类型映射），不复制算法，避免迁移写入的派生值与运行时重新计算的值分叉。**算法按 `IdentityVersion` 冻结发布**：已发布版本不可修改，新版本并行保留旧版本供历史迁移重放，禁止直接改旧版本算法。
9. **版本分层**：模型结构用 `ModelVersion`；表单与属性定义用 `schemaVersion`；身份归一化用 `IdentityVersion`；运行期连接池用连接配置指纹。各版本职责不混用，详见 2.3；单条资源不维护并发版本号（ToB 低频并发，编辑以保存事务内读-改-写合并，见 2.3）。

### 2.3 模型演进与版本策略

方案必须支持未来持续迭代，而不仅是本次迁移。五类版本各司其职：

| 版本 | 作用域 | 变更规则 |
|---|---|---|
| `ModelVersion`（TypeDef） | 单个内置类型的数据结构 | 兼容新增可选属性不改版本；属性重命名、类型变化、variant 废弃、默认值语义变化必须递增，并提供升级映射 |
| `schemaVersion` | 类型 + 属性定义集合 | 由内置 `ModelVersion` 与自定义属性定义的最大更新时间/内容哈希计算，供前端缓存失效与保存请求校验模型版本 |
| `IdentityVersion` | 身份归一化与哈希算法 | 已发布版本冻结在 `resmodel`；算法调整发布新版本，保存按当前版本计算，迁移/重算显式指定版本，重算前预检冲突 |
| 连接配置指纹 | 运行期连接池/隧道池 | 由连接相关字段与凭证版本计算；只有连接语义变化才失效，修改名称/备注不重建连接 |

演进规则：
- 新增可选属性、增加 variant、增加可检索自定义属性：向后兼容，不强制迁移存量。
- 属性重命名、类型变更、variant 废弃、内置属性删除：必须提供显式升级策略（数据映射、默认值、冲突处理），不得静默丢失存量值；删除内置属性前必须完成存量清理或转换，并同步更新 `ModelVersion`。
- 身份算法升级：保留旧版本归一化器与哈希版本标识；`identity_key` 仍为单列时，升级迁移必须按新版本重算并校验唯一冲突，失败 fail-closed。
- 历史迁移只调用其发布时冻结的算法版本，不随当前最新版本变化。
- 保存请求可携带 `schemaVersion`；服务端发现与当前类型版本不一致时拒绝保存并返回最新 schema，避免用旧表单覆盖新模型数据。

---

## 3. 表结构

> 字段长度按现有最大值取整。`t_resource` 嵌入 `model.Model`（审计列 + 逻辑删除）；`t_resource_change` 用 `model.CreateModelNLD`；`t_resource_attr_def`、`t_resource_attr_index`、`t_resource_type_state` 是硬删除表（只保留 `model.IdModel` 与必要审计列，不设 `is_deleted`——否则唯一索引会被软删行占住，见 3.3/3.4）。

### 3.1 t_resource（资源主表）

| 列 | 类型 | 约束 | 说明 |
|---|---|---|---|
| id | bigint | PK 自增 | **内部代理主键**，仅用于 ORM 更新与列表默认排序，不对外暴露、不被其他表引用、迁移不要求保留原值 |
| type | tinyint | not null | 复用 `consts.ResourceType*` 数值，与标签树 `TagType` 同值，不做二次映射 |
| code | varchar(32) | not null，唯一 (code) | 稳定编码，**全局唯一业务身份**（跨资源类型不重复）；既有资源保留原 code，新建资源按 4.5 前缀约定 `<prefix>_<RandLower(10)>` 生成；标签树、授权凭证、授权策略、所有关联表与 API 路径均按它关联；服务端生成、禁止修改 |
| name | varchar(255) | not null | 沿用现有最大值 255（原 32/50/255 不一），不缩窄存量数据 |
| variant | varchar(32) | index (type, variant) | 子类型：机器协议 ssh/rdp/vnc、db 方言、redis 模式、es 协议；其余为空 |
| host | varchar(500) | index (type, host) | 地址展示与搜索；kafka/redis 可以是地址列表；mongo 存脱敏后的连接串 |
| port | int | | 无端口的类型为 0 |
| ssh_tunnel_machine_code | varchar(32) | index (ssh_tunnel_machine_code)（跨类型反查引用）；index (type, ssh_tunnel_machine_code)（列表按类型过滤） | 跳板机器的资源 code，空串表示不走隧道；通用校验必须指向存活的 machine 且不能指向自身；machine 的隧道环路由 SaveValidator 校验 |
| status | tinyint | not null default 1 | 1 启用 / -1 停用；只有声明「可启停」能力的类型才开放修改 |
| identity_key | char(64) | not null default ''，唯一 (type, identity_key, alive_token) | 去重指纹（派生列，见 4.4）；唯一索引兜底并发重复创建 |
| alive_token | bigint | not null default 0 | 未删除行为 0；软删除时置为本行 id。使同指纹记录删除后可重建，又不会多条待删除行撞唯一索引 |
| remark | varchar(255) | | |
| extra | text | | 顶层键 = 内置属性值（保持原键名）；`custom` 对象 = 自定义属性值。不含任何敏感值 |
| secret_attrs | mediumtext（SQLite 为 text） | `json:"-"` | 连接配置类敏感属性：所有 secret 属性组成一个 JSON，整体 AES 加密后存放。列表与详情查询都不 select 该列，见 3.2 |
| secret_keys | text | | 已配置的 secret 属性键名清单（逗号分隔，只有键名，不是敏感值；上限与自定义属性数量匹配，避免 50 个键超 varchar(500)），供 `secretsConfigured` 直接返回，避免读详情时解密 |

`extra` 使用 `text`（MySQL 上限 65535 字节，按字节计；单条序列化上限按 60KB 校验，超出报错），原因是自定义属性会让 JSON 变长。**无需修改 `pkg/model`**：`Resource` 是新实体，在资源模块内声明自己的 `Extra` 字段类型（`collx.M` + `gorm:"type:text"`）及同名读写方法即可；全局 `model.ExtraData` 保持 `varchar(2000)` 不动，不扩大公共包影响面。

**name 长度与标签树一致性**：`t_tag_tree.name` 现为 `varchar(50)`（`server/internal/tag/domain/entity/tag_tree.go`），而本表放宽到 255；保存/改名会经 `tagApp.UpdateTagName` 与 `tagApp.SaveResourceTag` 写标签节点。迁移必须同批把 `t_tag_tree.name` 扩为 `varchar(255)`（见 6.3 步骤 1），否则 51–255 字符的名称在 MySQL 严格模式写入报错/截断，而 SQLite 不报错、测试掩盖。

### 3.2 敏感值的归属（不新建密文表）

敏感值按语义分为两类，分别存到已有的位置：

| 类别 | 判据 | 存放位置 | 本期涉及 |
|---|---|---|---|
| 登录账号 | 表示「以谁的身份连接资源」：有用户名、口令或私钥；一个资源可以有多个账号；需要按团队授权到具体账号 | `t_resource_auth_cert`（复用现有授权凭证体系） | 已接入：机器、db、redis、es、milvus。**本次新接入：kafka、mongo** |
| 连接配置中的敏感项 | 属于资源本身的连接参数，不代表任何身份，也不单独授权 | `t_resource.secret_attrs` 密文列 | 机器 SOCKS5 代理口令、db TLS 证书材料，以及用户定义的 secret 类型自定义属性 |

**凭证 extra 中的既有加密扩展字段（本期保持现状，不并入 `secret_attrs`）**：redis 哨兵节点口令 `redisNodePassword` 与私钥 `passphrase` 由 `ResourceAuthCert` 既有机制加密后存在授权凭证 `extra` 中，不属于连接配置类，也不受 `secretsConfigured`/`secretsClear` 管理。约束：① 凭证列表接口与详情 VO 不得回显凭证 extra 中的这两个键（`CiphertextClear` 同步清空 `passphrase` 与 `redisNodePassword`，`toVO` 丢弃凭证 `ExtraData`，并加单测断言）；② 凭证编辑弹窗在 redis 资源凭证下提供「哨兵节点口令」输入（仅详情接口 `detail` 回显明文，受 `authcert:showciphertext` 权限约束），保存时口令留空沿用旧密文（`RelateAuthCert`），资源测试连接同理（`TestConn` 只补请求里留空的敏感字段）；③ 若未来要纳入统一 secret 属性，须另立迁移，本期不做。

**连接配置类敏感项为什么不放授权凭证表**
- 授权凭证会作为资源的子节点挂进标签树（`类型|code/5|凭证名/`），可以单独授权给团队，连接时按默认、特权等类型挑选。代理口令和 TLS 的 CA 证书不是"一个账号"，放进去后会作为可选账号出现在资源树和授权配置里，语义不对。
- 凭证名全局唯一，一个资源可以挂多条；连接配置则是每个资源只有一份。

**为什么不放 extra（即使加密）**
- extra 会随列表 VO、审计日志、`MachineInfo` 等结构输出。敏感值放在里面，就必须在每个出口逐一剔除。项目里已经出现过"表单与实体共享同一个 extra map，剔除敏感值时连带删掉待加密明文"的缺陷。
- TLS 材料单份 3~5KB，放进 extra 会让每次列表查询都带上这部分数据。

**为什么用一列而不是一张表**
- 每个资源最多一份，只按资源 code 读写，没有按 key 单独查询的需求。用一列就够，少一次关联，也少一套仓储。
- 做法与 db 实例现有的 `tls_material` 列一致：整个 JSON 用 AES 加密，字段标 `json:"-"`。

**secret_attrs 的读写规则**（统一在资源模块实现，各类型不再各写一遍）
- 读接口只返回 `secretsConfigured: ["proxyPassword", ...]`（从 `secret_keys` 列读取，仅键名），不返回密文；列表、详情、导出均不读取 `secret_attrs`。
- 写入语义：
  - 留空：沿用库里的旧值；
  - `secretsClear: ["proxyPassword"]`：显式清空，一次性指令，不落库；
  - 同一个 key 既给了新值又要求清空：报错。
- `secret_attrs` 解密后的每个值都是**明文值**（如 `tlsMaterial` 为证书材料 JSON 原文，不是密文）；旧列 `tls_material`、旧 extra 里已加密的 `proxyPassword` 在迁移时必须先解密为明文再并入整体加密，禁止把旧密文当明文塞入导致双层加密。
- 并发正确性**不依赖行锁，也不引入单行乐观锁**：资源平台是 ToB 低频并发场景（运维个别操作），不做「多人同时编辑同一资源」的 CAS 防护；保存事务内按 code 读取旧行并做读-改-写合并（含密文合并），单行字段不会写一半，极端并发下后提交覆盖先提交，属可接受口径。SQLite 是本仓默认方言且驱动会静默丢弃 `FOR UPDATE`，因此任何路径都不得以 `SELECT ... FOR UPDATE` 作为正确性依据。
- 解密入口统一为 `resentity.SecretsOf(r *Resource)`：解密的是入参 `Resource` 内存中的 `secret_attrs`（不是按 code 再查库），因此持久化行、保存校验、连接测试与 dry-run 合并后的临时资源共用同一入口；只有 `SaveValidator`（如 db TLS 计算指纹）、`ConnTester` 与各模块连接构建函数按需调用，列表/详情路径不解密。
- `secretsClear` 里未配置的键幂等忽略；既不在请求 `secrets` 也不在当前类型 secret 属性定义中的未知键直接报错；`secret` 类型自定义属性禁止设置 `default_value`。

### 3.3 t_resource_attr_def（自定义属性定义）

| 列 | 类型 | 说明 |
|---|---|---|
| resource_type | tinyint | 所属类型；0 表示所有类型通用 |
| attr_key | varchar(32) | 正则 `^[a-z][a-zA-Z0-9_]{0,31}$`（首字符小写字母，长度 1..32，字符集与资源 code 的 `^[A-Za-z0-9_]+$` 一致，便于 `attr.<key>` 解析）；与该类型的内置属性 key 冲突则拒绝。**创建后不可修改** |
| label | varchar(64) | 用户输入的原文，前端按 `rawLabel` 展示，不走 i18n |
| data_type | varchar(16) | 见 3.6 |
| required | tinyint | |
| unique_attr | tinyint | 同类型内唯一，需同时开启可检索 |
| searchable | tinyint | 是否写入检索索引并出现在列表筛选里 |
| list_visible | tinyint | 是否作为列表列展示 |
| group_key | varchar(32) | 表单分组 |
| sort | int | |
| options | text | 枚举项 JSON：`[{"value":"prod","label":"生产"}]` |
| rules | varchar(500) | 校验 JSON：`{"pattern":"","minLength":0,"maxLength":0,"min":0,"max":0}` |
| default_value | varchar(1000) | |
| description | varchar(255) | 控件下方的说明文字 |

唯一约束：`(resource_type, attr_key)` 唯一。**本表不嵌入 `model.Model`**（不设 `is_deleted`）：只保留 `model.IdModel` 与创建/更新审计列，删除一律物理删除并同步清理值，避免软删除行挡住同名属性重建；若误嵌 `model.Model`，唯一索引会被软删行永久占住。

定义变更规则（管理接口直接约束，不靠调用方自觉）：
- 通用定义（`resource_type=0`）对全部类型生效；运行时合并视图 = 通用定义 ∪ 该类型定义，两者同名已在创建/修改时双向拒绝，不存在优先级问题。
- `attr_key`、`data_type` 创建后不可改；要改类型只能删了重建。
- `searchable` / `unique_attr` 变更统一按维护任务规则执行（开启 unique 前必须校验存量值无重复，重复则拒绝并返回重复样例）。
- `required` 只约束之后的保存，不回填也不追溯校验存量；删除定义时从所有该类型的 `extra.custom` 中删除该键（分批执行，不整表重写）。
- 自定义属性 key 不得与「该类型内置属性 key」「通用内置属性 key」或 `extra` 保留命名空间 `custom` 重名；同理，通用自定义属性（resource_type=0）与具体类型自定义属性对同一类型构成同一命名空间，创建/修改必须双向查重拒绝同名；启动自检时若代码新增的内置 key 与存量自定义 key 冲突，直接启动失败并指明冲突列表（fail-closed，宁可阻断也不静默丢值）。
- 数据类型约束：`secret` 不能开启 searchable / unique_attr / list_visible（避免把密文列入检索或列表），且禁止 `default_value`；`text` 不能 searchable；`multiEnum`、`tags` 等多值类型不能 unique_attr；searchable 的字符串类属性长度上限 255（配置时拒绝，保存时同样按该上限校验取值，超长报错而不是截断）。`unique_attr` 仅限单值、非 secret 且已开启 searchable 的类型。
- 定义变更走维护任务：`taskx.RunGuard` 只做运行期互斥加速，**不作为多实例正确性依据**；开启 searchable/unique 时先把该类型状态置为「重建中」（见下方状态表）并递增 `schema_version`，重建索引并校验无重复后才置回 ready，期间该类型的资源保存与按该属性的筛选 fail-closed 拒绝（防止并发写出未索引/重复值）。
- 由开变关的语义分开处理：关闭 `searchable` 时若 `unique_attr` 仍开启必须拒绝（或同事务先关 unique 再删索引行）；仅关闭 `unique_attr` 时**不删索引行**，只把该属性索引行的 `uniq_hash` 置 NULL，保留检索能力。删除定义时分批清理 `extra.custom`、若为 secret 类型同时清理 `secret_attrs`/`secret_keys` 与索引行。

「索引重建中」状态必须**落库**（进程内标记无法覆盖多实例，重启即丢）：新增小表 `t_resource_type_state`：

| 列 | 类型 | 说明 |
|---|---|---|
| resource_type | tinyint PK | 具体类型；全局属性（type=0）的维护对每个具体类型各写一行 |
| schema_version | bigint | 当前生效的模型版本（内置 `ModelVersion` + 自定义属性定义聚合哈希/版本号） |
| state | tinyint | 1 ready / 2 rebuilding / 3 failed |
| task_key | varchar(64) | 维护任务标识（幂等键，重启/多实例去重用） |
| cursor | varchar(128) | 分批重建已处理到的位置（主键游标/最后 code），支持中断续跑 |
| last_error | varchar(500) | 最近失败原因（脱敏） |
| started_at / finished_at / updated_at | datetime | 重建起止与状态更新时间 |

- 保存与 `attr.<key>` 筛选入口：事务开始读取状态与 `schema_version`；状态非 ready（rebuilding/failed）直接拒绝。写入时以「状态仍为 ready 且 `schema_version` 未变」作为提交前提（条件更新或同事务重读校验），保证模型切换期间不会按旧定义写入。只做「事务外/内各读一次」不足以阻止并发切换，必须与写入在同一事务裁决。
- 重建任务按 `task_key` 幂等：可中断续跑（`cursor` 记录进度）、失败置 failed 并记录脱敏后的 `last_error`、重试成功后更新 `schema_version` 并清空 cursor/started_at/last_error。failed 期间该类型写入保持拒绝，直到恢复成功。全局属性（type=0）变更对每个具体类型各写一行状态。
- 该表不嵌入 `model.Model`（无软删、无业务审计）。

### 3.4 t_resource_attr_index（检索索引，派生数据）

| 列 | 类型 | 约束 |
|---|---|---|
| resource_code | varchar(32) | index (resource_type, resource_code) |
| resource_type | tinyint | |
| attr_key | varchar(32) | |
| str_val | varchar(255) | index (resource_type, attr_key, str_val) |
| num_val | decimal(24,6) | index (resource_type, attr_key, num_val) |
| uniq_hash | char(64) | 唯一 (resource_type, attr_key, uniq_hash)，非唯一属性为 NULL |

- 只为「可检索」的属性生成索引行；多选值每个取值一行；unique_attr 由 3.3 限制为单值类型，因此 uniq_hash 对应资源唯一值。
- 按属性筛选时直接得到资源 code 集合，与标签可达的 code 集合取交集即可，不需要再做 id↔code 转换。
- 唯一性由数据库唯一索引保证（MySQL 和 SQLite 都允许多个 NULL），并发保存也不会写出重复值。
- `uniq_hash` = sha256(type + `\x1f` + attr_key + `\x1f` + 归一化值)；归一化：字符串去首尾空格，多选排序；数字按 `decimal(24,6)` 定点化后以字符串参与哈希，避免 `1` 与 `1.0` 穿透（bool 归一化为 1/0，date/datetime 使用定长格式）。索引行的 `resource_type` 始终是具体类型，因此通用属性（定义表 `resource_type=0`）的唯一性也是按具体类型各自独立的。
- 索引写入与主表同事务：先删后插；仅当本资源的可检索属性值发生变化时才重建（只改名称/备注不产生索引写放大）。并发唯一冲突先靠插入前查询给友好提示，最终由唯一索引兜底并把驱动错误按约束名映射为 `ErrAttrValueDuplicate`（带属性名）。
- 资源软删除时，删除该资源的全部索引行，释放唯一值。
- **本表不嵌入 `model.Model`**（物理删除、无 `is_deleted`）：只保留 `model.IdModel` 与创建审计列。否则软删行仍占用 `(resource_type, attr_key, uniq_hash)` 唯一索引，唯一值永远无法释放；`uniq_hash` 非唯一属性必须写 NULL（不能写空串，否则多条非唯一行互撞唯一索引）。

### 3.5 t_resource_change（变更记录）

| 列 | 类型 | 说明 |
|---|---|---|
| resource_code | varchar(32) | index (resource_code, create_time) |
| resource_type | tinyint | |
| action | varchar(16) | create / update / delete / status |
| diff | text | `[{"key":"host","old":"a","new":"b"}]`；自定义属性记 `custom.<key>`，敏感属性只记 `{"key":"password","changed":true}`（`secretsClear` 清空同样记 changed）；删除的键记 `new:null` |
| creator_id / creator / create_time | | 来自 `CreateModelNLD` |

### 3.6 属性数据类型

| data_type | 存储 | 前端控件（AutoForm） | 检索 |
|---|---|---|---|
| string | JSON 字符串 | input | str_val |
| text | JSON 字符串 | textarea | 不支持 |
| int | JSON 数字 | number（precision 0） | num_val |
| decimal | JSON 数字 | number | num_val |
| bool | JSON 布尔 | switch | str_val = "1"/"0" |
| enum | JSON 字符串 | select | str_val |
| multiEnum | JSON 字符串数组 | select multiple | 每个取值一行 str_val |
| date | "2006-01-02" | date | str_val（字典序可比较） |
| datetime | "2006-01-02 15:04:05" | datetime | str_val |
| ip | JSON 字符串 + 格式校验 | input | str_val |
| url | JSON 字符串 + 格式校验 | input | str_val |
| tags | JSON 字符串数组 | tags | 每个取值一行 str_val |
| secret | 存入 t_resource.secret_attrs | password | 不支持（也不允许 unique/list_visible） |

内置属性和自定义属性共用这张类型表。自定义属性的值固定放在 `extra.custom` 下（如 `{"db":"0","custom":{"env":"prod"}}`，redis 的 db 为字符串），`extra` 顶层只属于内置属性，`typed spec` 只读写顶层，天然不会碰到用户自定义键。前端可直接编译成 `AutoFormJsonSchema`（`frontend/src/components/auto-form/json/schema.ts`）；后端已有同构结构 `FormSchema`（`server/internal/redis/domain/entity/keyview.go`），需提到公共位置，见 5.2。

---

## 4. 各类型字段映射与内置属性

### 4.1 字段归属映射表（同时用作迁移规则）

| 类型 | variant | host | port | extra（键名不变） | secret |
|---|---|---|---|---|---|
| machine | protocol：1→ssh，2→rdp，3→vnc | ip | port | 原 extra 的 ciphers、keyExchanges（**旧值为逗号分隔字符串，迁移转 JSON 字符串数组**）、proxyType、proxyAddr、proxyUsername；新增 enableRecorder（旧列 int8 0/1 → bool） | secret_attrs.proxyPassword（原 extra 中已加密，解密后并入 secret_attrs，再从 extra 删除）；登录账号沿用现有授权凭证 |
| db | type | host | port | 原 extra 的 tlsMode、tlsServerName、tlsUseSystemCA、tlsFingerprint、sid、serviceName；新增 network、params（旧列 `params` 为 NULL 时不写键、空串按空串写入） | secret_attrs.tlsMaterial ← tls_material；登录账号沿用现有授权凭证 |
| redis | mode | host（原样） | 0 | db | — |
| mongo | — | 去掉账号口令后的连接串（authSource、replicaSet 等参数保留） | 0 | — | 连接串中的 userinfo 拆出，新建一条默认授权凭证（Username + 加密口令）；连接串不含账号时不建凭证 |
| es | protocol | host | port | network、version | — |
| container | — | addr | 0 | 原 extra | — |
| kafka | — | hosts | 0 | saslMechanism | username 或 password 任一非空则新建一条默认授权凭证（口令加密）；两者均为空时不建凭证 |
| milvus | — | host | 0 | database | — |

status：机器沿用原值，其余类型为 1。

迁移注意：
- 旧 `tls_material`、旧 extra 里已加密的 `proxyPassword` 必须先 **解密成明文值** 再合并进 `secret_attrs`（整个 JSON 再统一加密），不得把旧密文直接当明文塞入造成双层加密；解密失败时迁移 fail-closed 并列出资源。
- mongo URI 的 userinfo 按 URL 规则先解码再写入默认凭证（Username + 解码后的口令），host 保去掉 userinfo 的连接串（保留 query 参数原顺序）；解析失败则报错。
- kafka/mongo 只要 username 或 password 任一非空就建默认凭证（空口令也保留凭证）；默认凭证字段口径固定为 `Type=AuthCertTypePrivateDefault(12)`、`CiphertextType=Password`、`Ciphertext` 为加密后的口令、`Username` 可为空；凭证名随机且生成时需全局唯一（撞名重试）；无任何账号信息则不建。
- **旧 extra 顶层键必须全部落在本表映射清单内**（machine：ciphers/keyExchanges/proxyType/proxyAddr/proxyUsername/proxyPassword；db：tlsMode/tlsServerName/tlsUseSystemCA/tlsFingerprint/sid/serviceName；es：network/version；container：原 extra 原样；kafka：saslMechanism；milvus：database；redis：db）。出现清单外的历史顶层键时 fail-closed 并列出资源与键名，不静默丢弃；确需保留的键先在 TypeDef 中声明为 `AttrDef`。**已知可丢弃键**：machine 的 `proxyPasswordClear`（一次性清空指令，正常保存已由 `SetExtraValue(...,"")` 删除，历史残留直接丢弃并记日志，不阻断迁移）。
- machine 的 `ciphers`/`keyExchanges` 由逗号分隔字符串拆分为 JSON 字符串数组（去首尾空白与空项；重跑时若已是数组则原样保留）；对应属性类型声明为自由多值 `tags`，不要用封闭枚举 `multiEnum`，否则存量任意 cipher 值会在下次保存时被枚举校验拒绝。
- 迁移中所有加密（`secret_attrs` 整体加密、默认凭证口令、保留的 `tls_material` 明文）与运行时共用 `internal/pkg/resmodel` 的同一实现，并加一条「迁移写入、运行时解密」的跨测，禁止在 migrationx 另写一份 AES 格式。
- db/es 旧 `network` 若残留 `{proto}+ssh:{machineId}` 形式，迁移按旧机器 id 同步改写为 `+ssh:{machineCode}`（与隧道字段一致；未走隧道时仍为普通网络协议值）。
- 旧 variant：machine `protocol 1/2/3`、db `type`、redis `mode`、es `protocol` 逐类映射；若旧库存在空 variant，取 TypeDef 声明的 `VariantDef.Default`；无 Default 可取的记录 fail-closed 并列出，不静默置空。machine `enableRecorder` int8 0/1 转为 bool。

### 4.2 内置属性声明示例（Go，位于各业务模块）

```go
// server/internal/redis/application/resource_type.go
func init() {
    resourceapp.RegisterType(resourceapp.TypeDef{
        Type:          consts.ResourceTypeRedis,
        Label:         "tag.redis",
        // 属性集按维度可自由组合：AttrSetHost（仅 host）/ AttrSetHostPort（host+port）/ AttrSetVariant / AttrSetTunnel
        // redis 的 host 可含端口或为地址列表，故只取 AttrSetHost；container 只有 AttrSetHost，不含端口与隧道
        AttrSets:      []string{resourceapp.AttrSetHost, resourceapp.AttrSetVariant, resourceapp.AttrSetTunnel},
        Variants:      []resourceapp.VariantDef{{Value: "standalone"},
            {Value: "cluster"}, {Value: "sentinel"}},
        Attrs: []resourceapp.AttrDef{
            {Key: "db", Label: "redis.db", DataType: resourceapp.AttrString, Group: "conn"},
            // 仅某种 variant 才存在的属性（如 db 的 oracle: sid/serviceName）用 Variants 限定：
            // {Key: "sid", Label: "db.sid", DataType: resourceapp.AttrString, Variants: []string{"oracle"}},
        },
        IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrSshTunnel},
        CodePrefix:    "redis_",   // 新建资源 code 前缀（见 4.5）；同类前缀唯一
        Perm:          resourceapp.Perm{Save: "resource:redis:save", Delete: "resource:redis:del"},
        // UsesAuthCert：使用授权凭证；RequireAuthCert：至少一条凭证（machine/db/milvus/redis 为 true，es/mongo/kafka 可为空）
        Capabilities:  resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: true},
    }, resourceapp.WithConnTester(connTester),   // 可选能力，未注册即关闭
    )
}
```

内置属性分四类：

1. **公共列属性**：由属性集提供（`AttrSetHost`：仅 `host`；`AttrSetHostPort`：`host`+`port`；`AttrSetVariant`：`variant`；`AttrSetTunnel`：`sshTunnelMachineCode`），按类型组合，值写入物理列；地址自带端口或为地址列表的类型（redis/kafka/milvus/container）只取 `AttrSetHost`，避免表单出现无意义的 `port`；
2. **extra 属性**：如上例的 `db`，写 `extra` 顶层；
3. **secret 属性**：如机器的 `proxyPassword`，值存入 `secret_attrs`；
4. **条件属性**：声明 `Variants` 限定只在某些子类型下存在，表单与后端校验共用同一份定义。

用户自定义属性不写在 TypeDef 里，它们统一在 `extra.custom`。登录账号不作为属性声明。类型通过 `Capabilities.UsesAuthCert` 声明是否使用授权凭证，编辑抽屉复用现有的授权凭证组件。本期除容器外，7 类资源都声明为 true。

`AttrDef` 承载表单与列表所需的声明字段：`Group`（分组）、`Variants`（条件）、`DataType`、`ListVisible`（是否作为通用列表列）、`Control`（可选，指定共享特殊控件，取值必须在前后端约定的控件白名单内，如 db TLS 的 `tlsMaterial`）。内置属性与自定义属性走同一套类型/控件映射，后端不再为某类型单独发一份表单描述。

kafka、mongo 接入授权凭证后，连接时的取值方式：
- kafka：从默认凭证取 Username 和口令组装 SASL，SASL 机制从 extra 读取；
- mongo：先 `ApplyURI(host)`，再在解析出的 `Auth` 上补 Username 和口令，保留连接串里的 authSource 和 authMechanism。

### 4.3 各类型的 typed spec

业务代码不直接写字符串 key，每种类型定义一个配置结构体：

```go
// 领域投影只依赖稳定的资源语义，不嵌入持久化实体
type ResourceSnapshot struct {
    Type    int8
    Code    string
    Name    string
    Variant string
    Host    string
    Port    int
    Status  int8
    Extra   collx.M // 仅内置属性（不含 custom 与内部列）
}

// server/internal/redis/domain/entity/redis.go（原 GORM 实体改为领域投影）
type RedisSpec struct {
    Db string `json:"db"`
}

type Redis struct {
    ResourceSnapshot
    Spec RedisSpec
}
```

`resentity.DecodeSpec[T](r *ResourceSnapshot) (T, error)` 和 `resentity.EncodeSpec(snapshot, spec)` 用 JSON 往返实现 extra 顶层内置键与结构体之间的转换。
- 读取只解顶层键，`extra.custom` 与未识别的顶层键原样保留；
- 写回按 key 合并，只动 spec 声明的键，不整列覆盖，也不碰 `custom`；spec 字段的零值（`""`/`0`/`false`）按合法值写入而不是删键，需要删除键时走显式 null 语义（见 5.4 步骤 b）；
- 持久化实体 `Resource`（含 `model.Model` 的 `Id`、`IdentityKey`、`AliveToken`、`SecretAttrs`、`SecretKeys`）只存在于资源模块内部；`Id` 标 `json:"-"`，不得把持久化实体嵌入业务投影或直接序列化返回，列表/详情统一走 VO。需要敏感配置的连接构建函数在资源模块提供的解密入口按需读取，不把 `secret_attrs` 放进投影。

为了让 8 个模块不重复写同样的取数代码，资源模块提供一个小型泛型门面（新增类型无需改它）：

```go
func GetSnapshotByCode(ctx context.Context, rtype int8, code string) (*resentity.ResourceSnapshot, error)
func ListSnapshotsByCodes(ctx context.Context, rtype int8, codes []string) ([]*resentity.ResourceSnapshot, error)
// 模块内：snap, err := resourceapp.GetSnapshotByCode(ctx, consts.ResourceTypeRedis, code); spec, err := resentity.DecodeSpec[RedisSpec](snap)
```

模块内原来的 `entity.Machine`、`entity.Redis` 等名称保留，但不再是 GORM 实体（没有 TableName、没有仓储），且只持有稳定语义快照，不感知资源表的存储细节；写路径只提交属性与关联，不直接写 `t_resource`。

### 4.4 去重指纹 identity_key

```
identity_key = sha256(type + "\x1f" + 归一化(值1) + "\x1f" + 归一化(值2) …)
```

- 归一化：默认仅对身份属性做 trim；`AttrHost` 仅当取值是「逗号分隔的 `host[:port]` 列表」时才转小写、去空项、排序（kafka/milvus 的 `host:port` 属此类；redis `master=地址`、mongo URI 这类有语义的串不做整体小写/重排）。归一化、哈希与变体默认值统一放在与业务无关的 `internal/pkg/resmodel`，运行时 `TypeDef` 与迁移共用同一实现，禁止在 `migrationx` 复制一份。
- 只引用非敏感属性。mongo 用「去掉账号口令后的连接串 + 隧道」（按存储的脱敏 host 原串参与指纹），与现有"同连接串、同隧道视为同一实例"的口径一致。
- 保存时先按 `(type, identity_key, alive_token=0)` 查重，命中则返回 `ErrResourceExist`（i18n 消息带类型名）；并发穿透由该联合唯一索引兜底。唯一冲突必须按**约束名**区分：`code` 唯一冲突走重试，`(type, identity_key, alive_token)` 冲突才映射 `ErrResourceExist`（在 `pkg/gormx` 提供 MySQL/SQLite 跨方言的重复键识别，不能一刀切）。
- 软删除必须在同一条更新里写 `is_deleted=1, alive_token=id`（资源模块自定义删除语句，不走基类通用软删），否则第二条被删记录会与第一条撞唯一索引。
- **迁移期软删除**：身份重复预检只针对存活行（`is_deleted=0`）；软删除行允许与存活行或其他软删行具有相同身份。插入软删除行时就必须携带非零且唯一的 `alive_token`（最终为 `id`），不得先以 0 插入再回填——否则会与同身份存活行或彼此在插入阶段撞唯一索引。
- `identity_key` 是派生列，只由资源模块在保存时写入，其他代码不得直接改它。
- **迁移期预检**：归一化口径比旧去重更严（host 大小写、列表排序、mongo 去 userinfo 后同 URI 不同账号归一为同一身份），存量行可能塌缩为同一 `identity_key` 并撞唯一索引。迁移在插入 `t_resource` 前必须按新规则全量计算并查重，命中则自动保留一条存活（优先旧表引用更多、其次旧 id 更小），其余降级为软删除行并打 WARN 日志（保留原 `code`，引用回填与删表校验不受影响）；迁移软删行插入后必须回填 `alive_token=id`（否则与正常行或彼此冲突，且阻断后续同身份重建）。
- 这条规则取代 8 处各自手写的 `GetByCond(&entity.Xxx{Host:…})` 去重。

### 4.5 资源 code 前缀约定

新建资源的 code 统一采用 `<资源前缀>_<随机串>`（随机串仍 `stringx.RandLower(10)`，总长 ≤32），前缀由 TypeDef 声明（`CodePrefix`），便于日志、接口路径、故障排查时一眼区分类型，并天然避免跨类型撞名：

| 类型 | 前缀 | 示例 |
|---|---|---|
| 机器 machine | `machine_` | `machine_a1b2c3d4e5` |
| 数据库实例 db | `db_` | `db_k9f8e7d6c5` |
| 数据库库表 t_db（不并表，但同样适用约定） | `dbname_` | `dbname_x7y6z5w4v3`（与实例 `db_` 区分） |
| Redis | `redis_` | `redis_p0o9i8u7y6` |
| MongoDB | `mongo_` | `mongo_t5r4e3w2q1` |
| Elasticsearch | `es_` | `es_z1x2c3v4b5` |
| 容器 | `container_` | `container_n6m7k8j9h0` |
| Kafka | `kafka_` | `kafka_l1p2o3i4u5` |
| Milvus | `milvus_` | `milvus_y6t7r8e9w0` |

规则：
- 前缀只能小写字母/数字并以 `_` 结尾（正则 `^[a-z][a-z0-9]*_$`），合并随机串后总长 ≤32；TypeDef 自检要求 `CodePrefix` 非空、全局唯一（不同类型不得共用前缀）。
- **生成点唯一**：`t_resource` 的 code 只由资源模块 `GenerateCode(TypeDef)` 生成（`CodePrefix + RandLower(10)`，撞 `t_resource.code` 唯一索引有限次重试）；各业务模块不得再自己 `stringx.RandLower`。`t_db` 库资源（不存 t_resource）统一用 `dbname_` 常量生成，**不加数据库唯一索引**：生成后业务层 `Exists` 查重、撞则重试（随机 10 位冲突概率极低、库数量有限，不值得为它增加索引写放大）。
- **存量 code 不改**：已迁移的 8 类资源保留原 code（改 code 会连带改写 codePath、授权凭证、access_policy、操作日志与计划任务记录，收益不抵风险）；前缀约定只适用于迁移后新建的资源。注意存量口径并非全是 `RandLower(10)`：机器是 `stringx.Rand(12)`（含大写字母），其余 7 类才是 `RandLower(10)`。
- **跨方言大小写口径**：MySQL 默认排序规则大小写不敏感、SQLite 大小写敏感，而标签树 `code_path` 前缀匹配在 SQLite 走 `LIKE`（大小写不敏感）。迁移的全局 code 查重必须按大小写不敏感比较（`LOWER(code)` / `strings.EqualFold`），`t_resource.code` 唯一索引显式声明大小写口径，避免 MySQL 迁移失败而 SQLite 通过的方言分叉。
- code 通用校验格式：`^[A-Za-z0-9_]+$`、长度 1..32（兼容存量无下划线与历史大写；新生成保证小写前缀+小写随机串）；告警规则 scope_value、触发器 resourceCodes、API 路径参数均按此校验。`t_db.code` 定位按 code 精确查询，**必须唯一命中**：存量空值/重复在迁移前 fail-closed 消歧，运行时命中多条返回业务错误并记录告警，不得取首条。

---

## 5. 后端设计

### 5.1 新模块目录

```
server/internal/resource/
├── api/
│   ├── resource.go          # /resources 增删改查、测试连接、启停、变更记录
│   ├── resource_attr.go     # /resource-attrs 自定义属性定义
│   ├── form/  vo/
├── application/
│   ├── registry.go          # TypeRegistry：TypeDef / AttrDef / 能力接口 / RegisterType / 启动自检
│   ├── schema.go            # SchemaCompiler：内置 + 自定义属性 → FormSchema；schemaVersion 计算
│   ├── normalize.go         # ResourceNormalizer：属性规范化、variant 默认值、派生字段
│   ├── validate.go          # ResourceValidator：按属性定义校验 extra / secret_attrs
│   ├── identity.go          # IdentityService：identity_key 计算、查重、IdentityVersion
│   ├── secret.go            # SecretService：secret_attrs 合并、SecretsOf、secret_keys
│   ├── resource.go          # ResourceWriter / ResourceReader：生命周期编排与查询（对外应用服务）
│   ├── index.go             # ResourceIndexService：t_resource_attr_index 维护
│   ├── attr_maintain.go     # AttributeMaintenance：定义维护、t_resource_type_state 状态机
│   ├── change.go            # ChangeRecorder：变更 diff
│   ├── binding.go           # ResourceBinding：标签 / 凭证 / 子树同步
│   ├── resource_attr.go     # 自定义属性定义管理（含删除时清理值与索引）
│   └── dto/
├── domain/
│   ├── entity/              # Resource / ResourceAttrDef / ResourceAttrIndex / ResourceChange / ResourceTypeState / spec.go
│   └── repository/
├── infra/persistence/
├── imsg/
└── init/
```

注意：这里的 `Resource` 是运维资源，和 `server/internal/sys/domain/entity/resource.go`（菜单/按钮权限，表 t_sys_resource）没有关系，包注释里要写明。上述 `application` 内的文件是**资源模块内部职责划分**（包内结构体与纯函数组合），不是新增模块，也不要求每个职责都定义接口；只有真正存在跨模块替换需求时才抽接口，避免一个上帝对象与过度抽象两种极端。`ResourceRepository` 定义在资源模块自己的 domain/repository，使用基座已有事务与查询能力实现，不扩大 `pkg/base` 公共接口。

### 5.2 公共表单结构上提

把 `server/internal/redis/domain/entity/keyview.go` 中的 `FormSchema` / `FormField` 的**通用核心字段**（prop/label/type/placeholder/rules/options/rows/span/defaultValue 等）移到 `server/internal/pkg/formschema/`，redis 键视图和资源模型共用；按零兼容原则，redis 侧引用同批改写，不留别名。`RawLabel`、`Control`、`ListVisible`、`When`（由 `AttrDef.Variants` 生成，结构保持简单：字段名 + 取值集合，不引入通用表达式引擎）属于资源表单概念，放在 resource 模块的扩展结构里组合/内嵌，不污染公共包（避免 redis 键视图反向依赖资源模型）。前端 v-json 适配层同步支持 `rawLabel`/`control`/`when`，其中后端 `When` 编译为前端既有 `JsonCondition`（`{field, op:'in', value:[...]}`）。

共享特殊控件除 `tlsMaterial` 外，还需为隧道字段提供 `machineSelector`（或由后端 FormSchema 下发 `optionsSource: {url:'/api/resources?type=1', valueField:'code', labelField:'name'}`）：`sshTunnelMachineCode` 不是自由文本，前端必须渲染机器选择器；新增控件 key 时前后端白名单同步维护，并用单测断言两端清单一致。

**扩展边界分三级**（避免把 Schema 变成另一门编程语言）：① 普通 Schema 字段（input/select/number/switch/date 等）；② 共享复合控件（`tlsMaterial`、`machineSelector`、凭证选择器等，前后端白名单一致）；③ 受控业务扩展（确实无法用前两级表达的复杂交互，通过注册可复用扩展组件接入，不进入通用 Schema 表达式）。本期 8 类资源全部用前两级；`When` 只支持字段名 + 取值集合，不引入通用表达式引擎；未来确需第三级时按「一次实现、各类可复用」注册，禁止为单个类型在通用页面里写分支。

### 5.3 注册表与能力接口

```go
// server/internal/resource/application/registry.go
type TypeDef struct {
    Type          int8
    ModelVersion  uint16            // 该类型内置模型的数据结构版本；属性重命名/类型变化/variant 废弃时必须递增（见 2.3）
    Label         string            // 前端 i18n key（如 tag.redis）；后端错误消息的类型名用 consts.ResourceTypeKey(type)，不复用前端 key
    CodePrefix    string            // 新建资源 code 前缀，如 machine_ / db_ / redis_（见 4.5）
    Icon          string
    Category      string            // 仅用于前端分组展示
    AttrSets      []string          // 组合公共属性集：AttrSetHost（仅 host）/ AttrSetHostPort（host+port）/ AttrSetVariant / AttrSetTunnel；组合而非继承
    ColumnFieldWhen map[string][]string // 列属性按 variant 条件显隐（如 redis 的 host 仅 standalone 展示，集群/哨兵由结构化属性拼装写回列）
    Variants      []VariantDef      // 子类型枚举（Value/Label/Default；只声明取值与展示；条件属性由 AttrDef.Variants 声明，不在 Variant 上重复挂）
    Attrs         []AttrDef         // 本类型自有的内置属性（列属性 / extra / secret，可带 Variants 条件）
    IdentityAttrs []string
    IdentityNormalizer string // 可选：resmodel 注册的命名归一化器键（如 "mongo_uri"、"redis_master"），配合 IdentityVersion 使用；默认走 resmodel.NormalizeIdentity。禁止在业务模块自定义归一化函数——迁移不能 import 业务模块，双实现会漂移
    Perm          Perm              // View（可选）/ Save / Delete 权限码
    Capabilities  Capabilities      // 声明式能力位：UsesAuthCert / RequireAuthCert / TunnelProvider（连接能力由 WithConnTester 注册事实决定，不另设重复标志）
}

// 注册选项：行为能力通过「可选接口 + 函数选项」提供，未注册的能力在运行时为 nil，对应行为关闭。
// 新增一种能力 = 新增一个接口 + 一个 Option，现有类型与资源核心零改动（开闭原则）。
func RegisterType(def TypeDef, opts ...TypeOption)
func WithNormalizer(f func() SaveNormalizer) TypeOption        // 保存前归一化/派生（只改 new 与有效关联集合，不写库）
func WithValidator(f func() SaveValidator) TypeOption         // 工厂懒解析，避开 init 早于 IOC 就绪的顺序问题
func WithDeleteGuard(f func() DeleteGuard) TypeOption
func WithConnTester(f func() ConnTester) TypeOption
func WithChangeListener(f func() ChangeListener) TypeOption
func WithTagSubtreeBuilder(f func() TagSubtreeBuilder) TypeOption // 可选：构建业务标签子树（如 db 实例 → 凭证 → 库）
func WithResourceDescriber(f func() ResourceDescriber) TypeOption
func WithOperationTargetProvider(f func() OperationTargetProvider) TypeOption // 可选：一条资源展开零/一/多条可操作目标（AI 等）
func WithMetricProvider(f func() MetricProvider) TypeOption     // 可选：告警批量取数

// 保存上下文：本次操作的只读快照与有效关联集合，避免接口随业务增长不断加参数
type SaveContext struct {
    Op             SaveOp              // create / update / test-conn
    ChangedKeys    []string            // 本次变更的属性键（含 custom.<key>）
    AuthCerts      []*tagentity.ResourceAuthCert // 有效凭证集合（nil=保留，空数组=清空，非空=以列表为准）
    Tags           []string            // 有效标签路径集合
    ModelVersion   uint16
    SchemaVersion  int64
}

// 可选能力接口（资源服务按注册结果判空调用，不再用 any + 运行时多次断言）
type SaveNormalizer interface {  // 归一化/派生：默认值、TLS 指纹、mongo URI 拆分等；只改 new 与有效集合，不写库
    NormalizeSave(ctx context.Context, old, new *resentity.Resource, sc *SaveContext) error
}
type SaveValidator interface {   // 保存前业务校验（只读，不得修改 new）：机器隧道环路、mongo 新建连接串必填、db TLS 校验等；old 为 nil 表示新建
    ValidateSave(ctx context.Context, old, new *resentity.Resource, sc *SaveContext) error
}
type DeleteGuard interface {     // 删除守卫：机器有执行中任务或被其他资源用作隧道、db 实例下仍有库等
    GuardDelete(ctx context.Context, r *resentity.Resource) error
}
type ChangeListener interface {  // 提交后的通知：关闭连接池、刷新缓存（经 base.AfterCommit 执行，失败只记日志不回滚）
    AfterSave(ctx context.Context, r *resentity.Resource)
    AfterDelete(ctx context.Context, r *resentity.Resource)
}
type TagSubtreeBuilder interface { // 可选：构建资源标签子树（返回的根节点由资源模块与凭证节点拼装）
    BuildChildren(ctx context.Context, r *resentity.Resource, certs []*tagentity.ResourceAuthCert) ([]*tagdto.ResourceTag, error)
}
type ConnTester interface {      // 连接测试：ac 可为 nil（无凭证类型/未配置凭证）；按需调用 SecretsOf(r) 解密
    TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*ConnTestResult, error)
}
type ConnTestResult struct {     // 通用测试结果：保留诊断信息，避免各类型丢字段
    DurationMs int64
    Message    string
    Details    []DiagnosticItem
}
type DiagnosticItem struct {
    Key    string
    Label  string
    Value  string
    Status string // ok / warn / error
}
type ResourceDescriber interface { // 单个管理资源的 AI 目录/详情描述（不含敏感值）
    Describe(r *resentity.Resource) (title string, detail map[string]any)
}
type OperationTargetProvider interface { // 一条管理资源 → 零/一/多条可操作目标（如机器×凭证、库资源）
    ListTargets(ctx context.Context, r *resentity.Resource, accountId uint64) ([]*OperationTarget, error)
}
type OperationTarget struct {
    Id, Code, Name, Description string
    Extra, Detail               map[string]string
}
type MetricProvider interface {  // 告警批量采样：一次采集同一时间快照的多个指标，业务模块负责采样，告警模块负责条件判定
    ResourceName(r *resentity.Resource) string
    CollectMetrics(ctx context.Context, r *resentity.Resource, metrics []string) (*MetricSnapshot, error)
}
type MetricSnapshot struct {
    Values      map[string]float64
    Unavailable map[string]string // 指标 → 不可判定原因
    SampledAt   time.Time
}
```

- 能力接口拿到的是已校验的 `*Resource`，不把密文作为参数四处传递；需要明文的只有 `SaveNormalizer`/`SaveValidator`（如 db TLS 计算指纹）、`ConnTester` 与各模块连接构建函数，统一调用 `resentity.SecretsOf(r)` 解密**入参 `Resource` 内存中的 `secret_attrs`**（不按 code 再查库，dry-run 临时资源同样适用），列表/详情路径不调用。业务模块自己在内部调用 `DecodeSpec[T]` 拿强类型字段（4.3），领域模型不会被通用实体污染。`SaveNormalizer` 只做归一化/派生，`SaveValidator` 只读校验，二者分离；`ConnTester` 返回结构化诊断结果；`MetricProvider` 批量采样并区分不可判定指标。
- 注册表保存不可变的 `typeRuntime{def, normalizer, validator, guard, tester, listeners, subtreeBuilder, describer, targets, metrics}`，启动后只读无锁；能力工厂在首次使用时就绪后经 `sync.Once` 解析缓存（与 `flowapp.RegisterTriggerBiz` 在 init 只注册元数据、求值时惰性 `ioc.Get` 的既有做法一致）。
- `RegisterType` 在注册时自检，任一项不满足就 panic（属于启动期编程错误）：
  - Type 必须属于「可统一管理的资源类型」集合，且只能注册一次。该集合**从 `consts` 的稳定类型元数据派生**（`consts.ResourceTypeWithKey()` 对应的 8 类业务资源，排除授权凭证 5、db 库名 22），不在方案里再手工维护一份 `ModeledResourceTypes` 副本；`KnownResourceTypes` 继续供标签树使用；新增类型只在 `consts` 登记一次并同步类型元数据；
  - `ModelVersion` 必填（≥1）；`IdentityNormalizer` 非空时必须命中 `resmodel` 已注册命名器且其 `IdentityVersion` 已发布；
  - 引用的属性集必须存在；属性 key 在「属性集 + 自身」合并后不重复，且满足命名正则；`custom` 为 `extra` 保留命名空间，内置属性不得占用；
  - `CodePrefix` 非空、匹配 `^[a-z][a-z0-9]*_$`、不同类型不得重复，且前缀+10 位随机串 ≤32；`Perm.Save` 与 `Perm.Delete` 必填非空；`RequireAuthCert` 仅在 `UsesAuthCert=true` 时允许为 true；
  - IdentityAttrs 引用的属性必须存在且非 secret；`IdentityNormalizer` 非空时必须是 `internal/pkg/resmodel` 已注册的命名归一化器键；
  - TypeDef 声明了内置 secret 属性的类型必须注册 `ConnTester`；`Control` 非空时必须在共享控件白名单内；Variants 非空时取值非空且不重复；
  - 单元测试断言：可统一管理的资源类型集合中每个类型都有且仅有一个 TypeDef；该测试与 5.9 的防回退测试必须放在外部测试包（`package resource_test`）或独立包中，禁止放在 `package application` 内直接 import 业务模块（会与「业务模块 → resource/application」形成导入环）。
- **启动自检分两阶段**（与 `pkg/starter/initialize.go` 实际顺序一致：`AddInitIocFunc` 先顺序执行 → `ioc.InjectComponents()` → `AddInitFunc` 并发执行）：
  1. 元数据阶段（`AddInitIocFunc`，IOC 注入前）：注册完整性、Type/ModelVersion/IdentityNormalizer 等纯元数据自检；
  2. 运行期阶段（IOC 注入完成后、开始对外服务前）：能力工厂依赖校验、存量自定义属性与内置 key 冲突检查、`t_resource_type_state` 初始化等。不得把依赖 IOC 的检查放进包 `init()`（依赖 import 顺序）或 `AddInitFunc`（并发执行）。
- 新增类型时不需要改的地方（由测试固定）：统一 API、保存/删除编排、表单编译、列表筛选、标签计数、AI 资源目录（未声明 `ResourceDescriber`/`OperationTargetProvider` 的类型自动跳过）、告警取数。

### 5.4 保存编排（`resourceAppImpl.Save`）

**事务内读库约束**：`Tx(func(ctx){...})` 闭包内禁止出现 `GetById/GetByIds/GetByCond/SelectByCond/ListByCond/PageByCond/CountByCond` 等无 ctx 读入口（`internal/pkg/archguard/guard_test.go` 的 `TestNoCtxlessReadsInsideTxClosure` 会直接判红）；且无 ctx 读走另一条连接，看不到本事务未提交写入。资源模块在自有 `ResourceRepository` 中提供 ctx 版本读（基于基座已有 `SelectBySQL(ctx)`/`Exists(ctx)`/`CountByCondCtx(ctx)` 与 `Tx(ctx, ...)` 实现），**不扩大 `pkg/base` 公共接口**；`resourceAuthCertApp.RelateAuthCert`、`tagApp.SaveResourceTag`/`UpdateTagName` 同步提供 ctx 版本，其内部读取只读已提交数据或改由资源模块在事务内用 ctx 读后传入。

```
1. 取 TypeDef 与当前 schemaVersion（t_resource_type_state）；状态非 ready（rebuilding/failed）直接拒绝（fail-closed）
2. 开启事务：
   a. 按 code 读取旧行（仅此处 select secret_attrs/secret_keys 列；**不使用 FOR UPDATE**，也不做单行 CAS，ToB 低并发口径见 3.2）。
      修改：access 校验越权，禁止改 type 和 code
      新增：拒绝请求携带非空 code；生成 code（`TypeDef.CodePrefix + RandLower(10)`，撞 `t_resource.code` 唯一冲突则有限次重试），status=1
   b. 合并输入（merge-patch，禁止用零值删键）：extra 以旧值为基础，内置属性写顶层、自定义属性写 extra.custom，键缺省=保留、显式 null=删除、0/false/"" 合法；secret_attrs 按 3.2 合并并同步 secret_keys；authCerts/tags 按「nil=保留现有集合（跳过对应关联调用）、空数组=清空、非空=以列表为准」解析为**有效凭证集合与有效标签集合**；构造 SaveContext（op、changedKeys、有效凭证/标签、ModelVersion、SchemaVersion）。顶层未知键、extra.custom 未定义键 fail-closed；切换 variant 清理仅属于旧 variant 的条件属性键
   c. 归一化：调用 SaveNormalizer（未注册跳过）修正派生字段与默认值（如 db TLS 指纹、mongo 连接串拆分）；只改 new 与有效集合，不写库
   d. 校验：通用属性（内置 + 当前 variant 条件属性 + 自定义定义）校验必填、类型、枚举、正则、长度、范围（searchable 字符串 255 上限）；公共列：name 非空且 ≤255；variant 必须命中 TypeDef.Variants（Variants 非空时必填且必须命中，未传按 Default 预选不隐式补值）；host 按类型必填并 trim；port 0..65535；sshTunnelMachineCode 非空时必须指向存活的 machine 且不能是自身（环路由 machine SaveValidator 校验）；status 不在 Save 中修改（请求体显式带 status 直接报错，只走启停接口；启停是全类型统一能力）；若 UsesAuthCert 且 RequireAuthCert，按有效凭证集合校验不能为空；调用 SaveValidator（只读，不修改 new；需要明文用 SecretsOf(r)）
   e. 派生：按 TypeDef.IdentityNormalizer + IdentityVersion 计算 identity_key，按 (type, identity_key, alive_token=0) 预查重并排除自身；计算连接配置指纹（仅连接相关字段 + 凭证指纹，见 5.4 第 3 步）；计算可检索属性值与变更 diff（基于步骤 b 前旧值快照；敏感值只记 changed，secretsClear 同样记 changed）
   f. Insert / Update：更新按 `code + is_deleted=0` 定位；幂等重写（字段值未变化）在部分驱动下影响行数为 0，**不按受影响行数判错**；显式列清单必含 extra、identity_key、secret_keys 与审计列，secret_attrs 仅在密文变化时列入；唯一冲突按约束名区分：code 唯一冲突（仅新增）重试，`(type, identity_key, alive_token)` 冲突映射为 ErrResourceExist
   g. 若 UsesAuthCert：按有效凭证集合调用 resourceAuthCertApp.RelateAuthCert（nil 已跳过调用；空数组=清空；非空以列表为准；凭证名全局唯一，默认凭证随机名撞名重试须含软删行）
   h. 标签：按有效标签集合构建完整子树——注册了 TagSubtreeBuilder 的类型由其构建业务子节点（db 实例：实例 → 凭证 → 库），未注册时默认资源节点 + 凭证节点；资源名变化先 tagApp.UpdateTagName（节点名写入 `t_tag_tree.name`，迁移已扩为 varchar(255)）；再 tagApp.SaveResourceTag；子树构建失败回滚整个事务
   i. 若可检索属性值有变化，重建 t_resource_attr_index（先删后插；唯一冲突按约束名映射为 ErrAttrValueDuplicate，回滚整个事务）
   j. 写 t_resource_change（diff 用步骤 b 前的旧值快照）
   k. 提交前校验 `t_resource_type_state` 仍为 ready 且 schemaVersion 未变（否则回滚，避免模型切换期间按旧定义写入）
3. 提交后按注册顺序调用 ChangeListener.AfterSave（经 `base.AfterCommit` 登记，动作 ctx 由基座剥离事务连接；回调内 recover + 记日志并 **return nil**——`base.AfterCommit` 的回调返回 error 会被 `Tx` 包成 `ErrAfterCommit` 返回，从而把已提交的保存判成失败）：
   单个监听失败只记日志、**不返回给调用方**，也不回滚已提交事务。
   运行期连接池/隧道池键使用 `(type, code, 连接配置指纹)`：修改名称/备注/自定义属性不重建连接，只有连接相关字段或凭证变化才改变指纹（现有 db 模块 `dbInstanceConnectionChanged` 的语义）；配置变更后即使旧连接池关闭失败也不会被新请求命中（旧池由 LRU/过期回收）；监听器只加速释放，不承担正确性。
```

删除流程：按 code 校验越权（权限码取自库中资源类型）→ DeleteGuard（含「机器被其他存活资源用作 `ssh_tunnel_machine_code` 引用时拒绝删除」）→ 事务内（按 `code + is_deleted=0` 更新 `is_deleted=1, alive_token=id` 并清空密文列 → 删除索引 → 写变更记录 → 解绑凭证 → 删除标签，标签删除同样走 TagSubtreeBuilder 生成的完整子树）→ 提交 → AfterDelete（经 `base.AfterCommit`，回调吞错只记日志）。启停接口与删除一样按 code 定位、只更新显式声明的列，不允许绕过保存/删除流程直接写主表后台字段。

**跨行引用完整性**：无外键且不用行锁；删除机器与新建/修改指向该机器的资源（隧道引用）使用同一 `MachineOpsGuard`（`taskx.RunGuard`，Redis 可用时为跨实例分布式互斥，未配置 Redis 时退化为进程内）按机器 code 串行化，缩小并发窗口；多实例残留窗口由连接期校验（隧道机器已删/不存在即拒绝连接）与定期巡检兜底。隧道成环校验（A→B→A）在 machine 的 SaveValidator 内用 ctx 读检查，并发成环残留同样由连接期检测兜底。

### 5.5 业务模块的改造方式（以机器为例）

| 原来 | 改为 |
|---|---|
| `machine/domain/entity/machine.go` 是 GORM 实体 | 改为领域投影 `Machine{ResourceSnapshot; Spec MachineSpec}`（不嵌入持久化实体，见 4.3），删除 TableName |
| `machine/domain/repository/machine.go` 及 persistence 实现 | 删除 |
| `machineApp` 嵌入 `base.App[*entity.Machine]` | 不再嵌入；需要的读取方法（`GetByCode`、`ListByCondition`、`ToMachineInfoByCode`）改为基于资源模块快照门面实现并返回投影 |
| `SaveMachine`、`Delete`、`ChangeStatus`、`TestConn`、`GetMachineList` | 删除。保存、删除、启停、列表由资源模块统一提供；机器特有的归一化/校验移到 `SaveNormalizer` / `SaveValidator` / `DeleteGuard`，连接测试移到 `ConnTester`（返回 `ConnTestResult`） |
| `machine/api/machine.go` 中的 `POST ""`、`DELETE :machineId`、`POST test-conn`、`PUT :machineId/:status`、`GET ""` | 删除路由；终端、进程、文件、统计等操作路由保留，但路径参数由资源 id 改为资源 code（`:machineCode`） |
| `machine/infra/persistence/machine_probe.go` 中的 `INNER JOIN t_machine m` | 改为 `INNER JOIN t_resource m ON m.code = p.machine_code AND m.type = 1 AND m.is_deleted = 0`（`machine_probe.machine_id` 同步改为 `machine_code`，见 1.3） |
| 机器子表与运行期缓存（file/probe/metric/exec_task/term_op/script、连接池 ） | `machine_id` → `machine_code`；`machine_script` 的 0（公共）→ 空串；连接池键由机器 id 改为 `(code, 连接配置指纹)`（改名/改备注不重建连接）；隧道池键由 `machine-tunnel-<id>` 改为 `machine-tunnel-<code>-<fingerprint>` |
| 机器协议与隧道网络键 | 全模块（包括前后端）的 protocol 1/2/3 枚举改为 variant `ssh`/`rdp`/`vnc`；持久化配置值 `GetNetwork` 返回的 `类型+ssh:<machineCode>`（仍落库于 extra/network，语义稳定）；运行期 dialer/隧道池键由 `类型+ssh:<machineId>` 改为 `类型+ssh:<machineCode>:<fingerprint>`（运行期键不落库，新版启动重建） |
| 机器删除守卫 | DeleteGuard 检查 `t_resource` 中是否存在 `ssh_tunnel_machine_code = code` 的存活资源（被用作隧道时拒绝删除）；`t_resource.ssh_tunnel_machine_code` 单列索引支撑跨类型反查（见 3.1） |

其余 7 类同构改造。调用量（非测试代码）：machine 30 处/6 个文件，db_instance 31/6，redis 13/5，mongo 21/5，es 17/5，container 12/5，kafka 16/4，milvus 17/4。

**数据库实例的标签子树**：现有 `db/application/db_instance.go` 的 `genDbInstanceResourceTag` 会读取实例下 `t_db` 并按 `AuthCertName` 挂到对应凭证下（实例 → 凭证 → 库三层）。该逻辑迁移为 db 模块的 `TagSubtreeBuilder` 实现，由资源模块在 5.4 步骤 h 调用；普通类型不注册该能力时只生成资源节点 + 凭证节点。修改凭证或修改标签时都必须按「有效凭证集合 + 当前库列表」重建完整子树，否则现有 `SaveResourceTag` 的整树 diff 会误删数据库子节点。

### 5.6 API 定义

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | /api/resources/types | 登录即可 | 返回所有类型的描述：label、icon、variants、能力位、`viewable`（按 `TypeDef.Perm.View` 计算，View 为空则登录即可见）、`schemaVersion`（属性定义最大更新时间/哈希，供前端判断缓存失效），以及合并后的 FormSchema（内置 + 自定义） |
| GET | /api/resources/counts | 登录即可，数据按标签树可达收敛 | 按 `viewable` 类型返回各类型可达资源计数（支持 `types` 过滤与 `tagPath` 标签路径口径，供首页/统计计数，取代 tag/api 反向依赖资源注册表） |
| GET | /api/resources | 登录即可，数据按标签树可达收敛 | 参数：type（可选；**缺省/0 表示全部已注册类型，支持跨类型分页**，资源-资源树统一列表走此口径；指定单一 type 时追加该类型 schema/live 列并允许 `variant`/属性筛选）、tagPath、keyword（匹配 name/code/host）、variant、`attr.<key>=<val>`（只接受可检索属性，按属性筛选必须同时指定 type）、分页 |
| GET | /api/resources/:code | 登录 + 资源可达（权限按库中旧行的 type 取 `Perm.View`，非空时校验它）；**不要求 Save** | 详情：extra 全量 + secretsConfigured + 关联凭证与标签（不返回内部行 id） |
| POST | /api/resources | 动态取 TypeDef.Perm.Save：**仅新增，取请求 type** | 新建：拒绝请求携带非空 code（服务端生成）；authCerts/tags 缺省=保留、空数组=清空；返回创建后的资源 VO |
| PUT | /api/resources/:code | 动态取 TypeDef.Perm.Save：**修改，取库中旧行的 type** | 修改：type/code 禁止修改；可携带 `schemaVersion`，与当前类型模型不一致拒绝保存并返回最新 schema；authCerts/tags 缺省=保留、空数组=清空 |
| POST | /api/resources/test-conn | 新建要求该类型 Save 权限；已有资源要求标签可达 + Save 权限 | 已存在资源传 type+code（**以库中旧行 type 为准，请求 type 与旧行不一致直接报错**；表单作为覆盖层做 dry-run 合并，不落库）；留空密文与同名凭证留空口令从库里读取；新建时凭证随 `authCerts` 明文提交（不落库），`secretsClear` 忽略；返回 `ConnTestResult`（耗时、消息、结构化诊断项） |
| PUT | /api/resources/:code/status/:status | 动态取 TypeDef.Perm.Save（启停为全类型统一能力，不再按类型能力位分支） | 启停（仅此入口改 status） |
| DELETE | /api/resources/:code | 动态取 TypeDef.Perm.Delete | 删除 |
| GET | /api/resources/:code/changes | 同详情（不要求 Save） | 变更记录分页 |
| GET | /api/resource-attrs | `resource:attr:base` | 按 type 查询自定义属性定义（含全局资源类型 0） |
| POST | /api/resource-attrs | `resource:attr:save` | 新增或修改（attr_key、data_type 不可改；按 3.3 规则校验） |
| DELETE | /api/resource-attrs/:id | `resource:attr:del` | 删除定义，并分批清理 extra.custom / secret_attrs / secret_keys / 索引 |

动态权限的实现方式：handler 先确定 type（新增取请求体；修改/删除/启停/详情/已有资源 test-conn 先按 code 读旧行取旧行 type），再经**请求级**权限校验。**不得沿用 `rc.WithRequiredPermission(...)` 写路由级共享 `*Conf`**：`pkg/req/req_ctx.go` 的 `WithRequiredPermission` 直接改 `rc.Conf.requiredPermission`，而 `Conf` 由 `ToGinHFunc` 每请求共享同一指针（`pkg/req/conf.go`），并发请求会互相覆盖权限码、产生数据竞争，beforeHandler 还会用上一次残留的权限码校验本请求（现有 `machine/api/machine.go` 的 WsSSH 已有此隐患，本次一并修）。实现：`req.Ctx` 增加请求级 `permission` 字段（或 `WithRequiredPermission` 复制一份 `Conf` 副本），`PermissionHandler` 优先读请求级权限；beforeHandler 只校验 token，handler 内再做动态码校验。权限码缺失返回业务码 501（`errorx.ErrPermission`）。加 `-race` 并发单测：并发不同类型请求互不干扰。`TypeDef.Perm.View` 可选：本期 8 类均不声明 View 码（`viewable` 恒为 true），字段保留供以后按类型隐藏，非空时用于类型可见性与详情/变更查询；列表/详情永远不要求 Save 权限。**更新、删除、启停、详情与已有资源的 test-conn 必须先从库中按 code 读旧行并以旧行 type 取权限码**，不得用请求体 type 解析权限（否则可用低权限类型绕过高权限类型的保存校验）。

**统一的资源管理权限码**（类型 key 与资源类型一致，不再混用 machine:update / db:save / es:instance:save）：

| 类型 key | Save | Delete | 说明 |
|---|---|---|---|
| machine | `resource:machine:save` | `resource:machine:del` | 统一命名 |
| db | `resource:db:save` | `resource:db:del` | 仅用于 db 实例资源管理 |
| redis | `resource:redis:save` | `resource:redis:del` | 统一命名 |
| mongo | `resource:mongo:save` | `resource:mongo:del` | 统一命名 |
| es | `resource:es:save` | `resource:es:del` | 统一命名 |
| container | `resource:container:save` | `resource:container:del` | 统一命名 |
| kafka | `resource:kafka:save` | `resource:kafka:del` | 统一命名 |
| milvus | `resource:milvus:save` | `resource:milvus:del` | 统一命名 |
| 属性定义 | `resource:attr:save` | `resource:attr:del` | 菜单/查看权限 `resource:attr:base` |

- 新权限码由迁移在**现有菜单**下创建 button 资源，并按**旧业务权限一一映射**补授角色（不能只看父菜单）：拥有旧保存码（如 `machine:update`、`db:save`）→ 授予对应 `resource:<type>:save`；拥有旧删除码 → 授予对应 `resource:<type>:del`；仅有菜单/查看权限的角色不自动授予写权限。8 类资源按钮挂在现有 `/my-resource` 菜单下（不再新建「资源管理」菜单）；「资源属性管理」菜单挂在 `/tag` 菜单下，其下挂 `resource:attr:base/save/del`，属性写权限授予拥有任意旧资源写码的角色。`migrationx.InsertResource` 保证幂等（含软删复活）；全部 8 类 `Save/Delete` 与 `resource:attr:base/save/del` 同批写入。
- 旧权限码（`machine:update`、`db:save`、`machine:del` 等）**不删除**：它们仍被非资源管理的业务功能（终端、文件、SQL 执行、同步/迁移等）使用，本重构只切换统一资源 API 与资源管理按钮的权限码，不改变其他业务权限体系。
- `TypeDef.Perm.Save/Delete` 必填非空（每个内置类型都在注册表自检）；`View` 可选（本期不新增 View 码，保持登录+标签可达的原有可见性口径，需要按类型隐藏时再声明）。

保留旧的权限码不删（仍用于其它业务）；统一资源管理新增的权限码及授予规则见上方「统一的资源管理权限码」。

**统一 JSON 契约**（列表、详情、保存共用，字段名稳定）：

```json
{
  "type": 3, "code": "abc1234567", "name": "缓存集群A",
  "variant": "cluster", "host": "10.0.0.1", "port": 6379,
  "sshTunnelMachineCode": "", "status": 1, "remark": "",
  "extra": { "db": "0", "custom": { "env": "prod" } },
  "secretsConfigured": ["proxyPassword"],
  "secretsClear": ["proxyPassword"], "secrets": { "proxyPassword": "***" },
  "tags": [], "authCerts": []
}
```

- 旧字段收口为新契约：machine `ip→host`、`protocol 1/2/3→variant ssh/rdp/vnc`；db `type→variant`；redis `mode→variant`、`db→extra.db`；es `protocol→variant`；container `addr→host`；kafka `hosts→host`、用户名口令改凭证；mongo `uri→host`（脱敏）+ 凭证；milvus `host→host`；全部 `sshTunnelMachineId→sshTunnelMachineCode`。其余原 `extra` 键名不变。
- 接口响应不再返回 `id`；所有资源引用参数（包括各模块保留的运行期接口路由/请求体与列表返回）一律使用 code，不再暴露内部自增 id。
- `secrets` 只在保存与测试连接请求中出现，响应永不回显；`secretsClear` 是一次性指令，不落库。
- 列表返回的 `extra` 只含类型定义声明的内置键与 `custom` 对象（未知键不回显，避免脏数据泄漏到响应）；`secretsConfigured`（来自 `secret_keys`）在列表中正常返回，但不读取密文；`extra` 响应值保持存储类型（如 redis 的 db 为字符串）。
- 保存请求可携带 `schemaVersion`（来自 `/resources/types`）：与当前类型版本不一致时拒绝保存并返回最新 schema，避免旧表单覆盖新模型；响应返回最新 `schemaVersion`。

### 5.7 list 与 VO

- 公共 VO：`type/code/name/variant/host/port/sshTunnelMachineCode/status/remark/extra/secretsConfigured/tags/authCerts/审计列`；不包含内部 `id`。
- 因为 extra 中不含敏感值，可以直接输出。mongo 的 `host` 本身就不含账号口令。列表与详情的显式列清单中都不包含 `secret_attrs`，`secretsConfigured` 读自 `secret_keys`。
- 收敛方式：`tagApp.GetAccountTags(accountId, TypePaths=[type], CodePathLikes=[tagPath])` → **`tags.GetCodePaths()` + `tagentity.GetCodesByCodePaths(type, ...)` 取 code**（禁止用 `tags.GetCodes()`：它不按 type 过滤，会把授权凭证 code 混入），再 `IN (codes)` 查询。现有各模块列表的 `TypePaths` 口径不统一（machine `[Machine, AuthCert]`、db `[DbInstance, AuthCert]`/`[DbInstance, AuthCert, Db]`、redis `[Redis]`、es `[EsInstance]`/`[EsInstance, AuthCert]`、mongo `GetAccountResourceCodes`），统一为单段 `[type]`；已核对 `buildTypePathFilter`（`tag/application/tag_tree.go`）对单段 `[type]` 仍通过 `needFilter`/`CodePathLikes` 覆盖“账号只授权到凭证/子库子节点”的路径，但迁移前后必须做可达性对照测试（有凭证类型至少一个只授权到凭证节点的账号，无凭证类型如 container 只测资源节点，结果集合一致）。按属性筛选先查 `t_resource_attr_index` 得到 `resource_code` 集合，与标签可达 codes 取交集后直接查主表。**查询顺序固定为：标签可达集合 ∩ 属性筛选集合 ∩ 类型/关键字条件 → 去重 → 统一排序 → COUNT + 分页**；**禁止「先分页后内存过滤」**（会导致每页条数不稳定、total 不准、后续页漏项）。`IN (codes)` 在 codes 超过阈值（如 5000）时改为派生查询/关联查询，或按可达 code 分片取回后合并统一排序再分页，保证 total 与每页条数准确。无可达资源（nil 或空集合）直接返回空页，不构造无条件查询（`pkg/model/query_cond.go` 中 `In(nil)` 跳过条件、`In(空集合)` 恒假，必须显式区分）。
- **分页列表强制单 `type`**（`GET /api/resources` 的分页查询不接受空 type，避免跨类型拼接出现跨页重复/漏项）；`type` 为空或逗号分隔多个只用于不分页的全局资源目录与 AI 检索（按类型逐个取可达 codes 批量查，结果上限 500 条，超出返回业务错误并提示按 type 分页，不静默截断）。权限仍只要求登录 + 标签可达；不引入全文引擎，keyword 仍走普通 LIKE。
- 标签统计与子树口径由各模块注册的 `TagSubtreeBuilder`（以及标签树的 root contributor）决定，不再在 `TypeDef` 上维护一份无人消费的 `TagTypePath` 声明。**计数必须覆盖无凭证资源**：kafka/mongo 允许无凭证、container 无凭证，不能因缺少凭证节点而漏计；资源树按类型分批加载时同样使用该口径，避免树节点因目录上限静默缺失。

### 5.8 其他模块的配套修改

| 位置 | 修改 |
|---|---|
| `server/internal/ai/application/resource/*` | 删除 machine/db 专用的 provider 分支，改为通用目录：遍历注册表，`ResourceDescriber` 描述单个管理资源（不含敏感值），`OperationTargetProvider` 负责把一条管理资源展开为零/一/多条可操作目标（机器按凭证展开、数据库资源按 `t_db` 展开）；无目标的资源不产出。当前 `ai/application/resource/machine_provider.go`（机器 × 凭证多行）与 `db_provider.go`（返回 `t_db` 而非实例）的语义由各自模块实现该能力保留，不再硬编码在 ai 层 |
| `server/internal/alert/application/evaluator/*` | 删除 `ResourceIdsByCodes` 这层 code→id 反查：告警事件、规则 `scope_value`、查询过滤的 `ResourceId(s)` 改为 `ResourceCode(s)`，评估器统一直接以 code 为资源键；规则 scope 校验由「正整数 id」改为「合法 code 格式（`^[A-Za-z0-9_]+$`、长度 1..32）」；`ResourceName` 改为调用资源模块；指标取数通过 `MetricProvider.CollectMetrics` 批量采样（一次采集同一时间快照的多个指标，`Unavailable` 表示不可判定指标，告警模块继续负责条件组合与告警生命周期），不再直接注入 machine/db 应用服务（已核对 `t_alert_silence`/`t_alert_inhibition`/`t_alert_escalation` 不含资源数字 id 引用，不在改造范围；`imsg.ErrRuleScopeValueInvalid` 中英文文案同步改） |
| `server/internal/tag/api/tag_tree.go` 的 `CountTagResource` | 删除硬编码 8 行；计数逻辑迁到资源模块 `GET /api/resources/counts`（遍历注册表 + TypeDef，响应 key 来自 TypeDef），tag 模块不反向依赖 resource 模块；前端计数调用同批切换（前端消费点：`views/ops/tag/api.ts:countTagResource`、`views/ops/tag/TagTreeList.vue` 的 `resource.componentConf.name`/`countKey` 与计数调用，见 7.7） |
| `server/internal/label/**` + 前端 label 模块 | `TargetId uint64` 改为 `TargetCode string`（varchar 64）；运维资源目标统一 `target_type='resource'` + `target_code=资源 code`，非资源目标（告警规则等）保留 `target_type`、存十进制 id 字符串；同步改 `label` 模块 API 路径参数、form/VO（`targetId`→`targetCode`）、`ListByTargetIds`/`SaveBindingsByLabels`/`DeleteByTarget` 签名、`fillBindings` 的返回 key（`Record<number,…>`→`Record<string,…>`）及 alert 模块调用点（`alert_rule.go`/`alert_inhibition.go`/`alert_notify_policy.go` 传 `strconv.FormatUint(id)`）；唯一索引改 `(label_id, target_type, target_code)`（见 6.4）；调用点以全仓 grep `SaveBindingsByLabels`/`DeleteByTarget` 为准（`alert_silence.go`/`alert_escalation.go` 若有调用同口径传十进制 id 字符串） |
| `server/internal/agentops/**` + `internal/ai/**` | `match_cond.resourceIds []uint64` 改为 `resourceCodes []string`；`OpsTriggerEvent.ResourceId`→`ResourceCode`，webhook 解析同步改为 `resourceCode`（升级说明单列外部监控 webhook 需改字段；过渡期可同时接受 `resourceId`，映射来源限定为迁移导出的 `(type, 旧id, code)` CSV，由部署方一次性导入为静态配置或外部换码，**运行时不得依赖 CSV 文件**）；`t_aiops_task.extra.instructionSegments[].extra`、`t_ai_turn_item.payload`、`t_aiops_proposal.params` 中的资源 id 按 1.3/6.4 清单改写；`t_aiops_run.instruction` 中已由 `instructionText` 展开的文本（`agent_task.go` 保存运行时会写入）若含旧 `machineId`/`dbId` 文本，在途/排队 Run 按 `t_aiops_task` 同口径改写（无法解析 fail-closed 列出 run id，已终态历史 run 仅展示保留）；AI 资源目录与工具入参 schema 统一用 code（`ai/tools/monitor/monitor.go` 的 `ResourceId`、`ai/tools/dbtool/*.go` 的 `DbId`、`ai/tools/machinetool/command_exec.go` 的 `MachineId` 及工具描述/提示词同批改）；`t_ai_turn_item.payload` 中 tool_use 入参若持久化了 `machineId`/`dbId`，按历史快照仅展示保留、新写入用 code |
| SSH 隧道网络键 | `db_instance` / `es_instance` 等 `GetNetwork` 返回的 `类型+ssh:<id>` 及 dialer 解析统一改为编码 `machineCode`（仅运行期键，重启即废弃）；相关单测同步 |
| `server/internal/db/**` | db 库引用字段全部去 id 改 code：`DbSQL.DbId` / `DbSQLExec.DbId` / `DbAiTerm.DbId` / `DbSchemaBaseline.DbId` → `DbCode`；`DbTransferTask` / `DataSyncTask` 删除 `SrcDbId/TargetDbId` 只保留并校验 `SrcDbCode/TargetDbCode`（`TargetDbType` 是目标数据库类型、`TargetFileDbType` 是导出文件类型，均保留）；`DbMaskColumn` 以已有 `DbCode` 为权威、`InstanceId` → `InstanceCode`；查询条件/权限范围 `AccessibleInstanceIds/AccessibleDbIds/ScopeDbIds` → `AccessibleInstanceCodes/AccessibleDbCodes/ScopeDbCodes`（含软删 t_db 仍可回填 code）；模块 API 路径/表单/VO 中的资源标识 `dbId`（包括 DbSession 取消/会话类接口、`db/api/form/{db_column_acl,db_table_acl,db_sql_draft}.go`、`db/application/dto/acl.go` 的 `DbId`）同步改 `dbCode`；`db/domain/entity/query.go` 的 `AccessibleInstanceIds/AccessibleDbIds/ScopeDbIds` 一并改 code 集合；`t_db.code` 不加唯一索引，新建时业务层 `Exists` 查重 + 撞则重试，**存量空值/重复迁移前 fail-closed 消歧，运行时按 code 定位必须唯一（多条返回业务错误，不取首条）**；明确区分 `instanceCode`（`t_resource.code`）/`dbCode`（`t_db.code`）/`dbName`（物理库）三层身份：告警与实例健康用 `instanceCode`，SQL/同步/迁移/脱敏/基线/AI 数据库工具用 `dbCode` |
| `server/internal/mq/kafka/api/vo/kafka.go` | 删除（VO 统一），密码不再回显 |
| `cli/cmd/shared/resolve.go` 等 | 列表接口从 `/machines`、`/redis`、`/mongos` 改为 `/resources?type=` |
| `pkg/req/**` | `Ctx` 增加请求级权限字段（或 `WithRequiredPermission` 复制 `Conf` 副本），`PermissionHandler` 优先读请求级权限，不再写路由级共享 `*Conf`；现有 `machine/api/machine.go` 的 WsSSH 写法同步替换；补 `-race` 并发单测 |
| 资源模块 `domain/repository` + `infra/persistence` | 定义 `ResourceRepository`，基于基座已有 `SelectBySQL(ctx)`/`Exists(ctx)`/`CountByCondCtx(ctx)` 与 `Tx(ctx, ...)` 实现 ctx 版按 code 读取与按 code 的列级更新/软删/启停，满足 `archguard.TestNoCtxlessReadsInsideTxClosure`；**不扩大 `pkg/base` 公共接口**（确有跨模块通用需求再另行确认） |
| `server/internal/tag/application/tag_tree.go` | `UpdateTagName`/`SaveResourceTag` 提供 ctx 版本（或确认内部只读已提交数据）；`t_tag_tree.name` 扩列见 3.1/6.3；删除/保存标签时按 `TagSubtreeBuilder` 生成的完整子树比对 |
| `server/internal/tag/application/resource_auth_cert.go` | `FillAuthCert` 等出口核对不回显凭证 extra 中的 `redisNodePassword`/`passphrase`；`RelateAuthCert` 提供 ctx 版本并保持 nil=跳过、空数组=清空语义 |
| `server/internal/db/application/db_instance.go` | `genDbInstanceResourceTag` 迁移为 db 模块 `TagSubtreeBuilder`（实例→凭证→库）；`dbInstanceConnectionChanged` 的语义提升为连接配置指纹（修改名称/备注不重建连接）；`TestConn` 返回 `ConnTestResult`（保留 TLS 状态与 TLS 备注） |
| 各业务模块连接池/隧道池 | 池键统一为 `(type, code, 连接配置指纹)`；修改名称/备注/自定义属性不改变指纹、不重建连接；`GetNetwork` 持久化值只含 `+ssh:<machineCode>`，运行期 dialer/池键带指纹 |
| `server/internal/machine/**` 表单 | 批量参数 `MachineIds` 等改 `machineCodes`；`MachineProtocolEnum`/`protocol` 整数判断改 variant 字符串 |
| i18n | 新增 imsg：资源已存在、属性校验失败（带属性名）、属性值重复、类型未注册、密文冲突、模型版本过期（schemaVersion 冲突）等，中英文成对 |

### 5.9 新增一类资源的接入清单（开闭性验收）

以后加第 9、10 类资源（如 consul、etcd、git 仓库等），按下列清单作业，且**不修改** `internal/resource` 核心与已有类型的代码：

1. 后端：在业务模块定义领域投影（`ResourceSnapshot` + `Spec`）与 `TypeDef`（含 `ModelVersion`）；`init` 中 `resourceapp.RegisterType(def, opts...)`；按需实现并注册 `SaveNormalizer` / `SaveValidator` / `DeleteGuard` / `ConnTester` / `ChangeListener` / `TagSubtreeBuilder` / `ResourceDescriber` / `OperationTargetProvider` / `MetricProvider`；有特殊身份串时在 `internal/pkg/resmodel` 注册命名归一化器并用 `IdentityNormalizer` + `IdentityVersion` 引用（保证迁移与运行时同一实现）。
2. 表结构：不需要新建表；新增可选属性只改 TypeDef，不走迁移；需要新类型编号时在 `consts` 登记类型元数据（含类型 key、是否可统一管理），并在 TypeDef 声明唯一的 `CodePrefix`（如 `etcd_`）。
3. 权限与菜单：迁移插入菜单与新权限码（仅此一次数据改动）。
4. 前端：树侧沿用现有登记（root contributor / 运行期命令）；管理面板只需在 `ResourceConfig` 声明类型扩展——`list.liveColumns`（运行态列）、`list.toolbarActions` 与 `list.rowActions`（打开已有的终端/文件/SQL/脚本/批处理等运行期组件）。列表的类型筛选项由 `/resources/types` 的 `viewable` 决定（单一真源在服务端，前端不重复声明权限码）；不写列表页、不写编辑组件、不设 SpecSection；公共列、筛选、新增/编辑抽屉、授权凭证、自定义属性全由通用页与 schema 自动渲染。扩展边界按 5.2 三级：普通字段 → 共享复合控件 → 受控业务扩展；本期 8 类只用前两级。
5. 测试：注册表完整性断言自动覆盖新类型；补该类型的保存校验、连接测试、删除守卫单测；若声明了 `ResourceDescriber` / `OperationTargetProvider` / `MetricProvider` 补对应断言；并纳入 9.5 的架构验收（含测试专用虚拟类型）。

对应的防回退测试（M1 交付）：
- 注册完整性：可统一管理的资源类型集合（由 `consts` 元数据派生）中每个类型都有且仅有一个 TypeDef，且无重复注册（测试放外部测试包/独立包，避免导入环）；
- 无类型硬编码：对 `server/internal/resource` 做 AST/ grep 检查，出现 `ResourceTypeMachine` 等具体类型常量或 `"machine"`/`"db"` 等类型 key 字面量分支即失败（属性集常量除外）；
- 迁移隔离：对历史迁移做**类型级** AST 检查（不是粗暴禁止 import 整个实体包）：凡引用本次被删除/改字段的实体类型或字段（如 `machineentity.Machine`、`dbentity.DbMaskColumn.InstanceId`、`mqentity.Kafka`、`alertentity.AlertEvent`、`labelentity.LabelBinding`）即失败；`v1_13` 与 `migrationx` 除外；
- 前端注册完整性：vitest 断言 `/resources/types` 返回的每个类型在 `resourceRegistry` 中都有配置，且每个类型都能在资源-资源树统一列表（类型筛选选中该类型）渲染默认列、在统一抽屉渲染出表单（无 SpecSection 也能完整保存）；`ResourceListPage`/`ResourceEditDrawer` 内无 `resourceType === 具体类型` 分支。

---

## 6. 数据迁移

### 6.1 批次落点

- 以 `server/internal/pkg/config/app.go` 的 `Version` **当前值**为准。已按要求改为 `v1.13.0`，本次新建大版本目录 `server/migration/migrations/v1_13/`：版本入口 `v1_13.go` 的 `Migrations()` 调 `v1130()`，批次文件 `v1_13_0.go`，迁移 ID 前缀 `v1.13.0-resource-`；并在 `migration/migrations/migrations.go` 的 `All()` 末尾追加 `v113.Migrations`。已发布的 `v1_12` 及更早批次保持冻结不动（只允许等价快照替换，迁移 ID、顺序与行为不变，见 6.2）。
- 后续如需升级版本，必须先修改 `Version`，再按新值建目录和批次文件。**禁止**按"下一个版本号"自行新开文件（本次已按要求将 Version 改为 `v1.13.0`）。
- **执行环境约束（本次必须显式处理）**：`server/main.go` 通过 `starter.WithOnDbReady` 在数据库初始化后、Redis/Cache 初始化前执行迁移（`pkg/starter/starter.go`），因此 `migration.RunMigrations` 里的 Redis 分布式锁此时拿不到 Redis 客户端（`rediscli.NewLock` 返回 nil 直接跳过）。本次涉及删旧表与全量回填，不能依赖现有迁移锁保证多实例安全，必须按 6.6 的「单迁移执行 + 启动门禁」执行。

### 6.2 冻结迁移中的实体引用

这些已发布的迁移直接引用了即将删除或改字段的实体（当前核对到以下 9 个文件；**以受影响类型/字段的类型级 grep 为准，不以文件数量为验收依据**）：

- `initdb/initdb.go`（`Machine`、`MachineFile`、`MachineTermOp`、`MachineScript`、`DbInstance`、`Db`、`DbSQL`、`DbSQLExec`、`DataSyncTask`、`DbTransferTask`、`Mongo`、`Milvus`、`Redis` 等）
- `v1_9/v1_9.go`（Machine）
- `v1_10/v1_10.go`（EsInstance、Container、**`mqentity.Kafka`**）
- `v1_11/v1_11.go`（Milvus）
- `v1_12/v1_12.go`（DbMaskColumn、DbMaskRule、DbTransferTask、DbTransferCheckpoint、DbTransferLog、DataSyncTask、MachineScript、MachineMetric、DbSchemaBaseline、DbSQLExec、**AlertEvent**、**LabelBinding** 等）
- `v1_12/v1_12_3.go`（DbInstance 的 TLSMaterialEnc 列；**DbSQLExec、DbMetricSample**）
- `v1_12/v1_12_4.go`（DbAiTerm）
- `v1_12/v1_12_5.go`（DbSchemaBaseline、DbTransferLog、DbTransferCheckpoint、DataSyncTask、DbTransferTask、DbMaskColumn、Db；并**直接访问 `row.DbId`、`tag.InstanceId` 字段**，对 `t_db` 用 `Where("instance_id = ?")` 原始列条件）
- `v1_12/v1_12_6.go`（MachineProbe、MachineProbeCheck、MachineExecTask）

实体删除/字段改名后这些文件将无法编译或行为漂移。处理方式：

- 在 `server/migration/migrations/migrationx/legacy_resource.go` 中定义**表结构冻结快照**：`LegacyMachine`、`LegacyDbInstance`、`LegacyDbMaskColumn`、`LegacyDbSchemaBaseline`、`LegacyDbSQLExec`、`LegacyDbMetricSample`、`LegacyDbAiTerm`、`LegacyMachineProbe`、`LegacyMachineExecTask`、`LegacyKafka`、`LegacyAlertEvent`、`LegacyLabelBinding` 等，字段与 tag 与删除前的实体逐字一致，并带 TableName；**快照必须保留迁移代码直接访问的字段**（如 `LegacyDbMaskColumn.InstanceId`、`LegacyDbSchemaBaseline.DbId`、`LegacyMachineProbe.MachineId`）与原始列名（`instance_id`/`db_id`/`machine_id`）。
- 上述冻结文件只把类型引用替换为快照类型，迁移 ID、顺序和行为都不变。这是编译层面的必要替换，不算修改冻结迁移的逻辑。
- 冻结范围由**类型级 AST 测试**固定：扫描 `migration/migrations`（除 `v1_13` 与 `migrationx`），凡引用本次被删除/改字段的实体类型或字段即失败；不粗暴禁止 import 整个实体包（包内仍有不受影响的实体）。后续再改实体字段时测试会直接拦住漏冻结。
- 新装库仍会先建出旧表（快照类型建旧列），随后由本批迁移合并（空表）并删除，结果正确；升级库中已记账的旧迁移不会重跑，旧列由 v1_13 探针式迁移处理（新列已存在、旧列不存在且无数据时视为已完成）。

### 6.3 迁移步骤

gormigrate 配置了 `UseTransaction: true`，但 MySQL 的 DDL 会隐式提交事务。所以**每一步都必须能独立重跑**，不能依赖外层事务回滚。

| 序 | ID | 内容 | 幂等判据 |
|---|---|---|---|
| 1 | v1.13.0-resource-tables | AutoMigrate 五张新表（`t_resource`、`t_resource_attr_def`、`t_resource_attr_index`、`t_resource_change`、`t_resource_type_state`；`attr_index`/`change` 用 `resource_code`），以及辅助表 `t_resource_migrate_mark(step, detail)`；并把 `t_tag_tree.name` 由 `varchar(50)` 扩为 `varchar(255)`（Migrator AlterColumn，MySQL/SQLite 均可，扩列幂等） | AutoMigrate 本身幂等；扩列按当前列长探测（已 ≥255 则跳过） |
| 2 | v1.13.0-resource-merge | 依次处理 8 类资源（含软删除行）：先**跨 8 张旧表按大小写不敏感全局校验 `code` 非空且无重复**；校验 `t_db.code` 非空且唯一（空/重复 fail-closed 列出待消歧记录），已有 `src_db_code/target_db_code` 必须与旧 id 对应的 code 一致；再按 `internal/pkg/resmodel` 的新归一化规则全量计算 `identity_key` 并**仅对存活行预检同类型重复**（命中则自动保留一条存活、其余降级为软删除行并打 WARN 日志；软删除行允许与存活/其他软删行同身份）；均通过后保留原 `code`，`id` 由自增分配（**不保留原 id，也不做任何 id 映射**）；完成字段映射（1.1/4.1，machine `ciphers`/`keyExchanges` 逗号串转 JSON 数组）、`ssh_tunnel_machine_id→ssh_tunnel_machine_code`（旧值 ≤0（0/-1）→空串；否则查旧 `t_machine`（含软删除）的 code，查不到则报错停止）、旧密文先解密为明文再并入 `secret_attrs`、旧 extra 出现映射清单外的顶层键 fail-closed 列出（machine 的 `proxyPasswordClear` 属已知可丢弃键，丢弃并记日志不阻断）、kafka/mongo 拆默认授权凭证（`Type=AuthCertTypePrivateDefault(12)`、`CiphertextType=Password`）并按标签路径挂凭证节点，默认凭证用稳定迁移标记（`t_resource_migrate_mark` 记录 `type:code:default-cert`）保证重跑不重新生成随机名；软删行写入 `is_deleted=1` 且**插入时即携带非零唯一 `alive_token`（最终为 id）**，不得先以 0 插入再回填（会与同身份存活行或彼此撞唯一索引）。每行单事务完成插入与伴随写入，伴随写入自身幂等（凭证按 `resource_code+name` 查重、标签节点按 `type+code_path` 查重） | code 已在 `t_resource` 则跳过（但需补齐缺失的伴随写入，按各自幂等键判定）；旧表不存在则跳过整表 |
| 3 | v1.13.0-resource-attr-index | 为已迁移数据生成检索索引；本期内置属性均不可检索，实际为空，保留作为以后重建索引的统一入口 | 先删后插 |
| 4 | v1.13.0-resource-ref-code | 按 1.3 清单把各引用表改为 code 列：加新列 → 按旧资源表 `id→code` 回填 → 校验无悬挂 → 删旧 id 列并重建相关索引（逐表完成写 mark，详见 6.4）；所有回填 UPDATE 一律按主键游标分批（每批 500~1000 行，兼容 MySQL `sql_safe_updates=1`）；**`t_label_binding` 走独立子步骤**（先加 target_code 回填、建新唯一约束、再切 target_type、最后删旧列与旧索引，不能原地改 target_type 后删旧列，见 6.4）；JSON 类改写可重入 | 探针式状态机（见 6.4）；旧表不存在则跳过；DDL 后同时探测目标列与索引/约束存在且符合预期 |
| 5 | v1.13.0-resource-permissions | 写入新增权限码（`migrationx.InsertResource`）并授予角色；新增「资源属性」菜单。父菜单按 `t_sys_resource` 现有 code/ui_path 前缀反查（不硬编码 id）；需要显式 id 时按 `max(id)+1` 生成并查重 | InsertResource 自带幂等（包括复活软删除行） |
| 6 | v1.13.0-resource-drop-legacy | **先校验**：① 每类旧表与 `t_resource` 中该类型的 **code 集合逐项相等**（不只比较行数），软删状态与关键字段（name/host/port/variant/extra 归一化后）一致；② 各引用表无空/非法 code，且按 code 关联全量命中（白名单降级项：告警事件空 code、仅展示类历史快照：流程快照/已终态提案/AI 历史轮次保留旧 id）；③ 目标索引/唯一约束存在且列结构正确（防「删列已提交但新索引未建」被误判完成）。任一不满足返回错误、不删表（fail-closed）。默认将 `(type, 旧id, code)` 映射导出 CSV 写入日志目录，仅作外部调用方一次性换码参考，运行时不得读取（过渡兼容 webhook 的部署方一次性导入为静态配置，见 5.8）。校验通过后删除 8 张旧表与 mark 表 | 表不存在则跳过 |

`id` 在新表内由自增分配，没有任何业务含义，也不被任何引用表或 API 使用，因此无需保持区间不相交或做新旧 id 映射；迁移的全部对应关系只靠原 code（8 张旧表都已有）与旧 id 做一次就地查表回填。

**本批新增迁移的写法约束**：迁移文件内只使用私有行结构（字段与该步需要的列精确对应），不 import 业务实体与资源模块的 registry/校验器。原因：迁移 ID 一旦记账就永久有效，后续升级如果实体字段变化、`Version` 升级后代码变化，已发布的迁移不能跟着变；迁移里的去重/hash/加密只依赖与运行时共用的 `internal/pkg/resmodel`（按 `IdentityVersion` 冻结发布，见 2.3 原则 8）与 `migrationx` 中的固定数据表，不复制算法。

### 6.4 引用改为 code：就地查表回填，天然幂等

旧 id 不再被生成、不再有映射表，因此不存在旧新 id 区间重叠与二次映射问题；回填只依赖旧资源表自身的 `(id, code)`。每张表按「加新列 → 回填 → 校验无悬挂 → 删旧列/重建索引 → 写 mark」顺序执行，失败重跑时只回填仍为空的行。

同类型直接引用按主键游标分批做关联回填（MySQL 与 SQLite 都可用相关子查询）；**所有回填 UPDATE 一律带主键范围条件分批执行**，即使单条 UPDATE 可写也不整表更新——既避免长事务与内存膨胀，也避免 MySQL `sql_safe_updates=1` 对“无 key 列条件 UPDATE”直接报错：

```sql
-- 幂等：按主键游标分批（示例 id 区间 (0,1000]），只处理新列仍为空且旧引用非零的行；旧表在本步仍未删除
UPDATE t_db SET instance_code = (
    SELECT ti.code FROM t_db_instance ti WHERE ti.id = t_db.instance_id
) WHERE id > 0 AND id <= 1000 AND (instance_code IS NULL OR instance_code = '') AND instance_id <> 0;
-- 校验：有旧引用但没回填上 = 悬挂引用（旧数据里实例已被物理删除），fail-closed 不删旧列
SELECT COUNT(*) FROM t_db WHERE instance_id <> 0 AND (instance_code IS NULL OR instance_code = '');
```

所有回填（含大表 `t_db_metric_sample`、`t_machine_metric`、`t_machine_probe`、`t_alert_event` 等）统一按主键游标分批（每批 500~1000 行）执行同一语义；每批只更新仍为空的行，重跑安全。DDL（加列/删列/建索引）跨方言用 GORM Migrator 封装并**每次 DDL 后重新探测列存在性**（防止 MySQL DDL 自动提交后崩溃、或删列静默失败）。

逐表探针式状态机（崩溃点是 MySQL DDL 自动提交后的任何时刻）：
- 新列不存在 → 加列；有旧列且有非零旧引用 → 回填；校验无悬挂；删旧列/旧索引并建新索引；写 mark。
- 新列存在、旧列也存在、已回填无悬挂 → 跳过回填，直接删旧列/旧索引、建新索引，写 mark。
- 旧列已消失、新列存在且校验通过，**且目标索引/唯一约束存在并符合预期** → 视为已完成，补写 mark（防止「删列已提交但 mark 未写」或「删列已提交但新索引未建」的崩溃重跑）；旧列已消失但索引缺失/不符合预期 → 补建索引后再写 mark。
- 旧列已消失但校验不通过（如历史孤儿）→ 报错停止，不自动修改数据。
- JSON 类改写（alert_rule/trigger/flow/aiops task/ai turn item/proposal/aiops run）幂等判据：带独立目标键的 JSON（`resourceCodes`/`resourceCode`/`dbCode`/`instructionSegments` 等）以「目标键已存在」判定已改写，但若旧键与新键同时存在，必须校验二者解析结果一致（不一致 fail-closed 列出），不能只看新键存在就跳过；单值字段（`alert_rule.scope_value`、biz_form 的 `id`/`dbId`、proposal 参数）以「值命中旧资源表的 code 集合」判定已改写，否则按旧 id 解析改写，两边都解析不到即 fail-closed 列出。只改已知路径，保留未知键；JSON 解析使用 `json.Decoder.UseNumber()` 或 `json.RawMessage` 保留未修改字段，避免 `map[string]any` 把大整数转成 `float64` 造成精度丢失。

各表回填规则：

| 表 | 旧列 → 新列 | 回填来源与规则 |
|---|---|---|
| t_machine_file / t_machine_script / t_machine_term_op / t_machine_metric / t_machine_probe / t_machine_exec_task | machine_id → machine_code | `t_machine.id = machine_id → t_machine.code`（含软删除行）；t_machine_script 的旧值 ≤0（公共脚本 0 等）直接置空串；新列统一 `varchar(32) not null default ''`；引用列上的旧索引重建为新列索引 |
| t_db | instance_id → instance_code | `t_db_instance.id → t_db_instance.code` |
| t_db_mask_column | instance_id → instance_code；db_code 空且 db_name 非空的历史行按 `(instance_id, db_name)` 回填 `t_db.code` | `t_db_instance.id → code`、`t_db.id → t_db.code`（含软删除行）；回填不到则 fail-closed 不删旧列；实例级通配（db_name 为空）保留 db_code 为空 |
| t_db_metric_sample | instance_id → instance_code | `t_db_instance.id → code`；重建索引为 `(instance_code, metric, sample_time)` |
| t_db_schema_baseline | instance_id → instance_code；db_id → db_code | `t_db_instance.id → code`、`t_db.id → t_db.code`（含软删除行）；唯一索引重建为 `(db_code, db, table)` |
| t_db_ai_term / t_db_sql / t_db_sql_exec | db_id → db_code | `t_db.id → t_db.code`（含软删除行）；`t_db_ai_term` 索引改为 `(db_code)`；任何引用为空/悬挂都 fail-closed 不删旧列 |
| t_db_transfer_task | src_db_id / 仅目标为数据库时的 target_db_id 删除，保留已有 src_db_code / target_db_code | src 必填；mode=1（迁到数据库）时 target 必填；**mode=2（迁到文件）时 target_db_id/target_db_code 允许为 0/空串不参与校验**；已有 code 为空时按 `t_db.id → code` 回填，回填后仍空/找不到则报错停止（不删 id 列）；target_db_type 保留 |
| t_db_data_sync_task | src_db_id / target_db_id 删除，保留已有 src_db_code / target_db_code | src 与 target 均必填；已有 code 为空按 `t_db.id → code` 回填，仍空/找不到则报错停止（不删 id 列）；双向同步反向任务只互换 code |
| t_alert_event | resource_id → resource_code | 按 resource_type 路由到对应旧资源表（`id → code`）；索引重建为 `(resource_type, resource_code)`；resource_type 不在 8 类映射内或源资源已物理删除的历史孤儿事件允许 resource_code 置空并记 warn（已有 resource_name 展示） |
| t_alert_rule | scope_type=1 时 scope_value | 按 resource_type 路由，把数字 id 字符串换成 code；**存在无法解析的引用时直接报错停止并列出规则 id**（禁止改成空导致范围意外扩大或规则静默失效） |
| t_label_binding | target_type + target_id → target_type + target_code | 运维资源类旧 target_type（machine/db_instance/redis/mongo）统一改为 `target_type='resource'`、`target_code=旧资源表 code`；非资源类（alert_rule 等）保留 target_type、target_code 存原数字 id 的十进制字符串；资源目标悬挂绑定删除并记 warn。**必须走 6.4 专用子步骤**：旧唯一索引 `(label_id, target_type, target_id)` 下不同资源表的相同数字 id（如 machine=7 与 redis=7）在原地改 target_type 后会冲突，不能直接「加列回填→改 target_type→删旧列」 |
| t_aiops_trigger.match_cond | resourceIds → resourceCodes | 有 resourceType 时路由到对应旧资源表；**resourceType 为空且 resourceIds 非空时因旧数字 id 跨表重叠无法判定类型，报错停止并列出触发器 id**（要求人工补类型或清理，禁止错标）；解析改写保留其余键（`map[string]any`，不丢未知字段）；白名单任一项无法解析则报错停止并列出 id（禁止删成空白名单匹配全部）；解析失败的条件原样保留并记 warn（派发侧本来就会跳过） |
| t_flow_procinst.biz_form | `redis_run_cmd_flow` 的 `id` → `code`；`db_sql_exec_flow` / `db_export_flow` 的 `dbId` → `dbCode` | 解析并替换对应键，保留其余键；在途审批工单（未完成）必须改写成功，无法解析则 fail-closed 列出工单 id 与 biz_type（否则审批通过后执行必失败）；仅已完成的历史快照无法解析时保留原 id 并记 warn |
| t_aiops_task.extra / t_aiops_trigger 内联配置 | `instructionSegments[].extra` 的 `id` → `code` | 仅改 `type=resource` 的段，保留其余键；无法解析则 fail-closed 列出任务/触发器 id（避免模型拿到失效 id） |
| t_ai_turn_item.payload | `ContentSegment.extra` 的 `id` | 历史快照仅展示：保留原值并补写 `code`；新写入只带 `code`；无法解析记 warn 不阻断。若 tool_use 入参（工具调用参数）中也持久化了 `machineId`/`dbId`，按同一“仅展示保留、新写入用 code”口径处理 |
| t_aiops_proposal.params | 工具参数 `machineId` / `dbId` | 仅处理待审批（未终态）提案，按工具参数声明改写为 `machineCode` / `dbCode`；无法解析则 fail-closed 列出提案 id（已执行/已拒绝的历史提案不参与执行，可保留原值并记 warn） |

**`t_label_binding` 专用迁移子步骤**（独立探针状态机，崩溃可重入）：
1. 加 `target_code varchar(64) not null default ''`；若旧表 `target_id` 不存在（新装库）直接跳过并确保新唯一索引存在。
2. 回填：资源类按 `target_type` 路由到对应旧资源表（含软删行）取 code 写入 `target_code`；非资源类写 `target_id` 十进制字符串；回填不到的资源类悬挂绑定记 warn 并标记待删除（`target_code=''`）。
3. 校验：除待删除悬挂行外 `target_code` 非空；检查 `(label_id, target_type, target_code)` 无重复（重复时 fail-closed 列出）。
4. 在旧唯一索引仍存在时，先**新建**新唯一约束 `(label_id, target_type, target_code)`（或先删旧唯一索引再加新约束；两者顺序必须保证任一中途状态可重入）；资源类记录此时仍是旧 `target_type`，新约束下不会与旧索引冲突。
5. 将资源类 `target_type` 统一更新为 `'resource'`（此时旧唯一索引已移除，machine=7 与 redis=7 不会再冲突）；删除第 2 步标记的悬挂绑定。
6. 删除旧列 `target_id` 与旧索引，写 mark；重跑时按列/索引存在性与数据校验判定所处阶段。
7. 测试必须包含「同一 label 同时绑定 machine=7 与 redis=7」「资源类与非资源类 target_id 相同」「悬挂绑定」三类夹具。

**悬挂引用策略**（逐表写在迁移代码里）：结构性子表（machine 子表、t_db 族、db 库引用表、基线）与安全敏感条件（告警规则范围、触发器白名单）一律 fail-closed 报错停在不删旧列阶段；全量冗余/历史类数据（告警事件、标签绑定、流程快照）按上表降级并 warn。

迁移期的 `identity_key` 归一化与哈希只调用 `internal/pkg/resmodel`（与运行时同一函数；`TypeDef.IdentityNormalizer` 仅引用 resmodel 注册键，迁移不 import 业务模块），避免迁移写入值与运行时重算值分叉。

### 6.5 迁移测试（`server/migration/migrations/v1_13/v1_13_0_resource_test.go`）

使用 `migtest` 在 SQLite 上构造夹具，覆盖：

1. 8 类资源各至少 2 行，包含软删除行、extra 带键、kafka 明文密码、mongo 带口令的 uri（含 percent-encoded 字符）、db 的 tls_material；其中软删除行仍参与引用回填（旧表含软删行，code 不丢）；旧隧道字段包含 0 与 -1 两种不走隧道的取值，均映射为空串；
2. 1.3 中每张引用表均有命中行：machine 6 张子表、t_db 族（含 t_db_schema_baseline、t_db_ai_term、t_db_sql、t_db_sql_exec）、t_db_transfer_task（含迁到数据库 mode=1 与迁到文件 mode=2 目标为空的合法情况） / t_db_data_sync_task（含已有 code 为空需回填与已有 code 不覆盖两种情况）、t_db_mask_column（含 db_code 为空但 db_name 非空需回填与实例级通配两种情况）、alert_event、alert_rule、label_binding（含非资源目标与运维资源目标，资源目标统一 target_type='resource'）、trigger match_cond、flow biz_form；逐列断言回填后的 code 与原资源表一致（`machine_script` 的 ≤0 → 空串，`t_db` 引用按含软删除行的 t_db.code）；
3. 旧 id 与新 id 无关：故意让新分配的 id 与某类旧 id 相等，验证回填结果不受影响（因为只按旧表 id→code）；
4. 重跑整批迁移结果不变；批大小调小（如 2）后重跑结果与一次性处理一致；
5. 中途失败后恢复：人为在 merge 步骤第 N 行、回填步骤某张表半数行处、删旧列后写 mark 前注入错误，修复后重跑得到正确结果，不重复插资源、不重复建凭证；
6. 探针式恢复：模拟「旧列已删、mark 未写」「新列已加、未回填」「已回填、未删旧列」三种断点，重跑均能收敛；
7. 删除旧列前的校验：有悬挂引用时（如 t_db 指向已物理删除的实例、隧道字段指向不存在机器）断言报错且旧列仍在、旧表仍在；安全敏感条件（alert_rule、trigger 白名单无法解析或 resourceType 为空）断言报错并带出 ID；历史类降级项按 6.4 策略断言（告警事件空 code + warn、悬挂标签绑定删除、流程快照保留旧 id）；
8. 删表前的全局校验：人为让某类型 code 集合不一致（行数相同但 code 不同）、旧表 code 为空/重复/跨类型重复、新索引缺失，断言返回错误且旧表仍在；code 集合与关键字段一致时通过。
9. 断言敏感值：kafka、mongo 拆出的凭证能解密回原口令（mongo percent-encoded 口令已解码），且已挂到资源的每个标签路径下；mongo 的 host 不含 userinfo；无账号的 kafka、mongo 不产生凭证；机器 proxyPassword 和 db tlsMaterial 能从 secret_attrs **解密一层** 回原明文（防止双层加密）；extra 中不存在任何敏感键；
10. 断言 DDL 真生效：新 code 列存在且旧 id 列已消失，相关索引已按新列重建（避免删列假成功残留）；现有 `sqlite_full_chain_test.go`、`upgrade_path_test.go` 继续通过；迁移后资源能用 5.3 注册表完整加载，每张引用表按 code 关联 t_resource 全量命中，`t_resource` 行数与旧表一致。
11. 身份与软删：构造两条归一化后同身份的**存活**存量行（如 host 大小写不同 / mongo 同 URI 不同账号），断言 merge 预检 fail-closed 并列出；构造「一条存活行 + 多条同身份软删行」与「多条同身份软删行」，断言迁移不撞唯一索引、软删行 `is_deleted=1` 且 `alive_token=id`，同身份新建可成功；迁移后用运行时 TypeDef 重新计算 `identity_key`，逐行与库中值一致（单源校验）。
12. 新增引用面：`db_sql_exec_flow` / `db_export_flow` 的在途工单 biz_form `dbId`→`dbCode` 且审批通过后可执行；`t_aiops_task.extra.instructionSegments`、`t_ai_turn_item.payload`、`t_aiops_proposal.params`、`t_aiops_run.instruction` 按 6.4 策略改写/降级；machine `ciphers`/`keyExchanges` 逗号串已转数组；旧 extra 出现清单外键时 fail-closed；machine 旧 extra 残留 `proxyPasswordClear` 被丢弃且不阻断迁移；`t_machine_script.machine_code` 列默认空串；默认凭证 `Type=AuthCertTypePrivateDefault(12)`、`CiphertextType=Password`，重跑不重新生成随机凭证名（稳定迁移标记生效）；`t_db.code` 空/重复 fail-closed 并列出待消歧记录。
13. 加解密一致性：迁移写入的 `secret_attrs` 与默认凭证口令，运行时用 `utils.PwdAesDecrypt` 能解回原明文（防迁移侧另写 AES 格式）。
14. 名称长度与标签树：构造 200 字符资源名的存量行并执行迁移后改名，断言 `t_tag_tree.name` 已扩为 `varchar(255)`、MySQL/SQLite 均写入成功；`t_tag_tree` 节点名与资源名一致。
15. 冻结迁移编译面：类型级 AST 测试断言 `migration/migrations`（除 `v1_13`/`migrationx`）不引用本次删除/改字段的实体类型与字段；`go build ./migration/...` 通过；用快照类型跑通 `initdb → v1_12_6` 的新装库链路后再由 v1_13 合并删表，结果与升级库一致。
16. 标签绑定专用迁移：同一 label 同时绑定 machine=7 与 redis=7、资源类与非资源类 target_id 相同、悬挂绑定三类夹具，断言迁移后 `target_type='resource'` + 正确 code、非资源类保留原 target_type 与十进制 id、唯一约束 `(label_id, target_type, target_code)` 存在且旧列/旧索引已删除；模拟第 4/5/6 步间崩溃重跑可收敛。
17. `t_db.code` 与任务 code 一致性：存量 `t_db.code` 为空或重复时迁移 fail-closed 并列出记录；`t_db_transfer_task` / `t_db_data_sync_task` 已有 code 与旧 id 对应 code 不一致时 fail-closed；mode=2 目标为空仍合法。
18. JSON 改写一致性：新旧键并存且解析结果不一致时 fail-closed；改写保留未知字段且大整数（>2^53）不丢精度；`t_aiops_run.instruction` 在途 Run 按策略改写。
19. 迁移测试边界：在**历史结构**（旧表 + v1_12 已记账）上重跑 v1_12 迁移成功；在**新结构**（v1_13 已完成、旧表已删）上只重跑 v1_13 幂等；完整链第二次启动时已记账迁移全部跳过；MySQL 集成测试在设置 `MAYFLY_IT_MIGRATION_MYSQL_DSN` 时必须实际执行（未设置时 CI 门禁应判失败而不是静默跳过）。

MySQL 下用 `docker-compose.it.yaml` 跑同一套夹具的集成测试，并在测试结束时清理自建的临时库。现有 `sqlite_full_chain_test.go` 中对 v1_12 的直调重跑测试需按第 19 项调整为「历史结构重跑」夹具，不能再对新结构直接重跑旧批次。

### 6.6 升级执行与多实例门禁

本次升级包含删旧表与全量回填，且迁移在 Redis 初始化之前执行（见 6.1），必须按以下流程执行：

1. 停止所有旧版本实例、计划任务与后台 worker（包括 AI 任务/同步任务/迁移任务），确认无在途写入。
2. 备份数据库并校验可恢复；检查磁盘余量、`t_db.code` 重复与跨类型 code 冲突等升级前检查项。
3. 只启动**一个**新版本实例执行迁移（多实例同时启动时，除迁移记账外，DDL 与回填没有分布式锁保护，可能并发改表）。
4. 迁移完成后校验：`t_resource_type_state` 全部 ready、8 张旧表已删除、各引用表 code 关联全量命中（第 9.2 节 SQL）、迁移记账完整。
5. 再启动其余新版本实例；实例启动时执行**启动门禁**：若检测到迁移未完成（旧表仍存在或 v1.13 批次未全部记账）或类型状态非 ready，直接拒绝提供服务并输出明确错误，不允许带着半迁移状态对外服务。
6. 升级说明写明：外部 API 调用方与 webhook 的过渡方案（一次性导入静态映射，不依赖 CSV 文件）、回滚策略（仅支持备份恢复，不提供降级迁移）。

---

## 7. 前端改造

### 7.1 目录与文件

```
frontend/src/views/ops/resource/
├── api.ts                         # resourceApi / resourceAttrApi（统一走 Api 封装）
├── types.ts                       # ResourceVO / ResourceTypeDesc / AttrDef / ResourceAction
├── model/
│   ├── useResourceTypes.ts        # 拉取 /resources/types 并缓存（进入管理页/打开抽屉时按需刷新或带 schemaVersion 校验，属性变更与保存校验失败时强制失效；避免多管理员并发修改后陈旧）
│   ├── schema.ts                  # TypeDesc → 表单 schema + 列表列描述（复用 auto-form/json/compile.ts）；含嵌套对象/数组校验与字段展示辅助
│   ├── variantIcon.ts             # 子类型图标解析器注册表（模块贡献，schema/列表/详情共用）
│   └── authCert.ts                # 凭证类操作目标工厂（machine/milvus 等共用）
├── manage/
│   ├── ResourceListPage.vue       # 统一资源列表页（跨类型混排，嵌入资源-资源树；类型筛选/新增表单内选类型/详情抽屉/行内动作解析）
│   ├── ResourceDetailDrawer.vue   # 统一只读详情抽屉（基础信息 + 类型属性分组 + 凭证/敏感项 + 审计）
│   ├── rowScope.ts                # 行内动作/工具栏/运行态列按行类型合并去重（跨类型混排时每行按自身类型取动作）
│   └── liveColumns.ts             # 运行态列的声明式契约与批量取数
├── edit/
│   ├── ResourceEditDrawer.vue     # 唯一编辑抽屉（所有类型共用；新增态选类型，单页签合并基本信息+类型配置）
│   ├── ResourceCommonSection.vue  # 名称/备注/资源分组/状态（新增态选资源类型）
│   ├── ResourceSchemaSection.vue  # 内置属性与自定义属性分组（按 schema 自动渲染）
│   ├── ResourceChangeTab.vue      # 变更记录（diff 文本见 diffText.ts）
│   ├── tagPaths.ts                # 父标签路径归一（回填与列表/详情共用）
│   └── controls/                  # 共享特殊控件注册表（tlsMaterial / machineSelector / password / object / array 嵌套等）
├── attr/
│   └── ResourceAttrManage.vue     # 自定义属性管理页（类型列表复用 useResourceTypes）
├── ResourceOp.vue                 # 「我的资源」：左树 + 右侧运行期操作 tab（不承载资源管理）
├── ResourceOpOverlays.vue         # 全局浮层宿主（scope=overlay 的动作在此挂载；全站唯一，挂 layout 根，页面不得自挂）
└── （现有 tree/、resourceRegistry.ts、resourceOp.ts、locateResource.ts 等保留）
```

### 7.2 编辑：单一抽屉 + schema 驱动（取消 SpecSection）

```
ResourceEditDrawer（一个组件，所有类型共用）
├── 配置       单页签 config（合并「基本信息」与「类型配置」）
│     ├── ResourceCommonSection：资源类型（新增态可选，编辑态只读展示）/ 名称 / 资源分组（必填）/ 备注 / 状态（编辑态可切）
│     └── ResourceSchemaSection：按 /resources/types 返回的 FormSchema 自动渲染
│           · 属性集端点属性（host/port/variant/sshTunnelMachineCode）与类型属性按 Group 分组，variant 条件属性用 When 显隐
│           · extra 属性、secret 属性（password 控件 + 已配置占位 + 显式清空）统一由 schema 生成
│           · 嵌套对象/数组属性（如 redis 集群/哨兵 nodes）由 NestedControl 递归渲染，校验同源
│           · 特殊输入只通过共享控件：AttrDef.Control 指定，controls 注册表映射为组件
├── 授权凭证    ResourceAuthCertTableEdit（仅 UsesAuthCert 类型显示；凭证编辑弹窗在 redis 资源凭证下含哨兵节点口令）
├── 扩展属性    ResourceSchemaSection 的「自定义属性」分组（extra.custom，无定义则不渲染）
└── 变更记录    ResourceChangeTab（编辑态显示）
```

- 新增态在同一表单内选择**资源类型**（`ResourceCommonSection` 的类型下拉带类型图标）：切换类型时按新 schema 重建类型配置字段，保留名称/备注/资源分组与目标类型仍需的已录凭证；编辑态资源类型只读展示。
- 状态：编辑态可切换（新增态固定启用），保存成功后如状态有变化再调启停接口（后端 Save 不接受 status 字段）。
- 关闭守卫：表单改动做脏检查（快照比较），`beforeClose` 二次确认避免误关丢改动；校验错误按字段内联展示（`fieldErrors`），schemaVersion 冲突时刷新类型元数据并提示重试。
- 只读查看由统一详情抽屉 `ResourceDetailDrawer` 承载（基础信息 / 连接信息 / schema 属性分组 / 凭证与敏感项 / 审计），列表行与详情底部「编辑」再进入本抽屉，实现 view-first。
- 8 个旧编辑组件（`MachineEdit.vue`、`InstanceEdit.vue`…）删除，且**不设 SpecSection**；复杂表单全部属性化：
  - 机器：协议→variant；代理配置→一组带 When 的普通属性（口令为 secret 类型）；ciphers / keyExchanges→多选属性；终端录制→bool 属性；
  - db 实例：方言→variant；sid / serviceName 用 `Variants` 条件属性；TLS 可读项走 schema，证书材料用共享控件 `tlsMaterial`；
  - redis：模式→variant；standalone 直接填 host，cluster/sentinel 填结构化 `nodes`（数组）与 `masterName`（条件属性），保存由 `SaveNormalizer` 拼回 Host 列、读取由 `FormHydrator` 拆回；
  - 其余类型同理，所有字段都是普通属性，不再有类型专属整段组件。
- 新增特殊输入控件的唯一方式：前后端共享控件白名单加一个 key（Go 端只发 `control: "tlsMaterial"`，Vue 端在 `edit/controls` 注册组件），一次实现全类型可复用；不允许再写按类型拆的 SpecSection。本期只用普通字段与共享复合控件两级；未来确需第三级受控业务扩展时按 5.2 注册可复用扩展组件，不在通用页面写类型分支。
- 抽屉内「测试连接」统一调 `POST /api/resources/test-conn`（已存在资源传 type+code，留空密文由后端从库里补齐；请求里新填的哨兵节点口令/秘钥口令优先于库中旧值）；测试逻辑仍在各模块的 `ConnTester`，返回 `ConnTestResult`（耗时、消息、结构化诊断项），前端用通用诊断结果组件展示——db 的 TLS 协商状态与 TLS 备注、redis 的集群状态等作为 `Details` 保留，不再为单类型写测试结果组件。新建资源测试连接时凭证以 `authCerts` 明文随请求提交（不落库），已存在资源的同名凭证口令留空则沿用库中旧值。
- 抽屉提交时：**未改动 `authCerts`/`tags` 直接省略字段**（后端按 nil=保留，不触发关联重建），清空才传空数组；编辑保存走 `PUT /api/resources/:code`；请求携带 `schemaVersion`，服务端返回版本冲突/最新 schema 时刷新表单并提示重试。`sshTunnelMachineCode` 由 `machineSelector`（或后端下发的 `optionsSource`）选择机器 code，不提供自由文本输入。

表单编译需同步扩几处（目标：内置属性与自定义属性用同一套 schema 渲染）：
- `AutoFormItem`（`frontend/src/components/auto-form/types.ts`）增加 `rawLabel?: boolean`：现有 `label` 统一当 i18n key 翻译，而自定义属性名是用户原文（可能包含 `.` 被误当 key 路径），声明 `rawLabel` 后按原文展示（与现有 options 的 `raw` 一致）；
- `FormField`/json schema 编译支持 `when`（由后端按 `AttrDef.Variants` 生成）、`rawLabel`、`control`（共享控件名），两处适配层与单测同批改。

`ResourceConfig`（`frontend/src/views/ops/resource/resource.ts`）**删除**原来的 `manager.component`，也不再新增 `edit.specSection`；只保留声明式扩展：

```ts
export interface ResourceConfig {
    order?: number;
    resourceType: number | string;
    list?: {
        liveColumns?: ResourceLiveColumn[]; // 运行态列：列描述 + 批量 loader + 可选单元格组件
        toolbarActions?: ResourceAction[];  // 工具栏扩展（主机密钥/批量执行/文件分发/健康总览等）
        rowActions?: ResourceAction[];      // 行内运行期入口（SSH/文件/控制台等）
    };
}
```

类型可见性由 `/resources/types` 的 `viewable`（服务端按 `TypeDef.Perm.View` 计算）决定，`ResourceConfig` 不再重复声明权限码；资源-资源树页的右侧统一列表用该集合构造搜索条里的类型筛选选项，不引入双真源。

`ResourceAction` 为声明式动作（labelKey、perm、show(row)/批量条件、handler）；handler 直接打开已有的运行期弹窗/页签组件（`createResourceOpTab`、现有对话框），不引入新业务页面。资源树的 contributor / 命令注册不变（树侧仍由各模块声明节点渲染与运行期入口）。

### 7.3 列表：资源-资源树内单一统一列表（不按类型拆页签）

- **维护入口保持在「资源-资源树」（`/tag/tag-trees`，`TagTreeList.vue`）**：左侧标签树，右侧是**单一统一资源列表** `ResourceListPage`（跨全部可查看类型混排，按当前选中标签路径收敛），**不再展示按类型拆分的页签**，也不新建 `/resource-manage` 菜单。`ResourceOp.vue`（「我的资源」）保持原有左树 + 运行期操作 tab 职责，不承载资源管理。
- **类型由表格上方的类型切换条（`TypeTabs`）选择**（默认「全部类型」，带计数）：类型是视图轴而不是筛选条件，因此既不回到筛选条做下拉，也不另开一列「类型」——跨类型混排时行首的类型图标就是行身份（悬浮出类型名）。未选类型时展示公共列（名称/地址/状态/创建人/创建时间/备注/更新时间/操作），行内动作按每行自身类型合并解析（`rowScope.ts` 的 `mergeRowActions`，跨类型混排时每行只出现该类型声明的运行期入口）；选中单一类型时追加该类型 schema 列（`listVisible` 内置/自定义属性）、声明式运行态列 `liveColumns`、扩展工具按钮 `toolbarActions`，并可启用子类型/属性筛选。跨类型分页由 `GET /api/resources` 的 `type` 缺省（全部类型）口径支撑，属性筛选仅单类型可用。
- **统一创建**：列表只有一个「创建」按钮，打开的仍是同一个 `ResourceEditDrawer`；新增态在表单顶部提供**资源类型选择**（切换类型时按新类型 schema 重建类型配置字段，保留名称/备注/资源分组及目标类型需要的已录凭证），不再需要先切到某类型页签再创建。资源分组为必填项（无标签归属的资源在资源树/列表中不可达）。
- 列表页统一使用全局 `DataTable` 组件（`@/components/data-table/DataTable.vue`），列用 `TableColumn` 声明，禁止手写 `el-table`（弹窗/抽屉内子表同样用 DataTable 并设 `:card="false"`，遵守 `docs/frontend/component.md` 与表格密度门禁）。
- 列由公共列 + schema/AttrDef 生成：名称列两行式（首行类型图标 + 名称，次行资源分组父路径用 `TagCodePath` 展示标签名称路径，不展示 codePath 原文；**不设独立「类型」列**，类型图标在名称前与筛定单一类型时同形同位）、地址摘要（`addrTextOf` 由 variant/host/port 统一渲染，计宽上限按实测最长内容给值，不靠容器富余兜底）、状态（按行类型权限显示启停开关）、创建人/创建时间（创建时间默认 `show=0` 收起，可在列配置中打开）、备注、更新时间；`TypeDef.AttrDef.ListVisible` 的内置属性与 `list_visible` 的自定义属性在选中单一类型时自动成列；机器「运行状态 / 磁盘」这类非持久化实时列由 `ResourceConfig.list.liveColumns` 声明（统一按 code 批量取数 + 单元格组件，列 key 加类型前缀，仅渲染对应类型行；刷新期间保留上一次读数并淡出，不整列抹成 `-`）。
- 工具栏：新增/批量删除固定（重查走 DataTable 工具条自带的搜索图标，页面不再放第二个「刷新」入口）；扩展按钮由 `list.toolbarActions` 声明（机器的 主机密钥、批量执行命令、批量文件分发、健康总览等，选中对应类型时显示，带 `group` 声明的折进带文字的分组）。批量删除逐条调用统一删除接口（每条独立权限/DeleteGuard/事务），返回失败明细，不做跨资源大事务；`liveColumns` 的 loader 异步加载不阻塞列表，失败时对应单元格降级为 `-` 并提示。
- 行内操作：公共「详情 / 编辑 / 删除」恒在首位且唯一（按行类型权限显隐；模块若声明同 key 动作会被跳过并在 DEV 告警），运行期入口由 `list.rowActions` 声明（机器的 SSH/文件/脚本/进程、db 的数据操作与库管理、redis 控制台等），复用现有运行期页签/浮层/新窗口。动作目标解析统一在 `resolveTarget`/`runAction`（见 §14）：`scope: 'workspace'` 的动作先跳转定位再执行，目标有歧义时停在资源节点；浮层/新窗口动作不声明 `needs`，直接执行。
- 详情：公共「详情」打开只读的 `ResourceDetailDrawer`（基础信息、连接信息、schema 属性分组、凭证/敏感项、审计），底部「编辑」再进编辑抽屉；树节点右键的模块专属详情弹窗保留。
- 8 个旧列表页（`MachineList.vue`、`InstanceList.vue`、`RedisList.vue` 等）**全部删除**，其独有列与按钮全部搬到上表的声明配置；`ResourceListPage` 内禁止出现 `resourceType === X` 分支（防回退测试固定）。新增类型不写列表页、不写编辑页、不写 SpecSection，只登记配置与可选动作。
- 所有页面的资源标识统一用 `code`：列表行 key、跳转参数、请求体/查询参数、模块 API 路径参数（如 `/machines/:code/...`）逐步全部由资源 id 改为 code；隧道选择器返回机器 code（字段 `sshTunnelMachineCode`）。
- 左侧资源树保持贡献机制、节点渲染与运行期入口不变，但各模块 `loadRoots` 不再调用将被删除的旧 CRUD 列表接口（`machineApi.list`、`milvusApi.list`、`esApi.instances` 等），统一改调 `/api/resources?type=...` 并按类型分页/懒加载（不能因多类型目录 500 条上限被静默截断）；节点 key 与 `params` 用 code，`es/resource/index.ts` 的 `node.params?.id`、`machineId` 等数字参数同步改 code；改造清单见 7.7。
- 声明了 `searchable` 的属性追加到筛选条；筛选条遵循现有约定：工具条可读性优先于压成一行，换行兜底。
- 各模块 `api.ts` 中被取代的 list/save/delete/testConn 接口同批删除；运行期组件自己的 api（终端、SQL、脚本、批处理等）保留。

### 7.4 自定义属性管理页

- 菜单挂在「资源-资源树」（`/tag`）下（路径 `/resource-attr`），菜单权限码 `resource:attr:base`，按钮权限码 `resource:attr:save`、`resource:attr:del`；页面右侧属性表格同样使用 `DataTable`。
- 页面左侧是类型列表（数据来自 `/resources/types`，含“所有类型通用”），右侧是属性表格。新增/编辑表单用 AutoForm 声明，字段与 3.3 对应：
  - 编辑时 attr_key、data_type 置灰不可改；
  - 选择 enum/multiEnum 时显示枚举项编辑器；
  - 按 3.3 规则禁用非法能力：secret 禁用 searchable/unique/list_visible，text 禁用 searchable，multiEnum/tags 禁用 unique；勾选 unique 时自动勾选 searchable；
  - 搜索类字符串长度上限 255；定义变更/索引重建进行中时页面展示状态并禁止并发修改。
- 删除前确认，并提示“将清除所有资源上该属性的值（含已配置的密文属性）”。

### 7.5 i18n

- 新增的展示文本全部用 `$t()`，中英文成对：类型描述、分组名、错误提示、管理页文案。
- 自定义属性的 label 和枚举项按 `rawLabel` 展示原文。

### 7.6 前端本地缓存失效

- 凡按资源数字 id 组键的本地缓存（如 `frontend/src/views/ops/db/core/dbCache.ts` 的 `db-tables`，以及 `views/ops/db`、机器模块下的其它 useLocalStorage 键）全部改为按 code 组键，**升级键名**（如 `db-tables` → `db-tables-v2`），并在模块加载时删除旧键。
- 资源树本身按 code 组 key（`buildDbResourceNodeKey(instCode, dbCode)`），不受影响。

### 7.7 被删除契约的前端消费点清单（同批改造，避免删 `manager` 后断链）

- `views/ops/resource/tagResources.ts` 的 `deriveTypeOptions()`（依赖 `conf.manager?.componentConf`）→ 改为用 `/api/resources/types` 的 `label`/`icon`（不依赖 `manager`）；
- `views/ops/resource/TreeTypeFilter.vue`：类型过滤项同上改为来自 `/resources/types`；
- `views/ops/tag/TagTreeList.vue`（读 `resource.componentConf.name`/`countKey` 并调用 `countTagResource`）→ 类型名取 `/resources/types`，计数改调 `/api/resources/counts?tagPath=<当前标签路径>`（key 为类型 key），资源变更后刷新计数；`views/ops/tag/api.ts` 删除 `countTagResource`；
- `views/ops/machine/resource/index.ts`：`MachineProtocolEnum`/`isSsh`/`MachineNodeParams.protocol` 改为 `variant`（`ssh`/`rdp`/`vnc`），各命令传给运行期组件的 `machineId` 改为 `machineCode`；
- 各模块 `resource/index.ts` 的 `loadRoots` 改为统一资源接口：`machine/resource/index.ts`（`machineApi.list`）、`milvus/resource/index.ts`（`milvusApi.list`）、`es/resource/index.ts`（`esApi.instances`，`node.params?.id` 改 code）、`mongo`/`kafka`/`redis`/`docker` 同理；节点 key/params 用 code，按类型分页加载，不再依赖旧 CRUD 列表接口；
- 前端「测试连接」结果展示改为通用 `ConnTestResult` 组件（耗时/消息/诊断项），保留 db TLS 状态等原有信息；
- flow 回放表单写入方：前端发起 redis 命令 / SQL 执行 / 导出时写入 biz_form 的 `id`/`dbId` 改为 `code`/`dbCode`（与 6.4 后端改写一致）；
- `views/ops/alert/rule/AlertRuleEdit.vue` 资源选择结果由数字 id 改为资源 code；
- 8 个模块 `resource/index.ts` 删除 `manager` 配置（只保留 `list` 扩展），`resourceRegistry.ts` 的排序与重复注册检查保留；类型展示名/图标统一从 `/resources/types` 取，不再双源。

---

## 8. 实施分期与任务清单

> 全部改动在同一分支完成，一次合入、一次发布：删表迁移必须和"所有类型都已切换"同时上线，不存在只切换一半的中间版本。

### M0 前置约定与架构验证（3 人日）

| # | 任务 | 产出 |
|---|---|---|
| 0.1 | 确认模型边界与版本策略：三层数据库身份（instanceCode/dbCode/dbName）、`ModelVersion`/`schemaVersion`/`IdentityVersion`/连接配置指纹、三级前端扩展边界 | 架构决策记录（更新本文档 2.3、4.3、5.3） |
| 0.2 | 用测试专用虚拟资源类型验证开闭性：注册 TypeDef + Normalizer/Validator/SubtreeBuilder/ConnTester/Describer/OperationTargetProvider/MetricProvider 的最小实现，跑通保存/列表/计数/删除 | 虚拟类型测试原型；确认无需修改 `internal/resource` 核心 |
| 0.3 | 迁移与并发预演：在 SQLite/MySQL 夹具上验证软删行 `alive_token` 插入、标签绑定跨类型同 id 迁移、分页过滤顺序、`ResourceRepository` 事务内 ctx 读 | 验证记录与失败夹具（供 M2 测试复用） |

### M1 资源模块基座（后端，10 人日）

| # | 任务 | 产出 |
|---|---|---|
| 1.1 | resource 实体自带 `Extra`（text）与 `SecretAttrs`（mediumtext）、`SecretKeys`、`AliveToken` 字段（`Id` 标 `json:"-"`），不改 `pkg/model`；领域投影基类 `ResourceSnapshot`（4.3，不嵌入持久化实体） | 实体 + 快照 + 序列化/反序列化单测（持久化实体直接序列化不泄漏 `Id`/内部列） |
| 1.2 | FormSchema 通用核心上提到 `internal/pkg/formschema`（资源扩展字段留在 resource 模块），改写 redis 引用 | 编译通过，redis 键视图测试通过 |
| 1.3 | 五张表（`t_resource`、`t_resource_attr_def`、`t_resource_attr_index`、`t_resource_change`、`t_resource_type_state`）的实体与仓储（`attr_index`/`attr_def`/`type_state` 不嵌 `model.Model`，物理删除）；`ResourceRepository`（ctx 版按 code 读取与按 code 更新，不扩大 `pkg/base`） | entity / repository / persistence + 事务内 ctx 读通过 `archguard` |
| 1.4 | 注册表、属性集、`ModelVersion`、能力接口（`SaveNormalizer`/`SaveValidator`/`DeleteGuard`/`ConnTester`/`ChangeListener`/`TagSubtreeBuilder`/`ResourceDescriber`/`OperationTargetProvider`/`MetricProvider`）、可统一管理类型集合从 `consts` 元数据派生、两阶段启动自检（元数据阶段在 `AddInitIocFunc`，运行期阶段在 IOC 注入后） | registry.go + 自检单测（每种违规都有用例，含 `custom` 保留字、Control 白名单、未注册命名器、`ModelVersion` 缺失）；注册完整性测试放外部测试包 |
| 1.5 | 校验器（13 种数据类型 × 必填/枚举/正则/范围，searchable 字符串 255 上限）+ extra merge-patch（null 删除、0/false/"" 合法、缺键保留、未知顶层键与 `custom` 未定义键拒绝）+ variant/公共列校验 | validate.go + 表驱动单测 |
| 1.6 | 全局唯一且不可变的 code（生成冲突按约束名重试）+ secret_attrs 写入语义（`SecretsOf(r)` 内存解密）+ secret_keys + identity_key（归一化/哈希放 `internal/pkg/resmodel` 单源，含 mongo URI、redis `master=` 的命名归一化器与 `IdentityVersion`）+ alive_token（不依赖 FOR UPDATE）+ 连接配置指纹计算 | 单测：留空沿用、显式清空、冲突报错、列表/详情不带密文列、哈希稳定性、改名/改备注不改变连接指纹、改连接字段/凭证才改变、软删后同指纹可重建、修改 code 被拒、SQLite 下并发结论一致 |
| 1.7 | 保存/删除编排（5.4：`SaveContext`、合并→归一化→校验→派生→写入顺序、authCerts/tags 的 nil=保留/空数组=清空且 nil 跳过 `RelateAuthCert`、`TagSubtreeBuilder` 子树构建、改名 UpdateTagName、ChangeListener 走 AfterCommit 且回调吞错、删除机器与隧道引用的 `MachineOpsGuard` 串行化） | 单测：事务回滚时主表、索引、变更记录、凭证、标签全部回滚；局部更新不清空凭证/标签；nil 不触发凭证删除；子树构建失败整体回滚；归一化后校验/派生基于最终状态 |
| 1.8 | 检索索引重建与唯一冲突（按约束名映射、仅可检索值变化时重建） | 单测：并发写同一个唯一值，只有一个成功 |
| 1.9 | 变更记录 diff（敏感值只记 changed，secretsClear 记 changed） | 单测 |
| 1.10 | 自定义属性定义管理（全局/类型命名空间查重、类型能力约束、`t_resource_type_state` 完整字段：schema_version/state/task_key/cursor/last_error、状态非 ready 拒绝写入、写入提交前校验状态与 schema_version 未变、重建任务按 task_key 幂等续跑与失败重试、unique 关闭只置 NULL 不删行、删除清理 extra.custom/secret_attrs/secret_keys/索引） | 单测（含多实例并发切换模型时保存 fail-closed、重建中断续跑、失败重试） |
| 1.11 | API（`/resources/types` 返回 viewable + schemaVersion、`/resources/counts`、详情/变更不要求 Save、`POST /resources` 仅新增、`PUT /resources/:code` 修改、`test-conn` 返回 `ConnTestResult`）、动态权限（修改/删除/启停/详情/test-conn 按库中旧行 type 取码，**经请求级权限字段校验，不写共享 Conf**）、i18n、统一 JSON 契约 | 路由权限守卫测试（含 `TypeDef.Perm` 种子完整性）；只读用户可读详情不可保存、test-conn 返回 501；`-race` 并发不同类型请求互不串码；契约字段快照测试；旧表单携带过期 schemaVersion 被拒 |
| 1.12 | 防回退测试：注册完整性、资源核心无具体类型硬编码、迁移类型级隔离（5.9） | 对 `internal/resource` 的 AST 检查测试（外部测试包） |
| 1.13 | `pkg/req`：`Ctx` 请求级权限字段（或复制 Conf 副本），`PermissionHandler` 优先读请求级；`machine/api/machine.go` WsSSH 旧写法同步替换 | 单测 + `-race` 并发用例（并发不同权限码互不覆盖） |
| 1.14 | `tag` 的 `UpdateTagName`/`SaveResourceTag`/`RelateAuthCert` 提供 ctx 版本；`FillAuthCert` 等出口不回显凭证 extra 中的敏感键 | `archguard` 门禁通过；资源保存编排单测在 `-race` 下通过；凭证响应断言 |

### M2 数据迁移

| # | 任务 |
|---|---|
| 2.1 | `migrationx/legacy_resource.go` 冻结快照（含 `LegacyKafka`、`LegacyAlertEvent`、`LegacyLabelBinding` 等），按类型级 AST 测试替换并固定全部受影响的历史迁移引用；快照保留被直接访问字段（`DbMaskColumn.InstanceId`、`DbSchemaBaseline.DbId` 等）与原始列名 |
| 2.2 | 迁移步骤 1–6（跨表全局 code 大小写不敏感校验；`t_db.code` 空/重复 fail-closed 消歧、已有 src/target db_code 与旧 id 一致性校验；identity 预检仅存活行、按 code 插入不映射 id、软删行插入即携带非零唯一 alive_token；隧道 ≤0→空串、旧密文先解密再整体加密、旧 extra 未知键 fail-closed 且 `proxyPasswordClear` 丢弃、ciphers 逗号串转数组；默认凭证稳定迁移标记；`t_tag_tree.name` 扩列 255；`t_machine_script.machine_code` 默认空串；引用表按主键游标分批回填 code + 探针式删旧列；`t_label_binding` 专用子步骤；JSON 双键一致性校验与 UseNumber/RawMessage 精度保留；新增迁移只用私有冻结行结构） |
| 2.3 | 迁移测试（6.5 的 19 项）+ MySQL 集成测试（`MAYFLY_IT_MIGRATION_MYSQL_DSN` 未设置时门禁判失败）；按第 19 项调整历史批次重跑测试边界（历史结构重跑 v1_12、新结构只重跑 v1_13、完整链二次启动只跳过记账） |
| 2.4 | 升级门禁与启动校验：迁移状态检查（旧表/v1.13 记账/type_state ready）、单迁移执行流程、升级说明 `docs/release/<Version>-upgrade.md` 草稿（见 6.6） |

### M3 业务模块接入（顺序：先用最简与最复杂类型验证抽象，再批量接入其余类型；每完成一个类型就让门禁全绿再继续）

| 顺序 | 类型 | 主要工作 |
|---|---|---|
| 1 | container | 最简无凭证资源：spec、ConnTester、删除 repo/实体表/CRUD 路由（启停为全类型统一能力）；验证 `TagSubtreeBuilder` 未注册时的默认标签节点与无凭证计数 |
| 2 | redis | variant（standalone/cluster/sentinel）、凭证、连接配置指纹；`FlowRedisRunCmdBizForm` 改用资源 code；统一资源接口权限码改 `resource:redis:save/del`；验证哨兵口令不出现在响应 |
| 3 | db 实例 | TLS 材料改存 secret_attrs（SaveNormalizer 算指纹、SaveValidator 校验，经 `SecretsOf`）；DeleteGuard 检查实例下是否还有库；**`TagSubtreeBuilder` 构建「实例→凭证→库」子树**（原 `genDbInstanceResourceTag`）；`TestConn` 返回 `ConnTestResult` 保留 TLS 状态与备注；连接配置指纹沿用 `dbInstanceConnectionChanged` 语义；关联子表（t_db 族、mask、metric、baseline）instance_id → instance_code；db 库引用表（DbSQL/DbSQLExec/DbAiTerm/Transfer/DataSync/查询 DTO）dbId → dbCode，删除 SrcDbId/TargetDbId/DbId；ACL/草稿表单（`db_column_acl.go`/`db_table_acl.go`/`db_sql_draft.go`/`dto/acl.go`）DbId → dbCode；`db_sql_exec_flow` / `db_export_flow` biz_form 的 dbId → dbCode；t_db 新建库 code 用 `dbname_` 前缀 + 业务层 `Exists` 查重重试，按 code 定位必须唯一；告警评估器改用 `instanceCode`；AI 数据库资源目录用 `dbCode`（OperationTargetProvider） |
| 4 | machine | 隧道字段改 `ssh_tunnel_machine_code` 与 SaveValidator 环路检测；删除守卫（执行中任务/探测/被其他资源用作隧道）进 DeleteGuard；删除机器与隧道引用的 `MachineOpsGuard` 串行化；连接期校验隧道机器存活；启停走全类型统一启停接口；6 张子表 machine_id → machine_code；probe 的 JOIN 改写；终端、文件等保留路由的路径参数与缓存键改为 code；连接池/隧道池键使用连接配置指纹（`GetNetwork` 持久化值只含 `+ssh:<machineCode>`，运行期 dialer 带指纹）；AI 机器资源目录用 OperationTargetProvider 按凭证展开 |
| 5 | mongo | 连接串中的账号口令拆到授权凭证，host 存去掉凭证的连接串；保存时如果连接串里仍带 userinfo，自动拆成凭证（SaveNormalizer）；SaveValidator 校验"新建时连接串必填" |
| 6 | kafka | 账号口令改为授权凭证（`UsesAuthCert: true`，编辑抽屉使用凭证组件），删除自带的 username/password 字段和 VO；允许无凭证并验证计数覆盖 |
| 7 | es | 移除旧 CRUD 路由的 es:instance:save/del 校验（统一资源接口改用 `resource:es:save/del`；保留的运行期接口权限码按现有归属不动）；前端 `loadRoots` 与节点参数改 code |
| 8 | milvus | spec、ConnTester、删除 repo/实体表/CRUD 路由；前端 `loadRoots` 改统一资源接口 |

每个类型完成时的检查项：
- 该模块不再 import 自身的旧仓储，不再直接持有持久化 `Resource` 实体；
- `grep "t_<旧表>"` 无结果；
- 所有运行期路由/接口参数由资源 id 改为 code，连接池/缓存键改为 `(code, 连接配置指纹)`，SSH 隧道网络键编码 machineCode；
- 机器协议枚举、db/es 等的类型/方言枚举改 variant 字符串，旧 `protocol` 字段与整数判断无残留；
- 修改名称/备注/自定义属性不重建连接；连接相关字段或凭证变化才改变指纹；
- 模块单测和 `go vet` 通过。

### M4 前端

| # | 任务 |
|---|---|
| 4.1 | resource/api.ts、types.ts、useResourceTypes（进入管理页/打开抽屉按需刷新或 schemaVersion 校验；保存报校验错/版本冲突时强制重拉）、schema（表单 schema + 列表列描述）编译 |
| 4.2 | 统一编辑抽屉（公共分组 + schema 分组含端点属性/隧道 + 授权凭证 + 变更记录）+ 共享控件注册表（含 tlsMaterial、machineSelector）+ 测试连接 dry-run 入口（展示通用 `ConnTestResult`：耗时/消息/诊断项）；状态只读展示（启停走独立接口）；未改动省略 authCerts/tags、清空传空数组；编辑走 `PUT /resources/:code` |
| 4.3 | 统一资源列表页 ResourceListPage（跨类型混排单一列表，无类型页签；统一使用 DataTable；类型筛选、公共列/schema 列/liveColumns/筛选/分页/批量删除 + 失败明细）嵌入「资源-资源树」；统一创建在表单内选择资源类型；ResourceOp（我的资源）保持原有职责不承载资源管理 |
| 4.4 | 8 类 ResourceConfig 迁移为声明式 liveColumns / toolbarActions / rowActions（只保留 list 扩展，不再携带权限码）；删除 8 个旧列表页与 8 个旧 Edit 组件（不设 SpecSection）；按 7.7 清理 `manager.componentConf` 的全部消费点与资源树 `loadRoots` |
| 4.5 | 属性管理页 + 菜单和权限 |
| 4.6 | 本地缓存键升版（按 id 组键 → 按 code 组键） |
| 4.7 | 删除各模块 api.ts 中被取代的接口；全仓前端资源标识去数字 id 改 code（路由参数、请求体、列表行 key、隧道选择器）；alert 规则编辑与 flow 表单写入方改 code；按 7.7 清单逐项验收（含各模块 resource/index.ts 的 loadRoots、es node.params.id）；vitest 覆盖 schema 编译、`rawLabel`/`when`/`control` 渲染、统一管理页跨全部类型渲染与声明动作、编辑抽屉分组/secret 占位、前端注册完整性、无具体类型分支检查、ConnTestResult 展示 |
| 4.8 | 架构验收前端部分：测试专用虚拟类型在统一管理页/抽屉可渲染可保存；三级扩展边界单测（普通字段 / 共享复合控件 / 受控业务扩展） |

### M5 周边

| # | 任务 |
|---|---|
| 5.1 | AI resource 改为通用目录：`ResourceDescriber` 描述单资源，`OperationTargetProvider` 展开零/一/多可操作目标（保留机器×凭证多行与数据库资源 `t_db` 语义）；`t_aiops_run.instruction` 在途 Run 按 6.4 改写；不再按类型硬编码 |
| 5.2 | 计数能力迁到资源模块 `GET /api/resources/counts`（遍历注册表 + TypeDef），删除 tag 模块的硬编码 8 行，前端计数调用同批切换；无凭证资源计数正确 |
| 5.3 | CLI 列表接口切换，CLI/MCP/AI 工具参数由旧数字 id 改为 code（含 `ai/tools/monitor` 的 `ResourceId`、`ai/tools/dbtool` 的 `DbId`、`ai/tools/machinetool` 的 `MachineId` 入参 schema 与提示词） |
| 5.4 | 升级说明 `docs/release/<Version>-upgrade.md`：备份要求、6.6 单迁移执行与多实例门禁、外部 API 调用方由旧数字 id 改用 code、外部 webhook 的 `resourceId`→`resourceCode`（一次性导入静态映射，不依赖 CSV 文件）、旧 id→code CSV 仅作外部映射参考 |
| 5.5 | 更新 `docs/server/architecture.md`：补充"新增一类资源的接入清单"（与 5.9 一致）与三级前端扩展边界 |
| 5.6 | 告警评估器改用 `MetricProvider.CollectMetrics` 批量采样（同一时间快照、区分不可判定指标），保留现有告警条件组合与生命周期；告警范围/事件使用 `instanceCode`/`resourceCode` |

### 工作量估算

| 阶段 | 人日 |
|---|---|
| M0 架构验证 | 3 |
| M1 资源模块基座 | 10 |
| M2 数据迁移 | 8 |
| M3 业务模块接入 | 15（container/redis/db/machine 各 3，其余 4 类合计 3；复杂类型前置验证） |
| M4 前端 | 10 |
| M5 周边 | 5 |
| M6 集成测试、升级演练、性能与回归验收 | 6 |
| **合计** | **约 57 人日** |

> 估算为工程判断，非实测工期；M2 与 M3 的 db/machine 部分风险最高，若升级演练暴露迁移问题优先追加 M2。

---

## 9. 测试与验收

### 9.1 门禁

```bash
cd server && go build ./... && go vet ./... && go test ./...
cd server && MAYFLY_IT_REQUIRED_DIALECTS=mysql MAYFLY_IT_MIGRATION_MYSQL_DSN='<admin-dsn>' go test -tags it ./migration/... ./internal/resource/...
cd frontend && pnpm type-check && pnpm lint && pnpm test:run && pnpm build
```

> MySQL 集成测试需设置 `MAYFLY_IT_MIGRATION_MYSQL_DSN`（现有 `TestFullMigrationChainOnMysql` 在变量缺失时会 `t.Skip`）；门禁脚本必须检测「MySQL 用例是否实际执行」，未执行时判失败，不能以测试被跳过的绿灯放行。

### 9.2 后端必须覆盖的场景

- 8 类资源各自的新增、修改、删除、测试连接；资源启停（全类型统一能力；Save 请求显式携带 status 直接报错，不静默忽略）；test-conn 不落库，返回 `ConnTestResult`（db 保留 TLS 状态与 TLS 备注）。
- extra 合并：缺键保留、显式 null 删除（含自定义属性）、0/false/"" 等零值合法落库；系统切换 variant 清理旧 variant 专属键；顶层未知键报错；声明式校验覆盖 variant/name/host/port/tunnel。
- 去重：同 host+port+隧道重复录入时报错；修改为与另一条资源相同的地址时报错；改 tunnel 指向不存在/已删/自身/成环被拒。
- code 生成：新建资源 code = 注册表声明的 `CodePrefix`（machine_ / db_ / redis_ / mongo_ / es_ / container_ / kafka_ / milvus_）+ 10 位小写随机串；同前缀撞全局唯一冲突重试；存量资源原 code 不被修改；迁移后新建的 t_db 库资源 code 用 `dbname_`；注册表前缀重复或缺失启动即失败。
- 越权：A 团队账号修改 B 团队的资源返回业务错误；无 `resource:redis:save` 权限码时返回 501。
- 权限：只读账号能拉到列表与详情（不要求 Save），但保存/删除/启停返回 501；types 返回的 viewable 与 Perm.View 一致。
- 敏感值：列表和详情接口的响应中，不出现任何口令原文或密文，`proxyPassword`、`tlsMaterial` 只能作为 `secretsConfigured` 的元素出现；mongo 的 host 不含 userinfo；kafka、mongo 详情中的凭证信息只有名称、用户名和类型。
- 自定义属性：全局（type=0）与具体类型同名互斥；secret/text/multiEnum/tags 按 3.3 拒绝非法 unique/searchable/list_visible；开启 unique 重建中并发保存/筛选 fail-closed；新增必填属性后保存缺值报错；唯一值重复报错；删除定义清理 extra.custom / secret_attrs / secret_keys / 索引。
- 变更记录：修改 host 和密码后，diff 中有 host 的新旧值，密码只有 `changed: true`；自定义属性键名为 `custom.<key>`。
- 连接池/隧道：修改 host/port/凭证后连接配置指纹变化，后续连接不复用旧配置；旧连接池即使关闭失败也不再命中；修改名称/备注/自定义属性不改变指纹、不重建连接（保留现有 db 活跃会话语义）；`GetNetwork` 持久化值只含 `+ssh:<machineCode>`，运行期 dialer/池键带指纹。
- 引用一致性：迁移后 `t_db.instance_code`、`t_machine_* .machine_code` 等全部能在 `t_resource` 中找到对应 code 的行（SQL 断言）；`t_db_schema_baseline.db_code`、`t_db_ai_term.db_code`、`t_db_sql.db_code`、`t_db_sql_exec.db_code`、`t_db_mask_column.db_code`、迁移/同步任务的 src/target db_code 全部能在 `t_db.code` 找到；告警事件、告警规则 scope、标签绑定（resource）、触发器条件、工单 biz_form 同理；旧 `*_id` 列（含 `src_db_id/target_db_id`、`db_id`）已不存在。
- 缺省语义：只改名称/备注的保存请求不携带 `authCerts`/`tags` 时，现有凭证与标签保持不变；显式传空数组才清空；`extra` 缺键保留旧值、显式 null 删除、`0/false/""` 合法写入。
- 并发：并发创建同身份只有一条成功（另一条 `ErrResourceExist`）；并发保存同一资源不产生半写行（事务内读-改-写，字段、密文与索引保持同一版本；ToB 低并发口径以后提交为准，不做单行乐观锁）；SQLite 与 MySQL 下结论一致（不依赖 `FOR UPDATE`）。
- 动态权限并发：`-race` 下并发调用新增/修改/删除（不同类型）互不串权限码，beforeHandler 不受上一次请求残留影响。
- 名称长度：200/255 字符名称保存、改名在 MySQL 与 SQLite 均成功，`t_tag_tree.name` 与资源名一致。
- 可达性对照：有凭证类型至少一个“只授权到凭证节点”的账号、无凭证类型（container）只测资源节点，迁移前后列表返回的 code 集合一致（验证 `TypePaths=[type]` + `GetCodesByCodePaths` 口径）。
- 数据库身份分层：db 实例健康/告警按 `instanceCode` 定位；SQL/同步/迁移/脱敏/基线/AI 数据库工具按 `dbCode` 定位；`t_db.code` 重复时定位返回业务错误（不取首条），迁移前空值/重复 fail-closed。
- 标签子树：db 实例修改凭证或标签后「实例→凭证→库」子树完整（原有库节点不丢）；仅改凭证也重建子树；无 `TagSubtreeBuilder` 的类型只生成资源 + 凭证节点；子树构建失败整体回滚。
- 分页正确性：标签可达 ∩ 属性筛选后统一排序分页，`total` 与每页条数准确；codes 超过 5000 阈值时结果与分片前一致；无可达资源返回空页，不构造无条件查询；多类型目录超过 500 条返回明确错误而非截断。
- 模型版本：保存请求携带过期 `schemaVersion` 被拒并返回最新 schema；`ModelVersion` 变化有升级映射；`IdentityVersion` 旧版本迁移可重放，新版本重算前预检唯一冲突；属性重建中/失败时保存与按属性筛选 fail-closed，重建中断可续跑、失败可重试。
- AI 能力：机器按凭证展开多条可操作目标、数据库目录返回 `t_db` 资源（`dbCode`）、无可用凭证的机器不产出错误目标；`t_aiops_run.instruction` 在途 Run 按策略改写或 fail-closed；`MetricProvider.CollectMetrics` 返回同一时间快照并正确标记不可判定指标。
- 引用并发：删除机器与并发新建/修改隧道引用不产生悬挂（`MachineOpsGuard` 按机器 code 串行化）；并发成环残留由连接期校验 fail-closed。
- 敏感扩展字段：redis 哨兵口令 `redisNodePassword` 与私钥 `passphrase` 不出现在凭证接口/VO/树节点响应中。
- 权限：修改时用低权限 `type` 伪造请求体不能绕过（权限码按库中旧行 type 取）；只读账号对已有资源调用 test-conn 返回 501。
- 迁移在途数据：`db_sql_exec_flow`、`db_export_flow` 的在途工单升级后审批通过可正常执行；`t_aiops_task.extra.instructionSegments`、`t_ai_turn_item.payload`、`t_aiops_proposal.params` 按 6.4 改写/降级；存量同身份冲突时迁移自动保留一条存活、其余降级为软删除行并打 WARN 日志；软删资源迁移后同身份可重建。
- 属性定义：关闭 `unique_attr` 保留索引行且 `uniq_hash` 置 NULL；`searchable` 关闭而 `unique_attr` 仍开启被拒；重建中状态落库，多实例（模拟）保存与 `attr.<key>` 筛选均 fail-closed。

### 9.3 浏览器验收（agent 自行启动服务实测，留截图与断言输出）

1. 资源-资源树维护页（`/tag/tag-trees`）：右侧为单一统一列表（无类型页签），默认展示全部类型；类型筛选依次选完 8 类确认列表、schema 列/运行态列/扩展按钮正常；统一创建抽屉内切换资源类型并保存；编辑、测试连接、删除、批量删除全部可用，控制台无报错；「我的资源」（`/my-resource`）保持原样无「资源管理」页签。
2. 机器：新增后打开终端、文件管理、进程列表，确认按新 code 正常工作。
3. db 实例：新增库后打开 SQL 编辑器执行查询；确认数据脱敏标签在迁移后仍然生效（instance_code 已回填）。
4. redis：执行需要审批的命令，确认工单审批通过后能找到正确的 redis（biz_form.code 已改写）。
5. 自定义属性：给机器加"环境"枚举（可检索、列表可见）→ 编辑抽屉出现该字段 → 列表出现该列 → 按"生产"筛选结果正确。
6. 资源树：标签下各类资源平铺显示正常，定位、展开、右键菜单都正常。
7. 首页资源计数和标签树计数与迁移前一致。
8. 用一个只有查看权限的账号：能打开列表与详情，编辑/删除/启停按钮隐藏；直接调用保存接口返回 501。
9. 明暗两种主题、中英文切换下检查新抽屉和属性管理页。

### 9.4 升级演练

用一份生产形态的 MySQL 备份（或者用脚本造出每类上百行、含软删除、同身份软删行、跨类型同数字 id 标签绑定和各类引用的数据）按 6.6 执行升级：
- 停止全部旧实例后，仅启动一个实例执行迁移；迁移日志无报错；
- 迁移后 `t_resource_type_state` 全部 ready、8 张旧表已删除、目标索引/唯一约束存在；
- 第 9.2 节的引用一致性 SQL 全部通过（含 code 集合一致）；
- 再启动第二个实例：迁移已完成时正常启动；人为构造迁移未完成状态时启动门禁拒绝服务并输出明确错误；
- 重启服务后上述浏览器验收项全部通过；
- 历史结构重跑 v1_12 与新结构只重跑 v1_13 均符合第 6.5 节第 19 项。

### 9.5 架构验收（开闭性与演进能力）

除功能验收外，以下场景必须通过；其中 0.2 的**测试专用虚拟资源类型**是主要验证载体（不进入生产注册表）：

| 编号 | 验收项目 | 通过标准 |
|---|---|---|
| A01 | 新增第九类普通资源 | 不修改 `internal/resource` 核心与已有资源模块即可完成注册、表单、列表、保存、删除 |
| A02 | 新增无凭证资源 | 不提供空凭证实现即可正常工作，计数/列表不漏项 |
| A03 | 新增多层子树资源 | 通过 `TagSubtreeBuilder` 完成子节点构建，核心无类型分支 |
| A04 | 新增复杂连接测试 | 通过 `ConnTester` 返回结构化诊断项，前端通用组件可展示 |
| A05 | 新增批量指标采样 | 通过 `MetricProvider.CollectMetrics` 接入，告警编排无需修改 |
| A06 | 模型版本升级 | 旧数据按 `ModelVersion` 升级映射转换后可正确读取和编辑 |
| A07 | 身份算法升级 | 旧 `IdentityVersion` 保持稳定，新版本可重算并预检冲突 |
| A08 | 修改名称或备注 | 不改变连接配置指纹，不影响已有数据库连接及运行期会话 |
| A09 | 多实例维护 | 属性重建与普通保存并发时不会产生不一致数据（状态落库裁决） |
| A10 | 历史迁移 | 新装、升级、重跑、中断恢复、启动门禁全部通过 |
| A11 | 大规模资源分页 | 超过 5000 条资源时数据与 total 准确，过滤顺序固定 |
| A12 | 复杂关联保留 | db 实例修改后凭证、库节点及关联关系完整 |

同时用「无类型硬编码 / 迁移类型级隔离 / 前端无具体类型分支」三类防回退测试固定上述能力，后续迭代出现回退即门禁失败。

---

## 10. 风险与应对

| 风险 | 影响 | 应对 |
|---|---|---|
| 外部调用方/CLI 使用旧数字 id | 旧 API 路径/参数、MCP/AI 工具参数、脚本按 id 调用失效 | 新契约全部用 code 且不返回 id；升级说明写明；迁移删除旧表前导出 `(type, 旧id)→code` CSV 到日志目录供外部映射；CLI/MCP/AI 同批切换 |
| code 冲突、为空或被修改 | code 是全局关联身份，冲突或可变会导致串资源 | 全局唯一索引 `unique(code)`；服务端生成且禁止修改（保存拒绝、重试撞名、全仓测试固定）；迁移前校验 8 张旧表 code 非空且**跨类型全局无重复**，不满足 fail-closed |
| 大表 code 回填耗时/内存 | 迁移窗口长或 OOM | 按主键游标分批提交，整表完成后写 mark；只回填仍为空的行，重跑安全；上线前用生产形态备份演练 |
| 大表 code 索引变大 | `varchar(32)` 比 `bigint` 占更多索引空间（高写入的 metric/probe 表更明显） | 大表只保留必要索引（如 `(instance_code, metric, sample_time)`）；升级前检查磁盘余量；遇存储瓶颈再评估单表独立短哈希映射列（需单独设计，不先引入） |
| 迁移中途失败 | 半迁移状态 | 每一步都能独立重跑；删表前校验行数一致；升级前必须备份 |
| MySQL DDL 隐式提交 | 外层事务无法整体回滚 | 设计上不依赖外层事务，每步自身幂等 |
| 冻结迁移引用的实体被删 | 编译失败 | 冻结快照类型（6.2） |
| 多实例滚动升级 | 旧进程写已删除的旧表导致报错 | 升级说明要求先停全部旧实例再启动新版本 |
| extra 合并覆盖/零值丢失 | 表单没带的键被误删，0/false/空串被吞 | 采用 merge-patch（缺键保留、null 删除、零值合法写入），不再用零值删键的 SetExtraValue；用单测固定每类语义 |
| 旧密文双层加密 | tlsMaterial/proxyPassword 迁移后无法解密 | 迁移先解密旧密文为明文再并入 secret_attrs 整体加密；迁移测试断言「解密一层」得到原明文 |
| 表单与实体共享 extra map | 剔除敏感值时误删待加密的明文 | 敏感值已不在 extra 中，这类问题从结构上消除；剔除和审计只操作副本 |
| 并发创建重复资源 | 应用层预查通过后并发穿透，产生两条同指纹记录 | 联合唯一索引 `(type, identity_key, alive_token)` 兜底；软删除同步写 `alive_token=id`；唯一冲突映射为资源已存在 |
| 并发编辑相互覆盖 | 后写覆盖先写，静默丢失修改 | ToB 低频并发定位：不引入单行乐观锁；保存事务内按 code 读旧行做读-改-写合并（保证单行不写一半、密文合并一致）；前端打开编辑抽屉前按详情刷新表单缩小窗口；疑似被并发覆盖时刷新重存即可恢复 |
| 自定义属性定义变更 | 索引与存量值不一致、新增必填阻断存量 | 3.3 变更规则：key/type 不可改；searchable/unique 变更触发分批重建；required 不追溯；删除定义分批清理 extra.custom |
| 自定义属性名被当 i18n key 翻译 | 展示错乱 | schema 增加 `rawLabel`，单测覆盖含 `.` 的属性名 |
| 后续迭代在资源核心加类型分支 | 开闭原则回退，越改越乱 | 5.9 的 AST/grep 防回退测试，出现具体资源类型常量即失败 |
| 新增权限码导致用户失去权限 | 升级后无法保存 | 迁移把新码授予拥有对应列表菜单的角色 |
| 自定义属性滥用 | extra 膨胀 | 单个类型的自定义属性上限 50 个；单个字符串值上限 1000 字符；extra 序列化后上限 60KB（MySQL `text` 上限 65535 字节，留出多字节字符余量，超出报错） |
| 迁移期身份塌缩 | 新归一化口径下存量行撞 `(type, identity_key, alive_token)` 唯一索引，迁移整批失败 | merge 前按 `internal/pkg/resmodel` 全量预检并自动保留一条存活、其余降级为软删除行并打 WARN 日志；运行时与迁移共用同一归一化/哈希实现，迁移后用运行时重算逐行比对 |
| 持久化 JSON 引用遗漏 | 在途工单/任务/提案/会话仍带旧数字 id，升级后执行失败或模型拿到失效 id | 1.3 清单穷举 + 全仓 grep 复核；在途可执行数据 fail-closed 改写，仅展示类历史快照保留并补 code |
| 缺省被当清空 | 局部更新（改备注/CLI/AI）把 authCerts 或 tags 清空 | 保存契约用 nil 与空数组区分「保留」与「清空」，单测固定；`RelateAuthCert`/`SaveResourceTag` 调用前统一归一 |
| 密文可读性与 dry-run | 校验器/测试连接拿不到明文，或按 code 查库读不到未落库的 dry-run 资源 | `SecretsOf(r)` 解密入参内存中的 `secret_attrs`；保存/测试连接先合并覆盖层再调用能力接口 |
| SQLite 无行锁 | 依赖 `FOR UPDATE` 的并发方案在默认方言下静默失效 | 不使用行锁：创建去重由 `(type, identity_key, alive_token)` 唯一索引兜底；编辑在保存事务内读-改-写合并，不做单行乐观锁（低并发口径） |
| 属性索引重建中的多实例一致性 | 单进程标记导致另一实例继续写入未索引/重复值 | 重建状态落库 `t_resource_type_state`，保存与按属性筛选入口统一检查 |
| `t_db.code` 重复 | 业务层查重之外的极端重复导致按 code 定位取到错误库 | 不加数据库唯一索引；生成时 `Exists` 重试；**迁移前空值/重复 fail-closed 消歧，运行时定位必须唯一，多条返回业务错误（不取首条）** |
| 数据库三层身份混用 | 告警/健康用实例 code、SQL/同步/AI 用库 code，混用会指向错误对象 | 方案明确 `instanceCode`/`dbCode`/`dbName` 三层语义，AI 与告警分别使用对应身份，接口契约不混用 |
| 软删行迁移撞唯一索引 | 同身份存活行 + 多条软删行在插入阶段撞 `(type, identity_key, alive_token)` | 身份预检仅存活行；软删行插入即携带非零唯一 `alive_token`（最终为 id），不得先 0 后回填 |
| 标签绑定迁移唯一索引冲突 | 不同资源表相同数字 id 原地改 `target_type='resource'` 撞旧唯一索引 | `t_label_binding` 独立迁移子步骤：先加列回填、建新唯一约束、再切 target_type、最后删旧列；测试覆盖 machine=7 与 redis=7 同 label |
| 分页过滤顺序错误 | 先分页后过滤导致每页条数不稳、total 不准、漏项 | 固定「过滤→去重→排序→COUNT+分页」；大 codes 走派生查询/分片合并；无可达资源显式返回空页 |
| 标签子树丢失 | db 实例保存/改凭证时未重建「实例→凭证→库」子树，原库节点被 diff 删除 | `TagSubtreeBuilder` 可选能力；修改凭证或标签都重建完整子树，失败整体回滚 |
| 连接池键绑定变更频率 | 改名称/备注也重建连接，打断活跃数据库会话 | 池键使用连接配置指纹（仅连接字段+凭证变化才变），与保存流程解耦 |
| 模型/身份算法演进无版本 | 后续改归一化或属性结构导致历史迁移漂移、存量数据无法升级 | `ModelVersion`/`schemaVersion`/`IdentityVersion` 分层；resmodel 按版本冻结；属性重命名/类型变化/删除必须有显式升级映射 |
| 多实例迁移并发 | 迁移在 Redis 初始化前执行，现有分布式锁无效，多实例同时改表/删表 | 6.6：停旧实例、单迁移执行、迁移状态校验、其余实例启动门禁；未完成拒绝服务 |
| AI 资源目录语义丢失 | 机器×凭证多目标、数据库资源 `t_db` 被压成单条实例描述，模型拿到错误目标 | `ResourceDescriber` + `OperationTargetProvider` 拆分；在途 `t_aiops_run.instruction` 同口径改写 |
| 属性重建与保存并发 | 只做两次读状态无法阻止重建期间按旧定义写入 | `t_resource_type_state` 落库 schema_version/state/cursor；提交前校验状态与版本未变；失败可续跑/重试 |
| 动态权限写共享 `Conf` | 并发请求权限码互相覆盖、数据竞争、误拒/漏拒 | `req.Ctx` 请求级权限字段（或复制 Conf），不写路由级共享指针；`-race` 并发单测；WsSSH 旧写法同步替换 |
| 资源名与标签树列长不一致 | 51–255 字符名称在 MySQL 严格模式保存/改名失败，SQLite 不报错 | 迁移把 `t_tag_tree.name` 扩为 `varchar(255)`，测试在 MySQL 集成断言 200 字符名 |
| 冻结迁移随实体改名漂移 | 旧批次编译失败或新装库建表结构改变 | 按受影响类型/字段冻结快照（保留被访问字段与原始列名）；类型级 AST 测试拦住漏冻结，不以文件数量为验收 |
| 身份归一化双源 | 迁移写入的 `identity_key` 与运行时重算不一致，唯一索引冲突或漏判重复 | 归一化器全部注册在 `internal/pkg/resmodel`，`TypeDef.IdentityNormalizer` 只引用键；迁移与运行时同一函数 |
| 事务内无 ctx 读/跨连接读 | `archguard` 门禁判红；跨函数无 ctx 读看不到本事务写入导致校验与写入不一致 | 资源模块自有 `ResourceRepository` 提供 ctx 读与按 code 更新（不扩大 `pkg/base`）；`RelateAuthCert`/`SaveResourceTag`/`UpdateTagName` ctx 化 |
| 跨行引用完整性并发窗口 | 删除机器与新建隧道引用并发时出现悬挂；A→B→A 并发成环 | 同机器 code 的 `MachineOpsGuard` 串行化；连接期校验机器存活与环路，fail-closed；定期巡检 |

---

## 11. 预留：关系模型与自定义类型（本期不实现）

### 11.1 资源关系

- 表结构：
  - `t_resource_relation_type`（key、正向名称、反向名称、允许的源类型和目标类型）；
  - `t_resource_relation`（src_code、dst_code、relation_type、唯一 (src_code, dst_code, relation_type)）；引用资源一律用全局唯一 code，不存内部 id。
- 结构性外键（db 库 → 实例、隧道机器）继续用物理列，不进关系表。关系表只表达拓扑类的松散关系（如运行于、依赖），用于影响分析和拓扑图。
- 启动条件：出现拓扑展示或影响分析需求。

### 11.2 用户自定义类型（已评估并收缩，未实施）

曾按本节实施过一版「运行期自定义台账类型」（`t_resource_model` + 注册表双态 + `/resource-model` 管理页），已整链删除（见 16.3）。收缩判据：

- 净增量只有「类型轴多一个条目」：字段自定义、可检索、列显示、必填/枚举校验由**资源属性管理**承载，任意层级的分类由**标签树**承载，两者已覆盖台账纳管需求；
- 代价与权限体系不变量冲突：权限码的单一真源是 `consts/resource_type_manifest.go`（`no_type_hardcode` / `backendLabelKeys` / 菜单 i18n 守卫都围着它防漂移），而自建类型会把 `resource:<key>:save/del` 变成**用户可写的运行期数据**（动态插删 `t_sys_resource`），多实例下各自缓存注册表；
- 另附带两处专属约束：类型号 64–127 且永不复用、身份退化为 `code`。

纳管一类新资源的正确路径仍是 `docs/server/resource-type-onboarding.md`（manifest 登记一行 + `resourcegen` 骨架 + `contractgen` 同步前端 + `RegisterType` 声明能力）。若将来确有「客户自助扩展资产模型且不发版」的诉求（多租户形态），按「固定一个台账类型 + 属性集模板」立项，不要恢复动态权限码。
---

## 12. 默认约定（不阻塞开工，如有异议再改）

以下约定是按项目现状取的默认口径，实施时直接执行，不需要等待确认：

1. **统一资源管理权限码与授予口径**：全部 8 类资源使用 `resource:<type>:save` / `resource:<type>:del`（type key 与类型一致：machine/db/redis/mongo/es/container/kafka/milvus），属性管理使用 `resource:attr:base/save/del`；迁移在对应类型菜单下创建按钮权限，并按**旧业务权限一一映射**补授角色（旧保存码→新保存码、旧删除码→新删除码；仅菜单/查看角色不自动授予写权限；原本无保存/删除码的类型按父菜单授予并列入复核清单）；旧码（machine:update、db:save 等）保留给原有其他业务能力。
2. **迁移落点跟随当前 `Version`**：`app.go` 的 `Version` 已改为 `v1.13.0`，本次迁移新建 `v1_13/` 目录与批次文件 `v1_13_0.go`（ID 前缀 `v1.13.0-resource-`），并在 `migrations.All()` 末尾追加；`v1_12` 及之前批次冻结（只允许等价快照替换）。
3. **迁出旧数字 id 对照表**：迁移删除 8 张旧表前，默认把 `(type, 旧id, code)` 导出为 CSV 到日志目录，仅为可能存在的外部调用方一次性换码使用，不落库、不被运行时依赖；需要过渡兼容外部 webhook 的部署方一次性导入为静态映射；无外部调用方可忽略或删除该文件。
4. **`t_db.code` 唯一性与并发控制口径**：`t_db.code` 不建数据库唯一索引，由业务层生成时 `Exists` 查重并重试；迁移前存量空值/重复 fail-closed 消歧；运行时按 code 定位必须唯一，命中多条返回业务错误（不取首条）；并发控制不使用 `SELECT ... FOR UPDATE`，也不引入单行乐观锁，去重由 `(type, identity_key, alive_token)` 唯一索引裁决（SQLite 默认方言下同样成立）。
5. **动态权限实现口径**：资源 API 的权限码校验使用 `req.Ctx` 请求级权限（或复制 `Conf` 副本），不修改路由级共享 `*Conf`；现有 `machine/api/machine.go` 的 WsSSH 写法同批替换。
6. **身份归一化单源**：所有类型（含 mongo URI、redis `master=`）的归一化器按 `IdentityVersion` 冻结注册在 `internal/pkg/resmodel`，`TypeDef.IdentityNormalizer` 仅引用注册键；迁移不 import 业务模块，历史迁移使用其发布时的版本。
7. **`t_tag_tree.name` 扩列**：v1.13.0 资源表迁移步内把 `t_tag_tree.name` 从 `varchar(50)` 扩为 `varchar(255)`，与 `t_resource.name` 一致。
8. **冻结迁移范围**：按受影响类型/字段冻结快照（当前核对到 6.2 的 9 个文件，含 `initdb` 的多实体、`v1_10` Kafka、`v1_12` AlertEvent/LabelBinding），快照保留迁移直接访问的字段与原始列名；类型级 AST 测试固定冻结范围。
9. **版本分层口径**：`ModelVersion`（内置模型结构）、`schemaVersion`（表单/属性定义）、`IdentityVersion`（身份算法）、连接配置指纹（运行期池键）各司其职；单条资源不设并发版本号；属性重命名/类型变化/variant 废弃/内置属性删除必须递增 `ModelVersion` 并提供升级映射。
10. **连接池与隧道键口径**：运行期连接池/隧道池键使用 `(type, code, 连接配置指纹)`；修改名称/备注/自定义属性不重建连接；`GetNetwork` 持久化值只含 `+ssh:<machineCode>`，运行期 dialer 键带指纹。
11. **标签绑定迁移口径**：`t_label_binding` 走 6.4 独立迁移子步骤（先回填 target_code、建新唯一约束、再切 target_type、最后删旧列），不得原地改 target_type。
12. **升级执行口径**：按 6.6 停旧实例、单实例执行迁移、校验迁移状态后再启动其余实例；启动门禁发现迁移未完成或类型状态非 ready 时拒绝服务。
13. **前端扩展边界口径**：普通 Schema 字段 → 共享复合控件 → 受控业务扩展三级；本期 8 类资源只用前两级，禁止为单类型在通用页面写分支。

---

## 13. 实施偏差与对齐记录（v1.13.0 落地后回填）

以下为实施过程中与前文设计存在差异、且已评审确认的落点，前文相应条目以本节为准：

1. **资源实体基座**：`Resource` 直接嵌入基座 `model.Model`（审计列 + 逻辑删除），内部代理主键 `id`
   正常参与序列化；对外接口一律走 `dto.ResourceVO`（不含 id），实体本身不直接回给前端。
   内部列（`identity_key`/`alive_token`/密文列）仍为 `json:"-"`。
   `Extra` 直接嵌入基座 `model.ExtraData`（列名 `extra`），自定义属性命名空间通过
   `entity.CustomExtra` 读取；值语义为 JSON merge-patch（`mergeExtra`），不使用 `SetExtraValue`
   的零值删键语义（详见第 8 条）。
   `t_resource_change` 用 `model.CreateModelNLD`；`attr_def`/`attr_index`/`type_state` 保持硬删除表。
   **仓储统一复用基座**：资源模块各仓储实现嵌入 `base.RepoImpl[T]`，通用增删改查/按条件读取/存在性/
   计数/分页全部走基座（事务内读取用基座 ctx 版入口 `GetByCondCtx`/`SelectByCondCtx`/`PageByCondCtx`/
   `Exists`/`CountByCondCtx`）；仓储接口只保留基座表达不了的资源专属能力（带可达集合与
   属性子查询的分页、隧道引用统计）。`t_resource_type_state` 无代理主键、实体不实现
   `model.ModelI`，保留最小自定义接口。乐观锁 `rev` 已按第 9 条整体移除。
2. **权限迁移落点**：**不新建「资源管理」菜单**（资源维护入口在资源-资源树的统一列表）。8 类
   `resource:<type>:save/del` 按钮挂在现有 `/my-resource` 菜单下；「资源属性管理」菜单（`/resource-attr`，
   `routeName: ResourceAttrManage`）挂在现有 `/tag` 菜单下，其下挂 `resource:attr:base/save/del`；id 取 `max(id)+1`。
   写权限按角色实际拥有的旧权限码一一映射授予（machine:update / db:save|db:instance:save /
   redis:save / mongo:save / es:instance:save / container:save / mq:kafka:save / milvus:save 及其删除码），
   仅有菜单/查看权限的角色不自动获得写权限；属性写权限授予拥有任意旧资源写码的角色；菜单授予 COMMON 角色
   并按旧资源菜单/查看码为存量角色补授。菜单 `code` 是前端路由路径（`/resource-attr`），`routeName` 对应
   `views/ops/resource/route.ts` 的组件键。
3. **`t_resource_type_state` 口径**：迁移后该表为空表示「全部类型 ready（默认）」，运行时首次保存按类型
   计算 `schemaVersion` 落库；启动门禁与验收把「无记录」视为 ready，只有存在非 ready 记录才拒绝。
   迁移不预写状态行，避免写入过期的 `schemaVersion` 触发保存校验失败。
4. **历史迁移冻结**：被本次重构改动字段或已删除的实体，历史迁移一律改用 `migrationx` 冻结快照
   （`Legacy*` 为 v1.13 专用、`LegacyV112*` 为 v1.12 及更早），并由
   `migrationx/freeze_guard_test.go` 守卫（历史迁移不得再引用这些业务实体）。
   历史迁移在本次重构中为兼容「新装库/升级库」两种结构做过逻辑调整，该调整**不回滚**；
   类型引用已隔离，后续实体演进不会再改变历史迁移的建表行为。
   重跑边界按 §6.5 第 19 项执行：历史结构重跑 v1_12、新结构只重跑 v1_13。
5. **64 位整数 JSON 契约**：与前端往返的 `int64/uint64`（`schemaVersion`、行 id 等）统一用
   `model.Int64` / `model.Uint64`——反序列化同时接受数字与字符串，序列化固定输出字符串。
   前端 `json-bigint` 会把大整数存成字符串，DTO 只接受数字会导致保存直接 500。
6. **旧 id → code 映射 CSV**：删旧表前导出 `v1.13.0-resource-id-code-map.csv`
   （列 `type,type_key,old_id,code,is_deleted`），默认目录 `./log`，可用 `MAYFLY_MIGRATION_MAP_DIR` 覆盖；
   导出失败只告警不阻断迁移；旧表已删（重跑）时不覆盖已有文件。
7. **防回退测试落地**：`internal/resource` 无类型硬编码 AST 守卫、迁移类型级冻结守卫、
   前端统一页面无类型分支 + 8 类注册完整性、后端下发 i18n key 必须存在于前端字典、
   「新增一类资源」端到端验收（受管但无业务实现的类型跑通注册→保存→列表→测试连接→指标→目录能力→删除）。
8. **扩展属性复用 `model.ExtraData`（取代第 1 条早期 ExtraMap 方案）**：`Resource` 直接嵌入
   `model.ExtraData`，删除自建 `ExtraMap`；`collx.M` 的 `Scan` 同时兼容 `[]byte`/`string`，
   新增 `Clone()` 深拷贝，`model.ExtraData` 新增 `Clone()`；自定义属性统一由 `entity.CustomExtra(extra)`
   读取 `extra["custom"]`。资源写入采用 JSON merge-patch（显式 null 删键），不使用 `SetExtraValue`
   的零值删键语义，避免复用基座类型时改变已有字段语义。
9. **不采用单行乐观锁 `rev`（相对早期设计的决策）**：运维资源平台为 ToB 低频并发场景，不会多人同时编辑同一资源，不引入 `rev` 字段与 CAS 复杂度。仓储入口为 `Update(ctx, r, secretChanged)`、`SoftDelete(ctx, code)`、`UpdateStatus(ctx, code, status)`，
   按 `code + is_deleted=0` 条件更新且不按 `RowsAffected` 判错（幂等重写可能影响 0 行）；保存时仅保留
   `schemaVersion` 校验防止模型定义漂移。
10. **schema 复合类型（object/array）与结构化表单**：`AttrDataType` 新增 `object`/`array`
    （`IsCompositeAttrDataType`；不可检索/唯一/列表展示，值整体替换不做深层 merge）；`AttrDef` 新增
    `Placeholder/Fields/Item/MinItems/MaxItems`，`formschema.FormField` 新增
    `Children/Item/ItemType/MinItems/MaxItems/AddLabel` 支持任意层级对象/列表递归；
    `TypeDef.ColumnFieldWhen` 支持列属性按 variant 条件显隐；新增 `FormHydrator` 能力接口在 VO 回显时把
    持久化列还原为结构化字段。Redis 类型（`ModelVersion=2`）据此以 `masterName` + `nodes` 结构化填写
    单例/哨兵/集群端点，经 `SaveNormalizer` 拼装回 `Host` 列（持久化格式不变），回显由 `FormHydrator` 拆回。
    前端新增共享控件 `NestedControl`（注册为 `object`/`array`）递归渲染子字段/列表行，
    `schema.ts` 增加 `controlNameOf`/`compileNestedItems`/`validateFieldValue` 递归校验；
    嵌套子字段沿用 `SchemaField`（保留 `when/control` 等资源扩展），前端携带顶层表单上下文评估
    条件显隐，后端 `validateValue` 按 variant 跳过不适用子字段；支持对象/列表任意层级嵌套与数组套数组。
    自定义属性仅支持字符串数组（`array`，元素为 string），`object` 仅内置属性可声明。
11. **公开列投影结构体 `ResourcePublic`（取代手写列名清单）**：删除原 `ResourcePublicColumns []string`
    列清单，改为实体层声明 `entity.ResourcePublic`（公开字段唯一声明处，含 `model.Model` 审计列、
    `model.ExtraData` 与全部公开业务列，不含密文列），`entity.Resource` 嵌入它并仅额外声明
    `SecretAttrs`。只读查询直接以 `*ResourcePublic` 为结果类型，GORM 的 smaller-struct 规则按投影
    结构体字段自动生成 SELECT，天然不读取 `secret_attrs`，新增公开字段无需同步任何列清单
    （`domain/entity` 测试用 GORM schema 断言「Resource 列集合 = ResourcePublic 列集合 ∪ {secret_attrs}」
    防漂移）。应用层 `resByCode` / `resByCodeWithDeleted` / `resListByCodes`（批量去 N+1）与仓储
    `PageList` 均走该投影；删除/启停只需存活判断与基础字段，同样走公开列投影不读密文；需要密文合并、
    清空与明文读取的路径仍走 `resFullByCode` 读整行。`identity_key` 是身份去重指纹（类型 + 身份属性
    归一化后 sha256，由 `resmodel.HashIdentity` 计算并与迁移共用同一实现），配合
    `uniq_resource_identity(type, identity_key, alive_token)` 唯一索引兜底并发创建；`alive_token`
    存活为 0、软删行置为自身 id 以退出唯一约束，使同身份资源可重新录入。身份属性禁止引用复合类型
    （object/array）与 secret 属性（注册期自检）。
12. **`ResourceSnapshot` 定位**：业务模块领域投影统一持有的稳定只读语义载体（`Type/Code/Name/Variant/
    Host/Port/SshTunnelMachineCode/Status/Remark/Extra`），刻意不含持久化内部列（id/identity_key/
    alive_token/密文）与自定义属性，避免业务模块耦合表结构；`ToSnapshot()` 深拷贝 extra 并剔除
    `custom`，业务模块经 `DecodeSpec[T]`/`EncodeSpec[T]` 编解码类型化 Spec，`Fingerprint(snap, certs)`
    基于快照与凭证算连接池键。它与 `ResourcePublic` 职责不同：后者是资源模块内部的持久化读投影
    （含审计列与 SecretKeys），前者是跨模块稳定语义契约（字段只随业务语义演进），两者不互相替代。
13. **复审加固**：`toVO` 对 `state == nil` 做防御（原实现先取 `state.SchemaVersion` 再判空会 panic）；
    自定义属性定义新增/修改（非索引能力变化）/删除后刷新受影响类型 `t_resource_type_state.schema_version`，
    使前端缓存失效与保存请求的旧版本拒绝（`ErrSchemaOutdated`）对定义变化一致生效；索引行构造收敛为
    `buildAttrIndexRows` 供单资源重建与定义变更重建共用；变更监听回调传递的实体深拷贝 `extra`，避免
    回调内修改污染调用方；`ComputeSchemaVersion` 对空 `data_type` 防御。
14. **二次逐行复审加固（属性筛选/版本/索引/状态机）**：
    - `PageList` 按属性筛选入口只接受该类型声明为可检索的内置/自定义属性（未声明或非可检索返回
      `ErrInvalidAttr`），且类型状态非 ready（rebuilding/failed）时筛选 fail-closed 返回
      `ErrTypeStateNotReady`；前端列表仅在「属性键 + 属性值」都非空时才下发筛选参数。
    - 索引值与 `uniq_hash` 按属性数据类型归一化（`resmodel.NormalizeIndexValueByType`）：int/decimal
      定点化到 6 位小数（与 `decimal(24,6)` 对齐，`1` 与 `1.0` 不再穿透）、bool 归一 `1/0`，筛选查询值
      走同一函数，字符串类型不按数字归一（`01` 与 `1` 仍区分）。
    - `ComputeSchemaVersion` 改为长度前缀哈希并纳入 `ListVisible/GroupKey/Sort/Description` 等全部展示
      字段；`attrDefAppImpl.GetState` 无状态行时与资源层同口径现算 `schemaVersion`（不再返回 0）。
    - 属性定义重建/删除改为按主键分页批处理（每批 200，不整表加载）；`failed` 状态允许重新保存可检索/
      唯一定义触发重建重试恢复 ready（`rebuilding` 期间仍拒绝定义修改）；`truncateErr` 按 UTF-8 字符
      边界截断；移除未被使用的 `Resource.ListCodesByIndex` 仓储方法。
15. **资源维护入口与统一列表（按反馈整改）**：资源维护保持在「资源-资源树」页内以**单一统一列表**
    呈现（跨类型混排，不按类型拆页签），类型通过筛选条选择，新增时在编辑抽屉表单内选择资源类型
    （`ResourceCommonSection` 类型选择器，切换后按新类型 schema 重建字段）；`GET /api/resources`
    的 `type` 改为可选（缺省/0 = 全部已注册类型，支持跨类型分页；属性筛选仍要求单一类型）。
    列表名称列次行以 `TagCodePath` 展示资源分组父路径；资源分组为必填项，避免创建出无标签归属、
    在资源树中不可达的资源。前端列表/子表统一使用 `DataTable`（`TableColumn`/`SearchItem`），
    不再手写 `el-table`。迁移不新建 `/resource-manage` 菜单，8 类资源权限按钮挂在现有 `/my-resource`
    菜单下，「资源属性管理」菜单挂在 `/tag` 下。
16. **三次逐行复审加固（索引重建续跑/变更判等）**：
    - 索引重建按主键键集分批、**批间各自提交**，每批提交后把检查点（已提交批次末行 id，写进度
      而非读进度）落进 `t_resource_type_state.cursor`；`task_key` 改为确定性标识（类型+属性+能力位），
      同一任务失败/中断后重新保存定义从断点续跑，能力位变化（重建逻辑不同）则重置全量；
      全量起点的首批把「整体删旧」与「重建本批」并入同一事务，不存在删了前缀又中断、
      续跑跳过前缀的窗口；坏损检查点 fail-closed 报错不猜起点；启动期自愈重置 rebuilding 时
      保留检查点（`RecoverInterruptedRebuild`）。实现方案 3.3「重建任务按 task_key 幂等、可中断
      续跑」口径。
    - 变更审计 diff 弃用 `fmt.Sprint` 字符串化判等（`1` 与 `"1"` 假相等、`1` 与 `1.0` 假变更、嵌套
      结构不稳定），改为 `normalizedEqual`：数值统一 float64、map/slice 递归、nil 与键缺失同形，
      未知类型 fail-loud 按不等处理（宁可多记一条变更不静默漏记）。
17. **四次逐行复审加固（统一列表/详情/凭证/动作契约）**：
    - `ResourceListPage` 恢复刷新按钮（工具栏「新增/批量删除/刷新」固定项），清理孤立/重复注释；
      `resolveTarget`/`runAction` 的「目标有歧义即停在资源节点」仅对 `scope: 'workspace'` 动作生效，
      非 workspace（浮层/新窗口）动作即使误声明 `needs` 也不会静默无响应（DEV 告警）；机器
      `rdp`/`vnc`/`script` 移除 `needs`（浮层/新窗口无定位兜底，按首个凭证回落）。
    - `ResourceEditDrawer`：切类型时保留名称/备注/资源分组与目标类型需要的已录凭证，且不再误标
      干净（切类型前的改动仍触发关闭守卫）；凭证子表补传 `resource-type`；`init()` 失败兜底；
      `ResourceDetailDrawer` 空分组路径不渲染空 `TagCodePath`、凭证优先展示 `username`、加载失败兜底。
    - `redisNodePassword` 敏感链路补齐：`CiphertextClear` 同步清空凭证 extra 中的哨兵节点口令
      （防列表接口泄露密文）；凭证编辑弹窗在 redis 资源凭证下提供「哨兵节点口令」输入并在
      `detail` 回显；`TestConn` 在已存在凭证口令留空时只补库中旧值，保留本次新填写的节点口令。
    - 去重与清理：机器运行态单元格重复的 `usageClass` 抽到 `machine/health.ts` 共用；移除未消费的
      `TypeDef.TagTypePath` 字段（8 个类型定义与注册表同步删除）；清理 `db/resource/index.ts`
      未使用导入与 `useFileOperations.ts` 多余类型断言。

## 14. 前端「数据操作」定位与跳转接入契约（新增资源类型必读）

统一资源列表的行内动作要能「先精确跳转到资源工作区、再执行」，靠的是三份声明，**公共层不含任何
具体资源类型知识**（由 `resource/__tests__/noTypeBranch.test.ts` 锁死）。新增一类资源只需在自己的
`views/ops/<type>/resource/index.ts` 里声明，不需要改动 `manage/` 下任何文件。

### 14.1 三个声明点

| 声明 | 位置 | 作用 |
| --- | --- | --- |
| `defineResourceConfig({ list: { rowActions / liveColumns / toolbarActions } })` | 模块 `resource/index.ts` | 行内动作、运行态列、单类型工具栏 |
| `ResourceAction.scope: 'overlay' \| 'workspace'` | 同上 | `workspace` 表示该动作会在资源工作区开页签，必须先跳转定位 |
| `ResourceAction.needs: (row) => ResourceTarget[] \| Promise<ResourceTarget[]>` | 同上 | 报告「这一行到底要对哪个账号/库/索引操作」的候选 |

`ResourceTarget = { value, label, note?, codePath?, path? }`：

- `codePath`：目标本身就是标签树资源（授权凭证 type=5、库记录 type=22）时给完整路径，用
  `locateResource.ts` 的 **`buildCodePath(tagPath, sections)`** 生成，禁止手写 `${type}|${code}/`
  模板串（段顺序或尾部分隔符写错只会表现为「跳过去没定位」，静默难查）。
- `path: LocateChild[]`：目标层级**不是** tag 资源（redis 库号、mongo 库、es 索引）时，自浅到深
  逐段下钻，每段 `{ kind, code }` 按 `kind` 命中子节点、`code` 与该 kind 贡献者声明的
  `locateCode` 同口径。层数不限。

### 14.2 目标解析规则：无歧义直达，有歧义只落到资源节点

规则只在 `manage/ResourceListPage.vue` 的 `resolveTarget` 一处，**不提供跳转前的选择弹窗**：

| `needs` 的结果 | 处置 |
| --- | --- |
| 恰好 1 个候选 | 带着 target 精确直达：定位到那一层（凭证节点 / 库号节点）并执行 handler 开面板 |
| 多个候选 | **只跳转定位到资源节点，不执行 handler** |
| 空数组（没配凭证 / 没建库） | 同上，只跳转定位 |
| 抛错（候选要连服务端才列得出，如 mongo 的库、es 的索引） | 同上，只跳转定位，不报错 |

理由：资源工作区的树本身就把库列表、账号列表摊开在用户面前（实例节点展开即得），在跳转前再弹一个
选择框是多余的中间层，还会把「选择」这个动作与一次表单提交混在一起（实测：复用 AutoFormDialog 做
选择器时，宿主在提交成功路径统一弹「保存成功」，选个库就提示保存，语义荒谬）。有歧义时不替用户决定，
也不因此把入口堵死——跳过去让他自己在树上点，比弹框更直白。

`handler` 因此是**可选**的：只声明 `scope: 'workspace'`（可再加 `needs`）而不写 handler，动作语义就是
「把这个资源在工作区里打开并定位到它」，数据库的「数据操作」正是这种纯定位入口。

`scope: 'workspace'` 且带 handler 的动作一律**先 `openResourceWorkspace(codePath, path)` 跳转定位、
再执行 handler**；顺序反了会在目标连不上时把人留在原地只看到一条 toast。

`needs` 只对 `scope: 'workspace'` 动作有意义：浮层/新窗口动作（`scope` 缺省或 `overlay`）没有「定位到
资源节点」的兜底，若声明 `needs` 会在目标有歧义时被拦截而静默无响应，因此**不要为这类动作声明 `needs`**
（公共层只对 workspace 动作拦截歧义目标，非 workspace 动作即使声明了也会忽略目标并在 DEV 告警）。

### 14.3 新增一类资源要做的事

1. 根层贡献者声明 `locateCode`（`registerContributor({ kind, locateCode: n => n.params.code })`）——
   没有它外部跳转连资源节点都定位不到。
2. 若允许跳转到资源的**子层**，该子层贡献者同样声明 `locateCode`，并在 `needs` 返回的 target 里给
   `path: [{ kind: 子层Kind, code }]`。
3. 凭证类候选直接复用统一层工厂 `resource/model/authCert.ts` 的 `authCertTargets(row)`，不要各写一份。
   `ResourceTarget` 只带 `value / codePath / path`（定位与传参用），**不含展示字段**——没有选择弹窗就没有文案。
4. 目标不唯一时不要自己弹框问用户：声明 `needs` 即可，公共层会自动退化为「只跳到资源节点」。
4. 浮层宿主由 layout 根统一挂载（`<ResourceOpOverlays>` 已随其就绪），页面不要再自己挂：
   注册表与弹窗 teleport 都是全局的，keep-alive 缓存页失活后其弹窗仍留在 body，双宿主会为同一条目渲染两份。

### 14.4 门禁（约束自动扫描，新增模块无需改测试）

- `resource/__tests__/workspaceContract.test.ts`：从各模块源码扫出 `path: [{ kind: X }]` 声明，
  解析常量值后断言注册表里该 kind 确有 `locateCode`；并禁止手写 codePath 模板串、要求浮层宿主只挂 layout 根一处（页面不得自挂）。
- `manage/__tests__/workspaceJump.test.ts`：跳转单一真源、`needs` 四态语义、各模块 scope 声明。
- `resource/__tests__/noTypeBranch.test.ts`：统一层（含 TargetPicker / authCert）禁止出现具体类型分支。

## 15. 前端资源表现层扩展契约（新增资源类型必读）

统一资源管理页的「类型差异」全部来自声明或注册表，公共层不认识任何具体资源类型。新增一类资源
按 5.9 第 4 步在 `views/ops/<type>/resource/index.ts` 声明即可；下面是容易被忽略的表现层契约。

### 15.1 类型元数据与类型轴（无需前端改动即可出现）

- 单一真源是 `/resources/types`（label / icon / viewable / variants / capabilities / schema / perm）。
  前端不维护第二份类型清单，也不重复声明权限码。
- 类型轴 `model/typeAxis.ts::buildTypeAxis` 把可视图类型推导成统一模型（规范身份 = 后端数字 `type`，
  树侧 `kind` 只在交给树谓词时经 `kindOfType` 换算）。列表切换条（`manage/TypeTabs.vue`）、
  树筛选 chip（`TreeTypeFilter.vue`）、属性定义左栏（`attr/ResourceAttrManage.vue`）共用这一份；
  新增一个 `viewable: true` 的类型自动出现在切换条与筛选 chip，计数来自 `/resources/counts`（`model/typeCounts.ts`）。
- 若该类型要在资源树里占一层（可被树筛选、可被定位），需在模块入口 `registerContributor` 注册根贡献者，
  并声明 `locateCode`（见 §14.3）；否则 `kindOfType` 返回 undefined，列表仍可按它筛选、树里不占层。

### 15.2 子类型（variant）图标：按资源类型登记，零公共层改动

图标属于前端表现层，后端 `VariantDef` 只下发 `value / label / default`。子类型值的图标由各资源模块
自己声明，经 `model/variantIcon.ts` 的注册表汇合：

```ts
// views/ops/<type>/resource/index.ts（模块入口，副作用注册一次）
import { registerVariantIconResolver } from '@/views/ops/resource/model/variantIcon';
registerVariantIconResolver(ResourceTypeEnum.Xxx.value, (variant) => iconOfXxx(variant));
```

- **按资源类型登记**：`variantIconOf(resourceType, variant)` 只在登记了该类型的解析器里查，
  不同资源的同名子类型值（如两个类型都有 `standalone`）互不串图标；同一类型可登记多个解析器，
  按登记顺序取首个命中，解析器抛错不冒泡（元信息延迟装配时不拖垮整列/整个下拉）。
- 注册后自动生效于四处，取源同一份，不可能分叉：
  统一列表地址列（`ResourceListPage.vue`）；筛选条子类型下拉（`model/schema.ts::variantFilterOptions`）；
  编辑抽屉子类型下拉（`compileResourceSchema(desc)` 把 `desc.type` 下传给选项 `icon`）；
  详情抽屉子类型行（`ResourceDetailDrawer.vue`）。
- 未登记图标的类型自然无图标（文字兜底），不会报错；新增一类有图标的资源只需在自身入口加一行注册，
  公共页、schema 编译层与所有已有类型均无需修改。

**子类型在编辑表单里排在本分组首位**：后端 `schema.go` 下发顺序是 `host → port → variant → 隧道`，而
列属性的 `ColumnFieldWhen` 与内置属性的 `Variants` 都以 `variant` 为显隐条件——先定子类型再填同组其余
字段才是因果顺序（否则用户填完地址才发现子类型选错）。排序收在 `model/schema.ts::orderGroupFields`，
**只作用于表单 `items` 的分组内排序**（稳定排序，同权重字段保持原序）：后端 `Fields` 顺序同时是列表列序
与筛选条字段序的真源，不得把表现层偏好写进数据契约。新增资源类型无需任何声明，有 `variant` 就自动排首。

**端点列的宽度同样在表现层定**（`model/schema.ts::applyColumnSpans`）：子类型与端口都是短值，各占 6 格；
主机地址不吃定值，而是补满同一行剩余（有端口时 12，无端口时 18，只有地址时 24），所以
`子类型 + 主机地址 + 端口` 恰好一行且端口紧跟地址之后，redis 这类没有独立端口列的类型也不会留出一段空白。
后端已声明 `span` 的字段不被覆盖。

**列属性的占位由模块声明**（`TypeDef.ColumnFields map[string]ColumnFieldMeta{Placeholder}`，值为 i18n key）：
同一列在不同资源下语义可以不同——机器/库的 host 是纯主机名（端口单独一列），redis/mongo/kafka/milvus 的
host 则是含端口的完整地址串（它们只声明 `AttrSetHost`，因为集群/哨兵要逐节点带端口）。不声明则用通用占位；
注册时校验只能挂在类型确实声明了的列上（给不存在的列写占位不会报错，只会静默失效）。
元信息**只开放 Placeholder**：字段说明看起来是个对称的好扩展，但唯一的使用场景（redis 地址列）实际不需要——
占位示例已传达格式，而多模式填写说明在哨兵/集群下描述的是一个**被 `ColumnFieldWhen` 隐藏掉的列**
（那时用的是「主节点名称 + 节点地址」专用字段），纯属噪声。只声明不消费的表面会静默腐成死代码，
新增字段前先确认至少有一个模块真会用。声明的键受 `backendLabelKeys.test.ts` 守卫（label/placeholder/group
三类 + description 提取器的合成自测），写错键名会在界面上印出裸键。

### 15.3 筛选区与工具条的默认态

- **筛选表单默认折叠**（不传 `show-search`）：类型轴由表格上方的 `TypeTabs` 常驻承载，关键字检索由
  DataTable 工具条的**简易搜索条**（带字段切换下拉）承担，子类型/属性等多条件筛选收在展开箭头后面。
  折叠不等于丢失：简易条的字段下拉就是同一批 `searchItems`，选到「属性」时会渲染同一个插槽。
- **一个页面只允许一个重查入口**：DataTable 工具条的搜索图标就是按当前条件重查，页面不得再加
  一个文字「刷新」按钮（曾同时存在两个入口被指为冲突）。数据变更后的重拉走 `reload()`，
  它同时 `loadTypeCounts(true)` 刷新切换条计数。
- 展开后的宽度由**三层上限**钉住，而不是只调列数（栅格轨道随视口等分，只调列数会两头都错）：
  表单整行 `max-width: 1680px`、单个控件 `max-width: 260px`、属性成对控件各 `max-width: 190px`；
  列数取 `lg/xl = 5`（关键字 1 + 子类型 1 + 属性筛选 2 + 搜索按钮 1），再多一列就装不下
  「搜索/重置」那一格（按钮组实测需 ~180px），再少一列宽屏会把输入框拉到几百 px。
- **标签与占位文案都算宽度预算**：`el-form label-width="auto"` 按全表单最宽标签对齐，最长的一个
  标签会把同排所有控件压窄。因此标签用短名词（关键字 / 子类型 / 属性），下拉占位不重复标签文字
  而是回答「当前没筛」（全部 / 选择属性 / 属性值）；关键字占位文案按实测可容宽度取值
  （1440 视口文本区 ~85px → 「名称/编码」），写全「名称/编码/地址」在 1600 以下必被省略号截断。
- 工具条分组：`ResourceAction.group = { id, labelKey, icon? }`（`manage/toolbarGroups.ts::layoutToolbarActions`）
  声明即入组，不声明则常驻工具条；公共层不识别任何类型，组标题由声明方提供（带文字，不是无内容的「更多」）。

### 15.4 门禁（新增资源模块无需改测试）

- `resource/__tests__/noTypeBranch.test.ts` 的 `UNIFIED_FILES` 覆盖统一层全部组件/模型：
  `ResourceListPage / ResourceDetailDrawer / TypeTabs / rowScope / liveColumns / toolbarGroups /`
  `authCert / schema / typeAxis / typeCounts / typeSelection / variantIcon / TreeTypeFilter / ResourceOp /`
  `ResourceEditDrawer / ResourceCommonSection / ResourceSchemaSection`，出现具体类型分支即失败。
- `model/__tests__/variantIcon.test.ts`：注册表按类型隔离、同类型多解析器取首个命中、抛错不冒泡。
- `model/__tests__/schema.test.ts`：选项图标按 `desc.type` 注入（跨类型不串）；`variantFilterOptions` 带同源图标。
- `manage/__tests__/attrFilter.test.ts`：属性筛选占 2 列、`searchCol.lg = 5`、两控件平分列宽且有宽度上限、
  筛选区默认折叠（不得出现 `show-search`）、工具条无重复刷新入口、简易搜索条内属性筛选加宽、
  占位文案长度与中英成对键、无残留 `typeOptions`。
- `manage/__tests__/variantFilter.test.ts`：子类型筛选选项经 `variantFilterOptions` 生成；列表/详情/db 模块均按资源类型解析图标。
- `src/__tests__/pageReachable.test.ts`（全量页面可达性）：`views` 下每个 `.vue` 必须被非测试源码引用，
  或写进 `EXEMPT` 并附理由（条目还会反向复核「文件仍存在且仍无引用点」）。

### 15.5 页面可达性与入口归属（删旧页时必须照做）

统一建模删掉 8 个旧列表页时，它们**行内按钮承载的子视图**一起失去了入口（组件还在仓库里、后端接口与
数据都在，只是界面上点不到），而 type-check / eslint / vite build 与页面自己的守卫测全部放行。因此约定：

- **删页前先查两侧引用**：谁引用了这个页面（入口面）、它又引用了谁（被承载的子视图）。后者的每一个
  都必须在新架构里重新挂上入口，不允许漂成孤儿组件；收尾以 `pageReachable.test.ts` 全绿为准。
- **可达的两条合法通道**：
  1. 菜单页——组件键注册进模块 `route.ts`，且菜单行的 `meta.routeName` 命中它（`dynamicRouter.ts` 只按
     `routeName` 取组件，菜单 meta 里的 `component` 字符串前端从不消费）；缺任一侧就是静默空白页。
  2. 浮层/页签——经 `showResourceOpOverlay`（弹窗/抽屉）或 `createResourceOpTab`（工作区页签）打开，
     工厂函数收在模块自己的注册文件里，**树命令与列表行内动作共用同一实现**（一个动作只写一次）。
- **归属层级按对象粒度定**：实例级面板挂实例节点/实例行（mongo 的库列表与命令控制台）；库记录级挂库记录
  节点与库管理抽屉行（db 的 SQL 执行记录、结构对比）；同一实例的多个管理视图做成工作区页签
  （milvus 的权限组——它是「按权限组授权」的上游配置面，缺页签则该授权方式只能选内置组）。
- **浮层组件的取数必须能在「挂载即可见」下触发**：overlay 注册时 props 已含 `visible: true`，`visible` 不经历
  `false → true`，所以 `watch(visible, …)` 必须带 `immediate: true`，`el-dialog` 的 `@open` 也不会派发（见
  `MongoDbs.vue` / `MongoRunCommand.vue` / `DbSqlExecLogDialog.vue`）。漏写表现为弹窗打开一片空，静态门禁全绿。
- **宿主异步准备的入参不能当「同步可用」用**：面板若从 `props.xxx[0]` 初始化一个选中值（如
  `DbSchemaDiff.vue` 的 `srcDb` 取自 `srcDbs[0]`），而候选是宿主取完再传进来的，首帧就是空数组：
  必须同时做两件事——① `watch(() => props.候选)` 到货后回填选中值；② 一切按该值取数的入口加空值
  前置校验（后端多为必填，空值只会换来一条全局报错 toast）。`ready` 标志等候选取数结束再挂载面板可
  以多一层保险，但不能代替前两条（取数失败时候选永远为空）。
- **工作区页签的错误边界**：`ResourceOp.vue` 的动态组件被 `ErrorBoundary` 按 `tab.key` 包裹，单个页签抛错
  只塌自己那一格（真机验证：milvus 服务不可用时显示「页签加载失败 + 服务端原文 + 重试」，左侧树与其它
  页签不受影响）。结构不变式由 `src/__tests__/dynamicComponentDirective.test.ts` 钉住。
- **入口权限码与后端同源**：树命令/行内动作的 `permission` 取该接口 `RequiredPermissionCode` 的字面值
  （`/dbs/sql-execs` → `db:sqlscript:run`；mongo 的 databases/commands/run-command 无额外码 → `mongo:base`）。
- **真机验收判据必须包含「打开瞬间有无 error toast」**：只验「弹窗有内容」会漏掉带空参取数这类缺陷
  （结构对比就是这么漏过一次）；采样时机要盖住首帧（实测取 1.2s 与 7s 两次）。

### 15.6 架构守卫、回归网与扩展面清单（2026-12 架构升级）

本轮按「清晰 / 可扩展 / 可维护 / 内聚耦合 / 开闭」五维评估后的落地项，全部都有门禁或回归网兜底：

- **能力钩子零消费者守卫**：`server/internal/resource/application/hook_usage_test.go` 解析 `registry.go` 里所有
  `func With*(` 钩子，要求每个在 `server/internal` 生产代码（排除 registry.go 与 `_test.go`）里至少有一处调用；
  确需预留的必须写入 `hookAllowlist` 并写理由。变异验证：新增一个没人用的 `WithDummyUnused` 即红。
- **特殊控件只留平台白名单**：`WithControls` / 前端 `registerResourceControl`（模块级控件注册面）生产零消费者，
  已整体收口。`AttrDef.Control` 只认 `sharedControls`（`password` / `tlsMaterial` / `machineSelector`），
  注册期不在白名单即 panic（顶层与嵌套子属性都校验）；前端同名白名单在 `edit/controls/registry.ts`。
  新控件 = 前后端白名单各加一行，不开第二条按字符串对齐的注册通道。
- **隐式装配可观测化**：
  - 后端 `application.LogRegistrySummary()` 在 `main.go` 启动自检后每个类型打一行：
    `type=3 label=tag.redis variants=3 attrs=3 hooks=normalizer,validator,connTester,changeListener,hydrator`；
  - 前端 DEV 下 `runResourceStartupSelfChecks()` 打 `resourceRegistryDigest()`：每个已加载类型一行
    `type=20 root=machine rowActions=2 liveColumns=1 toolbarActions=1`（按类型数值升序）。
- **`resource.go` 按领域拆分**：原 1750 行/69 函数拆为 `resource.go`（契约与基础读取）/ `resource_query.go` /
  `resource_save.go` / `resource_support.go` / `resource_lifecycle.go` / `resource_testconn.go`，
  同包纯搬移（拆分后规范化语义行 diff = 0，包测试全绿）。
- **列属性字段表驱动**：`schema.go` 的 `columnFieldSpecs` 表（key / enabled / build）替代四段并列 if，
  新增列属性 = 加一行表项；表顺序即表单与列序（host → port → variant → 隧道）。
- **浏览器级冒烟回归网（多 spec 套件）**：`scripts/smoke/` 三层——`lib/harness.cjs`（登录、会话、条件等待
  `waitFor`、toast/console error 采集、结果收集）、`specs/*.cjs`（`resource`：统一资源主路径检查；
  `app`：跨页面加载 + 顶部菜单跳转 + 工作区树右键菜单）、`run.cjs` 调度器（`--spec` 选择、汇总耗时与失败项）。
  入口：`cd frontend && pnpm smoke`（全量）/ `pnpm smoke:resource` / `pnpm smoke:app`，或仓根
  `node scripts/smoke/run.cjs [--spec app,resource]`。条件等待替代固定 sleep 后，全量 30 项（2 specs）约 56s
  （拆分前单 spec 18 项需 131s）。依赖与前置同前：`puppeteer-core`、`CHROME_PATH`、前端 8889 + 后端 18888、
  默认 zh-CN。变异验证：把子类型排序反转 → 3 条 FAIL。
- **逐行审查轮收口（第五轮）**：确认并修掉 4 处实现缺陷——`RunCommand` 缺行级过滤兜底（跨集合读被过滤行，见 16.2）；`Delete`/`ChangeStatus` 走 `biz.ErrIsNil`
  把属性错误重包成 code=400（同文件注释明令禁止），改用 `failAttr` 保留分流码与本地化；`RecoverInterruptedRebuild` 原按「本机重启」把全表 `rebuilding` 打成 `failed`，
  多实例下会与对端并发重建互相覆盖区间，改为按 `UpdatedAt` 落后 `rebuildStaleAfter` 判定「停止推进」，并拆到 `attr_rebuild_recovery.go`；`resolveTestAuthCert` 的公共凭证分支漏
  `authCertApp` 判空（同函数其余三处都判）。另清死面与口径：`SaveContext` 六个字段只留被读的 `AuthCerts`（`Op/Tags/ModelVersion/SchemaVersion/ChangedKeys` 无读取方，连带删
  `changedKeysFrom` 与失实注释）；`GET /resources` 的 `attr.<key>` 兼容查询别名删除（前端零使用，与主路径语义还不等价）；`reachableCodesMulti` 的不可达 nil 分支与失实注释清理；
  `splitSentinelHostIfAny` 收敛为 `isSentinelHostFormat`。新增注册期断言 `IdentityAttrs` 非空（空身份会让同类型多条资源在唯一索引上互撞），并把 `control_whitelist_test.go`
  与 `resource_test.go` 里只判「有没有 panic」的 `expectPanic` 升级为断言 panic 原因，否则新校验会让用例因错误原因假绿。
- **后端大文件治理守卫（与前端同口径）**：`server/internal/guard/file_size_guard_test.go` 统计 `internal/` 与 `pkg/` 下非测试
  `.go` 文件的非空行，> 600 必须登记在 `frozen` 且只许缩短；登记条目失效（文件删除/改名/落进排除目录）即红。排除项写明了理由：
  测试文件、`*.generated.go` 与 `generated/` 产物、`migration/`（批次文件按「一大版本一目录、同版本一个批次文件」收口且 ID 与顺序冻结，
  不允许为控制行数拆文件）、各模块 `imsg/{zh_cn,en}.go`（文案字典天然长，条数由 imsg 自身齐备性测试守）。当前登记 28 个存量文件
  （最大 `internal/db/application/sqlexec/db_trigger.go` 1082、`internal/resource/application/registry.go` 914）。
  变异自证：造 601 行未登记文件 → 报「未登记冻结」；给冻结文件加一行 → 报「仍在变长」；还原后复绿。
- **零消费者面即删**：本轮两处死面按引用计数处置——`TypeDesc.ModelVersion` 前端只出现在生成的 `api-types.ts` 声明里、无任何读取者，
  已从下发结构删除并重跑 `contractgen`（`ModelVersion` 本身仍被后端真实使用：`schema.go` 计算 schemaVersion、`SaveContext` 携带，故只撤**下发**）；
  `resourceTypeIcon` 取值链末端的图标兜底不再是无判据的防御分支，`model/__tests__/resourceTypeIcon.test.ts` 钉住「未知类型/清单未到货也必须返回非空图标名」
  （去掉兜底该用例即红），因为 `SvgIcon` 拿到空 name 会渲染成空白方块。
- **前端大文件治理守卫**：`frontend/src/__tests__/fileSizeGovernance.test.ts` 规定非空行 > 600 的文件必须
  冻结登记且只许缩短。分批拆解后冻结清单由 25 个降至 8 个（第 1 批 7 个：`dm_dialect`→`dm_data_types`、`sqlParser`→`sqlLexTokens`、
  `MachineFile`→`utils/pathNav`、`DataTable`→`tableProps`、`DbTableData`→`rowContextmenu`、`DbTableDataOp`→`dataGridFilterText`、
  `machine/resource/index`→`machineNodeModel`/`machineLazyComponents`/`machineStats`；第 2 批 4 个：`templateData`→`services/templates/*` 每模板一文件、
  `SyncTaskEdit`→`syncTaskFormTabs`、`DbTableOp`→`services/tableFormModel`、`DbDataOp`→`composables/tableTabPolicy` + `composables/tabCloseBatch`；
  第 3 批 6 个：`useCollectionForm`→`composables/collectionFieldMeta`、`ErDiagram`→`services/erDiagramLayout` + `composables/useErDiagramHover`、
  `TerminalBody`→`useTerminalFileTransfer`、`DbSqlEditor`→`composables/useSqlEditorAssistant`、`policyModel`→`policyDescribe`（原路径再导出保持 API 不变）、
  `useSqlExec`→`sqlExecTab` + `sqlExecTabOps` + `sqlEditorSelection`；另统一资源表现层已全部低于上限）。新增逻辑请拆新文件/子组件，勿往冻结文件里加。
- **目录结构约定（防止单目录堆积）**：统一资源层根目录只留公共入口与内核（`index.ts`/`base.ts`/`ui.ts`/`route.ts`/`api.ts`/`types.ts`/`contracts.ts`/
  `resourceRegistry.ts`/`resourceModules.ts`/`selfCheck.ts` 等），按职责分子目录：`op/`（工作区操作页 ResourceOp 及其组件/页签编排）、`manage/`（资源树内列表）、
  `tree/`、`edit/`、`attr/`、`model/`。同理纯逻辑模型归 `model/`（`db/data-grid/model/`）、纯声明/服务归 `services/` 或 `composables/`，
  新增文件先选归位目录，不再平铺进目录根。

**新增一类资源要做的完整清单**见 `docs/server/resource-type-onboarding.md`（manifest 一行 + contractgen +
`RegisterType` + i18n + 可选运行期入口）；落地后跑一次 `pnpm smoke:resource` 确认主路径无回归。

---

## 16. 运行期扩展：行级策略（已实施）与用户自定义类型（已收缩）

> 结论先行：运行期扩展只落**有真实判定点**的能力。行级策略跨存储与查询执行，属安全敏感项，
> 已按「无法证明安全即拒绝」实施（16.2）；用户自定义类型属「扩展便利」项，评估后整链删除（16.1、16.3），
> 新增资源类型走 manifest + onboarding 的固定模型路径。

### 16.1 用户自定义类型：已收缩（无实施面）

本项目不存在运行期自定义资源类型，`internal/resource` 注册表只有内置类型一条形态：`RegisterType` 注册、
`IsManagedType` 只判 `consts` 受管集合、类型键只经 `consts.ResourceTypeKey` 取，类型可见性不再需要启停态。
判据与取舍见 11.2，删除面与等价性取证见 16.3。

### 16.2 行级策略（row-level policy）—— db.row 与 mongo.row 均已实施

> 实施澄清：db.row 行级过滤在 v1.13 落地期间已随 `sqlexec` 数据面实现（`row_filter.go` / `row_filter_lex.go` 及其表驱动测试），
> 本节原「设计草案」表述已过时；mongo.row 在随后的运行期扩展轮次按同一口径补齐。两者共用同一条原则：**结构化/声明式改写 +
> 无法证明安全即拒绝（fail-closed）**，引擎不解释策略条件内部语法，写不进能绕过过滤的入口。

- **对象种类**：
  - `db.row`（db 模块注册）：Pattern 是表名，Filter 是 SQL 谓词；`FilterMode=required`、`AllowListExempt`（allow 只表达命中表按谓词
    裁剪，不切换白名单默认拒绝）、效果只能 allow。
  - `mongo.row`（mongo 模块注册）：Pattern 是「库.集合」，Filter 是 Mongo 过滤文档 JSON；同样 `required + AllowListExempt + allow-only`。
- **db.row 数据面（已实施）**：只在「单表 SELECT」的 WHERE 注入谓词（原 WHERE 整体括起，避免 `OR` 优先级逃逸）；尾部 ORDER BY/LIMIT
  原文回放（保持分页语义）；词法层按方言跳过字符串/引用标识符/注释，多语句/CTE/子查询/JOIN/UNION/GROUP BY/HAVING/UPDATE/DELETE 等
  一律拒绝；仅拿到原 SQL 的预检入口（AI/导入/同步检查）命中行谓词直接拒绝；整表导出/复制/视图作用域命中即整条拒绝（产物不可裁剪）；
  不可解析语句只要库内存在行级策略即拒绝；校验测试 `row_filter_test.go` / `row_filter_wiring_test.go` 锁死接线。
- **mongo.row 数据面（本轮新增）**：
  - 只读查询 `QueryDocuments`（find + withCount）：策略过滤文档与业务条件整体 AND（`$and: [userFilter, P1, P2...]`，用户 `$or` 原样保留）；
    过滤文档必须是非空 JSON 对象且不含 `$where/$function/$accumulator`，非法配置按 fail-closed 拒绝执行（不能当成「无过滤」放行）。
  - 简单聚合 `Aggregate`：命中策略时在管道最前置注入 `$match`；递归检测跨集合/写入/元数据/脚本阶段（`$lookup/$graphLookup/$unionWith/
    $out/$merge/$facet/$collStats/$indexStats/$planCacheStats/$currentOp/$changeStream/$where/$function/$accumulator`），命中即拒绝；
    主集合无策略但实例存在任一行级策略且管道带上述阶段时同样拒绝（嵌套管道不改写）。
  - 命令控制台 `RunCommand`：命中集合只允许可安全合并过滤条件的 `find`（保留首键 find、过滤文档 AND 进 filter 字段），其余命令
    （aggregate/count/update/explain/getMore 等）一律拒绝；`explain` 内层命令按非 find 拒绝。
  - 写入/导出出口：Insert/Update/Delete/批量更新/批量删除（`assertNoRowFilteredWrite`）与导出 `ExportDocuments` 命中行级策略一律拒绝；
    `HasRules` 把 `mongo.row` 视为集合策略，删库/服务端脚本等实例级高危动作为 fail-closed；`$where` 等脚本操作符在有行级策略时一并拒绝。
  - 已知边界（明确不承诺）：集合元数据/统计（索引、`collectionStats` 总数）仍属集合级元数据，不做行级裁剪；`getMore` 续游标在行级
    过滤下被拒（命令控制台只支持一次性 `find`）；聚合的 `$facet` 等复合阶段不做嵌套改写而是直接拒绝。
- **测试与守卫**：db 侧 `sqlexec/row_filter_test.go`（含方言词法边界、非法形态矩阵）与 `row_filter_wiring_test.go`（源码守卫每个执行
  入口必须接改写/拒绝）；mongo 侧 `row_filter_test.go`（解析/合并/阻塞阶段/聚合改写/find 命令改写/写闸门/命令拒绝）+ 源码守卫
  `row_filter_wiring_test.go`（QueryDocuments/Aggregate/RunCommand/五个写入口/ExportDocuments 逐入口断言）+ `collection_acl_test.go`
  （种类注册与 RowFilters/HasRowRules/HasRules）。真机接口 e2e：建 mongo.row 策略后 find/聚合只返回命中行、filter 叠加 AND、
  其它集合不受影响、`$where`/`$lookup`/`$out`/写/批量写/命令 aggregate 全被拒、命令 find 被改写、删策略即恢复。
- **不做（保持克制）**：不把策略条件拼进 SQL/命令字符串、不做多表/跨集合谓词下推、不提供行级写入放行模型、不引入通用表达式引擎；
  其余对象种类（kafka topic 等）出现真实行语义需求时按同一模式补种类 + 数据面改写器 + 源码守卫。

### 16.3 实施记录：行级策略与自定义类型的收口

- **行级策略**：`db.row`（`sqlexec/row_filter.go` + `row_filter_lex.go`）与 `mongo.row`（`mongo/application/row_filter.go`）均已实施并配源码守卫，细节见 16.2。
  命令控制台的行级判定集中在 `rowFilterRunCommand`（`row_filter.go`）：命中策略的目标集合只允许可安全合并谓词的 `find`；目标未命中策略时仍兜底——命令里能用
  `$lookup`/`$unionWith`/服务端脚本从别的集合捞出被过滤的行，故实例内存在行级策略且命令含这些阶段一律拒绝，与 `Aggregate` 入口共用 `assertNoRowFilterUnsafePayload`。
  服务端脚本名单只维护在 `mongodoc.scriptOperators`（经 `mongodoc.IsScriptOperator` 复用），命令分级、集合授权与行级过滤不再各写一份。
  无登录上下文（定时任务、内部调用）的 `RowFilters` 返回空即不施加谓词：行级谓词约束的是「某个账号看到哪些行」，内部任务没有账号可归属；这与 `Decide` 用全员主体参与无人值守裁决不同。后续工作是 kafka topic 等其余对象种类出现真实行语义需求时按同一模式接入（种类注册 + 数据面改写器 + 源码守卫），以及前端大文件冻结清单的持续收缩（已降至 8 个：PatternEditor / RolesGrantPrivilege / DataOperation / setings / chatStore / AlertOverview / MongoDataOp / RedisDataOp）。
- **用户自定义类型（整链删除，未发布版本内）**：被删面为——表 `t_resource_model`（列 `model_key`）与迁移步骤 `v1.13.0-resource-model`（建表 + 播种 `/resource-model` 菜单与 `resource:model:base/save/del`）；`registry.go` 的 `TypeDef.Key` / `typeRuntime.enabled` 双态与 `registerRuntimeType` / `validateRuntimeTypeDefOnly` / `updateRuntimeTypeMeta` / `setRuntimeTypeEnabled` / `unregisterRuntimeType` / `typeKeyOf` / `isTypeListable` / `validateRuntimeTypeBasic`；`identity.go` 的空身份取 `code` 分支；`ResourceModel` 应用服务、仓储与 `/api/resources/models` 五端点；`main.go` 启动期 `LoadRuntimeModels`；前端 `type-model/ResourceModelManage.vue` 与 route/api/types 及 `resource.model.*`、`menu.resourceModelManage`、`menu.resource.model.*` 文案；`runtime_type_test.go`、迁移测试 `TestResourceModelMigration(+WithoutSysTables)`、跨层契约 `resourceModelContract.test.ts`、烟测 `specs/runtime.cjs`（14 项）与 `pnpm smoke:runtime`；`consts_test.go::TestRuntimeTypeRangeReserved`（64–127 区间预留随撞号对象消失而失去判据）。
- **删除后的等价性取证**：`GET /api/resources/types` 仍返回 8 个内置类型（machine/db/redis/mongo/es/container/kafka/milvus）；被删端点带令牌返回「资源不存在」即路由未注册；本地库存量痕迹清零（`t_resource_model` 表、4 条 `t_sys_resource` 行及其角色关联、`migrations` 记账行、64–127 区间无资源行）；浏览器侧栏 49 项菜单不含「资源模型」，直访 `#/resource-model` 落 404 页且无 error toast 与控制台报错；`virtual_type_acceptance_test.go`（新增一类资源的开闭性验收）与 `IsManagedType` 的六个消费点行为不变。
