package mysql

import (
	"slices"
	"strings"

	"mayfly-go/internal/db/dbm/sqlparser/base"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
)

// Parser MySQL 方言 SQL 解析器。
//
// SELECT / 表引用 / JOIN / 分页 / 层次与锁子句 / UPDATE / DELETE / SET 赋值都由 base 骨架实现一次；
// MySQL 真正特有的部分只有：REPLACE INTO、INSERT IGNORE、ON DUPLICATE KEY UPDATE、SHOW，
// 以及已在能力表（ExtraKeywords）登记的 STRAIGHT_JOIN 连接词
type Parser struct {
	*base.Lexer
}

// NewParser 创建 MySQL 解析器
func newParser(sql string) *Parser {
	return &Parser{Lexer: base.NewLexer(sql, Config)}
}

// Parse 解析单条 SQL 语句
func (p *Parser) Parse() (sqlstmt.Stmt, error) {
	p.SkipSemicolons()
	if p.Current().IsEOF() {
		return nil, nil
	}
	return p.parseStatement(), nil
}

func (p *Parser) parseStatement() sqlstmt.Stmt {
	switch tok := p.Current(); {
	case tok.IsKeyword("INSERT", "REPLACE"):
		// 先于共享分发：本方言的 INSERT 有 IGNORE / ON DUPLICATE KEY UPDATE 冲突处理形态，
		// REPLACE INTO 与 INSERT 同构（否则会被判为 OtherStmt 而走不到写入分支）
		return p.parseInsert()
	case tok.IsKeyword("SHOW"):
		return p.parseShow()
	}
	if stmt, ok := p.ParseSharedStatement(); ok {
		return stmt
	}
	return p.ParseOtherStmt()
}

// ---------- INSERT 解析 ----------

// parseInsert 解析 INSERT / REPLACE INTO。
//
// 三种 upsert 写形态都会让「INSERT 的回滚 = 删掉刚插入的行」失真，故统一标记冲突处理形态，
// 由采集层 fail-closed 跳过插入快照：
//   - REPLACE INTO：先删冲突行再插入，被顶掉的既有行无法恢复；
//   - INSERT IGNORE：冲突时跳过插入，目标行可能原本已存在；
//   - ON DUPLICATE KEY UPDATE：冲突时改为更新既有行
func (p *Parser) parseInsert() sqlstmt.Stmt {
	start := p.Pos
	// 冲突子句以方言无关的 ConflictClause 描述（Feature 为本方言声明支持的能力位键）
	var conflict *sqlstmt.ConflictClause
	if p.Current().IsKeyword("REPLACE") {
		conflict = &sqlstmt.ConflictClause{Feature: tokenizer.FeatureInsertReplaceInto, Text: strings.ToUpper(p.Current().Value)}
	} else if slices.Contains(p.ModifiersAfter(1), "IGNORE") {
		conflict = &sqlstmt.ConflictClause{Feature: tokenizer.FeatureInsertInsertIgnore, Text: "IGNORE"}
	}
	table, columns, valueRows, outputClause := p.ParseInsertHead()

	// ON DUPLICATE KEY UPDATE：整段消费到语句结束
	hasReturning := false
	if p.Current().IsKeyword("ON") {
		onStart := p.Pos
		p.SkipToStatementEnd()
		conflict = &sqlstmt.ConflictClause{
			Feature: tokenizer.FeatureInsertOnDuplicateKey,
			Text:    strings.TrimSpace(p.TextFromConsumed(onStart)),
		}
	} else {
		hasReturning = p.ParseReturning()
	}

	return &sqlstmt.InsertStmt{
		Base:              sqlstmt.Base{Text: p.TextFrom(start)},
		Table:             table,
		Columns:           columns,
		ValueRows:         valueRows,
		HasConflictClause: conflict != nil,
		HasReturning:      hasReturning,
		Conflict:          conflict,
		OutputClause:      outputClause,
	}
}

// ---------- SHOW 解析（MySQL 特有）----------

// parseShow SHOW 独立建模为 ShowStmt（不再伪装成 SelectStmt）。
//
// 伪装会导致类型失真：Classify 输出 select、下游按「查询」对待；而 SHOW 是元信息导航语句，
// 应归 other-read。列结构由服务端决定，故不建模主体。
func (p *Parser) parseShow() sqlstmt.Stmt {
	start := p.Pos
	p.SkipToNextStatement()
	return &sqlstmt.ShowStmt{
		Base: sqlstmt.Base{Text: p.TextFrom(start)},
	}
}
