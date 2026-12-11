package oracle

// oracle 元数据内省的 owner 归属回归（不连库）：钉死「owner 按库位配置下推、不依赖连接会话状态」。
//
// 背景（真实故障形态）：Oracle 的表/列/索引清单曾恒以 sys_context('USERENV','CURRENT_SCHEMA') 过滤，
// 而该值只在连接池建立时对一条物理连接 ALTER SESSION 设置过；池内连接被 database/sql 静默换血后，
// owner 落到登录账号，界面表现为「某用户下的表全不见了、刷新无效、同实例其他用户正常」。
// 连库侧的行为验证见 dbm/itest/oracle_it_test.go 的脏会话回归。

import (
	"fmt"
	"strings"
	"testing"

	"mayfly-go/internal/db/dbm/dbi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newOracleMeta 构造不连库的元数据实现：GetDialect 只需 Backend（Quoter 与连接无关）
func newOracleMeta(schema string) *OracleMetadata {
	return &OracleMetadata{di: &dbi.DbInfo{Type: DbTypeOracle, Backend: dbi.GetBackend(DbTypeOracle), Schema: schema}}
}

func TestOwnerExpr(t *testing.T) {
	// 未配 schema：回退当前会话模式（与原语义一致，不是旧行为兼容层）
	assert.Equal(t, currentSchemaExpr, ownerExpr(""))
	assert.Equal(t, currentSchemaExpr, ownerExpr("   "), "空白 schema 等同未配置")

	// 配了 schema：作为字面量下推，并在 SQL 侧 UPPER 折叠大写——不带引号的
	// ALTER SESSION SET CURRENT_SCHEMA=hr 本就被 Oracle 折叠为 HR，字典视图 OWNER 列亦存大写，
	// 故折叠与旧行为等价而非放宽（Go 侧不预大写，避免把「谁负责折叠」变成两处真源）
	assert.Equal(t, "UPPER('hr')", ownerExpr("hr"))
	assert.Equal(t, "UPPER('HR')", ownerExpr(" HR "), "两侧空白无意义")

	// 值转义：单引号必须双写，否则逃出 SQL 字面量
	assert.Equal(t, "UPPER('o''brien')", ownerExpr("o'brien"))

	// 连接级取的是 DbInfo.Schema（codec 在 ToDbInfo 阶段解析出的库位段），不再拆 Database 串
	assert.Equal(t, "UPPER('app')", newOracleMeta("app").ownerExpr())
}

// TestResolveSchemaFillsConnectionLocator 守护「形参为空则用本连接库位」：dbi 门面 GetPrimaryKeys 与
// sqlexec 取视图等调用点固定传空串，若不补库位段，主键/视图内省仍会跟着会话状态漂（同一缺陷形态）。
func TestResolveSchemaFillsConnectionLocator(t *testing.T) {
	md := newOracleMeta("hr")
	assert.Equal(t, "hr", md.resolveSchema("hr"), "显式 schema 优先")
	assert.Equal(t, "hr", md.resolveSchema(""), "空形参回退本连接库位")
	assert.Equal(t, "hr", md.resolveSchema("  "))
	// 库位也未配时保持为空，由 ownerExpr 落到会话当前模式
	assert.Equal(t, "", newOracleMeta("").resolveSchema(""))

	// 11g 实现内嵌 OracleMetadata，表名检索下推与 owner 谓词同样适用（能力声明非空头）
	md11 := &OracleMetadata11{OracleMetadata: *newOracleMeta("hr")}
	var _ dbi.TableSearcher = md11
	sql, err := md11.tableInfoSQL(nil, "t")
	require.NoError(t, err)
	assert.Contains(t, sql, "a.OWNER = UPPER('hr')")
}

func TestTableInfoSQL(t *testing.T) {
	sql, err := newOracleMeta("hr").tableInfoSQL([]string{"T1", "T2"}, "")
	require.NoError(t, err)

	// owner 是配置值字面量，与会话状态无关
	assert.Contains(t, sql, "a.OWNER = UPPER('hr')")
	assert.NotContains(t, strings.ToUpper(sql), "SYS_CONTEXT")
	assert.Contains(t, sql, "a.TABLE_NAME in ('T1','T2')")
	// 未传 like 时不得注入模糊条件（否则 GetTables 与 SearchTables 语义分叉）
	assert.NotContains(t, strings.ToLower(sql), "escape")

	// 表名清单同样经值转义，含单引号的表名不能逃出字面量
	quoted, err := newOracleMeta("hr").tableInfoSQL([]string{"O'BAD"}, "")
	require.NoError(t, err)
	assert.Contains(t, quoted, "in ('O''BAD')")

	// 空 schema 才允许出现会话级兜底谓词
	fallback, err := newOracleMeta("").tableInfoSQL(nil, "")
	require.NoError(t, err)
	assert.Contains(t, fallback, currentSchemaExpr)
}

func TestTableInfoSQLLike(t *testing.T) {
	sql, err := newOracleMeta("HR").tableInfoSQL(nil, "ord%er_'x")
	require.NoError(t, err)

	// 「包含」语义 + 通配符按字面匹配：oracle 的 LIKE 无默认转义符，必须自带 ESCAPE 子句
	assert.Contains(t, sql, `upper('%ord\%er\_''x%')`)
	assert.Contains(t, sql, `escape '\'`)
	// 两侧 UPPER：字典里表名是大写，而回退路径 filterTablesByLike 用小写包含比较，口径必须一致
	assert.Contains(t, sql, "upper(a.TABLE_NAME) like upper(")
}

func TestWrapRowNumPage(t *testing.T) {
	base := "select a.TABLE_NAME from SYS.ALL_TABLES a where a.OWNER = UPPER('HR') order by a.TABLE_NAME"

	// limit<=0 表示不截断（仅 like 过滤），原样返回，offset 不参与
	assert.Equal(t, base, wrapRowNumPage(base, 0, 40))
	assert.Equal(t, base, wrapRowNumPage(base, -1, 40))

	// 精确锁定分层形态：ORDER BY 必须留在最内层内联视图里，中层按 ROWNUM 截上界，外层再跳过 offset
	page := wrapRowNumPage(base, 20, 40)
	assert.Equal(t, fmt.Sprintf(
		"select * from (select mayfly_page__.*, rownum as mayfly_rn__ from (%s) mayfly_page__ where rownum <= %d) where mayfly_rn__ > %d",
		base, 20+40, 40), page)

	// 11g 兼容：本包与 metadata11.go 共享实现，不得使用 12c 才有的 OFFSET/FETCH FIRST 语法
	upper := strings.ToUpper(page)
	assert.NotContains(t, upper, "FETCH FIRST")
	assert.NotContains(t, upper, "FETCH NEXT")
	assert.NotContains(t, upper, "OFFSET")
}
