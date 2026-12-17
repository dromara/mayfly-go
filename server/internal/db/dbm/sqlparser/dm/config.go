package dm

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config 达梦方言词法能力表（兼容 Oracle 的 q-quote 与 PL-SQL 过程块，反斜杠为普通字符）：
// 解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting:    tokenizer.IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
	AltQuoteLiteral: true,
	BlockMode:       tokenizer.BlockProcedural,
	// 达梦兼容 Oracle 的 MINUS/USING；SELECT TOP 的 TOP 非保留字，同样按单词值匹配
	ExtraKeywords: map[string]bool{"MINUS": true, "USING": true, "LATERAL": true},
	// Capabilities 开放能力位集合（兼容层次查询等特性）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureHierarchicQuery, tokenizer.FeatureRowNumPagination,
		tokenizer.FeatureWindowFunctions, tokenizer.FeatureFetchFirst,
		tokenizer.FeatureTopClause, tokenizer.FeatureLateralJoin,
		tokenizer.FeaturePivotClause,
	),
}
