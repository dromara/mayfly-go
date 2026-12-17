package sqlparser

import (
	"fmt"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

// WarningKind 解析警告分类：供上层按类别做差异化处理
// （如 IDE 按 Kind 显示不同图标、CI 按 Severity 决定是否阻断）
type WarningKind int

const (
	WarningUnknown           WarningKind = iota
	WarningUnmatchedParen                // 括号不配对
	WarningUnmatchedQuote                // 引号不配对
	WarningInvalidKeyword                // 关键字错误（如期望 AS 得到其他词）
	WarningDeprecatedSyntax              // 废弃语法
	WarningPerformance                   // 性能风险（如 SELECT *）
	WarningSecurity                      // 安全风险（如 SQL 注入模式）
	WarningDialectCapability             // 方言能力位未声明的特性使用
)

// Severity 警告严重级别
type Severity int

const (
	SeverityInfo    Severity = iota // 信息提示
	SeverityWarning                 // 警告（建议修复）
	SeverityError                   // 错误（可能导致解析失败）
)

// ParseWarning 解析过程中的轻量级校验警告：不阻断解析，但提供诊断信息。
// 设计对齐 JSqlParser 的语法校验理念，但采用「收集警告而非抛异常」的宽松策略，
// 保证容错性的同时为 IDE/CI 提供诊断能力
type ParseWarning struct {
	Line     int         // 行号（1-based）
	Column   int         // 列号（1-based）
	Message  string      // 人类可读的警告描述
	Kind     WarningKind // 分类
	Severity Severity    // 严重级别
	SQL      string      // 相关 SQL 片段（可选，供 IDE 高亮）
}

func (w ParseWarning) String() string {
	return fmt.Sprintf("[%d:%d] %s", w.Line, w.Column, w.Message)
}

// ParseResult 解析结果：包含 AST、警告列表与错误。
// 错误为 nil 时 Stmt 一定非 nil；警告列表为空表示无诊断问题
type ParseResult struct {
	Stmt     sqlstmt.Stmt   // 解析出的 AST（解析失败时为 nil）
	Warnings []ParseWarning // 解析过程中的诊断警告
	Err      error          // 致命错误（解析完全失败时非 nil）
}

// HasErrors 是否有错误级别的警告
func (r *ParseResult) HasErrors() bool {
	for _, w := range r.Warnings {
		if w.Severity == SeverityError {
			return true
		}
	}
	return r.Err != nil
}
