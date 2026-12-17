package tokenizer

import "testing"

// TestDialectConfigSkipRegion 钉住统一的区域识别原语：方言能力表决定注释/引号/替代字面量边界，
// 上层扫描器只消费 (end, kind, closed, ok)，不再各自手写引号与注释判断。
func TestDialectConfigSkipRegion(t *testing.T) {
	cases := []struct {
		name       string
		cfg        DialectConfig
		sql        string
		start      int
		wantEnd    int
		wantKind   RegionKind
		wantClosed bool
		wantOK     bool
	}{
		{"mysql hash line comment", testMysqlConfig, "a # comment", 2, 11, RegionLineComment, true, true},
		{"pg hash is not comment", testPgConfig, "a # b", 2, 2, RegionNone, true, false},
		{"mysql arithmetic double dash", testMysqlConfig, "a--b", 1, 1, RegionNone, true, false},
		{"pg double dash comment", testPgConfig, "a--b", 1, 4, RegionLineComment, true, true},
		{"mysql double quote string", testMysqlConfig, `"a\"b"`, 0, 6, RegionString, true, true},
		{"pg double quote identifier", testPgConfig, `"a""b"`, 0, 6, RegionIdentifier, true, true},
		{"pg dollar quote", testPgConfig, "$$a ' -- ;$$", 0, 12, RegionDollar, true, true},
		{"pg dollar quote unclosed", testPgConfig, "$$a ' -- ;", 0, 10, RegionDollar, false, true},
		{"pg escape string", testPgConfig, `E'it\'s'`, 1, 8, RegionString, true, true},
		{"oracle q quote", testOracleConfig, `q'[it's; --]'`, 0, 13, RegionAltQuote, true, true},
		{"oracle q quote unclosed", testOracleConfig, `q'[it's; --]`, 0, 12, RegionAltQuote, false, true},
		{"mssql bracket", testMssqlConfig, `[a]]b]`, 0, 6, RegionIdentifier, true, true},
		{"pg nested block comment", testPgConfig, "/* a /* b */ c */x", 0, 17, RegionBlockComment, true, true},
		{"unclosed block comment", StdConfig, "/* abc", 0, 6, RegionBlockComment, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			end, kind, closed, ok := c.cfg.SkipRegion(c.sql, c.start)
			if end != c.wantEnd || kind != c.wantKind || closed != c.wantClosed || ok != c.wantOK {
				t.Fatalf("SkipRegion(%q,%d) = (%d,%v,%v,%v), want (%d,%v,%v,%v)",
					c.sql, c.start, end, kind, closed, ok, c.wantEnd, c.wantKind, c.wantClosed, c.wantOK)
			}
		})
	}
}

// TestDialectConfigCountKeyword 关键字计数必须复用方言词法：字符串/注释/引用标识符里的词
// 不算关键字，MySQL 可执行注释里的内容按 SQL 计数。
func TestDialectConfigCountKeyword(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want int
	}{
		{"plain select", testMysqlConfig, "SELECT * FROM t WHERE id IN (SELECT id FROM s)", 2},
		{"literal ignored", testMysqlConfig, "SELECT id FROM t WHERE note = 'select'", 1},
		{"line comment ignored", testMysqlConfig, "SELECT id FROM t -- select\nWHERE id = 1", 1},
		{"block comment ignored", testMysqlConfig, "SELECT /* select */ id FROM t", 1},
		{"quoted identifier ignored", testPgConfig, `SELECT "select" FROM t`, 1},
		{"backtick identifier ignored", testMysqlConfig, "SELECT `select` FROM t", 1},
		{"executable comment counted", testMysqlConfig, "SELECT id FROM t /*! SELECT id FROM s */", 2},
		{"word boundary", testMysqlConfig, "SELECT selected, unselect FROM t", 1},
		{"pg dollar quote ignored", testPgConfig, "SELECT $$select$$ FROM t", 1},
		{"oracle alt quote ignored", testOracleConfig, "SELECT q'[select]' FROM t", 1},
		{"unclosed literal stops", testMysqlConfig, "SELECT 'select", 1},
		{"unclosed block comment stops", testMysqlConfig, "SELECT /* select", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.CountKeyword(c.sql, "select"); got != c.want {
				t.Fatalf("CountKeyword(%q) = %d, want %d", c.sql, got, c.want)
			}
		})
	}
}
