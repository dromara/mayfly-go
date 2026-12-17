package itest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/dbm/dbi"
)

// TestITMysqlCopyTableGeneratedColumns 连库验证 MySQL CopyTable 对生成列（STORED/VIRTUAL）的处理：
// CREATE TABLE LIKE 会复制生成列定义，INSERT ... SELECT 必须使用剔除生成列的显式列清单，
// 否则 MySQL 报 Error 3105；复制后生成列应由新表按表达式重算而非 NULL。
func TestITMysqlCopyTableGeneratedColumns(t *testing.T) {
	conn := mysqlConn(t)
	defer conn.Close()
	quote := conn.GetDialect().Quoter().QuoteIdent

	table := "it_copy_gen"
	copyPrefix := table + "_copy_"
	dropCopies := func() {
		all, err := conn.Metadata().GetTables()
		if err != nil {
			return
		}
		for _, tb := range all {
			if strings.HasPrefix(tb.TableName, copyPrefix) {
				_, _ = conn.Exec("DROP TABLE IF EXISTS " + quote(tb.TableName))
			}
		}
	}
	mustExec(t, conn, "DROP TABLE IF EXISTS "+quote(table))
	dropCopies()
	defer dropCopies() // 注册于 defer conn.Close() 之后 → 返回时先清理（连接仍在）

	mustExec(t, conn, fmt.Sprintf(`CREATE TABLE %s (
		id int NOT NULL,
		a int NOT NULL,
		b int NOT NULL,
		g_sum int GENERATED ALWAYS AS (a + b) STORED,
		g_cat varchar(50) GENERATED ALWAYS AS (concat(a, '-', b)) VIRTUAL,
		PRIMARY KEY (id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`, quote(table)))
	mustExec(t, conn, fmt.Sprintf("INSERT INTO %s (id, a, b) VALUES (1, 10, 20), (2, 3, 4)", quote(table)))

	require.NoError(t, conn.GetDialect().CopyTable(&dbi.DbCopyTable{TableName: table, CopyData: true}))

	tables, err := conn.Metadata().GetTables()
	require.NoError(t, err)
	var copyName string
	for _, tb := range tables {
		if strings.HasPrefix(tb.TableName, copyPrefix) {
			copyName = tb.TableName
			break
		}
	}
	require.NotEmpty(t, copyName, "copy table not found")

	rows := readAllRows(t, conn, copyName, "id")
	require.Len(t, rows, 2)
	assertCell(t, "g_sum", 30, rows[0]["g_sum"])
	assertCell(t, "g_cat", "10-20", rows[0]["g_cat"])
	assertCell(t, "g_sum", 7, rows[1]["g_sum"])
	assertCell(t, "g_cat", "3-4", rows[1]["g_cat"])

	// 复制表继续写入（不写生成列）由目标表表达式重算
	mustExec(t, conn, fmt.Sprintf("INSERT INTO %s (id, a, b) VALUES (3, 5, 6)", quote(copyName)))
	rows = readAllRows(t, conn, copyName, "id")
	require.Len(t, rows, 3)
	assertCell(t, "g_sum", 11, rows[2]["g_sum"])
	assertCell(t, "g_cat", "5-6", rows[2]["g_cat"])
}
