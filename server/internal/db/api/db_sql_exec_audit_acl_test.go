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
	sqlexec.TableAcl
	visible map[uint64][]string
}

func (a auditAclStub) VisibleTables(_ context.Context, dbId uint64, tables []string) ([]string, error) {
	allowed := make(map[string]bool)
	for _, table := range a.visible[dbId] {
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
	acl := auditAclStub{visible: map[uint64][]string{1: {"visible"}}}
	rows := []*entity.DbSQLExec{
		{DbId: 1, Table: "secret"},
		{DbId: 1, Table: "visible"},
		{DbId: 1, Table: "-"},
		{DbId: 1, Table: ""},
		{DbId: 2, Table: "other"},
	}
	denied, err := auditDeniedTables(context.Background(), acl, rows)
	require.NoError(t, err)
	require.Equal(t, map[uint64][]string{1: {"secret"}, 2: {"other"}}, denied)
}
