package tokenizer

import "testing"

func TestDialectConfigUnquoteIdent(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		in   string
		want string
	}{
		{"mysql反引号", testMysqlConfig, "`col`", "col"},
		{"mysql反引号双写还原", testMysqlConfig, "`a``b`", "a`b"},
		{"mysql双引号按ANSI候选解码", testMysqlConfig, `"col"`, "col"},
		{"mysql双引号双写还原", testMysqlConfig, `"a""b"`, `a"b`},
		{"mysql不剥离方括号", testMysqlConfig, "[col]", "[col]"},
		{"pg双引号", testPgConfig, `"PHONE"`, "PHONE"},
		{"pg不剥离反引号", testPgConfig, "`col`", "`col`"},
		{"pg不剥离方括号", testPgConfig, "[col]", "[col]"},
		{"mssql方括号双写还原", testMssqlConfig, "[a]]b]", "a]b"},
		{"mssql双引号", testMssqlConfig, `"a""b"`, `a"b`},
		{"mssql不剥离反引号", testMssqlConfig, "`col`", "`col`"},
		{"sqlite反引号", testSQLiteConfig, "`col`", "col"},
		{"sqlite方括号", testSQLiteConfig, "[col]", "col"},
		{"单引号字符串不剥离", testPgConfig, "'col'", "'col'"},
		{"未配置引用符双引号不剥离", DialectConfig{}, `"col"`, `"col"`},
		{"首尾不成对保留", testMysqlConfig, "`col\"", "`col\""},
		{"裸名原样", testMysqlConfig, "col", "col"},
		{"空串", testMysqlConfig, "", ""},
		{"单字符", testMysqlConfig, "`", "`"},
		{"两侧空白", testMysqlConfig, "  `col`  ", "col"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.UnquoteIdent(tc.in); got != tc.want {
				t.Errorf("UnquoteIdent(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
