package oracle

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ownerPushdownPattern 匹配独占一行、右侧恰为占位符（text/template 的 {{.owner}} 或 fmt 的 %s）的字典 OWNER 谓词。
// 用正则而非裸 Contains：模板里 join 条件同样成串出现 `b.OWNER = a.OWNER`，Contains("OWNER =") 会假通过；
// 而把谓词写回会话级子查询（旧写法）不匹配本模式，必然红。
var ownerPushdownPattern = regexp.MustCompile(`(?im)^\s*(?:WHERE|AND)?\s*\w*\.?(?:SEQUENCE_)?OWNER\s*=\s*(\{\{\.owner\}\}|%s)\s*$`)

// TestSchemasTemplatesGateOracleMaintained 固化「12c+ 才引用 ORACLE_MAINTAINED」的契约。
//
// ALL_USERS.ORACLE_MAINTAINED 是 12c 新增列，11g 直接引用会 ORA-00904 让整个 schema 列表请求失败；
// 因此基础模板必须保持无该列，过滤版单独成段，由 GetSchemas 探测列存在后选用。
func TestSchemasTemplatesGateOracleMaintained(t *testing.T) {
	base := metaSQL.Get(ORACLE_DB_SCHEMAS)
	require.NotEmpty(t, base, "ORACLE_DB_SCHEMAS 模板未被解析")
	assert.NotContains(t, strings.ToUpper(base), "ORACLE_MAINTAINED", "基础模板必须兼容 11g，不得引用 12c 才有的列")

	filtered := metaSQL.Get(ORACLE_DB_SCHEMAS_MAINTAINED)
	require.NotEmpty(t, filtered, "ORACLE_DB_SCHEMAS_MAINTAINED 模板未被解析")
	assert.Contains(t, strings.ToUpper(filtered), "ORACLE_MAINTAINED = 'N'", "过滤版必须只保留非 Oracle 维护的账号")
}

// TestMetadataTemplatesPushOwnerDown 钉死「oracle 元数据内省的 owner 由 Go 侧下推，不写在模板里」。
//
// 旧写法把 `OWNER = (SELECT sys_context('USERENV','CURRENT_SCHEMA') ...)` 直接烤进 SQL，于是表/列/索引
// 清单取决于**连接会话状态**：而 CURRENT_SCHEMA 只在连接池建立时对一条物理连接执行过（见 backend.go），
// 池内连接因寿命/闲置到期、断线重连或并发新建而换血后，该设置就丢了，表清单整体变空且刷新不自愈。
// 因此任何把 owner 谓词改回会话态的改动都必须先让本守卫红。
func TestMetadataTemplatesPushOwnerDown(t *testing.T) {
	for _, key := range []string{
		ORACLE_TABLE_INFO_KEY, ORACLE_COLUMN_MA_KEY, ORACLE11_COLUMN_MA_KEY,
		ORACLE_INDEX_INFO_KEY, ORACLE_INDEX_EXPRESSIONS_KEY, ORACLE_VIEWS_KEY, ORACLE_SEQUENCES_KEY,
	} {
		sql := metaSQL.Get(key)
		require.NotEmpty(t, sql, "%s 模板未被解析", key)
		assert.True(t, ownerPushdownPattern.MatchString(sql),
			"%s 的字典 OWNER 谓词必须是 Go 侧占位符（{{.owner}} 或 %%s），不得写死会话级 CURRENT_SCHEMA", key)
	}

	// 会话态兜底只允许存在于 Go 的 currentSchemaExpr 一处：模板全文不应再出现 sys_context
	assert.NotContains(t, strings.ToUpper(metaSQLFile), "SYS_CONTEXT", "oracle 元数据模板不得内联会话级 CURRENT_SCHEMA")
}

// TestTableInfoTemplateIsSingleStatement 守护 SearchTables 的下推前提：ORACLE_TABLE_INFO 模板无尾分号。
//
// SearchTables 复用该模板再把整条语句包进 ROWNUM 内联视图，若模板自带尾分号就变成多语句，
// 驱动直接报错→门面捕获后回退「全量+内存过滤」，回退路径同样能跑通连库用例，会让「下推从未生效」长期潜伏。
func TestTableInfoTemplateIsSingleStatement(t *testing.T) {
	sql := strings.TrimSpace(metaSQL.Get(ORACLE_TABLE_INFO_KEY))
	require.NotEmpty(t, sql, "ORACLE_TABLE_INFO 模板未被解析")
	assert.False(t, strings.HasSuffix(sql, ";"), "表信息模板不得以分号结尾（供 SearchTables 包装分页）")
	assert.Equal(t, 1, strings.Count(strings.TrimRight(sql, ";"), ";")+1, "表信息模板必须是单条语句")
}
