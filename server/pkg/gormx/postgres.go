package gormx

import (
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// NewPostgresDialector 构造元数据库使用的 GORM PostgreSQL 方言。
//
// 类型推导完全交给 GORM 原生 postgres 方言：实体与迁移只写方言无关的 Go 类型或 size tag，
// 不在这里按 MySQL 类型名做二次翻译。本函数只补充一项 pgx 连接默认值：
// default_query_exec_mode=describe_exec（用户已在 DSN 显式配置时尊重原值）。
//
// 原因：pgx 默认缓存语句的服务端执行计划，迁移里 AutoMigrate 等 DDL 改变表结构后，
// 同一连接上的下一条缓存语句会报 "cached plan must not change result type"（迁移链重跑
// 与启动后立刻查询都会命中）。describe_exec 每次执行前重新描述语句，既保留参数化扩展协议，
// 又规避该错误。
func NewPostgresDialector(dsn string) gorm.Dialector {
	return postgres.Open(withDefaultQueryExecMode(dsn))
}

func withDefaultQueryExecMode(dsn string) string {
	if strings.Contains(dsn, "default_query_exec_mode=") {
		return dsn
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		if strings.Contains(dsn, "?") {
			return dsn + "&default_query_exec_mode=describe_exec"
		}
		return dsn + "?default_query_exec_mode=describe_exec"
	}
	return dsn + " default_query_exec_mode=describe_exec"
}
