package pgsql

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config postgres 系（含 gauss/人大金仓/vastbase/redshift 等兼容方言）词法能力表：
// 解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting:       tokenizer.IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
	DollarQuote:        true,
	EscapeStringPrefix: true,
	NestedBlockComment: true,
	BlockMode:          tokenizer.BlockSQL,
	// USING：JOIN..USING 与 DELETE..USING 的保留字（PostgreSQL 系及其兼容方言）；
	// ONLY/LATERAL/TABLESAMPLE 是 PG 的表引用修饰/采样语法关键字
	ExtraKeywords: map[string]bool{
		"USING": true, "ONLY": true, "LATERAL": true, "TABLESAMPLE": true,
	},
	// Capabilities 开放能力位集合（语义化特性键）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureLateralJoin, tokenizer.FeatureRecursiveCTE,
		tokenizer.FeatureWindowFunctions, tokenizer.FeatureJSONOperators,
		tokenizer.FeatureArrayOperators, tokenizer.FeatureInsertOnConflict,
		tokenizer.FeatureReturning, tokenizer.FeatureDistinctOn,
		tokenizer.FeatureFetchFirst, tokenizer.FeatureSampleClause,
	),
}
