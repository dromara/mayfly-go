package tokenizer

import (
	"strings"
	"testing"
)

// TestScannerPLSQLBlocks Oracle 系 PL/SQL 过程/函数/包/包体/触发器/TYPE BODY/匿名块
// 内部声明的分号不得切断语句；同时表列名/ALTER PACKAGE 等非过程对象不得误入块。
func TestScannerPLSQLBlocks(t *testing.T) {
	cases := []struct {
		name     string
		cfg      DialectConfig
		sql      string
		wantHead string // 第一条语句（函数/过程/包定义整体）
	}{
		{
			name:     "oracle procedure 声明段",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE PROCEDURE p IS x NUMBER; BEGIN x := 1; END;\nSELECT 1 FROM dual;",
			wantHead: "CREATE OR REPLACE PROCEDURE p IS x NUMBER; BEGIN x := 1; END",
		},
		{
			name:     "oracle function 声明段",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE FUNCTION f RETURN NUMBER IS BEGIN RETURN 1; END;\nSELECT f() FROM dual;",
			wantHead: "CREATE OR REPLACE FUNCTION f RETURN NUMBER IS BEGIN RETURN 1; END",
		},
		{
			name:     "oracle package 规范",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE PACKAGE pkg AS PROCEDURE p; FUNCTION f RETURN NUMBER; END;\nSELECT 1 FROM dual;",
			wantHead: "CREATE OR REPLACE PACKAGE pkg AS PROCEDURE p; FUNCTION f RETURN NUMBER; END",
		},
		{
			name:     "oracle package 内含 type 声明",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE PACKAGE pkg AS TYPE t IS TABLE OF NUMBER; PROCEDURE p; END;\nSELECT 1 FROM dual;",
			wantHead: "CREATE OR REPLACE PACKAGE pkg AS TYPE t IS TABLE OF NUMBER; PROCEDURE p; END",
		},
		{
			name: "oracle package body 嵌套过程函数与初始化块",
			cfg:  testOracleConfig,
			sql: `CREATE OR REPLACE PACKAGE BODY pkg AS
  PROCEDURE p IS
  BEGIN
    x := 1;
  END;
  FUNCTION f RETURN NUMBER IS
  BEGIN
    RETURN 1;
  END;
BEGIN
  x := 2;
END pkg;
SELECT 1 FROM dual;`,
			wantHead: `CREATE OR REPLACE PACKAGE BODY pkg AS
  PROCEDURE p IS
  BEGIN
    x := 1;
  END;
  FUNCTION f RETURN NUMBER IS
  BEGIN
    RETURN 1;
  END;
BEGIN
  x := 2;
END pkg`,
		},
		{
			name:     "oracle package body 字符串含 END 与分号",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE PACKAGE BODY pkg AS PROCEDURE p IS BEGIN x := ';END;'; END; END pkg;\nSELECT 1 FROM dual;",
			wantHead: "CREATE OR REPLACE PACKAGE BODY pkg AS PROCEDURE p IS BEGIN x := ';END;'; END; END pkg",
		},
		{
			name: "oracle trigger 带 DECLARE 声明段",
			cfg:  testOracleConfig,
			sql: `CREATE OR REPLACE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW
DECLARE
  x NUMBER;
BEGIN
  x := 1;
END;
SELECT 1 FROM dual;`,
			wantHead: `CREATE OR REPLACE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW
DECLARE
  x NUMBER;
BEGIN
  x := 1;
END`,
		},
		{
			name: "oracle trigger 无 DECLARE",
			cfg:  testOracleConfig,
			sql: `CREATE OR REPLACE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW
BEGIN
  NULL;
END;
SELECT 1 FROM dual;`,
			wantHead: `CREATE OR REPLACE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW
BEGIN
  NULL;
END`,
		},
		{
			name:     "oracle 匿名块",
			cfg:      testOracleConfig,
			sql:      "DECLARE x NUMBER; BEGIN DELETE FROM t; END;\nSELECT 1 FROM dual;",
			wantHead: "DECLARE x NUMBER; BEGIN DELETE FROM t; END",
		},
		{
			name: "oracle type body",
			cfg:  testOracleConfig,
			sql: `CREATE OR REPLACE TYPE BODY t AS
  MEMBER PROCEDURE p IS BEGIN NULL; END;
  MEMBER FUNCTION f RETURN NUMBER IS BEGIN RETURN 1; END;
END;
SELECT 1 FROM dual;`,
			wantHead: `CREATE OR REPLACE TYPE BODY t AS
  MEMBER PROCEDURE p IS BEGIN NULL; END;
  MEMBER FUNCTION f RETURN NUMBER IS BEGIN RETURN 1; END;
END`,
		},
		{
			name:     "oracle type 规范不占块",
			cfg:      testOracleConfig,
			sql:      "CREATE OR REPLACE TYPE t AS OBJECT (a NUMBER, MEMBER FUNCTION f RETURN NUMBER);\nSELECT 1 FROM dual;",
			wantHead: "CREATE OR REPLACE TYPE t AS OBJECT (a NUMBER, MEMBER FUNCTION f RETURN NUMBER)",
		},
		{
			name:     "oracle 表列名含 package 与 trigger",
			cfg:      testOracleConfig,
			sql:      "CREATE TABLE t (package NUMBER, trigger VARCHAR2(10));\nSELECT * FROM t;",
			wantHead: "CREATE TABLE t (package NUMBER, trigger VARCHAR2(10))",
		},
		{
			name:     "oracle alter package compile body",
			cfg:      testOracleConfig,
			sql:      "ALTER PACKAGE pkg COMPILE BODY;\nSELECT 1 FROM dual;",
			wantHead: "ALTER PACKAGE pkg COMPILE BODY",
		},
		{
			name:     "oracle declare 前导标识符作列名",
			cfg:      testOracleConfig,
			sql:      "SELECT declare FROM t;\nSELECT 1 FROM dual;",
			wantHead: "SELECT declare FROM t",
		},
		{
			name:     "oracle end 作列名",
			cfg:      testOracleConfig,
			sql:      "SELECT end_col FROM t;\nSELECT 1 FROM dual;",
			wantHead: "SELECT end_col FROM t",
		},
		{
			name:     "mysql definer 过程体嵌套 IF ELSE",
			cfg:      testMysqlConfig,
			sql:      "CREATE DEFINER=`root`@`localhost` PROCEDURE p() BEGIN DECLARE x INT DEFAULT 1; IF x = 1 THEN SELECT 1; ELSE SELECT 2; END IF; END;\nSELECT 2;",
			wantHead: "CREATE DEFINER=`root`@`localhost` PROCEDURE p() BEGIN DECLARE x INT DEFAULT 1; IF x = 1 THEN SELECT 1; ELSE SELECT 2; END IF; END",
		},
		{
			name:     "mysql 触发器体",
			cfg:      testMysqlConfig,
			sql:      "CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN SET @a=1; SET @b=2; END;\nSELECT 2;",
			wantHead: "CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN SET @a=1; SET @b=2; END",
		},
		{
			name:     "pg dollar quote 函数体",
			cfg:      testPgConfig,
			sql:      "CREATE OR REPLACE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;\nSELECT 2;",
			wantHead: "CREATE OR REPLACE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql",
		},
		{
			name:     "mssql DECLARE 变量与后续块同批",
			cfg:      testMssqlConfig,
			sql:      "DECLARE @i INT; WHILE @i < 10 BEGIN SET @i = @i + 1; END;\nSELECT 4;",
			wantHead: "DECLARE @i INT; WHILE @i < 10 BEGIN SET @i = @i + 1; END",
		},
		{
			name:     "mysql IF 函数不误入块",
			cfg:      testMysqlConfig,
			sql:      "SELECT IF(a, 1, 2) FROM t;\nSELECT 2;",
			wantHead: "SELECT IF(a, 1, 2) FROM t",
		},
		{
			name:     "mysql IF 字符串含 THEN 不误入块",
			cfg:      testMysqlConfig,
			sql:      "SELECT IF(a, 'THEN', 1) FROM t;\nSELECT 2;",
			wantHead: "SELECT IF(a, 'THEN', 1) FROM t",
		},
		{
			name:     "mysql IF 条件字符串含分隔符与 THEN",
			cfg:      testMysqlConfig,
			sql:      "CREATE PROCEDURE p() BEGIN IF x = ';THEN' THEN SELECT 1; END IF; END;\nSELECT 2;",
			wantHead: "CREATE PROCEDURE p() BEGIN IF x = ';THEN' THEN SELECT 1; END IF; END",
		},
		{
			name:     "pg BEGIN TRANSACTION 分号分隔",
			cfg:      testPgConfig,
			sql:      "BEGIN /* c */ TRANSACTION;\nSELECT 1;",
			wantHead: "BEGIN /* c */ TRANSACTION",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SplitStatements(tc.sql, tc.cfg, ';')
			if err != nil {
				t.Fatalf("切割失败: %v", err)
			}
			if len(got) != 2 {
				t.Fatalf("期望切成 2 条, got=%d: %q", len(got), got)
			}
			if got[0] != tc.wantHead {
				t.Fatalf("第一条不符:\n got=%q\nwant=%q", got[0], tc.wantHead)
			}
			if !strings.HasPrefix(got[1], "SELECT") {
				t.Fatalf("第二条应为后续查询: %q", got[1])
			}
			// 流式逐字节/小分块结果必须与一次性切割一致（等待边界重扫逻辑回归锁）
			for _, chunkSize := range []int{1, 5} {
				scanner := NewStatementScanner(tc.cfg, ';')
				var streamed []string
				for i := 0; i < len(tc.sql); i += chunkSize {
					end := min(i+chunkSize, len(tc.sql))
					stmts, err := scanner.Feed(tc.sql[i:end])
					if err != nil {
						t.Fatalf("chunk=%d 流式切割失败: %v", chunkSize, err)
					}
					streamed = append(streamed, stmts...)
				}
				rest, err := scanner.Finish()
				if err != nil {
					t.Fatalf("chunk=%d 收尾失败: %v", chunkSize, err)
				}
				streamed = append(streamed, rest...)
				if strings.Join(streamed, "\x00") != strings.Join(got, "\x00") {
					t.Fatalf("chunk=%d 流式与一次性不一致:\n got=%q\nwant=%q", chunkSize, streamed, got)
				}
			}
		})
	}
}

// TestScannerChunkedLineComment 行注释跨 Feed 块边界时必须停在注释起始处等待换行，
// 不能把注释内容当代码扫描（注释里的分号/写语句不得产出语句）。
func TestScannerChunkedLineComment(t *testing.T) {
	scanner := NewStatementScanner(testMysqlConfig, ';')
	var got []string
	for _, chunk := range []string{"SELECT 1; -- comm", "ent DELETE FROM secret;\n", "SELECT 2;"} {
		stmts, err := scanner.Feed(chunk)
		if err != nil {
			t.Fatalf("Feed 失败: %v", err)
		}
		got = append(got, stmts...)
	}
	rest, err := scanner.Finish()
	if err != nil {
		t.Fatalf("Finish 失败: %v", err)
	}
	got = append(got, rest...)
	want := []string{"SELECT 1", "-- comment DELETE FROM secret;\nSELECT 2"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("跨块行注释切割错误:\n got=%q\nwant=%q", got, want)
	}
}

// TestScannerChunkedAmbiguousCommentStart 块边界落在 '--' / '/*' 中间或行注释尾部无换行时，
// 必须等待后续块再判定（不得提前把 '-' 当运算符或把注释当代码）。
func TestScannerChunkedAmbiguousCommentStart(t *testing.T) {
	chunks := []string{"SELECT 1 -", "- c\nFROM t;", "SELECT /* a", "b */ 2;"}
	scanner := NewStatementScanner(testPgConfig, ';')
	var got []string
	for _, chunk := range chunks {
		stmts, err := scanner.Feed(chunk)
		if err != nil {
			t.Fatalf("Feed 失败: %v", err)
		}
		got = append(got, stmts...)
	}
	rest, err := scanner.Finish()
	if err != nil {
		t.Fatalf("Finish 失败: %v", err)
	}
	got = append(got, rest...)
	want := []string{"SELECT 1 -- c\nFROM t", "SELECT /* ab */ 2"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("歧义块边界处理错误:\n got=%q\nwant=%q", got, want)
	}
}
