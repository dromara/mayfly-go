package sqlutil

import (
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/mssql"
	"mayfly-go/internal/db/dbm/sqlparser/mysql"
	"mayfly-go/internal/db/dbm/sqlparser/oracle"
	"mayfly-go/internal/db/dbm/sqlparser/pgsql"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
)

func parseMySQLRefs(t *testing.T, sql string) []ColumnRef {
	t.Helper()
	stmt, err := (&mysql.MysqlParser{}).Parse(sql)
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	if stmt == nil {
		t.Fatalf("parse %q returned nil stmt", sql)
	}
	return StatementColumnRefs(stmt, mysql.Config)
}

func containsRef(refs []ColumnRef, table, column string) bool {
	for _, ref := range refs {
		if ref.Table == table && ref.Column == column {
			return true
		}
	}
	return false
}

// TestStatementColumnRefsResolvesJoinAliases 多表 JOIN 下列引用必须解析到真实表名：
// 同名列（u.phone / o.phone）归属各自表，不能再把别名或整条语句表清单混成一处判定。
func TestStatementColumnRefsResolvesJoinAliases(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT u.phone, o.amount, COUNT(o.id) AS cnt FROM t_user u JOIN t_order o ON o.user_id = u.id WHERE u.active = 1 ORDER BY u.phone")
	for _, want := range []ColumnRef{
		{Table: "t_user", Column: "phone"},
		{Table: "t_order", Column: "amount"},
		{Table: "t_order", Column: "id"},
		{Table: "t_order", Column: "user_id"},
		{Table: "t_user", Column: "id"},
		{Table: "t_user", Column: "active"},
	} {
		if !containsRef(refs, want.Table, want.Column) {
			t.Errorf("missing resolved ref %+v in %+v", want, refs)
		}
	}
	if containsRef(refs, "t_order", "phone") {
		t.Errorf("u.phone must not be attributed to t_order: %+v", refs)
	}
	if containsRef(refs, "t_user", "amount") {
		t.Errorf("o.amount must not be attributed to t_user: %+v", refs)
	}
}

// TestStatementColumnRefsKeepsUnqualifiedRefUnattributed 未限定的裸列名无法确定归属，
// 必须保持 Table 为空（由调用方按整条语句表清单保守判定），不能猜成第一张表。
func TestStatementColumnRefsKeepsUnqualifiedRefUnattributed(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT phone FROM t_user u JOIN t_order o ON o.user_id = u.id")
	if !containsRef(refs, "", "phone") {
		t.Errorf("unqualified phone must keep empty table, got %+v", refs)
	}
	if containsRef(refs, "t_user", "phone") || containsRef(refs, "t_order", "phone") {
		t.Errorf("unqualified phone must not be attributed to a guessed table, got %+v", refs)
	}
}

// TestStatementColumnRefsResolvesSchemaQualifiedAndQuoted 带 schema 与引用符的限定列也要归属到表名。
func TestStatementColumnRefsResolvesSchemaQualifiedAndQuoted(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT `u`.`phone`, db.t_order.`amount` FROM t_user `u` JOIN db.t_order o ON db.t_order.user_id = `u`.id")
	if !containsRef(refs, "t_user", "phone") {
		t.Errorf("quoted alias u.phone should resolve to t_user.phone: %+v", refs)
	}
	if !containsRef(refs, "t_order", "amount") {
		t.Errorf("schema.table.column should resolve to t_order.amount: %+v", refs)
	}
}

// TestStatementColumnRefsResolvesCorrelatedSubquery 子查询内层列归属内层表，
// 相关列（u.phone）穿透到外层作用域解析，不能整体留空或串到错的表。
func TestStatementColumnRefsResolvesCorrelatedSubquery(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT u.id FROM t_user u WHERE EXISTS (SELECT 1 FROM t_order o WHERE o.phone = u.phone)")
	if !containsRef(refs, "t_order", "phone") {
		t.Errorf("o.phone inside subquery should resolve to t_order.phone: %+v", refs)
	}
	if !containsRef(refs, "t_user", "phone") {
		t.Errorf("correlated u.phone should resolve to outer t_user.phone: %+v", refs)
	}
}

// TestStatementColumnRefsCoversUnionBranchConditions 集合操作各分支的 WHERE/JOIN 条件也要收集，
// 不能只收投影列（否则分支条件里的受保护列会漏掉）。
func TestStatementColumnRefsCoversUnionBranchConditions(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT u.id FROM t_user u WHERE u.id = 1 UNION SELECT o.id FROM t_order o WHERE o.phone = '1'")
	if !containsRef(refs, "t_order", "phone") {
		t.Errorf("union branch WHERE ref t_order.phone missing: %+v", refs)
	}
}

// TestStatementColumnRefsInsertDoesNotAttributeSourceToTarget INSERT…SELECT 的来源列
// 不能错归到写入目标表：否则来源表列保护会漏判，或目标表同名列表规则误拦来源列。
func TestStatementColumnRefsInsertDoesNotAttributeSourceToTarget(t *testing.T) {
	refs := parseMySQLRefs(t, "INSERT INTO t_order (amount) SELECT u.phone FROM t_user u WHERE u.id = 1")
	if !containsRef(refs, "t_order", "amount") {
		t.Errorf("target insert column must belong to target table: %+v", refs)
	}
	if containsRef(refs, "t_order", "phone") {
		t.Errorf("source column phone must not be attributed to target table t_order: %+v", refs)
	}
	if !containsRef(refs, "", "phone") {
		t.Errorf("source column phone should stay unattributed for conservative judging: %+v", refs)
	}
}

// TestStatementColumnRefsDerivedTableAliasStaysConservative 派生表别名无法解析到物理表，
// 限定列必须回落为空归属（fail-closed），不能把别名当作表名。
func TestStatementColumnRefsDerivedTableAliasStaysConservative(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT d.phone FROM (SELECT phone FROM t_order) d")
	if !containsRef(refs, "", "phone") {
		t.Errorf("derived table alias column must stay unattributed, got %+v", refs)
	}
}

// TestStatementColumnRefsUpdateSetTarget 单表 UPDATE 的 SET 列归属目标表；
// 多表 UPDATE 中限定列按别名解析，未限定 SET 列保持归属未知。
func TestStatementColumnRefsUpdateSetTarget(t *testing.T) {
	refs := parseMySQLRefs(t, "UPDATE t_order SET amount = 1 WHERE id = 2")
	if !containsRef(refs, "t_order", "amount") {
		t.Errorf("single-table UPDATE SET column must belong to target table: %+v", refs)
	}
	if !containsRef(refs, "t_order", "id") {
		t.Errorf("single-table UPDATE WHERE column must resolve to target alias/table: %+v", refs)
	}

	multiRefs := parseMySQLRefs(t, "UPDATE t_order o JOIN t_user u ON u.id = o.user_id SET o.amount = u.balance WHERE u.id = 1")
	if !containsRef(multiRefs, "t_order", "amount") {
		t.Errorf("qualified SET o.amount must resolve to t_order.amount: %+v", multiRefs)
	}
	if !containsRef(multiRefs, "t_user", "balance") {
		t.Errorf("SET value u.balance must resolve to t_user.balance: %+v", multiRefs)
	}

	ambiguousRefs := parseMySQLRefs(t, "UPDATE t_order o JOIN t_user u ON u.id = o.user_id SET amount = 1 WHERE u.id = 1")
	if containsRef(ambiguousRefs, "t_order", "amount") || containsRef(ambiguousRefs, "t_user", "amount") {
		t.Errorf("unqualified multi-table SET column must stay unattributed: %+v", ambiguousRefs)
	}
	if !containsRef(ambiguousRefs, "", "amount") {
		t.Errorf("unqualified multi-table SET column should be emitted with empty table: %+v", ambiguousRefs)
	}

	// 带引用符的点分 SET 列必须逐段解码，不能被整体 Unquote 破坏点分边界
	quotedRefs := parseMySQLRefs(t, "UPDATE t_order o JOIN t_user u ON u.id = o.user_id SET `o`.`amount` = u.balance WHERE u.id = 1")
	if !containsRef(quotedRefs, "t_order", "amount") {
		t.Errorf("quoted qualified SET o.amount must resolve to t_order.amount: %+v", quotedRefs)
	}
	if !containsRef(quotedRefs, "t_user", "balance") {
		t.Errorf("SET value u.balance must resolve to t_user.balance: %+v", quotedRefs)
	}
}

// TestScanColumnRefsSkipsLiteralsCommentsFunctionsAndAliases 文本扫描不得把
// 字符串字面量、注释、函数名、AS 别名与结构关键字当列引用；真实列引用必须保留。
func TestScanColumnRefsSkipsLiteralsCommentsFunctionsAndAliases(t *testing.T) {
	scope := newTableScope([]sqlstmt.TableRef{{Name: "t_user", Alias: "u"}}, nil)
	refs := scanColumnRefs("CONCAT('secret_col', u.name) AS display, MAX(u.phone) AS cnt, CASE WHEN u.active = 1 THEN 'x' ELSE 'y' END", scope, mysql.Config)
	for _, want := range []ColumnRef{
		{Table: "t_user", Column: "name"},
		{Table: "t_user", Column: "phone"},
		{Table: "t_user", Column: "active"},
	} {
		if !containsRef(refs, want.Table, want.Column) {
			t.Errorf("missing real column ref %+v in %+v", want, refs)
		}
	}
	forbidden := []string{"secret_col", "display", "cnt", "concat", "max", "case", "when", "then", "else", "end"}
	for _, ref := range refs {
		for _, name := range forbidden {
			if strings.EqualFold(ref.Column, name) {
				t.Errorf("non-column token %q must not be emitted as a column ref: %+v", ref.Column, refs)
			}
		}
	}

	// 行注释/块注释内容不得产出列引用；a--b 这类算术语义不能把后面的列吞掉
	commented := scanColumnRefs("u.id -- secret_comment\n + u.phone /* another_secret */", scope, mysql.Config)
	if !containsRef(commented, "t_user", "id") || !containsRef(commented, "t_user", "phone") {
		t.Errorf("real columns around comments must be kept: %+v", commented)
	}
	if containsRef(commented, "", "secret_comment") || containsRef(commented, "", "another_secret") {
		t.Errorf("comment content must not be emitted as column refs: %+v", commented)
	}
	if arith := scanColumnRefs("a--b", nil, mysql.Config); !containsRef(arith, "", "b") {
		t.Errorf("a--b must not be treated as a line comment: %+v", arith)
	}

	// 引号标识符保留，AS 后的引号别名跳过
	quoted := scanColumnRefs("`u`.`phone` AS `display_name`", scope, mysql.Config)
	if !containsRef(quoted, "t_user", "phone") || containsRef(quoted, "", "display_name") {
		t.Errorf("quoted identifier/alias handling broken: %+v", quoted)
	}

	// MySQL 反斜杠转义由方言能力表描述：转义引号后的真实列仍须保留
	backslash := scanColumnRefs("CONCAT('it\\'s', u.phone)", scope, mysql.Config)
	if !containsRef(backslash, "t_user", "phone") {
		t.Errorf("column after backslash-escaped string literal must be kept: %+v", backslash)
	}
}

// TestStatementColumnRefsIgnoresExpressionNoise 结构化 SELECT 的表达式列项：
// 字面量/函数名/别名不进列引用，参数里的真实列仍需收集。
func TestStatementColumnRefsIgnoresExpressionNoise(t *testing.T) {
	refs := parseMySQLRefs(t, "SELECT CONCAT('phone', name) AS display FROM t_user")
	if !containsRef(refs, "t_user", "name") {
		t.Errorf("real argument column name missing: %+v", refs)
	}
	for _, ref := range refs {
		if strings.EqualFold(ref.Column, "phone") || strings.EqualFold(ref.Column, "display") || strings.EqualFold(ref.Column, "concat") {
			t.Errorf("literal/alias/function must not be emitted as column refs: %+v", refs)
		}
	}

	funcRefs := parseMySQLRefs(t, "SELECT MAX(phone) AS cnt FROM t_user")
	if !containsRef(funcRefs, "t_user", "phone") {
		t.Errorf("function argument column must be kept: %+v", funcRefs)
	}
	for _, ref := range funcRefs {
		if strings.EqualFold(ref.Column, "max") || strings.EqualFold(ref.Column, "cnt") {
			t.Errorf("function name/alias must not be emitted as column refs: %+v", funcRefs)
		}
	}
}

// TestScanColumnRefsUsesDialectRegions 文本扫描的字符串/注释边界按方言能力表判定：
// 方言专属字面量内容不产出列引用；注释与运算符按方言语义区分；双引号按潜在标识符保守提取。
func TestScanColumnRefsUsesDialectRegions(t *testing.T) {
	scope := newTableScope([]sqlstmt.TableRef{{Name: "t_user", Alias: "u"}}, nil)

	// PostgreSQL dollar-quote 内容里的词不是列引用
	pgRefs := scanColumnRefs("CONCAT($$it's secret_col$$, u.phone)", scope, pgsql.Config)
	if !containsRef(pgRefs, "t_user", "phone") || containsRef(pgRefs, "", "secret_col") {
		t.Errorf("pg dollar-quote content must not be emitted as column refs: %+v", pgRefs)
	}

	// PG 嵌套块注释直到最外层闭合；# 在 PG 是运算符而不是注释
	nested := scanColumnRefs("u.id /* outer /* inner */ still_comment */ + u.phone", scope, pgsql.Config)
	if !containsRef(nested, "t_user", "id") || !containsRef(nested, "t_user", "phone") {
		t.Errorf("real columns around nested comment must be kept: %+v", nested)
	}
	if containsRef(nested, "", "still_comment") || containsRef(nested, "", "inner") {
		t.Errorf("nested comment content must not be emitted: %+v", nested)
	}
	hashOp := scanColumnRefs("u.id # u.phone", scope, pgsql.Config)
	if !containsRef(hashOp, "t_user", "id") || !containsRef(hashOp, "t_user", "phone") {
		t.Errorf("pg # is an operator, not a comment: %+v", hashOp)
	}

	// MySQL # 是行注释
	mysqlHash := scanColumnRefs("u.id # secret_col\n + u.phone", scope, mysql.Config)
	if !containsRef(mysqlHash, "t_user", "id") || !containsRef(mysqlHash, "t_user", "phone") || containsRef(mysqlHash, "", "secret_col") {
		t.Errorf("mysql # comment handling broken: %+v", mysqlHash)
	}

	// Oracle q-quote 内容里的引号与词都是字面量
	oracleRefs := scanColumnRefs(`NVL(q'[it's secret_col]', u.phone)`, scope, oracle.Config)
	if !containsRef(oracleRefs, "t_user", "phone") || containsRef(oracleRefs, "", "secret_col") || containsRef(oracleRefs, "", "it") {
		t.Errorf("oracle q-quote content must not be emitted: %+v", oracleRefs)
	}

	// PG E'...' 前缀不是列引用
	escRefs := scanColumnRefs(`CONCAT(E'it\'s secret_col', u.phone)`, scope, pgsql.Config)
	if !containsRef(escRefs, "t_user", "phone") || containsRef(escRefs, "", "e") || containsRef(escRefs, "", "secret_col") {
		t.Errorf("pg escape string prefix/content must not be emitted: %+v", escRefs)
	}

	// MySQL 双引号默认字符串，ANSI_QUOTES 下是标识符：保守提取为列引用
	ansi := scanColumnRefs(`"secret_col" + u.phone`, scope, mysql.Config)
	if !containsRef(ansi, "t_user", "secret_col") || !containsRef(ansi, "t_user", "phone") {
		t.Errorf("double-quoted content must stay conservatively extracted: %+v", ansi)
	}

	// MSSQL 方括号标识符保留，`]]` 双写还原为单个 `]`
	bracket := scanColumnRefs(`[u].[phone] + [a]]b]`, scope, mssql.Config)
	if !containsRef(bracket, "t_user", "phone") || !containsRef(bracket, "t_user", "a]b") {
		t.Errorf("bracket quoted identifier decoding broken: %+v", bracket)
	}

	// MySQL 反引号双写转义同样由方言能力表统一解码
	backtick := scanColumnRefs("`a``b`", nil, mysql.Config)
	if !containsRef(backtick, "", "a`b") {
		t.Errorf("backtick escaped identifier decoding broken: %+v", backtick)
	}
}

// TestStatementColumnRefsWithDialectParsers 方言解析器产生的表达式文本同样按方言词法扫描，
// 避免把方言字面量内容误报成列引用或吞掉真实列。
func TestStatementColumnRefsWithDialectParsers(t *testing.T) {
	pgStmt, err := (&pgsql.PgsqlParser{}).Parse("SELECT u.id, CONCAT($$it's secret_col$$, u.phone) AS body FROM t_user u")
	if err != nil || pgStmt == nil {
		t.Fatalf("parse pg sql: %v", err)
	}
	pgRefs := StatementColumnRefs(pgStmt, pgsql.Config)
	if !containsRef(pgRefs, "t_user", "id") || !containsRef(pgRefs, "t_user", "phone") || containsRef(pgRefs, "", "secret_col") {
		t.Errorf("pg expression refs wrong: %+v", pgRefs)
	}

	oracleStmt, err := (&oracle.OracleParser{}).Parse(`SELECT u.id, NVL(q'[it's secret_col]', u.phone) AS body FROM t_user u`)
	if err != nil || oracleStmt == nil {
		t.Fatalf("parse oracle sql: %v", err)
	}
	oracleRefs := StatementColumnRefs(oracleStmt, oracle.Config)
	if !containsRef(oracleRefs, "t_user", "id") || !containsRef(oracleRefs, "t_user", "phone") || containsRef(oracleRefs, "", "secret_col") {
		t.Errorf("oracle expression refs wrong: %+v", oracleRefs)
	}
}
