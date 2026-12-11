package api

// 复制表触发策略接线守卫：copy-table 与 SQL 编辑器/数据导入共用权限码
// db:sqlscript:run，必须共用同一套触发策略判定（import-data 先例，见
// db_data_import.go 的 TestDataImportIsGoverned 同构守卫）。
//
// 曾缺陷：路由无权限码、执行前一次策略都不查——编辑器敲 INSERT...SELECT 被拦，
// 同库点「复制表（含数据）」畅通。判定依赖 IOC 装配的连接与策略应用，
// 单测起不了完整链路，用源码接线断言钉住「判定存在且先于执行」。
//
// 运行：cd server && go test -count=1 -run TestCopyTableIsGoverned ./internal/db/api/

import (
	"os"
	"strings"
	"testing"
)

func TestCopyTableIsGoverned(t *testing.T) {
	src, err := os.ReadFile("db.go")
	if err != nil {
		t.Fatalf("read db.go: %v", err)
	}
	body := string(src)
	start := strings.Index(body, "func (d *Db) CopyTable(")
	if start == -1 {
		t.Fatal("Db.CopyTable 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}

	checkPos := strings.Index(fn, "d.dbSQLExecApp.CheckSqlsWithoutTicket(")
	execPos := strings.Index(fn, "conn.GetDialect().CopyTable(copy)")
	if checkPos == -1 {
		t.Fatal("复制表必须过触发策略判定：与编辑器/导入同权限码的写库入口不得绕过审批闸门")
	}
	if execPos == -1 || checkPos > execPos {
		t.Fatal("策略判定必须先于执行，被拒时不建表不写行")
	}

	// 探针必须覆盖两种形态：结构复制是 DDL，带数据复制是 INSERT...SELECT 写库
	if !strings.Contains(fn, `probes := []string{fmt.Sprintf("create table`) {
		t.Fatal("只复制结构也是 DDL，必须有建表代表语句参与判定")
	}
	if !strings.Contains(fn, `insert into %s select * from %s`) {
		t.Fatal("带数据复制必须有 INSERT...SELECT 代表语句参与判定")
	}
	// 新表名与执行侧同源，禁止在 API 侧另写一份命名约定
	if !strings.Contains(fn, "dbi.CopyTableNewName(") {
		t.Fatal("探针新表名必须用 dbi.CopyTableNewName 单一真源")
	}
	// 带数据复制的表/列硬边界不得丢失
	if !strings.Contains(fn, "AssertWholeTableAllowed(") {
		t.Fatal("带数据复制必须保留整表列级权限校验")
	}
}
