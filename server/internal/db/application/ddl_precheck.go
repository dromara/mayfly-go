package application

// DDL 预检：在把变更交出去之前，说清「这条语句会怎么疼」。
//
// 与触发策略的分工是刻意的：策略回答「要不要人批」，预检回答「批了之后大概会发生什么」
// （会不会丢数据、要不要重建整表、能不能回滚）。两者互补，预检**不参与放行判定**，
// 所以它是只读的、可以随便多点几次的。
//
// 语句切分由调用方完成（执行前本来就切好了），这里不重复造切割器；分类用关键字粗判，
// 因为预检是提示性输出，权威分类仍在 sqlparser 那条治理链路上。

import (
	"context"
	"regexp"
	"strings"

	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
)

// DdlRiskLevel 风险等级：danger 会造成不可逆的数据损失，warn 是耗时/兼容性风险
type DdlRiskLevel string

const (
	DdlRiskDanger DdlRiskLevel = "danger"
	DdlRiskWarn   DdlRiskLevel = "warn"
	DdlRiskInfo   DdlRiskLevel = "info"
)

// ddlLargeTableRows 大表阈值：超过它，任何需要重建表的变更都不该在业务高峰做。
// 与审核规则里的「大表 DDL」阈值取同一数量级，避免两处口径打架。
const ddlLargeTableRows = 1_000_000

// DdlFinding 一条预检发现；Args 交给前端插值（不把拼好的中文写到后端，便于 i18n）
type DdlFinding struct {
	Level DdlRiskLevel `json:"level"`
	Code  string       `json:"code"`
	Table string       `json:"table,omitempty"`
	Args  collx.M      `json:"args,omitempty"`
}

// DdlStatement 单条语句的预检视图
type DdlStatement struct {
	SQL    string   `json:"sql"`
	Kind   string   `json:"kind"`
	Tables []string `json:"tables"`
}

// DdlTableStat 参与本次变更的表规模（前端要能看见「你说它大，多大」）
type DdlTableStat struct {
	Name  string `json:"name"`
	Rows  int    `json:"rows"`
	Bytes int64  `json:"bytes"`
	HasPk bool   `json:"hasPk"`
}

// DdlPrecheckResult 预检结果
type DdlPrecheckResult struct {
	Statements []DdlStatement `json:"statements"`
	Tables     []DdlTableStat `json:"tables"`
	Findings   []DdlFinding   `json:"findings"`
}

// DdlPrecheckApp DDL 预检
type DdlPrecheckApp interface {
	// Precheck 对一组已切分的语句做只读预检（会连库读表规模与主键，不执行任何变更）
	Precheck(ctx context.Context, dbId uint64, dbName string, script string) (*DdlPrecheckResult, error)
}

func GetDdlPrecheckApp() DdlPrecheckApp {
	return ioc.Get[DdlPrecheckApp]()
}

type ddlPrecheckAppImpl struct {
	dbApp    Db                   `inject:"T"`
	tableAcl sqlexec.TableAclGate `inject:"T"`
}

var _ DdlPrecheckApp = (*ddlPrecheckAppImpl)(nil)

// ---------------------------------- 语句分类与目标表 ----------------------------------

var (
	reDropTable     = regexp.MustCompile(`(?is)^\s*drop\s+(?:temporary\s+)?table\s+(?:if\s+exists\s+)?([^\s,;]+)`)
	reTruncate      = regexp.MustCompile(`(?is)^\s*truncate\s+(?:table\s+)?([^\s,;]+)`)
	reAlterTable    = regexp.MustCompile(`(?is)^\s*alter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?([^\s,;]+)`)
	reCreateTable   = regexp.MustCompile(`(?is)^\s*create\s+(?:temporary\s+)?table\s+(?:if\s+not\s+exists\s+)?([^\s(,;]+)`)
	reCreateIndex   = regexp.MustCompile(`(?is)^\s*create\s+(?:unique\s+|fulltext\s+|spatial\s+)?index\s+[^\s]+\s+on\s+([^\s(,;]+)`)
	reRenameTable   = regexp.MustCompile(`(?is)^\s*rename\s+tables?\s+([^\s,;]+)`)
	reDropColumn    = regexp.MustCompile(`(?is)\bdrop\s+column\b`)
	reTypeChange    = regexp.MustCompile(`(?is)\b(modify|change|alter\s+column)\b`)
	reAddIndex      = regexp.MustCompile(`(?is)\badd\s+(?:unique\s+|fulltext\s+|spatial\s+|constraint\s+\S+\s+)?(?:index|key|primary\s+key)\b`)
	reDropIndexKind = regexp.MustCompile(`(?is)^\s*(drop|create|alter|truncate|rename)\b`)
)

// normalizeTableName 去掉引号与 schema 前缀引号：统计与展示都按裸表名比对
func normalizeTableName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.Trim(name, "`\"[]")
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		name = name[idx+1:]
	}
	return strings.Trim(name, "`\"[]")
}

// ddlKindOf 使用方言解析器分类，再从 AST/归一化文本提取预检子类型与目标表。
// 未传方言时仅用于纯函数测试，默认 MySQL 词法。
func ddlKindOf(sql string, dialects ...dbi.Dialect) (kind string, tables []string) {
	dialect := dbi.Dialect(dbi.GetDialect("mysql"))
	if len(dialects) > 0 && dialects[0] != nil {
		dialect = dialects[0]
	}
	if dialect == nil {
		return "", nil
	}
	parser, splitter := dialect.GetSQLParser(), dialect.GetSQLSplitter()
	stmt, parseErr := parser.Parse(sql)
	if sqlparser.Classify(parser, splitter, sql, stmt, parseErr) != sqlstmt.StmtTypeDDL {
		return "", nil
	}
	if ddl, ok := stmt.(*sqlstmt.DdlStmt); ok {
		if ddl.Target != "" {
			tables = append(tables, normalizeTableName(ddl.Target))
		}
		for _, rename := range ddl.Renames {
			if rename.From != "" {
				tables = append(tables, normalizeTableName(rename.From))
			}
			if rename.To != "" {
				tables = append(tables, normalizeTableName(rename.To))
			}
		}
	}
	text := sqlparser.NormalizeStmtText(splitter, sql)
	// 子类型与目标表：优先用 AST（权威解析结果），AST 给不出目标表时回退到归一化文本的正则。
	// 回退是必要的：mysql 允许省略 TABLE 关键字（`truncate t_e`），标准 SQL 解析器不认这种写法，
	// 目标表只能从文本取——否则预检会报「truncate 了未知表」，大表风险提示直接失效。
	var targetRe *regexp.Regexp
	switch {
	case reDropTable.MatchString(text):
		kind = "drop_table"
		targetRe = reDropTable
	case reTruncate.MatchString(text):
		kind = "truncate_table"
		targetRe = reTruncate
	case reRenameTable.MatchString(text):
		kind = "rename_table"
		targetRe = reRenameTable
	case reAlterTable.MatchString(text):
		kind = "alter_table"
		targetRe = reAlterTable
	case reCreateIndex.MatchString(text):
		kind = "create_index"
		targetRe = reCreateIndex
	case reCreateTable.MatchString(text):
		kind = "create_table"
		targetRe = reCreateTable
	default:
		kind = "other_ddl"
	}
	if len(tables) == 0 && targetRe != nil {
		// 表名必须从保留大小写的原文里取：归一化文本会把标识符一并大写，
		// 统计与展示用的表名变成大写形态后与元数据里的真名对不上。
		if m := targetRe.FindStringSubmatch(splitter.MaskComments(sql)); len(m) > 1 {
			tables = append(tables, normalizeTableName(m[1]))
		}
	}
	return kind, tables
}

// ddlPrecheck 纯函数：语句 + 表规模事实 → 发现清单（不连库，便于用例覆盖每条规则）
func ddlPrecheck(statements []DdlStatement, stats map[string]*DdlTableStat) []DdlFinding {
	findings := make([]DdlFinding, 0, len(statements))
	appendFinding := func(level DdlRiskLevel, code, table string, args collx.M) {
		findings = append(findings, DdlFinding{Level: level, Code: code, Table: table, Args: args})
	}

	for _, statement := range statements {
		switch statement.Kind {
		case "drop_table":
			appendFinding(DdlRiskDanger, "drop_table", firstTable(statement.Tables), nil)
		case "truncate_table":
			appendFinding(DdlRiskDanger, "truncate_table", firstTable(statement.Tables), nil)
		case "rename_table":
			appendFinding(DdlRiskWarn, "rename_table", firstTable(statement.Tables), nil)
		case "alter_table":
			if reDropColumn.MatchString(statement.SQL) {
				appendFinding(DdlRiskDanger, "drop_column", firstTable(statement.Tables), nil)
			}
			if reTypeChange.MatchString(statement.SQL) {
				appendFinding(DdlRiskWarn, "type_change", firstTable(statement.Tables), nil)
			}
			if reAddIndex.MatchString(statement.SQL) {
				appendFinding(DdlRiskWarn, "add_index", firstTable(statement.Tables), nil)
			}
		}

		// 规模类判定对所有 DDL 生效：大表上任何结构性变更都要有心理准备
		for _, table := range statement.Tables {
			stat := stats[table]
			if stat == nil {
				// 表不存在：可能是新建，也可能是名字写错——后者比前者常见，提一句
				if statement.Kind != "create_table" {
					appendFinding(DdlRiskInfo, "table_unknown", table, nil)
				}
				continue
			}
			if stat.Rows >= ddlLargeTableRows {
				appendFinding(DdlRiskWarn, "large_table", table, collx.M{"rows": stat.Rows})
			}
			if !stat.HasPk && statement.Kind == "alter_table" {
				appendFinding(DdlRiskWarn, "no_primary_key", table, nil)
			}
		}
	}
	return findings
}

func firstTable(tables []string) string {
	if len(tables) == 0 {
		return ""
	}
	return tables[0]
}

// ---------------------------------- 应用层 ----------------------------------

// Precheck 读表规模后给出预检结论
func (a *ddlPrecheckAppImpl) Precheck(ctx context.Context, dbId uint64, dbName string, script string) (*DdlPrecheckResult, error) {
	if strings.TrimSpace(script) == "" {
		return nil, errorx.NewBiz("no sql to precheck")
	}
	conn, err := a.dbApp.GetDbConn(ctx, dbId, dbName)
	if err != nil {
		return nil, err
	}
	dialect := conn.GetDialect()
	sqls, err := splitSQLStatements(dialect, script)
	if err != nil {
		return nil, err
	}
	if len(sqls) == 0 {
		return nil, errorx.NewBiz("no sql to precheck")
	}

	statements := make([]DdlStatement, 0, len(sqls))
	tableNames := make([]string, 0, len(sqls))
	seen := make(map[string]bool, len(sqls))
	for _, sql := range sqls {
		kind, tables := ddlKindOf(sql, dialect)
		statements = append(statements, DdlStatement{SQL: sql, Kind: kind, Tables: tables})
		for _, table := range tables {
			if table != "" && !seen[table] {
				seen[table] = true
				tableNames = append(tableNames, table)
			}
		}
	}

	if err := a.tableAcl.AssertTablesAllowed(ctx, dbId, tableNames); err != nil {
		return nil, err
	}
	stats := make(map[string]*DdlTableStat, len(tableNames))
	tableStats := make([]DdlTableStat, 0, len(tableNames))
	if len(tableNames) > 0 {
		tables, err := conn.Metadata().GetTables(tableNames...)
		if err != nil {
			// 读不到规模不等于没有风险：明确告诉调用方预检不完整，而不是给出「一切正常」
			logx.WarnfContext(ctx, "ddl precheck read tables of db [%d/%s] failed: %s", dbId, dbName, err.Error())
			return nil, errorx.NewBizI(ctx, imsg.ErrDdlPrecheckTables, "err", err.Error())
		}
		for _, table := range tables {
			stat := &DdlTableStat{Name: table.TableName, Rows: table.TableRows, Bytes: table.DataLength}
			if indexes, idxErr := conn.Metadata().GetTableIndex(table.TableName); idxErr == nil {
				for _, index := range indexes {
					if index.IsPrimaryKey {
						stat.HasPk = true
						break
					}
				}
			}
			stats[stat.Name] = stat
			tableStats = append(tableStats, *stat)
		}
	}

	return &DdlPrecheckResult{
		Statements: statements,
		Tables:     tableStats,
		Findings:   ddlPrecheck(statements, stats),
	}, nil
}

// splitSQLStatements 与执行链共用方言切割器，注释、引号、dollar quote、过程块和未闭合输入
// 都由同一套词法规则处理，避免预检与真实执行看到不同语句边界。
func splitSQLStatements(dialect dbi.Dialect, script string) ([]string, error) {
	var statements []string
	err := dialect.GetSQLSplitter().SplitSQL(strings.NewReader(script), func(sql string) error {
		statements = append(statements, sql)
		return nil
	})
	return statements, err
}
