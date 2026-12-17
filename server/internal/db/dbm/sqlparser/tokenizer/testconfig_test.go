package tokenizer

// 通用词法单测夹具：tokenizer 位于方言包下层，不能反向 import 具体方言包；
// 生产配置由各 sqlparser/<dialect>/config.go 维护，真实配置集成由 sqlparser/dbm 测试覆盖。
var (
	testMysqlConfig = DialectConfig{
		IdentQuoting:               IdentQuoting{Prefix: '`', Suffix: '`', BacktickAsIdentifier: true},
		BackslashEscape:            true,
		HashLineComment:            true,
		LineCommentNeedsWhitespace: true,
		ExecutableComment:          true,
		BlockMode:                  BlockProcedural,
		ExtraKeywords: map[string]bool{
			"IGNORE": true, "STRAIGHT_JOIN": true, "DELAYED": true,
			"LOW_PRIORITY": true, "HIGH_PRIORITY": true, "QUICK": true, "USING": true,
		},
	}

	testClickhouseConfig = DialectConfig{
		IdentQuoting:    IdentQuoting{Prefix: '`', Suffix: '`', BacktickAsIdentifier: true},
		BackslashEscape: true,
		HashLineComment: true,
	}

	testPgConfig = DialectConfig{
		IdentQuoting:       IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
		DollarQuote:        true,
		EscapeStringPrefix: true,
		NestedBlockComment: true,
		BlockMode:          BlockSQL,
		ExtraKeywords:      map[string]bool{"USING": true},
	}

	testSQLiteConfig = DialectConfig{
		IdentQuoting: IdentQuoting{
			Prefix:                  '"',
			Suffix:                  '"',
			BacktickAsIdentifier:    true,
			DoubleQuoteAsIdentifier: true,
			BracketQuote:            true,
		},
		ExtraKeywords: map[string]bool{"USING": true},
	}

	testMssqlConfig = DialectConfig{
		IdentQuoting: IdentQuoting{
			Prefix:                  '[',
			Suffix:                  ']',
			BracketQuote:            true,
			DoubleQuoteAsIdentifier: true,
		},
		BlockMode: BlockSQL,
	}

	testOracleConfig = DialectConfig{
		IdentQuoting:    IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
		AltQuoteLiteral: true,
		BlockMode:       BlockProcedural,
		ExtraKeywords:   map[string]bool{"MINUS": true, "USING": true},
		Capabilities:    NewCapabilities(FeatureHierarchicQuery),
	}

	testDmConfig = DialectConfig{
		IdentQuoting:    IdentQuoting{Prefix: '"', Suffix: '"', DoubleQuoteAsIdentifier: true},
		AltQuoteLiteral: true,
		BlockMode:       BlockProcedural,
		ExtraKeywords:   map[string]bool{"MINUS": true, "USING": true},
		Capabilities:    NewCapabilities(FeatureHierarchicQuery),
	}
)
