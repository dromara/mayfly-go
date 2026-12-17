package tokenizer

import (
	"strings"
	"testing"
)

// tokenSummary 将 token 序列编码为可读字符串：类型简称:值，用于词法边界的精确断言。
func tokenSummary(sql string, cfg DialectConfig) string {
	parts := make([]string, 0, 16)
	for _, tok := range New(sql, cfg).Tokens {
		if tok.IsEOF() {
			break
		}
		kind := "?"
		switch tok.Type {
		case TokenKeyword:
			kind = "kw"
		case TokenIdentifier:
			kind = "id"
		case TokenString:
			kind = "str"
		case TokenNumber:
			kind = "num"
		case TokenOperator:
			kind = "op"
		case TokenPunctuation:
			kind = "punct"
		case TokenParameter:
			kind = "param"
		}
		parts = append(parts, kind+":"+tok.Value)
	}
	return strings.Join(parts, " | ")
}

// TestTokenizerUnicodeIdentifiers Unicode（含中文）标识符与词内 $ / @ 的完整性，
// 以及非哈希注释方言中 # 临时表名与 #> 运算符的区分。
func TestTokenizerUnicodeIdentifiers(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want string
	}{
		{"中文列名与表名", StdConfig, "SELECT 中文列, 表名 FROM 数据表", "kw:SELECT | id:中文列 | punct:, | id:表名 | kw:FROM | id:数据表"},
		{"中文别名与引号混合", testMysqlConfig, "SELECT `用户 id` AS 编号 FROM 订单", "kw:SELECT | id:`用户 id` | kw:AS | id:编号 | kw:FROM | id:订单"},
		{"标识符内 $ 与数字", testPgConfig, "SELECT col$1 FROM t", "kw:SELECT | id:col$1 | kw:FROM | id:t"},
		{"标识符内 @（MySQL 用户）", testMysqlConfig, "SELECT 'a'@'%'", "kw:SELECT | str:'a' | id:@ | str:'%'"}, // 列 @'%' 本身是 id 起始，不做特殊合并
		{"变量 @x 为标识符", testMssqlConfig, "SET @a = @b + 1", "kw:SET | id:@a | op:= | id:@b | op:+ | num:1"},
		{"系统变量 @@ROWCOUNT 为标识符", testMssqlConfig, "SELECT @@ROWCOUNT", "kw:SELECT | id:@@ROWCOUNT"},
		{"mssql 临时表 #tmp", testMssqlConfig, "SELECT * FROM #tmp", "kw:SELECT | op:* | kw:FROM | id:#tmp"},
		{"mssql 全局临时表 ##tmp", testMssqlConfig, "SELECT * FROM ##tmp", "kw:SELECT | op:* | kw:FROM | id:##tmp"},
		{"mssql 表名含 #", testMssqlConfig, "SELECT * FROM t#1", "kw:SELECT | op:* | kw:FROM | id:t#1"},
		{"mysql # 行为注释", testMysqlConfig, "SELECT 1 # c\nFROM t", "kw:SELECT | num:1 | kw:FROM | id:t"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenSummary(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("tokens(%q) =\n  %s\nwant\n  %s", tc.sql, got, tc.want)
			}
		})
	}
}

// TestTokenizerOperators 多字符运算符最长匹配（含 PG 运算符与 @/# 不是标识符时的组合）。
func TestTokenizerOperators(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want string
	}{
		{"json 运算符", testPgConfig, "a->b, a->>'k', a#>'{x}', a#>>'{y}'",
			"id:a | op:-> | id:b | punct:, | id:a | op:->> | str:'k' | punct:, | id:a | op:#> | str:'{x}' | punct:, | id:a | op:#>> | str:'{y}'"},
		{"pg 无空格 #>>", testPgConfig, "payload#>>'{a}'", "id:payload | op:#>> | str:'{a}'"},
		{"pg 词首运算符", testPgConfig, "SELECT #> FROM t", "kw:SELECT | op:#> | kw:FROM | id:t"},
		{"pg 位或 #", testPgConfig, "a # b", "id:a | op:# | id:b"},
		{"pg 包含运算符", testPgConfig, "a @> b, c <@ d, e @? f", "id:a | op:@> | id:b | punct:, | id:c | op:<@ | id:d | punct:, | id:e | op:@? | id:f"},
		{"pg 全文检索 @@ 带空白", testPgConfig, "tsv @@ tsq", "id:tsv | op:@@ | id:tsq"},
		{"mysql 空安全等号", testMysqlConfig, "a <=> b", "id:a | op:<=> | id:b"},
		{"正则不匹配 !~* 与 ~*", testPgConfig, "a !~* 'x' AND b ~* 'y'", "id:a | op:!~* | str:'x' | kw:AND | id:b | op:~* | str:'y'"},
		{"类型转换 ::", testPgConfig, "a::int", "id:a | op::: | id:int"},
		{"pl/sql 赋值 :=", testOracleConfig, "x := 1", "id:x | op::= | num:1"},
		{"比较与不等", StdConfig, "a<>b, c!=d, e<=f, g>=h, i!<j, k!>l",
			"id:a | op:<> | id:b | punct:, | id:c | op:!= | id:d | punct:, | id:e | op:<= | id:f | punct:, | id:g | op:>= | id:h | punct:, | id:i | op:!< | id:j | punct:, | id:k | op:!> | id:l"},
		{"移位与 JSON 存在", testPgConfig, "a << 2, b >> 1, c ?| d, e ?& f, g && h",
			"id:a | op:<< | num:2 | punct:, | id:b | op:>> | num:1 | punct:, | id:c | op:?| | id:d | punct:, | id:e | op:?& | id:f | punct:, | id:g | op:&& | id:h"},
		{"复合赋值", testMysqlConfig, "a += 1, b -= 2, c *= 3, d /= 4, e &= 5, f |= 6, g ^= 7",
			"id:a | op:+= | num:1 | punct:, | id:b | op:-= | num:2 | punct:, | id:c | op:*= | num:3 | punct:, | id:d | op:/= | num:4 | punct:, | id:e | op:&= | num:5 | punct:, | id:f | op:|= | num:6 | punct:, | id:g | op:^= | num:7"},
		{"范围运算符 ..", testOracleConfig, "FOR i IN 1..3 LOOP", "kw:FOR | id:i | kw:IN | num:1 | op:.. | num:3 | id:LOOP"},
		{"范围运算符不吞小数", testPgConfig, "SELECT 1..2, 1.5", "kw:SELECT | num:1 | op:.. | num:2 | punct:, | num:1.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenSummary(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("tokens(%q) =\n  %s\nwant\n  %s", tc.sql, got, tc.want)
			}
		})
	}
}

// TestTokenizerNumbersAndParameters 数字形态（小数/科学计数/十六进制/二进制）与占位参数。
func TestTokenizerNumbersAndParameters(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want string
	}{
		{"整数与小数", StdConfig, "1 1.5 .5 1.", "num:1 | num:1.5 | num:.5 | num:1."},
		{"科学计数法", StdConfig, "1e10 1E-5 2.5e+3", "num:1e10 | num:1E-5 | num:2.5e+3"},
		{"无指数数字不吞 e", StdConfig, "1e + 1", "num:1 | id:e | op:+ | num:1"},
		{"十六进制与二进制", testMysqlConfig, "0x1f 0b101 0xF", "num:0x1f | num:0b101 | num:0xF"},
		{"非法前缀回退", testMysqlConfig, "0x 0b2", "num:0 | id:x | num:0 | id:b2"},
		{"pg 位置参数", testPgConfig, "SELECT * FROM t WHERE id = $1 AND n = $12", "kw:SELECT | op:* | kw:FROM | id:t | kw:WHERE | id:id | op:= | param:$1 | kw:AND | id:n | op:= | param:$12"},
		{"jdbc 问号参数", testMysqlConfig, "SELECT * FROM t WHERE a = ? AND b = ?", "kw:SELECT | op:* | kw:FROM | id:t | kw:WHERE | id:a | op:= | op:? | kw:AND | id:b | op:= | op:?"},
		{"命名参数冒号", testPgConfig, "SELECT * FROM t WHERE id = :user_id AND st = :st", "kw:SELECT | op:* | kw:FROM | id:t | kw:WHERE | id:id | op:= | op:: | id:user_id | kw:AND | id:st | op:= | op:: | id:st"},
		{"dollar-quote 不误判参数", testPgConfig, "SELECT $tag$ $1 ; $tag$", "kw:SELECT | str:$tag$ $1 ; $tag$"},
		{"孤立 dollar", testPgConfig, "SELECT $ FROM t", "kw:SELECT | kw:FROM | id:t"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenSummary(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("tokens(%q) =\n  %s\nwant\n  %s", tc.sql, got, tc.want)
			}
		})
	}
}

// TestTokenizerLiteralsAndQuotes 前缀字符串（E/N/X/B）、Oracle 替代引用 q/nq/uq、
// PG dollar-quote 与各方言引用符区域必须整体成 token。
func TestTokenizerLiteralsAndQuotes(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want string
	}{
		{"pg E 转义串", testPgConfig, `SELECT E'a\'b'`, `kw:SELECT | str:E'a\'b'`},
		{"pg 列名尾 e 紧跟引号不开启 E 串", testPgConfig, "SELECT cole'a\\b' FROM t", "kw:SELECT | id:cole | str:'a\\b' | kw:FROM | id:t"},
		{"mssql N 串", testMssqlConfig, "SELECT N'中文'", "kw:SELECT | str:N'中文'"},
		{"十六进制 x 串", testMysqlConfig, "SELECT X'1F', B'101'", "kw:SELECT | str:X'1F' | punct:, | str:B'101'"},
		{"前缀必须是独立词", testPgConfig, "SELECT colN'x'", "kw:SELECT | id:colN | str:'x'"},
		{"未闭合前缀串不丢后续 token", testPgConfig, "SELECT E'a''", `kw:SELECT | str:E'a''`},
		{"pg 双引号标识符含双写", testPgConfig, `SELECT "a""b"`, `kw:SELECT | id:"a""b"`},
		{"mysql 双引号默认字符串", testMysqlConfig, `SELECT "a\"b"`, `kw:SELECT | str:"a\"b"`},
		{"mysql 反引号标识符双写", testMysqlConfig, "SELECT `a``b`", "kw:SELECT | id:`a``b`"},
		{"mssql 方括号双写", testMssqlConfig, "SELECT [a]]b]", "kw:SELECT | id:[a]]b]"},
		{"oracle q quote", testOracleConfig, "SELECT q'[a;b]' FROM dual", "kw:SELECT | str:q'[a;b]' | kw:FROM | id:dual"},
		{"oracle nq uq", testOracleConfig, "SELECT nq'[x;y]', uq'{z;w}' FROM dual", "kw:SELECT | str:nq'[x;y]' | punct:, | str:uq'{z;w}' | kw:FROM | id:dual"},
		{"oracle q quote 镜像括号", testOracleConfig, "SELECT q'(a)b)' FROM dual", "kw:SELECT | str:q'(a)b)' | kw:FROM | id:dual"},
		{"列名尾 q 不开启 q quote", testOracleConfig, "SELECT seq'x' FROM dual", "kw:SELECT | id:seq | str:'x' | kw:FROM | id:dual"},
		{"pg dollar quote", testPgConfig, "SELECT $$a;b$$, $t$x;y$t$", "kw:SELECT | str:$$a;b$$ | punct:, | str:$t$x;y$t$"},
		{"oracle q quote 在非 oracle 方言是普通串", testPgConfig, "SELECT q'[a]'", "kw:SELECT | id:q | str:'[a]'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenSummary(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("tokens(%q) =\n  %s\nwant\n  %s", tc.sql, got, tc.want)
			}
		})
	}
}

// TestTokenizerPunctuation 花括号/方括号等标点与未知字符推进（不得丢后续 token 或死循环）。
func TestTokenizerPunctuation(t *testing.T) {
	cases := []struct {
		name string
		cfg  DialectConfig
		sql  string
		want string
	}{
		{"标点符号", StdConfig, "(a, b); {x} [y]", "punct:( | id:a | punct:, | id:b | punct:) | punct:; | punct:{ | id:x | punct:} | punct:[ | id:y | punct:]"}, // 未开启方括号引用的方言里 [ ] 退化为标点
		{"mssql 方括号是标识符", testMssqlConfig, "SELECT [y]", "kw:SELECT | id:[y]"},
		{"未知字节跳过但后续保留", StdConfig, "SELECT § 1", "kw:SELECT | num:1"},
		{"分号与点", StdConfig, "a.b; c", "id:a | punct:. | id:b | punct:; | id:c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenSummary(tc.sql, tc.cfg); got != tc.want {
				t.Fatalf("tokens(%q) =\n  %s\nwant\n  %s", tc.sql, got, tc.want)
			}
		})
	}
}
