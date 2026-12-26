package migrationx

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 本文件收口迁移代码用的跨方言 DDL 查询/变更原语。
//
// 迁移必须同时在 SQLite / MySQL / PostgreSQL 三种元数据库上可执行：
//   - 列存在性不能用 tx.Migrator().HasColumn：glebarez/sqlite 按建表 SQL 子串模糊匹配
//     （id 命中 creator_id、db_id 命中 src_db_id、code 命中 resource_code、type 命中 ciphertext_type），
//     迁移按新旧列存在性分支时会走错路径；MySQL/PostgreSQL 的 HasColumn 走 information_schema 精确比对。
//   - 删列/改列名不能直接用 Migrator().DropColumn / AlterColumn：glebarez/sqlite 会按模型重建整张表，
//     静默丢失该表全部索引，对模型未声明的旧列还会直接 panic 或空操作；
//     MySQL 8.0.3 之前与 MariaDB 不支持 RENAME COLUMN（生产 MySQL 连接也固定 DontSupportRenameColumn）。
//   - 裸 SQL 里的标识符一律交给 clause.Table / clause.Column 或 gormx.QuoteIdent 按方言引用，
//     禁止写死反引号或双引号。

// ColumnExists 精确判断 table.column 是否存在（SQLite / MySQL / PostgreSQL 通用）。
func ColumnExists(tx *gorm.DB, table, column string) bool {
	if tx.Dialector.Name() == "sqlite" {
		var count int64
		if err := tx.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, column).Scan(&count).Error; err != nil {
			return false
		}
		return count > 0
	}
	return tx.Migrator().HasColumn(table, column)
}

// ModelHasColumn 同 ColumnExists，入参为 GORM 模型与字段名（Go 字段名或数据库列名均可）。
func ModelHasColumn(tx *gorm.DB, model any, field string) bool {
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(model); err != nil || stmt.Schema == nil {
		// 模型无法解析时的兜底：MySQL/PostgreSQL 精确；正常调用不会走到这里
		return tx.Migrator().HasColumn(model, field)
	}
	column := field
	if f := stmt.Schema.LookUpField(field); f != nil {
		column = f.DBName
	}
	return ColumnExists(tx, stmt.Schema.Table, column)
}

// DropColumn 幂等删除列（SQLite / MySQL / PostgreSQL 通用）。
//
// 列不存在直接跳过；先删引用该列的非主键索引（SQLite 的 DROP COLUMN 要求列未被任何索引引用，
// MySQL/PostgreSQL 删列虽会连带删除索引，显式先删保证三方行为一致），再用 clause.Table /
// clause.Column 让驱动按方言引用标识符执行 ALTER TABLE ... DROP COLUMN（三方言交集语法）。
func DropColumn(tx *gorm.DB, table, column string) error {
	if !ColumnExists(tx, table, column) {
		return nil
	}
	indexes, err := tx.Migrator().GetIndexes(table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		if pk, ok := index.PrimaryKey(); ok && pk {
			continue
		}
		name := index.Name()
		// SQLite 由表内约束生成的自索引无法 DROP INDEX，也不在可删列范围
		if strings.HasPrefix(strings.ToLower(name), "sqlite_autoindex_") {
			continue
		}
		for _, col := range index.Columns() {
			if strings.EqualFold(col, column) {
				if err := tx.Migrator().DropIndex(table, name); err != nil {
					return err
				}
				break
			}
		}
	}
	return tx.Exec("ALTER TABLE ? DROP COLUMN ?", clause.Table{Name: table}, clause.Column{Name: column}).Error
}

// RenameColumn 跨方言改列名：MySQL 8.0.3 之前与 MariaDB 不支持 RENAME COLUMN（实测报 1064），
// 且生产 MySQL 连接固定 DontSupportRenameColumn=true，因此 MySQL 一律走 CHANGE COLUMN
// 并回填旧列的完整定义（类型/字符集/可空/默认值/自增或更新属性/注释），避免改名丢属性；
// SQLite 与 PostgreSQL 直接 RENAME COLUMN。
func RenameColumn(tx *gorm.DB, table, oldCol, newCol string) error {
	if tx.Dialector.Name() != "mysql" {
		return tx.Exec("ALTER TABLE ? RENAME COLUMN ? TO ?",
			clause.Table{Name: table}, clause.Column{Name: oldCol}, clause.Column{Name: newCol}).Error
	}
	var col struct {
		ColumnType    string  `gorm:"column:column_type"`
		IsNullable    string  `gorm:"column:is_nullable"`
		ColumnDefault *string `gorm:"column:column_default"`
		Extra         string  `gorm:"column:extra"`
		ColumnComment string  `gorm:"column:column_comment"`
		CharacterSet  *string `gorm:"column:character_set_name"`
		Collation     *string `gorm:"column:collation_name"`
	}
	if err := tx.Raw(
		"SELECT COLUMN_TYPE AS column_type, IS_NULLABLE AS is_nullable, COLUMN_DEFAULT AS column_default, "+
			"EXTRA AS extra, COLUMN_COMMENT AS column_comment, CHARACTER_SET_NAME AS character_set_name, "+
			"COLLATION_NAME AS collation_name FROM information_schema.COLUMNS "+
			"WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?",
		table, oldCol,
	).Scan(&col).Error; err != nil {
		return err
	}
	if col.ColumnType == "" {
		return fmt.Errorf("rename column %s.%s: definition not found in information_schema", table, oldCol)
	}
	var def strings.Builder
	def.WriteString(col.ColumnType)
	if col.CharacterSet != nil && *col.CharacterSet != "" {
		def.WriteString(" CHARACTER SET " + *col.CharacterSet)
	}
	if col.Collation != nil && *col.Collation != "" {
		def.WriteString(" COLLATE " + *col.Collation)
	}
	if col.IsNullable == "NO" {
		def.WriteString(" NOT NULL")
	} else {
		def.WriteString(" NULL")
	}
	if col.ColumnDefault != nil {
		def.WriteString(" DEFAULT " + mysqlColumnDefault(*col.ColumnDefault, col.Extra))
	}
	if extra := mysqlColumnExtra(col.Extra); extra != "" {
		def.WriteString(" " + extra)
	}
	if col.ColumnComment != "" {
		def.WriteString(" COMMENT '" + strings.ReplaceAll(col.ColumnComment, "'", "''") + "'")
	}
	return tx.Exec("ALTER TABLE ? CHANGE COLUMN ? ? ?",
		clause.Table{Name: table}, clause.Column{Name: oldCol}, clause.Column{Name: newCol}, clause.Expr{SQL: def.String()}).Error
}

// mysqlColumnDefault 还原 MySQL CHANGE COLUMN 的 DEFAULT 子句：
// CURRENT_TIMESTAMP 与表达式默认（EXTRA 标记 DEFAULT_GENERATED）保持原样，
// 其余（数值与字符串，information_schema 不区分）统一按单引号字面量加引号，避免被当成关键字。
func mysqlColumnDefault(value, extra string) string {
	upper := strings.ToUpper(strings.TrimSpace(value))
	if upper == "CURRENT_TIMESTAMP" || strings.HasPrefix(upper, "CURRENT_TIMESTAMP(") {
		return value
	}
	if strings.Contains(strings.ToUpper(extra), "DEFAULT_GENERATED") {
		return "(" + value + ")"
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// mysqlColumnExtra 剔除 information_schema.EXTRA 中不属于列定义子句的派生标记
// （DEFAULT_GENERATED / VIRTUAL GENERATED / STORED GENERATED），
// 保留 auto_increment、on update CURRENT_TIMESTAMP 等可写属性。
func mysqlColumnExtra(extra string) string {
	fields := strings.Fields(extra)
	kept := fields[:0]
	for i := 0; i < len(fields); i++ {
		switch strings.ToUpper(fields[i]) {
		case "DEFAULT_GENERATED":
			continue
		case "VIRTUAL", "STORED":
			if i+1 < len(fields) && strings.ToUpper(fields[i+1]) == "GENERATED" {
				i++
			}
			continue
		}
		kept = append(kept, fields[i])
	}
	return strings.Join(kept, " ")
}
