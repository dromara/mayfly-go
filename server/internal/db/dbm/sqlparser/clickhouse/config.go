package clickhouse

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config clickhouse 方言词法能力表（# 与 -- 均为行注释，-- 不要求后随空白）：解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting:    tokenizer.IdentQuoting{Prefix: '`', Suffix: '`', BacktickAsIdentifier: true},
	BackslashEscape: true,
	HashLineComment: true,
	// ClickHouse 专属子句关键字：仅登记在本方言能力表，通用骨架按 IsKeyword 作用域识别，
	// 不会污染其他方言里同名的普通列名/表别名（如 mysql 的 settings/final 列）。
	ExtraKeywords: map[string]bool{
		"PREWHERE": true, "SETTINGS": true, "FINAL": true, "ARRAY": true, "SAMPLE": true,
	},
	// Capabilities 开放能力位集合（语义化特性键）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureRecursiveCTE, tokenizer.FeatureWindowFunctions,
		tokenizer.FeatureFinalClause, tokenizer.FeatureSampleClause,
		tokenizer.FeaturePrewhereClause, tokenizer.FeatureArrayJoin,
		tokenizer.FeatureGlobalJoin, tokenizer.FeatureSettingsClause,
		tokenizer.FeatureBacktickQuote,
	),
}
