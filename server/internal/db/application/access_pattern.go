package application

// db 对象种类（db.table / db.row / db.column）的结构化模式结构体与 codec。
//
// 存储层/API 只搬运 entity.PatternFields（JSON），这里把它解码为各自的结构体，
// 再按数据面同一套归一化函数（NormalizeTableName / NormalizeColumnName）编译为
// 判定用规范串——保证「配置页报的模式」与「数据面判定的名字」是同一个形态。

import (
	"strings"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/sqlexec"
)

// dbTablePattern 表级（db.table / db.row）的结构化对象名模式。
type dbTablePattern struct {
	Table string
}

type dbTablePatternCodec struct{}

func (dbTablePatternCodec) Decode(fields accessentity.PatternFields) (accessentity.PatternValue, error) {
	cleaned, err := accessentity.DecodePatternFields(fields, "table")
	if err != nil {
		return nil, err
	}
	table := strings.TrimSpace(cleaned["table"])
	if table == "" {
		return nil, accessentity.PatternFieldRequiredError("table")
	}
	return dbTablePattern{Table: table}, nil
}

func (dbTablePatternCodec) Encode(value accessentity.PatternValue) accessentity.PatternFields {
	pattern, ok := value.(dbTablePattern)
	if !ok || pattern.Table == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"table": pattern.Table}
}

func (dbTablePatternCodec) Compile(_ *accessentity.ObjectKind, value accessentity.PatternValue) accessentity.CompiledPattern {
	pattern, _ := value.(dbTablePattern)
	table := strings.TrimSpace(pattern.Table)
	return accessentity.CompiledPattern{
		Display:    table,
		Normalized: sqlexec.NormalizeTableName(table),
		Tail:       sqlexec.NormalizeTableName(table),
	}
}

func (dbTablePatternCodec) Legacy(raw string) accessentity.PatternFields {
	table := strings.TrimSpace(raw)
	if table == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"table": table}
}

// dbColumnPattern 列级（db.column）的结构化对象名模式：表 + 列。
//
// 表字段可为空表示「不限定表的全局列规则」（历史裸列名的语义保留），列字段必填；
// 两个字段都允许通配值（* / t_*）。
type dbColumnPattern struct {
	Table  string
	Column string
}

type dbColumnPatternCodec struct{}

func (dbColumnPatternCodec) Decode(fields accessentity.PatternFields) (accessentity.PatternValue, error) {
	cleaned, err := accessentity.DecodePatternFields(fields, "table", "column")
	if err != nil {
		return nil, err
	}
	table := strings.TrimSpace(cleaned["table"])
	column := strings.TrimSpace(cleaned["column"])
	if column == "" {
		return nil, accessentity.PatternFieldRequiredError("column")
	}
	return dbColumnPattern{Table: table, Column: column}, nil
}

func (dbColumnPatternCodec) Encode(value accessentity.PatternValue) accessentity.PatternFields {
	pattern, ok := value.(dbColumnPattern)
	if !ok {
		return accessentity.PatternFields{}
	}
	fields := accessentity.PatternFields{}
	if pattern.Table != "" {
		fields["table"] = pattern.Table
	}
	if pattern.Column != "" {
		fields["column"] = pattern.Column
	}
	return fields
}

func (dbColumnPatternCodec) Compile(_ *accessentity.ObjectKind, value accessentity.PatternValue) accessentity.CompiledPattern {
	pattern, _ := value.(dbColumnPattern)
	table := strings.TrimSpace(pattern.Table)
	column := strings.TrimSpace(pattern.Column)
	display := column
	if table != "" {
		display = table + "." + column
	}
	tableNorm := sqlexec.NormalizeTableName(table)
	columnNorm := sqlexec.NormalizeColumnName(column)
	normalized := columnNorm
	if tableNorm != "" {
		normalized = tableNorm + "." + columnNorm
	}
	return accessentity.CompiledPattern{
		Display:    display,
		Normalized: normalized,
		Qualifier:  tableNorm,
		Tail:       columnNorm,
	}
}

func (dbColumnPatternCodec) Legacy(raw string) accessentity.PatternFields {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return accessentity.PatternFields{}
	}
	idx := strings.LastIndex(raw, ".")
	if idx < 0 {
		return accessentity.PatternFields{"column": raw}
	}
	table := strings.TrimSpace(raw[:idx])
	column := strings.TrimSpace(raw[idx+1:])
	if column == "" {
		return accessentity.PatternFields{"column": raw}
	}
	fields := accessentity.PatternFields{"column": column}
	if table != "" {
		fields["table"] = table
	}
	return fields
}
