package sqlite

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config sqlite 方言词法能力表（兼容 MySQL 的两种引用符，但反斜杠为普通字符）：
// 解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting: tokenizer.IdentQuoting{
		Prefix:                  '"',
		Suffix:                  '"',
		BacktickAsIdentifier:    true,
		DoubleQuoteAsIdentifier: true,
		BracketQuote:            true,
	},
	// SQLite 支持 JOIN..USING，但 DELETE..UPDATE 无 USING 保留语义；仍登记为保留字与 pg 一致
	ExtraKeywords: map[string]bool{"USING": true},
	// Capabilities 开放能力位集合（语义化特性键）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureRecursiveCTE, tokenizer.FeatureWindowFunctions,
		tokenizer.FeatureInsertOnConflict, tokenizer.FeatureInsertOr,
		tokenizer.FeatureInsertReplaceInto, tokenizer.FeatureReturning,
		tokenizer.FeatureBacktickQuote, tokenizer.FeatureBracketQuote,
		tokenizer.FeatureAutoincrement, tokenizer.FeatureWithoutRowid,
		tokenizer.FeaturePragma,
	),
}
