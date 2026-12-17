package sqlparser_test

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

var updateClassifyCases = flag.Bool("update-classify", false, "把复杂 SQL 准确性语料导出到 testdata/classify_cases.json")

type classifyCaseJSON struct {
	Name     string `json:"name"`
	DBType   string `json:"dbType"`
	SQL      string `json:"sql"`
	StmtType string `json:"stmtType"`
	IsQuery  bool   `json:"isQuery"`
}

// TestExportClassifyCases 把 TestComplexSQLAccuracy 的语料导出成跨语言契约。
//
// 目的：同一批语料同时驱动「后端 Go 断言」与「前端 TS 的 isQueryStatement 断言」，
// 任一侧漂移都会立刻变红（避免再出现"后端只读、前端写入"这类分叉）。
// 用法：go test ./internal/db/dbm/sqlparser/ -run TestExportClassifyCases -update-classify
func TestExportClassifyCases(t *testing.T) {
	if !*updateClassifyCases {
		t.Skip("use -update-classify to regenerate testdata/classify_cases.json")
	}
	const path = "testdata/classify_cases.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	var doc struct {
		Comment json.RawMessage    `json:"_comment"`
		Cases   []classifyCaseJSON `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse contract: %v", err)
	}

	// 幂等：先移除上一次导出的 acc-* 条目，再按当前语料重写（否则规则调整后旧值不会更新）
	kept := make([]classifyCaseJSON, 0, len(doc.Cases))
	for _, c := range doc.Cases {
		if strings.HasPrefix(c.Name, "acc-") {
			continue
		}
		kept = append(kept, c)
	}
	doc.Cases = kept

	seen := make(map[string]bool, len(doc.Cases))
	for _, c := range doc.Cases {
		seen[c.DBType+"|"+c.SQL] = true
	}

	sets := []struct {
		dbType string
		cases  []accuracyCase
	}{
		{"mysql", append(append([]accuracyCase{}, accMy...), accCommon...)},
		{"postgres", append(append([]accuracyCase{}, accPg...), accCommon...)},
		{"oracle", append(append([]accuracyCase{}, accOr...), accCommon...)},
		{"dm", append(append([]accuracyCase{}, accOr...), accCommon...)},
		{"mssql", append(append([]accuracyCase{}, accMs...), accCommon...)},
		{"sqlite", append(append([]accuracyCase{}, accSl...), accCommon...)},
		{"clickhouse", append(append([]accuracyCase{}, accCh...), accCommon...)},
	}
	added := 0
	for _, set := range sets {
		for i, c := range set.cases {
			key := set.dbType + "|" + c.sql
			if seen[key] {
				continue
			}
			seen[key] = true
			doc.Cases = append(doc.Cases, classifyCaseJSON{
				Name:     fmt.Sprintf("acc-%s-%d", set.dbType, i),
				DBType:   set.dbType,
				SQL:      c.sql,
				StmtType: string(c.wantType),
				IsQuery:  isQueryExpected(c.sql, c.wantType),
			})
			added++
		}
	}

	out, err := json.MarshalIndent(doc, "", "    ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Logf("exported %d new cases (total %d)", added, len(doc.Cases))
}

// classifyQueryCfg 覆盖各方言引号/注释能力的合并词法配置，供 isQueryExpected 推演前端判定
var classifyQueryCfg = tokenizer.DialectConfig{
	IdentQuoting: tokenizer.IdentQuoting{
		Prefix: '"', Suffix: '"', BacktickAsIdentifier: true, DoubleQuoteAsIdentifier: true, BracketQuote: true,
	},
	BackslashEscape:            true,
	HashLineComment:            true,
	DollarQuote:                true,
	AltQuoteLiteral:            true,
	EscapeStringPrefix:         true,
	NestedBlockComment:         true,
	ExecutableComment:          true,
	LineCommentNeedsWhitespace: true,
}

// isQueryExpected 推演前端 isQueryStatement 的期望值（前端只读集合 + 隐藏写降级），
// 与 frontend core/sqlKind.ts 同口径：
//   - 跳过前导括号后取首词；首词 ∈ {select,with,table,values,show,explain,describe,desc}；
//   - with/select 体内代码区存在内嵌写（INSERT/DELETE/非锁 UPDATE/INTO/MERGE INTO）→ 假；
//   - explain 会真执行内层（ANALYZE，括号选项 ANALYZE false/off/0 除外）→ 假；
//   - other-read 中只有 show/desc/explain(非 ANALYZE)/pragma 算查询。
func isQueryExpected(sql string, typ sqlstmt.StmtType) bool {
	toks := tokenizer.New(sql, classifyQueryCfg).Tokens
	i := 0
	for i < len(toks) && (toks[i].Value == "(" || toks[i].Value == ";") {
		i++
	}
	if i >= len(toks) || toks[i].IsEOF() {
		return false
	}
	first := strings.ToLower(toks[i].Value)
	switch typ {
	case sqlstmt.StmtTypeSelect:
		switch first {
		case "with", "select":
			return !hasEmbeddedWriteTokens(toks, i)
		}
		return true
	case sqlstmt.StmtTypeOtherRead:
		switch first {
		case "show", "describe", "desc", "table", "pragma":
			// PRAGMA 是 sqlite 的只读扩展词（前端 dialect 能力位 queryStatementKeywords 含它）
			return true
		case "explain":
			// EXPLAIN ANALYZE 会真执行内层语句；括号选项 ANALYZE false/off/0 显式关闭
			_, analyze := tokenizer.ExplainInnerStart(toks, i)
			return !analyze
		}
		return false
	}
	return false
}

// isQuotedTokenValue 引用标识符/字符串的原文带引号（不参与关键字匹配）
func isQuotedTokenValue(tok tokenizer.Token) bool {
	if tok.Type == tokenizer.TokenString {
		return true
	}
	if tok.Type != tokenizer.TokenIdentifier || tok.Value == "" {
		return false
	}
	switch tok.Value[0] {
	case '"', '`', '[':
		return true
	}
	return false
}

// hasEmbeddedWriteTokens 与后端 scanEmbeddedWriteRange / 前端 hasEmbeddedWrite 同口径：
// 扫描代码区 token，遇 INSERT/DELETE/INTO/非锁 UPDATE/MERGE INTO 即判内嵌写。
func hasEmbeddedWriteTokens(toks []tokenizer.Token, from int) bool {
	var prev1, prev2, prev3 string
	for i := from; i < len(toks); i++ {
		tok := toks[i]
		if tok.IsEOF() || tok.Value == ";" {
			break
		}
		if (tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenIdentifier) || isQuotedTokenValue(tok) {
			prev3, prev2, prev1 = prev2, prev1, ""
			continue
		}
		upper := strings.ToUpper(tok.Value)
		switch upper {
		case "INSERT", "DELETE", "INTO":
			return true
		case "UPDATE":
			isLock := prev1 == "FOR" || (prev1 == "KEY" && prev2 == "NO" && prev3 == "FOR")
			if !isLock {
				return true
			}
		case "MERGE":
			if i+1 < len(toks) && toks[i+1].IsKeyword("INTO") {
				return true
			}
		}
		prev3, prev2, prev1 = prev2, prev1, upper
	}
	return false
}
