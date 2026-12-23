package persistence

import (
	"fmt"

	"gorm.io/gorm"
)

// dialectExprs 隔离元数据库各方言在聚合 SQL 里的时间表达式差异。
//
// 普通 CRUD 由 GORM 生成方言无关的 SQL；只有按小时分组、时间差这类函数在三方言里语法
// 互不兼容，才需要按方言生成表达式。业务查询只依赖本接口，新增元数据库方言时补一份实现
// 并在 dialectExprsRegistry 注册即可，不改动 alert_event.go / alert_notify_log.go。
type dialectExprs interface {
	// hourSlot 按小时截断的时间表达式，输出格式为 YYYY-MM-DD HH:00
	hourSlot(column string) string
	// secondsBetween 两时间值之间的秒差（可带小数），归一到浮点类型供 AVG/MAX/排序使用
	secondsBetween(from, to string) string
	// now 当前时间表达式
	now() string
}

type mysqlExprs struct{}

func (mysqlExprs) hourSlot(column string) string {
	return "DATE_FORMAT(" + column + ", '%Y-%m-%d %H:00')"
}

func (mysqlExprs) secondsBetween(from, to string) string {
	return "TIMESTAMPDIFF(SECOND, " + from + ", " + to + ")"
}

func (mysqlExprs) now() string { return "NOW()" }

type postgresExprs struct{}

func (postgresExprs) hourSlot(column string) string {
	return "TO_CHAR(" + column + ", 'YYYY-MM-DD HH24:00')"
}

func (postgresExprs) secondsBetween(from, to string) string {
	return "CAST(EXTRACT(EPOCH FROM (" + to + " - " + from + ")) AS DOUBLE PRECISION)"
}

func (postgresExprs) now() string { return "NOW()" }

type sqliteExprs struct{}

func (sqliteExprs) hourSlot(column string) string {
	// sqlite 驱动写入的 time.Time 带本地时区偏移，strftime 默认会先换算成 UTC 再格式化，
	// 必须加 localtime 修饰符才能得到与 Go 侧 time.Now() 一致的本地小时分桶。
	return "strftime('%Y-%m-%d %H:00', " + column + ", 'localtime')"
}

func (sqliteExprs) secondsBetween(from, to string) string {
	return "((julianday(" + to + ") - julianday(" + from + ")) * 86400.0)"
}

func (sqliteExprs) now() string { return "CURRENT_TIMESTAMP" }

var dialectExprsRegistry = map[string]dialectExprs{
	"mysql":    mysqlExprs{},
	"postgres": postgresExprs{},
	"sqlite":   sqliteExprs{},
}

// exprDialect 取当前连接对应的方言表达式实现；未知方言返回错误而非静默降级到某一方言
// 的语法（那会让查询在新方言上报不明所以的 SQL 错误，或产生错误的时间分桶结果）。
func exprDialect(db *gorm.DB) (dialectExprs, error) {
	if db == nil || db.Config == nil || db.Dialector == nil {
		return nil, fmt.Errorf("metadata database is not initialized")
	}
	name := db.Dialector.Name()
	d, ok := dialectExprsRegistry[name]
	if !ok {
		return nil, fmt.Errorf("unsupported metadata database dialect: %s", name)
	}
	return d, nil
}
