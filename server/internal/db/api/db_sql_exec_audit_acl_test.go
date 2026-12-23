package api

// 审计列表的表级 ACL 预过滤：只把当前账号不可见的表下沉给仓储，分页前完成。

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/domain/entity"
)

type auditAclStub struct {
	sqlexec.TableAclGate
	visible map[string][]string
}

func (a auditAclStub) VisibleTables(_ context.Context, dbCode string, tables []string) ([]string, error) {
	allowed := make(map[string]bool)
	for _, table := range a.visible[dbCode] {
		allowed[table] = true
	}
	result := make([]string, 0, len(tables))
	for _, table := range tables {
		if allowed[table] {
			result = append(result, table)
		}
	}
	return result, nil
}

func TestAuditDeniedTablesBuildsPaginationFilter(t *testing.T) {
	acl := auditAclStub{visible: map[string][]string{"db_1": {"visible"}}}
	rows := []*entity.DbSQLExec{
		{DbCode: "db_1", Table: "secret"},
		{DbCode: "db_1", Table: "visible"},
		{DbCode: "db_1", Table: "-"},
		{DbCode: "db_1", Table: ""},
		{DbCode: "db_2", Table: "other"},
	}
	denied, err := auditDeniedTables(context.Background(), acl, rows)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"db_1": {"secret"}, "db_2": {"other"}}, denied)
}

type auditSnapshotGate struct {
	sqlexec.TableAclGate
	hasRules    bool
	hasRulesErr error
	denied      map[string]struct{}
	deniedErr   error
	deniedCols  []string
	hasRulesHit int
}

func (g *auditSnapshotGate) AssertTablesAllowed(context.Context, string, []string) error {
	return nil
}

func (g *auditSnapshotGate) HasRules(context.Context, string) (bool, error) {
	g.hasRulesHit++
	return g.hasRules, g.hasRulesErr
}

func (g *auditSnapshotGate) DeniedColumnNames(_ context.Context, _ string, _ []string, columns []string) (map[string]struct{}, error) {
	g.deniedCols = columns
	return g.denied, g.deniedErr
}

func TestAuditSnapshotColumnNames(t *testing.T) {
	names, err := auditSnapshotColumnNames(`[{"t_order.id":1,"PHONE":"138"},{"phone":"139","note":"x"}]`)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"id", "phone", "note"}, names)

	names, err = auditSnapshotColumnNames("")
	require.NoError(t, err)
	require.Empty(t, names)
	names, err = auditSnapshotColumnNames(hiddenAuditSnapshot)
	require.NoError(t, err)
	require.Empty(t, names)

	_, err = auditSnapshotColumnNames(`{broken`)
	require.Error(t, err)
}

// 审计快照解析失败不得丢行（分页 Total 已计入）：库有保护规则时整份隐藏，
// 无规则时保留原值；正常快照仍按列级拒绝集合脱敏。
func TestFilterAuditRecordsHidesUnreadableSnapshotWithoutDroppingRow(t *testing.T) {
	broken := &entity.DbSQLExec{DbCode: "db_1", Table: "t_order", OldValue: `{broken`, NewValue: `[{"phone":"138"}]`}

	gate := &auditSnapshotGate{hasRules: true}
	filtered, err := filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{broken})
	require.NoError(t, err)
	require.Len(t, filtered, 1, "解析失败不得丢失审计记录")
	require.Equal(t, hiddenAuditSnapshot, filtered[0].OldValue)
	require.Equal(t, hiddenAuditSnapshot, filtered[0].NewValue)
	require.Equal(t, 1, gate.hasRulesHit)

	gate = &auditSnapshotGate{hasRules: false}
	unprotected := &entity.DbSQLExec{DbCode: "db_2", Table: "t_order", OldValue: `{broken`, NewValue: `[{"phone":"138"}]`}
	filtered, err = filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{unprotected})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	require.Equal(t, `{broken`, filtered[0].OldValue, "无保护规则的库保留原值")
	require.Equal(t, `[{"phone":"138"}]`, filtered[0].NewValue)

	gate = &auditSnapshotGate{denied: map[string]struct{}{"phone": {}}}
	normal := &entity.DbSQLExec{DbCode: "db_3", Table: "t_order", OldValue: `[{"id":1,"phone":"138"}]`, NewValue: `[{"id":1,"phone":"139"}]`}
	filtered, err = filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{normal})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	require.ElementsMatch(t, []string{"id", "phone", "id", "phone"}, gate.deniedCols)
	require.JSONEq(t, `[{"id":1}]`, filtered[0].OldValue)
	require.JSONEq(t, `[{"id":1}]`, filtered[0].NewValue)

	// HasRules 报错必须 fail-closed 返回错误，不能悄悄保留或丢弃记录
	gate = &auditSnapshotGate{hasRulesErr: context.DeadlineExceeded}
	_, err = filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{{DbCode: "db_1", Table: "t_order", OldValue: `{broken`}})
	require.Error(t, err)

	// 列级判定报错同样 fail-closed 上抛，不能把受保护列原样返回
	gate = &auditSnapshotGate{deniedErr: context.DeadlineExceeded}
	_, err = filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{{DbCode: "db_1", Table: "t_order", OldValue: `[{"phone":"138"}]`}})
	require.Error(t, err)
}

// 同一页混合不可解析快照与正常快照时，坏行只隐藏自己，不得影响其它行的保留与脱敏。
func TestFilterAuditRecordsKeepsOtherRowsWhenOneSnapshotUnreadable(t *testing.T) {
	broken := &entity.DbSQLExec{DbCode: "db_1", Table: "t_order", OldValue: `{broken`, NewValue: `[{"phone":"138"}]`}
	normal := &entity.DbSQLExec{DbCode: "db_1", Table: "t_order", OldValue: `[{"id":1,"phone":"138"}]`, NewValue: `[{"id":1,"phone":"139"}]`}

	gate := &auditSnapshotGate{hasRules: true, denied: map[string]struct{}{"phone": {}}}
	filtered, err := filterAuditRecords(context.Background(), gate, []*entity.DbSQLExec{broken, normal})
	require.NoError(t, err)
	require.Len(t, filtered, 2, "坏快照不得导致同页其它审计记录丢失")
	require.Equal(t, hiddenAuditSnapshot, filtered[0].OldValue)
	require.Equal(t, hiddenAuditSnapshot, filtered[0].NewValue)
	require.JSONEq(t, `[{"id":1}]`, filtered[1].OldValue)
	require.JSONEq(t, `[{"id":1}]`, filtered[1].NewValue)
}
