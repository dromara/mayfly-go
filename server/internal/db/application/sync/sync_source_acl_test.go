package sync

// 同步源侧 ACL：SELECT *、FieldMap 映射列与运行期追加列都不能绕过列保护。
// 同步是产物级搬运，不能像交互查询那样静默裁列，因此星号命中整表拒绝，显式列逐项判定。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/domain/entity"
)

type syncSourceAclStub struct {
	sqlexec.TableAclGate
	denyColumn      string
	wholeDeny       bool
	viewScope       *sqlexec.ViewScope
	viewScopeDenied bool
	refs            []sqlexec.ColumnRef
	tables          []string
}

func (s *syncSourceAclStub) HasRules(context.Context, string) (bool, error) { return true, nil }

func (s *syncSourceAclStub) ExpandViewScope(_ context.Context, _ *dbi.DbConn, tables []string) (sqlexec.ViewScope, error) {
	if s.viewScope != nil {
		return *s.viewScope, nil
	}
	return sqlexec.ViewScope{Tables: tables, Resolvable: true}, nil
}

func (s *syncSourceAclStub) AssertViewScopeAllowed(context.Context, string, []string) error {
	if s.viewScopeDenied {
		return fmt.Errorf("view scope denied")
	}
	return nil
}

func (s *syncSourceAclStub) AssertExportAllowed(_ context.Context, _ string, tables []string, _ sqlstmt.Stmt, _ tokenizer.DialectConfig) error {
	s.tables = tables
	if s.wholeDeny {
		return fmt.Errorf("whole table denied")
	}
	return nil
}

func (s *syncSourceAclStub) AssertColumnsAllowed(_ context.Context, _ string, tables []string, refs []sqlexec.ColumnRef) error {
	s.tables = tables
	s.refs = refs
	for _, ref := range refs {
		column := ref.Column
		if idx := strings.LastIndex(column, "."); idx >= 0 {
			column = column[idx+1:]
		}
		if strings.EqualFold(column, s.denyColumn) {
			return fmt.Errorf("column denied: %s", column)
		}
	}
	return nil
}

func syncAclConn() *dbi.DbConn {
	return &dbi.DbConn{Info: &dbi.DbInfo{InstanceCode: "inst_1", DbCode: "db_1", Type: "mysql", Backend: dbi.GetBackend("mysql")}}
}

func TestAssertSyncSourceAclRejectsStarWhenWholeTableDenied(t *testing.T) {
	acl := &syncSourceAclStub{wholeDeny: true}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{SrcDbCode: "db_1", DataSQL: "SELECT * FROM protected_table", FieldMap: `[{"src":"id","target":"id"}]`}

	err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn())
	if err == nil || !strings.Contains(err.Error(), "whole table denied") {
		t.Fatalf("SELECT * must reject whole-table denied source, got %v", err)
	}
}

func TestAssertSyncSourceAclChecksFieldMapAndRuntimeColumns(t *testing.T) {
	acl := &syncSourceAclStub{denyColumn: "phone"}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{
		SrcDbCode: "db_1", DataSQL: "SELECT id, name FROM users", UpdField: "phone",
		FieldMap: `[{"src":"id","target":"id"},{"src":"name","target":"name"}]`,
	}

	err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn())
	if err == nil || !strings.Contains(err.Error(), "phone") {
		t.Fatalf("runtime predicate column must be checked, got %v", err)
	}

	acl.denyColumn = "phone"
	task.UpdField = "id"
	task.FieldMap = `[{"src":"id","target":"id"},{"src":"phone","target":"phone"}]`
	err = app.assertSyncSourceAcl(context.Background(), task, syncAclConn())
	if err == nil || !strings.Contains(err.Error(), "phone") {
		t.Fatalf("field-map source column must be checked, got %v", err)
	}
}

func TestAssertSyncSourceAclAllowsExplicitVisibleColumns(t *testing.T) {
	acl := &syncSourceAclStub{denyColumn: "phone"}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{
		SrcDbCode: "db_1", DataSQL: "SELECT id, name FROM users", UpdField: "id",
		FieldMap: `[{"src":"id","target":"id"},{"src":"name","target":"name"}]`,
	}

	if err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn()); err != nil {
		t.Fatalf("visible explicit columns should pass: %v", err)
	}
}

func TestAssertSyncSourceAclExpandsViewDependencies(t *testing.T) {
	acl := &syncSourceAclStub{
		viewScope: &sqlexec.ViewScope{Tables: []string{"v_users", "users"}, Resolvable: true, HasView: true},
	}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{
		SrcDbCode: "db_1", DataSQL: "SELECT id, name FROM v_users",
		FieldMap: `[{"src":"id","target":"id"},{"src":"name","target":"name"}]`,
	}

	if err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn()); err != nil {
		t.Fatalf("view over unrestricted table should pass: %v", err)
	}
	if !strings.Contains(strings.Join(acl.tables, ","), "users") {
		t.Fatalf("view dependencies must be expanded before export checks, got tables %v", acl.tables)
	}
}

func TestAssertSyncSourceAclRejectsUnresolvableView(t *testing.T) {
	acl := &syncSourceAclStub{
		viewScope: &sqlexec.ViewScope{Tables: []string{"v_users"}, Resolvable: false, HasView: true},
	}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{
		SrcDbCode: "db_1", DataSQL: "SELECT id FROM v_users",
		FieldMap: `[{"src":"id","target":"id"}]`,
	}

	if err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn()); err == nil {
		t.Fatal("unresolvable view dependency must be rejected for synchronization")
	}
}

func TestAssertSyncSourceAclRejectsViewWithProtectedBaseTable(t *testing.T) {
	acl := &syncSourceAclStub{
		viewScope:       &sqlexec.ViewScope{Tables: []string{"v_users", "users"}, Resolvable: true, HasView: true},
		viewScopeDenied: true,
	}
	app := &DataSyncAppImpl{tableAcl: acl}
	task := &entity.DataSyncTask{
		SrcDbCode: "db_1", DataSQL: "SELECT id FROM v_users",
		FieldMap: `[{"src":"id","target":"id"}]`,
	}

	err := app.assertSyncSourceAcl(context.Background(), task, syncAclConn())
	if err == nil || !strings.Contains(err.Error(), "view scope denied") {
		t.Fatalf("view over protected base table must be rejected, got %v", err)
	}
}
