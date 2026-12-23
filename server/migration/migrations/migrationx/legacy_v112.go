package migrationx

import (
	"mayfly-go/pkg/model"
	"strings"
	"time"
)

// v1.12 及更早的已发布迁移引用的旧业务实体冻结快照。
//
// v1.13 统一资源模型把资源标识由数字 id 改为 code 后，这些实体的字段已经变化；历史迁移必须
// 保持「迁移 ID、顺序与行为不变」，因此把它们按 v1.12 时的定义逐字冻结在这里，历史迁移只把
// 类型引用换成快照类型。新增冻结结构只允许照抄旧定义，禁止随业务模型演进。
//
// 命名统一带 V112 前缀，避免与 v1_13 专用的 Legacy* 快照（legacy_resource.go）混淆。
// 只重命名包级类型与常量，不改结构体字段名与方法名，保证 gorm 列名与迁移行为不变。

// ---- 来源 internal/db/domain/entity/db.go（v1.12 冻结） ----

type LegacyV112Db struct {
	model.Model

	Code            string                      `json:"code" gorm:"size:32;not null;index:idx_db_code"`
	Name            string                      `json:"name" gorm:"size:255;not null;"`
	GetDatabaseMode LegacyV112DbGetDatabaseMode `json:"getDatabaseMode" gorm:"comment:库名获取方式（-1.实时获取、1.指定库名）"` // 获取数据库方式
	Database        string                      `json:"database" gorm:"size:2000;"`
	Remark          string                      `json:"remark" gorm:"size:255;"`
	InstanceId      uint64                      `json:"instanceId" gorm:"not null;"`
	AuthCertName    string                      `json:"authCertName" gorm:"size:255;"`
}
type LegacyV112DbGetDatabaseMode int8

const (
	LegacyV112DbGetDatabaseModeAuto   LegacyV112DbGetDatabaseMode = -1 // 自动获取（根据凭证获取对应所有库名）
	LegacyV112DbGetDatabaseModeAssign LegacyV112DbGetDatabaseMode = 1  // 指定库名
)

// AllowsDatabase 判断资源是否允许访问指定物理库名。空库名表示资源下全部物理库。
func (d *LegacyV112Db) AllowsDatabase(dbName string) bool {
	if dbName == "" || d.GetDatabaseMode == LegacyV112DbGetDatabaseModeAuto {
		return true
	}
	for _, name := range strings.Fields(d.Database) {
		if name == dbName {
			return true
		}
	}
	return false
}
func (LegacyV112Db LegacyV112Db) TableName() string {
	return "t_db"
}

// ---- 来源 internal/db/domain/entity/mask.go（v1.12 冻结） ----

// MaskRuleStatus 脱敏规则状态
type LegacyV112MaskRuleStatus int8

const (
	LegacyV112MaskRuleStatusEnabled  LegacyV112MaskRuleStatus = 1 // 启用
	LegacyV112MaskRuleStatusDisabled LegacyV112MaskRuleStatus = 0 // 停用
)

// MaskMatchType 脱敏规则匹配类型
type LegacyV112MaskMatchType int8

const (
	LegacyV112MaskMatchTypeRegex  LegacyV112MaskMatchType = 1 // 正则匹配
	LegacyV112MaskMatchTypeExact  LegacyV112MaskMatchType = 2 // 精确匹配
	LegacyV112MaskMatchTypePrefix LegacyV112MaskMatchType = 3 // 前缀匹配
)

// MaskColumnAction 列标签动作
type LegacyV112MaskColumnAction int8

const (
	LegacyV112MaskColumnActionBind   LegacyV112MaskColumnAction = 1 // 绑定规则：对该列执行指定算法
	LegacyV112MaskColumnActionExempt LegacyV112MaskColumnAction = 2 // 豁免：该列不脱敏
)

// DbMaskColumn 脱敏列标签（实例级覆盖与豁免，优先级高于全局规则）
type LegacyV112DbMaskColumn struct {
	model.Model

	InstanceId uint64 `json:"instanceId" gorm:"not null;comment:数据库实例id"`
	DbCode     string `json:"dbCode" gorm:"size:32;not null;default:'';comment:数据库稳定code"`
	DbName     string `json:"dbName" gorm:"size:128;not null;default:'';comment:库名，空为所有库"`
	// MatchTable 标签匹配的表名；不能直接命名为TableName，与gorm.TableName()表名方法冲突
	MatchTable string                     `json:"tableName" gorm:"column:table_name;size:128;not null;default:'';comment:表名，空为所有表"`
	ColumnName string                     `json:"columnName" gorm:"size:128;not null;default:'';comment:列名，空为所有列"`
	Action     LegacyV112MaskColumnAction `json:"action" gorm:"not null;comment:动作:1绑定规则 2豁免"`
	RuleId     uint64                     `json:"ruleId" gorm:"default:0;comment:绑定的规则id"`
	Algorithm  string                     `json:"algorithm" gorm:"size:32;comment:直接指定的算法，优先于规则"`
	Params     string                     `json:"params" gorm:"size:500;comment:算法参数json"`
	Remark     string                     `json:"remark" gorm:"size:255;comment:备注"`
}

func (LegacyV112DbMaskColumn) TableName() string {
	return "t_db_mask_column"
}

// ---- 来源 internal/db/domain/entity/db_data_sync.go（v1.12 冻结） ----

// DataSyncMode 数据同步模式。
//
// 每种模式的语义不同，开启前需确认它的前提与局限（实现见 application/sync）：
//
//   - 完整性前提：能读到哪些源行、需要哪些目标列属性；
//   - 提交点：批次事务、目标写入、水位推进三者何时发生，中途失败后什么能回滞；
//   - 失败行为：目标数据与水位处于什么状态、重启后如何继续。
//
// 新模式不得默默往枚举里加，必须同步补全以上三段、并使前端 tooltip/单测同时覆盖。
type LegacyV112DataSyncMode int8

const (
	// DataSyncModeIncrementalAppend 增量追加：仅 INSERT 新数据（默认，兼容旧行为）。
	// 完整性前提：目标表无主键/唯一约束时行可重复；有约束时冲突行静默丢失（需搭配 DuplicateStrategy=Ignore 避免报错）。
	// 提交点：批次事务内 INSERT 成功即持久；失败批次可回滞。水位在批次提交后单独推进，与事务非同原子。
	// 失败行为：中途崩溃时本批次回滞，水位可能已推至上一批末尾；重启后从水位继续，不重补本批。
	LegacyV112DataSyncModeIncrementalAppend LegacyV112DataSyncMode = 1
	// DataSyncModeIncrementalMerge 增量合并：UPSERT（INSERT + UPDATE，各方言原生语法）。
	// 完整性前提：目标表需有主键或单一非空唯一索引作冲突键，否则退化为直插（同模式 1）。增量字段需能被业务推高，自增 id 不行。
	// 提交点：与模式 1 一致；水位推进与写入同分批次。
	// 失败行为：与模式 1 一致；重启后可能重跑同批，幂等由 UPSERT 保证。
	LegacyV112DataSyncModeIncrementalMerge LegacyV112DataSyncMode = 2
	// DataSyncModeFullRefresh 全量刷新：GenTruncate + 全量 INSERT。
	// 完整性前提：不依赖增量字段，每次读全量源行；但目标表与写入中途失败时旧数据已被清空、不能恢复。
	// 提交点：TRUNCATE 与批次写入不在同一事务——truncate 成功即不可逆；批次逐个提交。
	// 失败行为：中途失败时目标处于部分写入状态，需人工或下次任务重启从头重试（不是原子切换）。
	LegacyV112DataSyncModeFullRefresh LegacyV112DataSyncMode = 3
	// DataSyncModeIncrementalSoftDel 全量对账（源软删除）：源存在删除标记列，写入时排除已标记行，并对目标执行保留集 NOT IN 删除。
	// 完整性前提：主键集必须来自全量扫描（代码已强制 needsFullScan，不叠水位）；目标主键列非空；保留集不超上限。
	// 提交点：批次写入 + 删除对账均在目标执行；删除语句单条完成，不按批拆（拆分会退化为交集保留 → 误删）。
	// 失败行为：源结果为空会清空目标（代码仅对 clickhouse 拒绝）；删除失败时写入已完成，任务整体失败。
	LegacyV112DataSyncModeIncrementalSoftDel LegacyV112DataSyncMode = 4
	// DataSyncModeIncrementalHardDel 全量对账（源缺失删除）：与模式 4 同构，仅少了“源删除标记”这一层。
	// 完整性前提：同模式 4；尤其要求“本轮读到的所有源主键均属于保留集”——即扫描必须全量、不能被水位/分页/参数上限切断。
	// 提交点与失败行为：同模式 4。
	LegacyV112DataSyncModeIncrementalHardDel LegacyV112DataSyncMode = 5
	// DataSyncModeValidation 数据校验：对比源/目标行数 + 排序后前 100 行映射字段原值。
	// 完整性前提：不写目标。配了 TransformRules 时不执行内容比对（仅保留行数），因为源原值与目标写入值天然不等。
	// 提交点：无。失败行为：任一步骤报错即整体失败，不产生目标侧副作用。
	LegacyV112DataSyncModeValidation LegacyV112DataSyncMode = 6
)

// ConflictStrategy 双向同步冲突仲裁策略
type LegacyV112ConflictStrategy int8

const (
	// ConflictStrategySourceWins 源优先（默认）
	LegacyV112ConflictStrategySourceWins LegacyV112ConflictStrategy = 1
	// ConflictStrategyTargetWins 目标优先
	LegacyV112ConflictStrategyTargetWins LegacyV112ConflictStrategy = 2
	// ConflictStrategySkip 冲突跳过
	LegacyV112ConflictStrategySkip LegacyV112ConflictStrategy = 3
)

// NullStrategy 空值处理策略
type LegacyV112NullStrategy int8

const (
	// NullStrategyPass 保持 NULL（默认）
	LegacyV112NullStrategyPass LegacyV112NullStrategy = 0
	// NullStrategyDefault 替换为默认值
	LegacyV112NullStrategyDefault LegacyV112NullStrategy = 1
	// NullStrategySkipRow 跳过该行
	LegacyV112NullStrategySkipRow LegacyV112NullStrategy = 2
)

// SchemaEvolveMode Schema 演化检测模式
type LegacyV112SchemaEvolveMode int8

const (
	// SchemaEvolveOff 不检测
	LegacyV112SchemaEvolveOff LegacyV112SchemaEvolveMode = 0
	// SchemaEvolveWarn 仅告警（日志记录）
	LegacyV112SchemaEvolveWarn LegacyV112SchemaEvolveMode = 1
	// SchemaEvolveAuto 自动适配（跳过缺失列并告警）
	LegacyV112SchemaEvolveAuto LegacyV112SchemaEvolveMode = 2
)

// DataSyncTask 数据同步
type LegacyV112DataSyncTask struct {
	model.Model
	model.ExtraData

	// 基本信息
	TaskName     string                       `json:"taskName" gorm:"not null;size:255;comment:任务名"`                       // 任务名
	TaskCron     string                       `json:"taskCron" gorm:"not null;size:50;comment:任务Cron表达式"`                  // 任务Cron表达式
	Status       LegacyV112DataSyncTaskStatus `json:"status" gorm:"not null;default:1;comment:状态 1启用 -1禁用"`                // 状态 1启用 -1禁用
	TaskKey      string                       `json:"taskKey" gorm:"size:100;comment:任务唯一标识"`                              // 任务唯一标识
	RecentState  int8                         `json:"recentState" gorm:"not null;default:0;comment:最近执行状态 1成功 -1失败"`       // 最近执行状态 1成功 -1失败
	RunningState int8                         `json:"runningState" gorm:"not null;default:2;comment:运行时状态 1运行中、2待运行、3已停止"` // 运行时状态 1运行中、2待运行、3已停止

	// 同步模式
	SyncMode LegacyV112DataSyncMode `json:"syncMode" gorm:"not null;default:1;comment:同步模式 1增量追加 2增量合并 3全量刷新 4增量+软删除 5增量+硬删除 6数据校验"` // 同步模式

	// 源数据库信息
	SrcDbId     int64  `json:"srcDbId" gorm:"not null;comment:源数据库ID"`                                                           // 源数据库ID
	SrcDbCode   string `json:"srcDbCode" gorm:"size:32;not null;default:'';comment:源数据库稳定code"`                                  // 源数据库稳定 code
	SrcDbName   string `json:"srcDbName" gorm:"size:100;comment:源数据库名"`                                                          // 源数据库名
	DataSQL     string `json:"dataSql" gorm:"not null;type:text;comment:数据查询sql"`                                                // 数据源查询sql
	PageSize    int    `json:"pageSize" gorm:"not null;comment:数据同步分页大小"`                                                        // 配置分页sql查询的条数
	UpdField    string `json:"updField" gorm:"not null;size:100;default:'id';comment:更新字段，默认'id'"`                               // 更新字段， 选择由哪个字段为更新字段，查询数据源的时候会带上这个字段，如：where update_time > {最近更新的最大值}
	UpdFieldVal string `json:"updFieldVal" gorm:"size:100;comment:当前更新值"`                                                        // 更新字段当前值
	UpdFieldSrc string `json:"updFieldSrc" gorm:"comment:更新值来源, 如select name as user_name from user;  则updFieldSrc的值为user_name"` // 更新值来源, 如select name as user_name from user;  则updFieldSrc的值为user_name

	// 多字段增量条件（辅助增量字段，与 UpdField 联合构建 AND 条件）
	UpdFieldSecondary string `json:"updFieldSecondary" gorm:"size:200;comment:辅助增量字段"` // 辅助增量字段（如 update_time），与主增量字段联合使用

	// 数据转换与过滤
	TransformRules  string                 `json:"transformRules" gorm:"type:text;comment:字段转换规则json"`               // [{"targetColumn":"col","type":"expr","config":{"expression":"UPPER(src.col)"}}]
	FilterCondition string                 `json:"filterCondition" gorm:"size:500;comment:数据过滤条件"`                   // Go 层过滤条件表达式（如 "status == 1"）
	NullStrategy    LegacyV112NullStrategy `json:"nullStrategy" gorm:"not null;default:0;comment:空值策略 0保持 1默认值 2跳过"` // 空值处理策略
	NullDefault     string                 `json:"nullDefault" gorm:"size:200;comment:空值默认值"`                        // NullStrategy=1 时的默认值

	// 删除同步配置（SyncMode为4/5时使用）
	SoftDeleteField string `json:"softDeleteField" gorm:"size:100;comment:软删除标记源字段"` // 软删除标记源字段名
	SoftDeleteValue string `json:"softDeleteValue" gorm:"size:100;comment:软删除标记值"`   // 软删除标记值（如 "1" 表示已删除）

	// 目标数据库信息
	TargetDbId        int64  `json:"targetDbId" gorm:"not null;comment:目标数据库ID"`                                  // 目标数据库ID
	TargetDbCode      string `json:"targetDbCode" gorm:"size:32;not null;default:'';comment:目标数据库稳定code"`         // 目标数据库稳定 code
	TargetDbName      string `json:"targetDbName" gorm:"size:150;comment:目标数据库名"`                                 // 目标数据库名
	TargetTableName   string `json:"targetTableName" gorm:"size:150;comment:目标数据库表名"`                             // 目标数据库表名
	FieldMap          string `json:"fieldMap" gorm:"type:text;comment:字段映射json"`                                  // 字段映射json
	DuplicateStrategy int    `json:"duplicateStrategy" gorm:"not null;default:-1;comment:唯一键冲突策略 -1：无，1：忽略，2：覆盖"` // 冲突策略 -1：无，1：忽略，2：覆盖

	// Schema 演化感知
	SchemaEvolveMode LegacyV112SchemaEvolveMode `json:"schemaEvolveMode" gorm:"not null;default:0;comment:Schema演化检测 0关 1告警 2自动适配"` // Schema 变更检测模式

	// 双向同步
	BiDirEnabled        bool                       `json:"biDirEnabled" gorm:"not null;default:false;comment:是否启用双向同步"`            // 是否启用双向同步
	ReverseTaskId       uint64                     `json:"reverseTaskId" gorm:"comment:反向同步任务ID"`                                  // 反向同步任务 ID（0 表示未创建）
	ConflictStrategy    LegacyV112ConflictStrategy `json:"conflictStrategy" gorm:"not null;default:1;comment:冲突策略 1源优先 2目标优先 3跳过"` // 冲突仲裁策略
	BiDirTimestampField string                     `json:"biDirTimestampField" gorm:"size:100;comment:双向同步时间戳比较字段"`                // 用于冲突检测的时间戳字段
}

func (d *LegacyV112DataSyncTask) TableName() string {
	return "t_db_data_sync_task"
}

// DataSyncTaskStatus 数据同步任务状态
type LegacyV112DataSyncTaskStatus int8

const (
	LegacyV112DataSyncTaskStatusEnable  LegacyV112DataSyncTaskStatus = 1  // 启用状态
	LegacyV112DataSyncTaskStatusDisable LegacyV112DataSyncTaskStatus = -1 // 禁用状态

	LegacyV112DataSyncTaskStateSuccess int8 = 1  // 执行成功状态
	LegacyV112DataSyncTaskStateRunning int8 = 2  // 执行中状态
	LegacyV112DataSyncTaskStateFail    int8 = -1 // 执行失败状态
	LegacyV112DataSyncTaskStateStop    int8 = 3  // 手动停止状态

	LegacyV112DataSyncTaskRunStateRunning int8 = 1 // 运行中状态
	LegacyV112DataSyncTaskRunStateReady   int8 = 2 // 待运行状态
	LegacyV112DataSyncTaskRunStateStop    int8 = 3 // 手动停止状态
)

// ---- 来源 internal/machine/domain/entity/machine_file.go（v1.12 冻结） ----

type LegacyV112MachineFile struct {
	model.Model

	Name      string `json:"name" gorm:"not null;size:50;comment:机器文件配置（linux一切皆文件，故也可以表示目录）"` // 机器文件配置（linux一切皆文件，故也可以表示目录）
	MachineId uint64 `json:"machineId" gorm:"not null;comment:机器id"`                           // 机器id
	Type      int8   `json:"type" gorm:"not null;comment:1：目录；2：文件"`                           // 1：目录；2：文件
	Path      string `json:"path" gorm:"not null;size:150;comment:路径"`                         // 路径
}

func (LegacyV112MachineFile LegacyV112MachineFile) TableName() string {
	return "t_machine_file"
}

// ---- 来源 internal/machine/domain/entity/machine_script.go（v1.12 冻结） ----

type LegacyV112MachineScript struct {
	model.Model

	Name        string `json:"name" gorm:"not null;size:255;comment:脚本名"`     // 脚本名
	MachineId   uint64 `json:"machineId" gorm:"not null;comment:机器id[0:公共]"`  // 机器id
	Type        int    `json:"type" gorm:"comment:脚本类型[1: 有结果；2：无结果；3：实时交互]"` // 脚本类型[1: 有结果；2：无结果；3：实时交互]
	Category    string `json:"category" gorm:"size:20;comment:分类"`
	Description string `json:"description" gorm:"size:255;comment:脚本描述"` // 脚本描述
	Params      string `json:"params" gorm:"size:1500;comment:脚本入参"`     // 参数列表json
	Script      string `json:"script" gorm:"type:text;comment:脚本内容"`     // 脚本内容
}

func (LegacyV112MachineScript LegacyV112MachineScript) TableName() string {
	return "t_machine_script"
}

// ---- 来源 internal/label/domain/entity/label_binding.go（v1.12 冻结） ----

// LabelBinding 标签绑定关系表
// 通过 label_id 关联 t_label，绑定到各类目标实体（资源、告警规则等）。
type LegacyV112LabelBinding struct {
	model.Model

	LabelId    uint64 `json:"labelId" gorm:"not null;index:idx_lb_label;uniqueIndex:idx_lb_unique;comment:标签 ID"`
	TargetType string `json:"targetType" gorm:"size:50;not null;uniqueIndex:idx_lb_unique;comment:目标类型"`
	TargetId   uint64 `json:"targetId" gorm:"not null;index:idx_lb_target;uniqueIndex:idx_lb_unique;comment:目标 ID"`
}

func (l *LegacyV112LabelBinding) TableName() string {
	return "t_label_binding"
}

// ---- 来源 internal/db/domain/entity/db_metric_sample.go（v1.12 冻结） ----

// DbMetricSample 实例指标采样点。
//
// 为什么落表而不是每次现算：趋势（「连接数是什么时候涨上来的」）必须靠历史点，
// 现算只能给当下值；而告警评估器的现算结果也不该被图表复用——评估是按规则需求采的，
// 采样频率与保留期都与图表不同，混用会让两边互相绑架。
type LegacyV112DbMetricSample struct {
	model.Model

	InstanceId uint64    `json:"instanceId" gorm:"not null;index:idx_db_metric_sample,priority:1;comment:实例id"`
	Metric     string    `json:"metric" gorm:"size:48;not null;index:idx_db_metric_sample,priority:2;comment:指标名"`
	Value      float64   `json:"value" gorm:"not null;comment:采样值"`
	SampleTime time.Time `json:"sampleTime" gorm:"not null;index:idx_db_metric_sample,priority:3;comment:采样时间"`
}

func (LegacyV112DbMetricSample) TableName() string {
	return "t_db_metric_sample"
}

// ---- 来源 internal/db/domain/entity/db_ai_term.go（v1.12 冻结） ----

// DbAiTerm 文生 SQL 的业务词典条目（语义层最小形态）。
//
// 为什么需要它：确定性召回只有两条词面通道（表名、表注释），而大量存量库的表注释为空，
// 「活跃实例」「坏账率」这类业务口径在 schema 里根本不存在，模型只能凭表名猜——真机实测
// 就会挑错同义表。业界同类产品（语义模型 / MDL）都是把这类知识**显式登记**而不是让模型猜，
// 本实体就是那份登记。
//
// 为什么独立成表而不是塞进 Db 的 Extra：词典是按库/按术语增删改的集合，条数无上界，
// Extra 是 varchar(2000) 且随库列表整体回显；与「表名清单独立成表而非进 Extra」同判据。
//
// Schema 为空串表示该资源（库连接）下的所有库共用，便于全库型资源一次登记。
type LegacyV112DbAiTerm struct {
	model.Model

	DbId uint64 `json:"dbId" gorm:"not null;index:idx_db_ai_term_db;comment:数据库资源id"`
	// 列名用 schema_name：schema 在部分方言里是关键字，直接当列名会建表失败
	Schema  string   `json:"schema" gorm:"column:schema_name;size:150;comment:库名，空=该资源下所有库共用"`
	Term    string   `json:"term" gorm:"size:150;not null;comment:业务术语/指标名"`
	Tables  []string `json:"tables" gorm:"column:table_names;type:json;serializer:json;comment:该术语对应的表名"`
	Details string   `json:"details" gorm:"size:1000;comment:口径说明（取值含义、计算规则、默认过滤条件）"`
}

func (LegacyV112DbAiTerm LegacyV112DbAiTerm) TableName() string {
	return "t_db_ai_term"
}

// ---- 来源 internal/machine/domain/entity/machine_exec_task.go（v1.12 冻结） ----

// MachineExecTask 一次性命令执行任务，持久化运行态并支持跨实例停止与重试。
type LegacyV112MachineExecTask struct {
	model.Model

	MachineId      uint64     `json:"machineId" form:"machineId" gorm:"not null;index:idx_machine_exec_task_machine;comment:机器id"`
	AuthCertName   string     `json:"authCertName" form:"authCertName" gorm:"not null;size:64;comment:授权凭证名"`
	Name           string     `json:"name" form:"name" gorm:"not null;size:100;comment:任务名称"`
	Cmd            string     `json:"cmd" form:"cmd" gorm:"type:text;not null;comment:执行命令"`
	Status         int8       `json:"status" gorm:"not null;default:1;comment:1等待 2运行 3成功 -1失败 0取消"`
	TimeoutSeconds int        `json:"timeoutSeconds" gorm:"not null;comment:单次超时秒数"`
	RetryTimes     int8       `json:"retryTimes" gorm:"not null;default:0;comment:失败重试次数"`
	Attempt        int8       `json:"attempt" gorm:"not null;default:0;comment:已尝试次数"`
	RunId          string     `json:"runId" gorm:"size:64;comment:本次运行归属id"`
	Result         string     `json:"result" gorm:"type:text;comment:执行结果"`
	Error          string     `json:"error" gorm:"size:2000;comment:错误信息"`
	StartTime      *time.Time `json:"startTime" gorm:"comment:开始时间"`
	EndTime        *time.Time `json:"endTime" gorm:"comment:结束时间"`
}

func (LegacyV112MachineExecTask) TableName() string {
	return "t_machine_exec_task"
}

// ---- 来源 internal/machine/domain/entity/machine_metric.go（v1.12 冻结） ----

// MachineMetric 机器指标历史采样点。
//
// 时序语义：追加写 + 定期物理清理，不做软删除（用 CreateModelNLD，LogicDelete=false）。
// 字段口径与 mcm.Stats 及告警评估器 MachineEvaluator 对齐：
//   - CpuUsage = 100 - CPU.Idle
//   - MemUsage = (Total-Available)/Total*100
//   - DiskUsage = 根分区使用率，无根分区则取最满分区
//   - NetRx/NetTx 存累计字节，速率由查询侧相邻点差分得到（采集端不存 rate）
//   - Status 1 在线、0 离线；采集失败也落一个离线点，保证趋势不断线
type LegacyV112MachineMetric struct {
	model.CreateModelNLD

	MachineId   uint64    `json:"machineId" gorm:"not null;index:idx_machine_collect,priority:1;comment:机器id"`
	CollectTime time.Time `json:"collectTime" gorm:"not null;index:idx_machine_collect,priority:2;comment:采集时间"`
	CpuUsage    float64   `json:"cpuUsage" gorm:"comment:CPU使用率%"`
	MemUsage    float64   `json:"memUsage" gorm:"comment:内存使用率%"`
	DiskUsage   float64   `json:"diskUsage" gorm:"comment:磁盘使用率%"`
	Load1       float64   `json:"load1" gorm:"comment:1分钟负载"`
	Load5       float64   `json:"load5" gorm:"comment:5分钟负载"`
	Load10      float64   `json:"load10" gorm:"comment:10分钟负载"`
	NetRx       uint64    `json:"netRx" gorm:"comment:网络累计接收字节"`
	NetTx       uint64    `json:"netTx" gorm:"comment:网络累计发送字节"`
	Status      int8      `json:"status" gorm:"not null;comment:1在线 0离线"`
}

func (m *LegacyV112MachineMetric) TableName() string {
	return "t_machine_metric"
}

// ---- 来源 internal/db/domain/entity/schema_baseline.go（v1.12 冻结） ----

// DbSchemaBaseline 表结构基线（一张表一行）。
//
// 拆到表粒度而不是整库一行 JSON 的理由：
//   - 结构快照序列化后轻松上百 KB，塞进一个 varchar 列会在 mysql 上撞行长度上限，
//     截断存储又会让「漂移明细」悄悄失真；
//   - 表粒度天然给出「哪张表变了」这一最有用的信息，也无需再设计一份明细格式。
//
// 基线指纹（Fingerprint）代表「用户确认过的结构」，只有显式刷新基线才会变；
// Drifted/DriftDetail 是最近一次比对的结果，由定时任务写入，两者生命周期不同，不能合并
type LegacyV112DbSchemaBaseline struct {
	model.Model

	DbId uint64 `json:"dbId" gorm:"not null;uniqueIndex:idx_schema_baseline_scope,priority:1;index:idx_schema_baseline_db"`
	// InstanceId 冗余存一份所属实例 id：告警按实例评估，否则每评一次都要关联查一遍 t_db
	InstanceId uint64 `json:"instanceId" gorm:"not null;index:idx_schema_baseline_inst"`
	// Db 库名（pg 系可能是 `库/schema` 形态，与结构对比的库标识同源）
	Db string `json:"db" gorm:"size:150;not null;uniqueIndex:idx_schema_baseline_scope,priority:2"`
	// Table 表名，一律以小写存：比对按表名不区分大小写进行
	Table string `json:"table" gorm:"size:150;not null;uniqueIndex:idx_schema_baseline_scope,priority:3"`
	// ScopeAll 为 true 表示基线覆盖整库，需要检测新增表；false 表示只覆盖行内记录的显式表集合。
	ScopeAll bool `json:"scopeAll" gorm:"not null;default:true"`

	// Fingerprint 基线结构指纹；空串表示这张表是漂移时才被记下的（基线里没有它）
	Fingerprint string `json:"fingerprint" gorm:"size:64;"`
	// ColumnCount/PrimaryKeys/IndexCount 指纹之外的人类可读摘要，
	// 让告警能说「列数 8→9」而不只是「结构变了」
	ColumnCount int    `json:"columnCount" gorm:"not null;"`
	PrimaryKeys string `json:"primaryKeys" gorm:"size:500;"`
	IndexCount  int    `json:"indexCount" gorm:"not null;"`

	// Drifted 最近一次比对是否发现漂移
	Drifted bool `json:"drifted" gorm:"not null;index:idx_schema_baseline_drift"`
	// DriftDetail 漂移摘要（如「列数 8→9；主键 id→id,tenant_id」）
	DriftDetail string `json:"driftDetail" gorm:"size:1000;"`
	// CheckedAt 最近一次比对时间；从未比对过时为 nil（不能拿零值当「1970 年检查过」）
	CheckedAt *time.Time `json:"checkedAt"`
}

func (d *LegacyV112DbSchemaBaseline) TableName() string {
	return "t_db_schema_baseline"
}

// ---- 来源 internal/db/domain/entity/db_transfer.go（v1.12 冻结） ----

type LegacyV112DbTransferTask struct {
	model.Model
	model.ExtraData

	TaskName         string                        `json:"taskName" gorm:"size:255;not null;"`      // 任务名称
	TaskKey          string                        `json:"taskKey" gorm:"size:100;not null;"`       // 定时任务唯一uuid key
	CronEnabled      LegacyV112TransferCronEnabled `json:"cronEnabled" gorm:"default:-1;not null;"` // 是否定时  1是 -1否
	Cron             string                        `json:"cron" gorm:"size:32;"`                    // 定时任务cron表达式
	Mode             LegacyV112TransferMode        `json:"mode"`                                    // 数据迁移方式，1、迁移到数据库  2、迁移到文件
	TargetFileDbType string                        `json:"targetFileDbType" gorm:"size:32;"`        // 目标文件数据库类型
	FileSaveDays     int                           `json:"fileSaveDays"`                            // 文件保存天数
	Status           LegacyV112TransferTaskStatus  `json:"status"`                                  // 启用状态 1启用 -1禁用
	RunningState     LegacyV112TransferRunState    `json:"runningState"`                            // 运行状态
	LogId            uint64                        `json:"logId"`

	CheckedKeys string `json:"checkedKeys" gorm:"type:text;"` // 选中需要迁移的表
	DeleteTable int8   `json:"deleteTable"`                   // 创建表前是否删除表
	NameCase    int8   `json:"nameCase"`                      // 表名、字段大小写转换  1无  2大写  3小写
	Strategy    int8   `json:"strategy"`                      // 迁移策略  1全量  2增量
	Concurrency int    `json:"concurrency" gorm:"default:4;"` // 迁移并行度（数据导入工作池大小），0=默认4，范围1~16

	SrcDbId   int64  `json:"srcDbId" gorm:"not null;"`                      // 源库id
	SrcDbCode string `json:"srcDbCode" gorm:"size:32;not null;default:'';"` // 源库稳定 code
	SrcDbName string `json:"srcDbName" gorm:"size:255;not null;"`           // 源库名

	TargetDbId   int    `json:"targetDbId" gorm:"not null;"`                      // 目标库id
	TargetDbCode string `json:"targetDbCode" gorm:"size:32;not null;default:'';"` // 目标库稳定 code
	TargetDbName string `json:"targetDbName" gorm:"size:255;not null;"`           // 目标库名
	TargetDbType string `json:"targetDbType" gorm:"size:32;not null;"`            // 目标库类型
}

func (d *LegacyV112DbTransferTask) TableName() string {
	return "t_db_transfer_task"
}

const (
	LegacyV112DbTransferTaskStatusEnable  LegacyV112TransferTaskStatus = 1  // 启用状态
	LegacyV112DbTransferTaskStatusDisable LegacyV112TransferTaskStatus = -1 // 禁用状态

	LegacyV112DbTransferTaskCronEnabled  LegacyV112TransferCronEnabled = 1  // 是否定时  1是
	LegacyV112DbTransferTaskCronDisabled LegacyV112TransferCronEnabled = -1 // 是否定时  -1否

	LegacyV112DbTransferTaskModeDb   LegacyV112TransferMode = 1 // 数据迁移方式，1、迁移到数据库
	LegacyV112DbTransferTaskModeFile LegacyV112TransferMode = 2 // 数据迁移方式，2、迁移到文件

	LegacyV112DbTransferTaskRunStateNotRun  LegacyV112TransferRunState = 0  // 从未执行过（实体字段零值，不能当成执行成功）
	LegacyV112DbTransferTaskRunStateSuccess LegacyV112TransferRunState = 2  // 执行成功
	LegacyV112DbTransferTaskRunStateRunning LegacyV112TransferRunState = 1  // 运行中状态
	LegacyV112DbTransferTaskRunStateFail    LegacyV112TransferRunState = -1 // 执行失败
	LegacyV112DbTransferTaskRunStateStop    LegacyV112TransferRunState = -2 // 手动终止

	// 建表前是否删除表（DeleteTable）：1是（生成 DROP，默认） 2否（保留已有表）
	LegacyV112DbTransferTaskDeleteTableYes int8 = 1
	LegacyV112DbTransferTaskDeleteTableNo  int8 = 2

	// 表名/字段名大小写转换（NameCase）：1无 2大写 3小写
	LegacyV112DbTransferTaskNameCaseNone  int8 = 1
	LegacyV112DbTransferTaskNameCaseUpper int8 = 2
	LegacyV112DbTransferTaskNameCaseLower int8 = 3
)

// TransferTaskStatus 迁移任务启用状态
type LegacyV112TransferTaskStatus int8

// TransferCronEnabled 迁移任务定时开关
type LegacyV112TransferCronEnabled int8

// TransferMode 迁移模式
type LegacyV112TransferMode int8

// TransferRunState 迁移任务运行状态
type LegacyV112TransferRunState int8

// ---- 来源 internal/machine/domain/entity/machine_term_op.go（v1.12 冻结） ----

type LegacyV112MachineTermOp struct {
	model.DeletedModel

	MachineId uint64 `json:"machineId" gorm:"not null;comment:机器id"`    // 机器id
	Username  string `json:"username" gorm:"size:60;comment:登录用户名"`     // 登录用户名
	FileKey   string `json:"fileKey" gorm:"size:36;comment:文件"`         // 文件key
	ExecCmds  string `json:"execCmds" gorm:"type:text;comment:执行的命令记录"` // 执行的命令

	CreateTime *time.Time `json:"createTime" gorm:"not null;comment:创建时间"` // 创建时间
	CreatorId  uint64     `json:"creatorId" gorm:"comment:创建人ID"`
	Creator    string     `json:"creator" gorm:"size:50;comment:创建人"` // 创建人
	EndTime    *time.Time `json:"endTime" gorm:"comment:结束时间"`        // 结束时间
}

func (LegacyV112MachineTermOp LegacyV112MachineTermOp) TableName() string {
	return "t_machine_term_op"
}

// ---- 来源 internal/alert/domain/entity/alert_event.go（v1.12 冻结） ----

// AlertEvent 告警事件
type LegacyV112AlertEvent struct {
	model.Model
	model.ExtraData // 扩展字段：告警详情快照、上下文信息等

	RuleId       uint64                  `json:"ruleId" gorm:"not null;index:idx_alert_event_rule;comment:规则ID"`
	RuleName     string                  `json:"ruleName" gorm:"size:100;comment:规则名称"`
	Priority     LegacyV112AlertPriority `json:"priority" gorm:"not null;comment:优先级"`
	ResourceType int8                    `json:"resourceType" gorm:"not null;comment:资源类型"`
	ResourceId   uint64                  `json:"resourceId" gorm:"not null;index:idx_alert_event_resource;comment:资源ID"`
	ResourceName string                  `json:"resourceName" gorm:"size:100;comment:资源名称"`

	Status       LegacyV112AlertEventStatus `json:"status" gorm:"not null;default:1;index:idx_alert_event_status;comment:告警状态"`
	Metric       string                     `json:"metric" gorm:"size:50;comment:触发指标"`
	CurrentValue float64                    `json:"currentValue" gorm:"comment:当前值"`
	Threshold    string                     `json:"threshold" gorm:"size:200;comment:阈值描述"`

	FirstTriggerTime time.Time  `json:"firstTriggerTime" gorm:"not null;comment:首次触发时间"`
	LastTriggerTime  time.Time  `json:"lastTriggerTime" gorm:"not null;index:idx_alert_event_last;comment:最近触发时间"`
	RecoverTime      *time.Time `json:"recoverTime" gorm:"comment:恢复时间"`
	AckUserId        int64      `json:"ackUserId" gorm:"comment:确认人"`
	AckTime          *time.Time `json:"ackTime" gorm:"comment:确认时间"`

	TriggerCount   int        `json:"triggerCount" gorm:"default:0;comment:累计触发次数"`
	NotifyCount    int        `json:"notifyCount" gorm:"default:0;comment:已通知次数"`
	LastNotifyTime *time.Time `json:"lastNotifyTime" gorm:"comment:最近通知时间"`
	EscalationLvl  int        `json:"escalationLevel" gorm:"default:0;comment:已升级到的级别索引"`
	Labels         string     `json:"labels" gorm:"type:json;comment:标签(用于分组/路由)"`
}

func (a *LegacyV112AlertEvent) TableName() string {
	return "t_alert_event"
}

// AlertEventStatus 告警事件状态
type LegacyV112AlertEventStatus int8

const (
	LegacyV112AlertEventStatusFiring       LegacyV112AlertEventStatus = 1 // 告警中
	LegacyV112AlertEventStatusAcknowledged LegacyV112AlertEventStatus = 2 // 已确认
	LegacyV112AlertEventStatusRecovered    LegacyV112AlertEventStatus = 3 // 已恢复
	LegacyV112AlertEventStatusClosed       LegacyV112AlertEventStatus = 4 // 已关闭
)

// ---- 来源 internal/db/domain/entity/db_sql_exec.go（v1.12 冻结） ----

// 数据库sql执行记录
type LegacyV112DbSQLExec struct {
	model.Model

	DbId  uint64                  `json:"dbId" gorm:"not null;"`
	Db    string                  `json:"db" gorm:"size:150;not null;"`
	Table string                  `json:"table" gorm:"size:150;"`
	Type  LegacyV112DbSQLExecType `json:"type" gorm:"not null;"` // 类型
	// SQL 执行的语句原文。
	//
	// 必须是 mediumtext：单条语句超过 5000 字符（批量 INSERT、长 DDL）时 varchar(5000) 会让
	// 整条审计记录写不进去，而失败只落一条 error 日志——表现是「SQL 执行了、审计里查不到」。
	// 写入侧另有 truncateForAudit 兜住病态长度（见 sqlexec），这里只解决存不下。
	SQL string `json:"sql" gorm:"column:sql;size:16777216;not null;"` // 执行的sql
	// OldValue 执行前采集的行级旧值（UPDATE=变更列+主键，DELETE=整行），回滚与审计的数据源。
	// 用 mediumtext 而非 varchar：上限 200 行的行级 JSON 轻易超过 varchar(5000)，
	// 超限时记录整体写不进去——连审计都会一起丢，而回滚能力本身也依赖它
	OldValue string `json:"oldValue" gorm:"size:16777216;"`
	// NewValue 执行后采集的行级快照（UPDATE=变更后状态；INSERT=插入的字面量值）。
	// 生成回滚时以它做并发校验与 CAS 条件：SQL 文本推不出真实写入值（表达式、函数、触发器、类型归一），
	// 只有执行后的实际状态能证明「这行至今没被再改过」
	NewValue string                    `json:"newValue" gorm:"size:16777216;"`
	Remark   string                    `json:"remark" gorm:"size:255;"`
	Status   LegacyV112DbSQLExecStatus `json:"status"`                // 执行状态
	Res      string                    `json:"res" gorm:"size:1000;"` // 执行结果

	FlowBizKey string `json:"flowBizKey" gorm:"size:50;index:idx_flow_biz_key;comment:流程关联的业务key"` // 流程业务key
}

// DbSQLExecType SQL 执行类型
type LegacyV112DbSQLExecType int8

const (
	LegacyV112DbSQLExecTypeOther  LegacyV112DbSQLExecType = -1 // 其他类型
	LegacyV112DbSQLExecTypeUpdate LegacyV112DbSQLExecType = 1  // 更新类型
	LegacyV112DbSQLExecTypeDelete LegacyV112DbSQLExecType = 2  // 删除类型
	LegacyV112DbSQLExecTypeInsert LegacyV112DbSQLExecType = 3  // 插入类型
	LegacyV112DbSQLExecTypeQuery  LegacyV112DbSQLExecType = 4  // 查询类型，如select、show等
	LegacyV112DbSQLExecTypeDDL    LegacyV112DbSQLExecType = 5  // DDL
)

// DbSQLExecStatus SQL 执行状态
type LegacyV112DbSQLExecStatus int8

const (
	LegacyV112DbSQLExecStatusWait    LegacyV112DbSQLExecStatus = 1
	LegacyV112DbSQLExecStatusSuccess LegacyV112DbSQLExecStatus = 2
	LegacyV112DbSQLExecStatusNo      LegacyV112DbSQLExecStatus = -1 // 不执行
	LegacyV112DbSQLExecStatusFail    LegacyV112DbSQLExecStatus = -2
)

func (LegacyV112DbSQLExec LegacyV112DbSQLExec) TableName() string {
	return "t_db_sql_exec"
}

// ---- 来源 internal/db/domain/entity/db_sql.go（v1.12 冻结） ----

// DbSQL 用户保存的数据库sql
type LegacyV112DbSQL struct {
	model.Model

	DbId uint64 `json:"dbId" gorm:"not null;"`
	Db   string `json:"db" gorm:"size:100;not null;"`
	Type int    `json:"type" gorm:"not null;"` // 类型
	SQL  string `json:"sql" gorm:"column:sql;size:16777217;comment:sql语句"`
	Name string `json:"name" gorm:"size:255;not null;comment:sql模板名"`
}

func (LegacyV112DbSQL LegacyV112DbSQL) TableName() string {
	return "t_db_sql"
}

// ---- 来源 internal/machine/domain/entity/machine_probe.go（v1.12 冻结） ----

// MachineProbe 机器关联的服务探测配置。探测由平台网络直接执行，目标必须解析到所关联机器。
type LegacyV112MachineProbe struct {
	model.Model

	MachineId       uint64     `json:"machineId" form:"machineId" gorm:"not null;index:idx_machine_probe_machine;comment:机器id"`
	Name            string     `json:"name" form:"name" gorm:"not null;size:100;comment:名称"`
	Type            int8       `json:"type" form:"type" gorm:"not null;comment:1TCP 2HTTP 3TLS"`
	Target          string     `json:"target" form:"target" gorm:"not null;size:500;comment:目标地址"`
	Port            int        `json:"port" form:"port" gorm:"comment:端口"`
	IntervalSeconds int        `json:"intervalSeconds" form:"intervalSeconds" gorm:"not null;comment:探测间隔秒数"`
	TimeoutSeconds  int        `json:"timeoutSeconds" form:"timeoutSeconds" gorm:"not null;comment:单次超时秒数"`
	Enabled         int8       `json:"enabled" form:"enabled" gorm:"not null;comment:1启用 -1禁用"`
	Status          int8       `json:"status" gorm:"not null;default:-1;comment:1正常 0异常 -1未知"`
	LastLatencyMs   int64      `json:"lastLatencyMs" gorm:"comment:最近延迟毫秒"`
	LastError       string     `json:"lastError" gorm:"size:1000;comment:最近错误"`
	LastCheckTime   *time.Time `json:"lastCheckTime" gorm:"comment:最近探测时间"`
	NextCheckTime   *time.Time `json:"nextCheckTime" gorm:"index:idx_machine_probe_due;comment:下次探测时间"`
	NotifyTmplCode  string     `json:"notifyTmplCode" gorm:"size:64;comment:状态变化通知模板code"`
}

func (LegacyV112MachineProbe) TableName() string {
	return "t_machine_probe"
}

// MachineProbeCheck 探测历史采样，追加写并定期物理清理。
type LegacyV112MachineProbeCheck struct {
	model.CreateModelNLD

	ProbeId   uint64    `json:"probeId" gorm:"not null;index:idx_machine_probe_check,priority:1;comment:探测id"`
	Success   bool      `json:"success" gorm:"not null;comment:是否成功"`
	LatencyMs int64     `json:"latencyMs" gorm:"comment:延迟毫秒"`
	Error     string    `json:"error" gorm:"size:1000;comment:错误"`
	CheckTime time.Time `json:"checkTime" gorm:"not null;index:idx_machine_probe_check,priority:2;comment:探测时间"`

	NotifyStatus   int8   `json:"notifyStatus" gorm:"not null;default:0;comment:1待通知 2已通知 -1失败"`
	NotifyTimes    int    `json:"notifyTimes" gorm:"not null;default:0;comment:通知尝试次数"`
	NotifyTmplCode string `json:"notifyTmplCode" gorm:"size:64;comment:通知模板code"`
	NotifyParams   string `json:"notifyParams" gorm:"type:text;comment:通知参数JSON"`
	NotifyError    string `json:"notifyError" gorm:"size:1000;comment:最近通知错误"`
}

func (LegacyV112MachineProbeCheck) TableName() string {
	return "t_machine_probe_check"
}

// ---- 来源 internal/alert/domain/entity/alert_rule.go（v1.12 冻结） ----

// AlertPriority 告警优先级
type LegacyV112AlertPriority int8

const (
	LegacyV112AlertPriorityCritical LegacyV112AlertPriority = 0 // P0 紧急
	LegacyV112AlertPriorityHigh     LegacyV112AlertPriority = 1 // P1 重要
	LegacyV112AlertPriorityMedium   LegacyV112AlertPriority = 2 // P2 一般
	LegacyV112AlertPriorityLow      LegacyV112AlertPriority = 3 // P3 提示
)
