package itest

// oracle 扩展对象（视图/序列）内省的连库回归。
// 与 mssql 同为「非必装实例」：连接不可达则 t.Skip，不影响其余方言回归。
// 验证目标：listSequences 从 ALL_SEQUENCES 填的 attrs（增量/范围/缓存/循环）与真实定义一致，
// 且 ObjectDDL 经 DBMS_METADATA.GET_DDL 能取回 CREATE SEQUENCE。

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cast"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	_ "mayfly-go/internal/db/dbm/dialect/oracle"
	"mayfly-go/internal/db/ititest/scratchclean"
	"mayfly-go/pkg/utils/collx"
)

const (
	itOracleUser = "mayfly"
	itOraclePwd  = "Mayfly_123456"
	itOracleSvc  = "FREEPDB1"
)

// oracleDbInfo 构造 Oracle 连接信息：oracle 方言从 Extra.serviceName 取服务名（否则 DSN 报 empty SID and service name）。
func oracleDbInfo() *dbi.DbInfo {
	di := &dbi.DbInfo{
		Type: "oracle", Host: "127.0.0.1", Port: 1521,
		Username: itOracleUser, Password: itOraclePwd, Database: itOracleSvc,
	}
	di.SetExtraValue("serviceName", itOracleSvc)
	return di
}

// oracleConn 连本机 Oracle Free 测试实例；不可达则跳过
func oracleConn(t *testing.T) *dbi.DbConn {
	t.Helper()
	conn, err := dbm.Conn(itCtx(), oracleDbInfo())
	if err != nil {
		scratchclean.SkipOrRequire(t, "oracle", err.Error())
	}
	if err = conn.Ping(); err != nil {
		_ = conn.Close()
		scratchclean.SkipOrRequire(t, "oracle", err.Error())
	}
	return conn
}

func TestITOracleSequenceObjectIntrospection(t *testing.T) {
	conn := oracleConn(t)
	defer conn.Close()
	md := conn.Metadata()

	seq := "IT_" + strings.ToUpper(rand.Text())
	mustExec(t, conn, "CREATE SEQUENCE "+seq+" START WITH 1 INCREMENT BY 5 MINVALUE 1 MAXVALUE 999999 CACHE 7 CYCLE")
	// 仅登记创建成功的独占序列，连接关闭前清理，清理失败使测试失败。
	defer func() {
		_, err := conn.Exec("DROP SEQUENCE " + seq)
		assert.NoError(t, err, "清理测试序列 %s", seq)
	}()

	objs, err := md.ListObjects(itCtx(), "", dbi.KindSequence)
	require.NoError(t, err)
	var found *dbi.MetadataObject
	for i := range objs {
		if strings.EqualFold(objs[i].Name, seq) {
			found = &objs[i]
		}
	}
	require.NotNil(t, found, "ListObjects 应含刚建序列")
	assert.Equal(t, "5", found.Attrs["incrementBy"])
	assert.Equal(t, "999999", found.Attrs["maxValue"])
	assert.Equal(t, "1", found.Attrs["minValue"])
	assert.Equal(t, "true", found.Attrs["isCycle"])

	ddl, err := md.ObjectDDL(itCtx(), "", dbi.KindSequence, seq)
	require.NoError(t, err, "oracle 序列 DDL 经 GET_DDL 应成功")
	assert.Contains(t, strings.ToUpper(ddl), "CREATE SEQUENCE")
	assert.Contains(t, strings.ToUpper(ddl), seq)
}

// TestITOracleTableColumnViewIntrospection 实跑验证 oracle 元数据内省 SQL（ALL_TABLES / ALL_TAB_COLUMNS /
// ALL_CONSTRAINTS / ALL_VIEWS / sys_context）：建一张含主键/非空/精度的表与一个视图，
// 断言 GetTables/GetColumns/GetPrimaryKeys/ListObjects(view) 与真实定义逐项一致。
func TestITOracleTableColumnViewIntrospection(t *testing.T) {
	conn := oracleConn(t)
	defer conn.Close()
	md := conn.Metadata()

	tbl := "IT_META_" + strings.ToUpper(rand.Text()[:8])
	vw := tbl + "_V"
	mustExec(t, conn, "CREATE TABLE "+tbl+" (ID NUMBER(10) PRIMARY KEY, NAME VARCHAR2(50) NOT NULL, AMT NUMBER(12,2), CREATED DATE)")
	mustExec(t, conn, "CREATE VIEW "+vw+" AS SELECT ID, NAME FROM "+tbl)
	defer func() {
		_, _ = conn.Exec("DROP VIEW " + vw)
		_, err := conn.Exec("DROP TABLE " + tbl)
		assert.NoError(t, err, "清理测试表 %s", tbl)
	}()

	tables, err := md.GetTables(tbl)
	require.NoError(t, err)
	require.Len(t, tables, 1, "GetTables(ALL_TABLES) 应能按名取回刚建表")
	assert.Equal(t, tbl, tables[0].TableName)

	cols, err := md.GetColumns(tbl)
	require.NoError(t, err)
	require.Len(t, cols, 4, "ALL_TAB_COLUMNS 应返回 4 列")
	byName := map[string]dbi.Column{}
	for _, c := range cols {
		byName[strings.ToUpper(c.ColumnName)] = c
	}
	id, ok := byName["ID"]
	require.True(t, ok, "应含 ID 列")
	assert.True(t, id.IsPrimaryKey, "ID 应被识别为主键（ALL_CONSTRAINTS）")
	assert.False(t, id.Nullable, "主键列应非空")
	name := byName["NAME"]
	assert.False(t, name.Nullable, "NOT NULL 列应非空")
	assert.Equal(t, 50, name.CharMaxLength, "VARCHAR2(50) 长度应回填")
	amt := byName["AMT"]
	assert.Equal(t, 12, amt.NumPrecision, "NUMBER(12,2) 精度应回填")
	assert.Equal(t, 2, amt.NumScale, "NUMBER(12,2) 标度应回填")

	pks, err := md.GetPrimaryKeys(tbl)
	require.NoError(t, err)
	assert.Equal(t, []string{"ID"}, upperAll(pks), "GetPrimaryKeys 应返回 [ID]")

	views, err := md.ListObjects(itCtx(), "", dbi.KindView)
	require.NoError(t, err)
	found := false
	for i := range views {
		if strings.EqualFold(views[i].Name, vw) {
			found = true
		}
	}
	assert.True(t, found, "ALL_VIEWS 经 ListObjects 应含刚建视图 %s", vw)
}

func upperAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strings.ToUpper(s)
	}
	return out
}

// oracleSchemaConn 以「库位带 schema」形态连接（等价生产上 `服务名/用户` 的库记录）：
// 建池时会执行一次 ALTER SESSION SET CURRENT_SCHEMA，后续用例故意把它改脏以模拟池内连接换血。
func oracleSchemaConn(t *testing.T) *dbi.DbConn {
	t.Helper()
	di := oracleDbInfo()
	di.Schema = strings.ToUpper(itOracleUser)
	conn, err := dbm.Conn(itCtx(), di)
	if err != nil {
		scratchclean.SkipOrRequire(t, "oracle", err.Error())
	}
	if err = conn.Ping(); err != nil {
		_ = conn.Close()
		scratchclean.SkipOrRequire(t, "oracle", err.Error())
	}
	return conn
}

// TestITOracleMetadataSurvivesDirtySession 连库钉死「元数据内省不依赖会话 CURRENT_SCHEMA」。
//
// 故障形态（用户报障原型）：mayfly 只在连接池建立时对当时那一条物理连接执行 ALTER SESSION SET
// CURRENT_SCHEMA，池内连接因寿命/闲置到期或断线重连被 database/sql 静默换血后，该设置就丢了，
// CURRENT_SCHEMA 退回登录账号。旧实现把字典查询的 owner 恒等于这个会话值，于是「该用户下的表全不见了、
// 刷新也刷不出来、同实例其他用户正常」。
//
// 本用例把会话当前模式显式改到与本库位无关的 SYSTEM 来构造脏连接：修复后表/列/主键/搜索下推/视图
// 五路内省仍按库位 owner 命中；若实现退回读会话状态，五组断言同时变空（而非报错），故必须连库跑。
func TestITOracleMetadataSurvivesDirtySession(t *testing.T) {
	conn := oracleSchemaConn(t)
	defer conn.Close()
	md := conn.Metadata()

	tbl := "IT_DIRTY_" + strings.ToUpper(rand.Text()[:8])
	vw := tbl + "_V"
	mustExec(t, conn, "CREATE TABLE "+tbl+" (ID NUMBER(10) PRIMARY KEY, NAME VARCHAR2(50) NOT NULL)")
	mustExec(t, conn, "CREATE VIEW "+vw+" AS SELECT ID FROM "+tbl)
	// 清理必须带 owner 限定：用例末尾会话当前模式已被改成 SYSTEM，裸名 DROP 会解析到 SYSTEM 下（ORA-00942）
	owner := strings.ToUpper(itOracleUser)
	defer func() {
		_, _ = conn.Exec("DROP VIEW " + owner + "." + vw)
		_, err := conn.Exec("DROP TABLE " + owner + "." + tbl)
		assert.NoError(t, err, "清理测试表 %s", tbl)
	}()

	// 会话改脏：当前模式指向与本库位无关的账号，等价于池里一条未执行过 ALTER SESSION 的新连接。
	// 必须在下推前改、且先断言确实改成了，否则本用例退化为「会话本来就是对的」的空跑
	mustExec(t, conn, "ALTER SESSION SET CURRENT_SCHEMA=SYSTEM")
	_, rows, err := conn.Query("SELECT sys_context('USERENV', 'CURRENT_SCHEMA') AS CS FROM SYS.dual")
	require.NoError(t, err)
	require.Equal(t, "SYSTEM", cast.ToString(rows[0]["CS"]), "前置哨兵：会话必须已脏")

	tables, err := md.GetTables(tbl)
	require.NoError(t, err)
	require.Len(t, tables, 1, "脏会话下按名取表仍须命中库位 owner")
	assert.Equal(t, tbl, tables[0].TableName)

	// 全量清单（/t-infos 与资源树走这条路）：旧实现此时返回的是 SYSTEM 的表，刚建的表必不在其中
	all, err := md.GetTables()
	require.NoError(t, err)
	assert.Contains(t, collx.ArrayMap[dbi.Table, string](all, func(val dbi.Table) string {
		return val.TableName
	}), tbl, "脏会话下全量表清单仍须包含库位下的刚建表")

	cols, err := md.GetColumns(tbl)
	require.NoError(t, err)
	require.Len(t, cols, 2, "ALL_TAB_COLUMNS 应按库位 owner 返回 2 列")
	byName := map[string]dbi.Column{}
	for _, c := range cols {
		byName[strings.ToUpper(c.ColumnName)] = c
	}
	idCol, ok := byName["ID"]
	require.True(t, ok, "应含 ID 列")
	assert.True(t, idCol.IsPrimaryKey, "ID 应被识别为主键（约束内省同走 owner 下推）")

	pks, err := md.GetPrimaryKeys(tbl)
	require.NoError(t, err)
	assert.Equal(t, []string{"ID"}, upperAll(pks), "GetPrimaryKeys 经 GetKeys 应仍返回 [ID]")

	// 表名检索下推（SearchTables）：与 GetTables 共用同一模板与 owner 谓词，脏会话下同样须命中
	found, err := md.SearchTables(tbl, 10, 0)
	require.NoError(t, err)
	require.Len(t, found, 1, "SearchTables 下推应按库位 owner 命中")
	assert.Equal(t, tbl, found[0].TableName)

	// 视图内省（schema 形参传空 → 取本连接库位，而非会话状态）
	views, err := md.ListObjects(itCtx(), "", dbi.KindView)
	require.NoError(t, err)
	assert.True(t, collx.AnyMatch(views, func(val dbi.MetadataObject) bool {
		return strings.EqualFold(val.Name, vw)
	}), "脏会话下 ALL_VIEWS 仍须含库位下的刚建视图 %s", vw)
}

// TestITOracleTableSearchPagination 连库验证 SearchTables 的 ROWNUM 分页数学：上界 limit+offset、
// 外层跳过 offset 两者配合必须「逐页不重不漏」，否则资源树「加载更多」会重复或丢表；
// 同时守住与回退路径（全量 + filterTablesByLike）的同口径：拼接结果与全量清单逐项相等。
func TestITOracleTableSearchPagination(t *testing.T) {
	conn := oracleSchemaConn(t)
	defer conn.Close()
	md := conn.Metadata()

	owner := strings.ToUpper(itOracleUser)
	prefix := "IT_PG_" + strings.ToUpper(rand.Text()[:6])
	const total = 5
	created := make([]string, 0, total)
	for i := 0; i < total; i++ {
		name := fmt.Sprintf("%s_%d", prefix, i)
		mustExec(t, conn, "CREATE TABLE "+name+" (ID NUMBER(10) PRIMARY KEY)")
		created = append(created, name)
	}
	defer func() {
		for _, name := range created {
			if _, err := conn.Exec("DROP TABLE " + owner + "." + name); err != nil {
				t.Errorf("清理测试表 %s 失败: %s", name, err.Error())
			}
		}
	}()
	// 同名前缀的视图不得混进表清单（ALL_TABLES 本身不含视图，此处防模板改动把视图也纳进来）
	mustExec(t, conn, "CREATE VIEW "+owner+"."+prefix+"_V AS SELECT 1 AS ID FROM SYS.dual")
	defer func() { _, _ = conn.Exec("DROP VIEW " + owner + "." + prefix + "_V") }()

	names := func(tables []dbi.Table) []string {
		return collx.ArrayMap[dbi.Table, string](tables, func(val dbi.Table) string { return val.TableName })
	}

	// 不分页：命中条数与升序序与刚建表集一致（大小写不敏感匹配，与回退路径同口径）
	all, err := md.SearchTables(prefix, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, created, names(all), "limit<=0 时应返回全部命中且按表名升序")

	// 小写关键词：字典里表名存大写，不两侧 UPPER 就命中不到（与回退路径 ToLower 包含比较同口径）
	lower, err := md.SearchTables(strings.ToLower(prefix), 2, 0)
	require.NoError(t, err)
	assert.Equal(t, created[:2], names(lower), "小写关键词按 limit 截断后须命中前两表")

	// 带引号创建的小写表名：字典里真存小写，列侧不 UPPER 就永远命中不到（这才是大小写不敏感的真判据）
	mixed := "it_mixed_" + strings.ToLower(rand.Text()[:4])
	mustExec(t, conn, fmt.Sprintf(`CREATE TABLE "%s" (ID NUMBER(10))`, mixed))
	defer func() {
		_, _ = conn.Exec(fmt.Sprintf(`DROP TABLE %s."%s"`, owner, mixed))
	}()
	hits, err := md.SearchTables(strings.ToUpper(mixed), 5, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{mixed}, names(hits), "大写关键词须命中字典里存小写的表名")

	// 逐页续载：每页 limit 条，拼起来必须等于不分页的完整结果
	var paged []string
	for offset := 0; ; {
		page, err := md.SearchTables(prefix, 2, offset)
		require.NoError(t, err)
		require.LessOrEqual(t, len(page), 2, "每页不得超过 limit")
		paged = append(paged, names(page)...)
		if len(page) < 2 {
			break
		}
		offset += len(page)
		require.LessOrEqual(t, offset, total*2, "翻页未收敛，分页数学有误")
	}
	assert.Equal(t, created, paged, "逐页拼接应与全量一致（无重页无漏页）")
}
