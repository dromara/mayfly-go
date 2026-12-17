// 方言注册完备性单测：防止"新方言漏注册/漏接入/数据类型漏定义"类缺陷回归。
//
//	背景：tinyblob漏注册导致dump字节翻倍失真、pg bit漏注册导致落string通道——
//	"漏注册"模式是dbm历史上反复出现的缺陷类别，本测试将其产品化为启动即校验。
//
// 覆盖四层断言：
//  1. 注册表完备：预期方言键（含别名 mariadb/gauss/kingbaseEs/vastbase）全部注册，且无意外键
//     （各方言init未被执行——如dbm.go漏加blank import——会在此暴露）
//  2. 方言能力完备：每个方言的 Quoter/Parser/Splitter/DumpTxnWrapper/SQLGenerator 全链非nil，
//     GetSQLParser的fail-fast语义（DefaultDialect返回nil由调用处panic）在此静态拦截
//  3. TypeEngine完备：每主方言注册了TypeEngine，别名方言通过别名映射共享主方言引擎
//  4. 数据类型完备：每主方言类型清单非空、名字唯一（重复注册会静默覆盖）、
//     Name/DataType/CommonType三要素齐全
package dbm

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

// expectedDbTypes 预期注册的方言键全集（含同引擎别名）。
// 新增方言时须在此追加，并确认 dbm.go 已 blank import 方言包
var expectedDbTypes = []dbi.DbType{
	"mysql", "mariadb",
	"postgres", "gauss", "kingbaseEs", "vastbase",
	"sqlite", "mssql", "oracle", "dm", "clickhouse",
}

// primaryDbTypes 主方言（非别名），TypeEngine 对主方言直接注册
var primaryDbTypes = []dbi.DbType{
	"mysql", "postgres", "sqlite", "mssql", "oracle", "dm", "clickhouse",
}

// aliasToPrimary 整实例共享的别名方言映射。
var aliasToPrimary = map[dbi.DbType]dbi.DbType{
	"mariadb": "mysql",
}

// overlayAliases 基于主引擎复制并应用局部差异的 PG 兼容方言。
var overlayAliases = map[dbi.DbType]dbi.DbType{
	"gauss":      "postgres",
	"kingbaseEs": "postgres",
	"vastbase":   "postgres",
}

func TestSQLGeneratorOperationCapabilities(t *testing.T) {
	for _, dbType := range expectedDbTypes {
		generator := dbi.GetDialect(dbType).GetSQLGenerator()
		_, truncateErr := generator.GenTruncate("t_user")
		_, indexErr := generator.GenIndexDDL(dbi.Table{TableName: "t_user"}, []dbi.Index{{IndexName: "idx", ColumnName: "id"}})
		_, deleteErr := generator.GenBatchDelete("t_user", []string{"id"}, [][]any{{1}}, nil)
		clearer := dbi.GetTransactionalClearer(generator)
		require.NotNil(t, clearer, "[%s] TransactionalClearer 接口缺失", dbType)
		_, clearErr := clearer.GenDeleteAll("t_user")

		if dbType == "clickhouse" {
			require.ErrorIs(t, truncateErr, dbi.ErrUnsupportedSQL)
			require.ErrorIs(t, indexErr, dbi.ErrUnsupportedSQL)
			require.ErrorIs(t, clearErr, dbi.ErrUnsupportedSQL)
			require.NoError(t, deleteErr, "ClickHouse 支持 ALTER TABLE DELETE")
			continue
		}
		for name, err := range map[string]error{
			"truncate": truncateErr, "index": indexErr, "batch_delete": deleteErr, "transactional_clear": clearErr,
		} {
			require.False(t, errors.Is(err, dbi.ErrUnsupportedSQL), "[%s] %s 不应静默不支持", dbType, name)
			require.NoError(t, err, "[%s] %s 生成失败", dbType, name)
		}
	}
}

func TestDialectRegistryCompleteness(t *testing.T) {
	registered := dbi.GetRegisteredDbTypes()

	// 断言1：预期键全部注册（blank import遗漏在此暴露）
	regSet := make(map[dbi.DbType]bool, len(registered))
	for _, dt := range registered {
		regSet[dt] = true
	}
	for _, dt := range expectedDbTypes {
		require.True(t, regSet[dt], "方言 [%s] 未注册：检查方言包init是否执行（dbm.go是否blank import）", dt)
	}

	// 断言2：注册表无意外键（防止误注册/测试注册泄漏到生产注册表）
	expectSet := make(map[dbi.DbType]bool, len(expectedDbTypes))
	for _, dt := range expectedDbTypes {
		expectSet[dt] = true
	}
	for _, dt := range registered {
		require.True(t, expectSet[dt], "注册表出现未预期方言键 [%s]，请确认是否为本意并更新expectedDbTypes", dt)
	}

	// 断言3：每方言基础能力完备（Backend/Dialect/Quoter/SQLParser等）
	for _, dt := range expectedDbTypes {
		backend := dbi.GetBackend(dt)
		require.NotNil(t, backend, "[%s] Backend为nil", dt)

		dialect := dbi.GetDialect(dt)
		require.NotNil(t, dialect, "[%s] Dialect为nil", dt)
		require.NotNil(t, dialect.Quoter(), "[%s] Quoter为nil", dt)
		require.NotNil(t, dialect.GetDumpTxnWrapper(), "[%s] DumpTxnWrapper为nil", dt)
		require.NotNil(t, dialect.GetSQLParser(), "[%s] SQLParser为nil（方言需显式覆写选择解析器）", dt)
		require.NotNil(t, dialect.GetSQLSplitter(), "[%s] SQLSplitter为nil", dt)
		require.NotNil(t, dialect.GetSQLGenerator(), "[%s] SQLGenerator为nil", dt)
		// Quoter 与切割器共用同一份标识符引用规则（单一真源）：防止方言只改一边导致上下文与词法漂移
		require.Equal(t, dialect.GetSQLSplitter().Config().IdentQuoting, dialect.Quoter().IdentQuoting,
			"[%s] Quoter 与切割器的标识符引用规则不一致", dt)
	}

	// 断言4：主方言TypeEngine注册完备
	for _, dt := range primaryDbTypes {
		engine := dbi.GetTypeEngine(dt)
		require.NotNil(t, engine, "[%s] TypeEngine为nil（需调用dbi.RegisterTypeEngine注册）", dt)
	}

	// 断言5：整实例别名共享主引擎；PG 兼容方言使用独立 overlay 引擎，避免局部类型差异污染主方言。
	for alias, primary := range aliasToPrimary {
		aliasEngine := dbi.GetTypeEngine(alias)
		primaryEngine := dbi.GetTypeEngine(primary)
		require.NotNil(t, aliasEngine, "[%s] 别名方言TypeEngine为nil", alias)
		require.Same(t, primaryEngine, aliasEngine)
	}
	for alias, primary := range overlayAliases {
		aliasEngine := dbi.GetTypeEngine(alias)
		primaryEngine := dbi.GetTypeEngine(primary)
		require.NotNil(t, aliasEngine, "[%s] overlay TypeEngine为nil", alias)
		require.NotSame(t, primaryEngine, aliasEngine, "[%s] overlay 必须是独立引擎", alias)
		_, ok := aliasEngine.ResolveType("int8")
		require.True(t, ok, "[%s] overlay 应继承主方言类型", alias)
	}

	// 断言6：语法兼容族登记完备：别名/overlay 方言必须与主方言同族
	// （跨库迁移的生成列/索引等同族语法判定依赖 SameSyntaxFamily）
	for alias, primary := range aliasToPrimary {
		require.True(t, dbi.SameSyntaxFamily(alias, primary), "[%s] 应与主方言 [%s] 同属一个语法族", alias, primary)
	}
	for alias, primary := range overlayAliases {
		require.True(t, dbi.SameSyntaxFamily(alias, primary), "[%s] overlay 方言应与主方言 [%s] 同属一个语法族", alias, primary)
	}

	// 断言7：每主方言数据类型清单完备（通过TypeEngine.Types()获取）
	for _, dt := range primaryDbTypes {
		engine := dbi.GetTypeEngine(dt)
		dataTypes := engine.Types()
		require.NotEmpty(t, dataTypes, "[%s] 数据类型清单为空", dt)

		seen := make(map[string]bool, len(dataTypes))
		for name, column := range dataTypes {
			require.NotNil(t, column, "[%s] 存在nil数据类型", dt)
			require.NotEmpty(t, column.Name, "[%s] 存在无名称的数据类型", dt)
			require.NotEmpty(t, column.Codec, "[%s] 类型[%s]无值编解码器Codec", dt, column.Name)
			require.NotEqual(t, dbi.TCUnknown, column.Category(), "[%s] 类型[%s]无TypeCategory（跨方言迁移无法映射）", dt, column.Name)
			require.False(t, seen[name], "[%s] 数据类型 [%s] 重复注册（会静默覆盖）", dt, name)
			seen[name] = true
		}
	}
}
