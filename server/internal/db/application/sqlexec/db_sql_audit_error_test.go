package sqlexec

// 数据已提交后的审计失败必须与“执行失败”区分，避免调用方盲目重试造成重复写入。

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/pkg/i18n"
)

type failingAuditRepo struct {
	repository.DbSQLExec
}

func (failingAuditRepo) Insert(context.Context, *entity.DbSQLExec) error {
	return errors.New("audit db unavailable")
}

func TestSaveSQLExecLogAuditFailureStatesDataCommitted(t *testing.T) {
	app := &DbSQLExecAppImpl{dbSQLExecRepo: failingAuditRepo{}}
	ctx := context.Background()
	record := &entity.DbSQLExec{Type: entity.DbSQLExecTypeUpdate}

	err := app.saveSQLExecLog(ctx, record, nil)
	require.Error(t, err)
	require.Equal(t, i18n.TC(ctx, imsg.ErrSqlExecAuditAfterCommit, "error", "audit db unavailable"), err.Error())
	require.Contains(t, err.Error(), "audit db unavailable")
}
