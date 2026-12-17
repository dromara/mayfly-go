package oracle

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config oracle 方言词法能力表（q-quote + PL-SQL 过程块）：解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting:    tokenizer.IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
	AltQuoteLiteral: true,
	BlockMode:       tokenizer.BlockProcedural,
	// MINUS/USING 是 Oracle 的保留字；START/CONNECT 系层次查询词不是保留字（START 可作裸列名），
	// 故不登记，由骨架在「只能是子句头部」的位置按单词值匹配
	ExtraKeywords: map[string]bool{"MINUS": true, "USING": true, "LATERAL": true},
	// Capabilities 开放能力位集合（层次查询等 Oracle 系语法能力位）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureHierarchicQuery, tokenizer.FeatureModelClause,
		tokenizer.FeaturePivotClause, tokenizer.FeatureFlashbackQuery,
		tokenizer.FeatureRowNumPagination, tokenizer.FeatureWindowFunctions,
		tokenizer.FeatureFetchFirst, tokenizer.FeatureLateralJoin,
	),
}
