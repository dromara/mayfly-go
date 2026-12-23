package sqldraft

import (
	"context"
	"errors"
	"strings"
	"testing"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/dbm/dbi"
)

// 列规则在无列名阶段不可完整枚举（白名单/通配）不应阻断结构快照：
// 后续 ensureColumns 拿到真实列名后会用 DeniedColumnNames 精确判定。
func TestBuildSnapshotDegradesWhenDeniedColumnsNotEnumerable(t *testing.T) {
	meta := fixtureMeta()
	dialect := dbi.GetDialect(dbi.ToDbType("mysql"))
	acl := &fakeAcl{
		deniedErr: accessapp.ErrNamesNotEnumerable,
		denied:    map[string]struct{}{"phone": {}},
	}

	snap, err := buildSnapshot(context.Background(), meta, dialect, dbi.ToDbType("mysql"), acl, "db_1", "demo")
	if err != nil {
		t.Fatalf("non-enumerable column rules must not fail snapshot: %v", err)
	}
	if len(snap.tables) != len(fixtureMeta().tables) {
		t.Fatalf("visible tables lost: %d", len(snap.tables))
	}

	// 按表取列时用真实列名精确判定，无权列仍被剔除
	snap.ensureColumns(context.Background(), meta, []string{"t_user"})
	info, ok := snap.find("t_user")
	if !ok {
		t.Fatal("t_user missing from snapshot")
	}
	for _, column := range info.Columns {
		if strings.EqualFold(column.Name, "phone") {
			t.Fatal("denied column phone leaked when DeniedColumns was not enumerable")
		}
	}
	if len(info.Columns) == 0 {
		t.Fatal("allowed columns must still be loaded after degradation")
	}
}

// 非「不可枚举」的读策略失败仍必须让整次快照失败（不能把读库故障当无列规则）。
func TestBuildSnapshotFailsOnOtherDeniedColumnsError(t *testing.T) {
	meta := fixtureMeta()
	dialect := dbi.GetDialect(dbi.ToDbType("mysql"))
	acl := &fakeAcl{deniedErr: errors.New("policy store down")}

	if _, err := buildSnapshot(context.Background(), meta, dialect, dbi.ToDbType("mysql"), acl, "db_1", "demo"); err == nil {
		t.Fatal("policy read failure must fail snapshot")
	}
}

// 按真实列名评估列规则出错时必须 fail-closed：不把任何列明细交给上下文，
// 不能只记日志后照常返回全部列（那会把可能受限的列泄露进提示词/校验结果）。
func TestEnsureColumnsFailsClosedWhenDeniedColumnNamesErrors(t *testing.T) {
	meta := fixtureMeta()
	dialect := dbi.GetDialect(dbi.ToDbType("mysql"))
	acl := &fakeAcl{deniedNamesErr: errors.New("policy store down")}

	snap, err := buildSnapshot(context.Background(), meta, dialect, dbi.ToDbType("mysql"), acl, "db_1", "demo")
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	snap.ensureColumns(context.Background(), meta, []string{"t_user"})
	info, ok := snap.find("t_user")
	if !ok {
		t.Fatal("t_user missing from snapshot")
	}
	if len(info.Columns) != 0 {
		t.Fatalf("columns must not leak when column permission check fails, got %+v", info.Columns)
	}
}
