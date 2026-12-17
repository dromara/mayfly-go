package sqlite

import (
	"fmt"
	"strings"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlite"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/pkg/errorx"

	"github.com/spf13/cast"
)

var _ dbi.Dialect = (*SQLiteDialect)(nil)

var sqliteQuoter = dbi.Quoter{
	IdentQuoting: sqlite.Config.IdentQuoting,
	IsReserved:   dbi.AlwaysReserve,
}

type SQLiteDialect struct {
	dbi.DefaultDialect

	di *dbi.DbInfo
}

// Quoter 输出侧首选双引号，输入侧解码按 SQLiteConfig 兼容 `x` / "x" / [x] 并还原双写转义
func (sd *SQLiteDialect) Quoter() dbi.Quoter {
	return sqliteQuoter
}

// GetSQLParser 使用 SQLite 自己的解析器：语法骨架各方言共用，但引用符形态（`x` / "x" / [x]）
// 与字符串反斜杠语义必须按 SQLiteConfig 词法化，否则引用名在解析阶段不被识别、表名列名提取失真。
// 由本方言显式选择解析器（dbi通用层不依赖任何具体方言）
func (sd *SQLiteDialect) GetSQLParser() sqlparser.SQLParser {
	return new(sqlite.SqliteParser)
}

func (sd *SQLiteDialect) CopyTable(copy *dbi.DbCopyTable) error {
	tableName := copy.TableName
	quote := sd.Quoter().QuoteIdent

	// 生成新表名,为老表明+_copy_时间戳
	newTableName := dbi.CopyTableNewName(tableName)

	// 直接从 sqlite_master 逐行取建表/建索引语句（每行即一条完整语句，不拼接后切割，
	// 也不含触发器：触发器名库级唯一且语义绑定源表，复制会冲突或误作用于源表），
	// 再按 token 重写表名/索引名（兼容 `x` / "x" / [x] / 裸名各种存储形态）
	_, rows, err := sd.di.Query("select sql from sqlite_master where tbl_name = ? and type in ('table', 'index') and sql is not null order by case type when 'table' then 0 else 1 end", tableName)
	if err != nil {
		return err
	}
	var statements []string
	for _, row := range rows {
		stmt := strings.TrimSpace(cast.ToString(row["sql"]))
		if stmt == "" {
			continue
		}
		rewritten, include := sd.rewriteCopyStatement(stmt, newTableName)
		if include {
			statements = append(statements, rewritten)
		}
	}
	if len(statements) == 0 {
		return errorx.NewBizf("table [%s] not found", tableName)
	}
	for _, stmt := range statements {
		if _, err := sd.di.Exec(stmt); err != nil {
			return err
		}
	}

	if !copy.CopyData {
		return nil
	}
	// 显式列清单：目标表由原 DDL 重建，可能含生成列；生成列不可显式插入，
	// 且显式列清单避免列顺序/数量失配
	columns, err := sd.di.Metadata().GetColumns(tableName)
	if err != nil {
		return err
	}
	columnNames := make([]string, 0, len(columns))
	for _, column := range columns {
		if column.IsGenerated {
			continue
		}
		columnNames = append(columnNames, quote(column.ColumnName))
	}
	if len(columnNames) == 0 {
		return errorx.NewBizf("table [%s] has no insertable columns", tableName)
	}
	colList := strings.Join(columnNames, ", ")
	if _, err := sd.di.Exec(fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s", quote(newTableName), colList, colList, quote(tableName))); err != nil {
		return err
	}
	return nil
}

// rewriteCopyStatement 重写复制表的 DDL 语句：
//   - CREATE TABLE：仅替换表名标识符；
//   - CREATE [UNIQUE] INDEX：索引名追加新表名前缀（SQLite 索引名库级唯一），并替换 ON 后的表名；
//   - CREATE TRIGGER：跳过（触发器名库级唯一且语义绑定源表）。
//
// 全程用方言词法 token 定位名称位，不做字符串前缀匹配，兼容各种引用符形态。
func (sd *SQLiteDialect) rewriteCopyStatement(stmt, newTableName string) (string, bool) {
	tokens := tokenizer.New(stmt, sqlite.Config).Tokens
	if len(tokens) == 0 || !tokens[0].IsKeyword("CREATE") {
		return stmt, true
	}
	typeIdx := -1
	for i := 1; i < len(tokens); i++ {
		if sqliteDDLWord(tokens[i], "TABLE", "INDEX", "TRIGGER", "VIEW") {
			typeIdx = i
			break
		}
	}
	if typeIdx < 0 {
		return stmt, true
	}
	quote := sd.Quoter().QuoteIdent
	switch strings.ToUpper(tokens[typeIdx].Value) {
	case "TRIGGER", "VIEW":
		return "", false
	case "TABLE":
		nameTok, ok := nextSQLiteNameToken(tokens, typeIdx+1)
		if !ok {
			return stmt, true
		}
		return spliceSQLiteToken(stmt, nameTok, quote(newTableName)), true
	case "INDEX":
		nameTok, ok := nextSQLiteNameToken(tokens, typeIdx+1)
		if !ok {
			return stmt, true
		}
		onIdx := -1
		for i := typeIdx + 1; i < len(tokens); i++ {
			if tokens[i].IsKeyword("ON") {
				onIdx = i
				break
			}
		}
		if onIdx < 0 {
			return stmt, true
		}
		tableTok, ok := nextSQLiteNameToken(tokens, onIdx+1)
		if !ok {
			return stmt, true
		}
		oldIndexName := sd.Quoter().UnquoteIdent(nameTok.Value)
		// 两个替换点彼此独立：先替换靠后的表名，再替换靠前的索引名，避免偏移失效
		result := spliceSQLiteToken(stmt, tableTok, quote(newTableName))
		result = spliceSQLiteToken(result, nameTok, quote(newTableName+"_"+oldIndexName))
		return result, true
	}
	return stmt, true
}

// sqliteDDLWord 匹配 DDL 对象类型词（TRIGGER 未登记为全局关键字，可能是标识符 token，
// 故按值大小写不敏感比较，不依赖词法类型）
func sqliteDDLWord(tok tokenizer.Token, words ...string) bool {
	if tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenIdentifier {
		return false
	}
	upper := strings.ToUpper(tok.Value)
	for _, word := range words {
		if upper == word {
			return true
		}
	}
	return false
}

// nextSQLiteNameToken 从 start 起找到名称 token（跳过 IF/NOT/EXISTS 修饰），
// 若为 schema.name 形态则取点号后的末段名称。
func nextSQLiteNameToken(tokens []tokenizer.Token, start int) (tokenizer.Token, bool) {
	i := start
	for i < len(tokens) && tokens[i].IsKeyword("IF", "NOT", "EXISTS") {
		i++
	}
	if i >= len(tokens) || !isSQLiteNameToken(tokens[i]) {
		return tokenizer.Token{}, false
	}
	for i+2 < len(tokens) && tokens[i+1].Value == "." && isSQLiteNameToken(tokens[i+2]) {
		i += 2
	}
	return tokens[i], true
}

func isSQLiteNameToken(tok tokenizer.Token) bool {
	return tok.Type == tokenizer.TokenIdentifier || tok.Type == tokenizer.TokenKeyword
}

// spliceSQLiteToken 用 replacement 替换 stmt 中 tok 对应的原文区间。
func spliceSQLiteToken(stmt string, tok tokenizer.Token, replacement string) string {
	if tok.Pos < 0 || tok.Pos > tok.End || tok.End > len(stmt) {
		return stmt
	}
	return stmt[:tok.Pos] + replacement + stmt[tok.End:]
}

func (sd *SQLiteDialect) GetDumpTxnWrapper() dbi.DumpTxnWrapper {
	return new(DumpTxnWrapper)
}

// GetSQLSplitter sqlite切割器：反斜杠为普通字符（若按mysql语义会把 '\' 误判为转义引号导致后续语句被吞），
// 并兼容 mysql 形态的反引号与方括号引用标识符
func (sd *SQLiteDialect) GetSQLSplitter() sqlparser.SQLSplitter {
	return sqlparser.NewSplitter(sqlite.Config)
}

func (sd *SQLiteDialect) GetSQLGenerator() dbi.SQLGenerator {
	return &SQLGenerator{
		DefaultSQLGenerator: dbi.DefaultSQLGenerator{QuoterFn: sd.Quoter},
		dialect:             sd,
	}
}

// 编译期契约：解析 / 分页改写 / 语句分类三者缺一不可。
// 历史实现把它们做成「可选能力 + 类型断言 + 默认 LIMIT 回退」，漏实现时运行期会静默
// 生成非法 SQL（Oracle/MSSQL 不支持 LIMIT）；现收敛为必需方法，缺实现直接编译失败。
var _ sqlparser.SQLParser = (*sqlite.SqliteParser)(nil)
