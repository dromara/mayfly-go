package mysql

import "mayfly-go/internal/db/dbm/sqlparser/tokenizer"

// Config mysql/mariadb/tidb 方言词法能力表：本方言解析器、切割器与 SQL 引用/去引用共用。
var Config = tokenizer.DialectConfig{
	IdentQuoting:               tokenizer.IdentQuoting{Prefix: '`', Suffix: '`', BacktickAsIdentifier: true},
	BackslashEscape:            true,
	HashLineComment:            true,
	LineCommentNeedsWhitespace: true,
	ExecutableComment:          true,
	BlockMode:                  tokenizer.BlockProcedural,
	// IGNORE 是 mysql 特有的 INSERT 修饰符（INSERT IGNORE，冲突时跳过插入），
	// 非跨方言标准关键字，故只登记在 mysql 能力表：解析器据 IsKeyword("IGNORE")
	// 识别冲突处理形态并让采集层 fail-closed，避免污染其他方言把 ignore 当关键字
	// STRAIGHT_JOIN 是 mysql 的连接词（等价 INNER JOIN + 强制左表先行），
	// IsJoinStart 已含该词（跨方言共用），登记后 mysql 才能识别并解析它；
	// DELAYED / LOW_PRIORITY / HIGH_PRIORITY / QUICK 是 INSERT/UPDATE/DELETE 的语句级修饰词，
	// 同为 MySQL 保留字，登记后骨架才认得出「INSERT DELAYED IGNORE INTO」这类形态
	// （登记在 mysql 一侧，其他方言里 delayed/quick 仍可作裸表名）
	// USE/FORCE 是索引提示 `USE|FORCE INDEX (...)` 的结构词，LATERAL 是 8.0.14+ 的派生表修饰词：
	// 登记后骨架只在 MySQL 内识别这些结构，其他方言里同名标识符不受影响
	ExtraKeywords: map[string]bool{
		"IGNORE": true, "STRAIGHT_JOIN": true, "DELAYED": true,
		"LOW_PRIORITY": true, "HIGH_PRIORITY": true, "QUICK": true, "USING": true,
		"USE": true, "FORCE": true, "LATERAL": true,
	},
	// Capabilities 开放能力位集合（语义化特性键，非方言枚举）
	Capabilities: tokenizer.NewCapabilities(
		tokenizer.FeatureRecursiveCTE, tokenizer.FeatureWindowFunctions,
		tokenizer.FeatureJSONOperators, tokenizer.FeatureLateralJoin,
		tokenizer.FeatureStraightJoin, tokenizer.FeatureIndexHints,
		tokenizer.FeatureInsertOnDuplicateKey, tokenizer.FeatureInsertReplaceInto,
		tokenizer.FeatureInsertInsertIgnore, tokenizer.FeatureBacktickQuote,
	),
}
