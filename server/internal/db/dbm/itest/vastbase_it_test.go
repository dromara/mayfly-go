package itest

// Vastbase 真机元数据回归：默认跳过，设置 MAYFLY_IT_VASTBASE_* 后执行。
// 需要真实实例时同时设置 MAYFLY_IT_REQUIRED_DIALECTS=vastbase，连接失败会使门禁失败而不是静默跳过。
//
// 运行示例：
// MAYFLY_IT_VASTBASE_HOST=<host> MAYFLY_IT_VASTBASE_PORT=<port> \
// MAYFLY_IT_VASTBASE_USERNAME=<user> MAYFLY_IT_VASTBASE_PASSWORD=... \
// MAYFLY_IT_VASTBASE_DATABASE=vastbase MAYFLY_IT_REQUIRED_DIALECTS=vastbase \
// go test -count=1 -run '^TestITVastbaseTableMetadata$' -v ./internal/db/dbm/itest/

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cast"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/ititest/scratchclean"
)

func TestITVastbaseTableMetadata(t *testing.T) {
	host := strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_HOST"))
	if host == "" {
		scratchclean.SkipOrRequire(t, "vastbase", "MAYFLY_IT_VASTBASE_HOST is not configured")
		return
	}

	port := 5432
	if value := strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_PORT")); value != "" {
		parsed, err := strconv.Atoi(value)
		require.NoError(t, err)
		port = parsed
	}
	database := strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_DATABASE"))
	if database == "" {
		database = "vastbase"
	}

	info := &dbi.DbInfo{
		Type: "vastbase", Host: host, Port: port,
		Username: strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_USERNAME")),
		Password: os.Getenv("MAYFLY_IT_VASTBASE_PASSWORD"),
		Database: database,
	}
	probe, err := dbm.Conn(itCtx(), info)
	if err != nil {
		scratchclean.SkipOrRequire(t, "vastbase", err.Error())
		return
	}
	defer probe.Close()

	_, serverRows, err := probe.Query("SELECT current_database() AS dbname, current_schema() AS schema_name, version() AS server_version")
	require.NoError(t, err)
	require.Len(t, serverRows, 1)
	t.Logf("vastbase server: db=%v schema=%v version=%v", serverRows[0]["dbname"], serverRows[0]["schema_name"], serverRows[0]["server_version"])

	_, tableRows, err := probe.Query(`SELECT n.nspname AS "schemaName", c.relname AS "tableName"
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'r'
  AND n.nspname NOT LIKE 'pg_%'
  AND n.nspname <> 'information_schema'
  AND has_schema_privilege(n.oid, 'USAGE')
ORDER BY n.nspname, c.relname`)
	require.NoError(t, err)
	if len(tableRows) == 0 {
		scratchclean.SkipOrRequire(t, "vastbase", "no accessible business schema contains base tables")
		return
	}

	schema := strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_SCHEMA"))
	table := strings.TrimSpace(os.Getenv("MAYFLY_IT_VASTBASE_TABLE"))
	if schema == "" || table == "" {
		schema = strings.TrimSpace(cast.ToString(tableRows[0]["schemaName"]))
		table = strings.TrimSpace(cast.ToString(tableRows[0]["tableName"]))
	}
	require.NotEmpty(t, schema)
	require.NotEmpty(t, table)
	require.NoError(t, probe.Close())

	info.Schema = schema
	conn, err := dbm.Conn(itCtx(), info)
	require.NoError(t, err)
	defer conn.Close()
	t.Logf("vastbase metadata table: %s.%s", schema, table)

	tables, err := conn.Metadata().GetTables(table)
	require.NoError(t, err, "Vastbase 表列表元数据查询失败")
	require.Len(t, tables, 1)
	assert.Equal(t, table, tables[0].TableName)

	columns, err := conn.Metadata().GetColumns(table)
	require.NoError(t, err, "Vastbase 列元数据查询失败")
	require.NotEmpty(t, columns, "Vastbase 列元数据不应为空")

	primaryKeys, err := conn.Metadata().GetPrimaryKeys(table)
	require.NoError(t, err, "Vastbase 主键元数据查询失败")
	keys, err := conn.Metadata().GetKeys(itCtx(), schema, table)
	require.NoError(t, err, "Vastbase 主键/唯一键元数据查询失败")
	for _, key := range keys {
		for i, column := range key.Columns {
			assert.Equal(t, i+1, column.Ordinal, "Vastbase 约束 [%s] 键内顺序失真", key.Name)
		}
	}
	for _, column := range columns {
		if column.IsPrimaryKey {
			assert.Positive(t, column.PrimaryKeyOrdinal, "Vastbase 主键列 [%s] 缺少键内顺序", column.ColumnName)
		}
	}
	if len(primaryKeys) > 0 {
		for _, key := range keys {
			if key.Type == dbi.KeyTypePrimary {
				require.Len(t, key.Columns, len(primaryKeys))
				for i := range primaryKeys {
					assert.Equal(t, primaryKeys[i], key.Columns[i].Name)
				}
				break
			}
		}
	}

	indexes, err := conn.Metadata().GetTableIndex(table)
	require.NoError(t, err, "Vastbase 索引元数据查询失败")
	for _, index := range indexes {
		assert.NotEmpty(t, index.ColumnName, "Vastbase 索引 [%s] 列名为空", index.IndexName)
		assert.Positive(t, index.SeqInIndex, "Vastbase 索引 [%s] 缺少键内顺序", index.IndexName)
	}

	sequenceCaps, err := conn.Metadata().SequenceCapabilities(itCtx())
	require.NoError(t, err, "Vastbase 序列能力探测失败")
	sequences, err := conn.Metadata().ListObjects(itCtx(), schema, dbi.KindSequence)
	require.NoError(t, err, "Vastbase 序列元数据查询失败")
	if sequenceCaps.Cache {
		for _, sequence := range sequences {
			assert.NotEmpty(t, sequence.Attrs["cacheSize"], "Vastbase 序列 [%s] 应读取到 cache", sequence.Name)
		}
	}
	t.Logf("vastbase schema objects: keys=%d indexes=%d sequences=%d", len(keys), len(indexes), len(sequences))

	_, err = conn.Metadata().LockWaits(itCtx())
	require.NoError(t, err, "Vastbase 锁等待元数据应回退到 PG9.2 兼容查询")

	if len(sequences) > 0 {
		sequenceIdent := conn.GetDialect().Quoter().QuoteIdent(sequences[0].Name)
		tx, err := conn.Begin()
		require.NoError(t, err)
		// 校正分两条语句：先取事务级咨询锁，再读 last_value 并 setval。
		// 取锁不能并回 setval 同句：等锁的语句沿用等待前的快照，会读到旧值（详见 postgres.AfterInsert）
		lockQuery := fmt.Sprintf("SELECT pg_advisory_xact_lock(hashtext('%s'))", dbi.QuoteEscape(sequenceIdent))
		setvalQuery := fmt.Sprintf("SELECT setval('%s', GREATEST((SELECT last_value FROM %s), 1), true)",
			dbi.QuoteEscape(sequenceIdent), sequenceIdent)
		_, err = conn.TxExecContext(itCtx(), tx, "PREPARE it_vastbase_lock_probe AS "+lockQuery)
		if err == nil {
			_, err = conn.TxExecContext(itCtx(), tx, "DEALLOCATE it_vastbase_lock_probe")
		}
		if err == nil {
			_, err = conn.TxExecContext(itCtx(), tx, "PREPARE it_vastbase_setval_probe AS "+setvalQuery)
		}
		if err == nil {
			_, err = conn.TxExecContext(itCtx(), tx, "DEALLOCATE it_vastbase_setval_probe")
		}
		dbi.RollbackTx(tx)
		require.NoError(t, err, "Vastbase 应能解析先取锁后校正的两条序列语句")
	}

	ddl, err := conn.Metadata().GetTableDDL(table, false)
	require.NoError(t, err, "Vastbase 建表 DDL 读取失败")
	assert.Contains(t, strings.ToUpper(ddl), "CREATE TABLE")
}
