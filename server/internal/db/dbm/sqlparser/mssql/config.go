package mssql

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config T-SQL 方言词法能力表（方括号标识符 + BEGIN..END/BEGIN TRY；IF、WHILE 无 END 闭合故不纳入过程关键字）：
// 解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting: tokenizer.IdentQuoting{
		Prefix:                  '[',
		Suffix:                  ']',
		BracketQuote:            true,
		DoubleQuoteAsIdentifier: true,
	},
	BlockMode: tokenizer.BlockSQL,
	// APPLY：CROSS APPLY / OUTER APPLY 的结构关键字；TABLESAMPLE：表采样子句关键字；
	// OUTPUT 是 T-SQL DML 的输出子句保留字（仅登记在 mssql，不污染其他方言同名标识符）
	ExtraKeywords: map[string]bool{"APPLY": true, "TABLESAMPLE": true, "OUTPUT": true},
	// Capabilities 开放能力位集合（语义化特性键）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureWindowFunctions,
		tokenizer.FeatureFetchFirst, tokenizer.FeatureTopClause,
		tokenizer.FeatureCrossApply, tokenizer.FeatureOutputClause,
		tokenizer.FeaturePivotClause, tokenizer.FeatureSampleClause,
		tokenizer.FeatureNoLockHint, tokenizer.FeatureBracketQuote,
	),
}
