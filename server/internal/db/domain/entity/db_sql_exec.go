package entity

import (
	"mayfly-go/pkg/model"
)

// 数据库sql执行记录
type DbSQLExec struct {
	model.Model

	DbCode string        `json:"dbCode" gorm:"size:32;not null;default:'';index:idx_db_sql_exec_code"`
	Db     string        `json:"db" gorm:"size:150;not null;"`
	Table  string        `json:"table" gorm:"size:150;"`
	Type   DbSQLExecType `json:"type" gorm:"not null;"` // 类型
	// SQL 执行的语句原文。
	//
	// 需要 mediumtext 级别容量：单条语句超过 5000 字符（批量 INSERT、长 DDL）时 varchar(5000) 会让
	// 整条审计记录写不进去，而失败只落一条 error 日志——表现是「SQL 执行了、审计里查不到」。
	// gorm tag 用方言无关的 size:16777216：MySQL 推导为 mediumtext，PG/SQLite 推导为 text。
	// 写入侧另有 truncateForAudit 兜住病态长度（见 sqlexec），这里只解决存不下。
	SQL string `json:"sql" gorm:"column:sql;size:16777216;not null;"` // 执行的sql
	// OldValue 执行前采集的行级旧值（UPDATE=变更列+主键，DELETE=整行），回滚与审计的数据源。
	// 用 mediumtext 而非 varchar：上限 200 行的行级 JSON 轻易超过 varchar(5000)，
	// 超限时记录整体写不进去——连审计都会一起丢，而回滚能力本身也依赖它
	OldValue string `json:"oldValue" gorm:"size:16777216;"`
	// NewValue 执行后采集的行级快照（UPDATE=变更后状态；INSERT=插入的字面量值）。
	// 生成回滚时以它做并发校验与 CAS 条件：SQL 文本推不出真实写入值（表达式、函数、触发器、类型归一），
	// 只有执行后的实际状态能证明「这行至今没被再改过」
	NewValue string          `json:"newValue" gorm:"size:16777216;"`
	Remark   string          `json:"remark" gorm:"size:255;"`
	Status   DbSQLExecStatus `json:"status"`                // 执行状态
	Res      string          `json:"res" gorm:"size:1000;"` // 执行结果

	FlowBizKey string `json:"flowBizKey" gorm:"size:50;index:idx_flow_biz_key;comment:流程关联的业务key"` // 流程业务key
}

// DbSQLExecType SQL 执行类型
type DbSQLExecType int8

const (
	DbSQLExecTypeOther  DbSQLExecType = -1 // 其他类型
	DbSQLExecTypeUpdate DbSQLExecType = 1  // 更新类型
	DbSQLExecTypeDelete DbSQLExecType = 2  // 删除类型
	DbSQLExecTypeInsert DbSQLExecType = 3  // 插入类型
	DbSQLExecTypeQuery  DbSQLExecType = 4  // 查询类型，如select、show等
	DbSQLExecTypeDDL    DbSQLExecType = 5  // DDL
)

// DbSQLExecStatus SQL 执行状态
type DbSQLExecStatus int8

const (
	DbSQLExecStatusWait    DbSQLExecStatus = 1
	DbSQLExecStatusSuccess DbSQLExecStatus = 2
	DbSQLExecStatusNo      DbSQLExecStatus = -1 // 不执行
	DbSQLExecStatusFail    DbSQLExecStatus = -2
)
