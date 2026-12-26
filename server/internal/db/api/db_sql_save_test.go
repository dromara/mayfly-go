package api

// 个人 SQL 保存的失败必须上抛：UpdateById/Insert 的错误曾被静默丢弃，
// 界面提示保存成功而 SQL 实际未落库（静默丢用户数据）。这里用真实 handler +
// 故障注入桩钉住「写入失败 → 业务错误上抛」，成功路径同时校验属主隔离字段。
//
// 运行：cd server && go test -count=1 -run TestSaveSQL ./internal/db/api/

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type saveSQLStub struct {
	sqlexec.DbSQL
	existing  bool
	updateErr error
	insertErr error
	updated   *entity.DbSQL
	inserted  *entity.DbSQL
}

func (s *saveSQLStub) GetByCond(ctx context.Context, cond any) error {
	if s.existing {
		if dbSQL, ok := cond.(*entity.DbSQL); ok {
			dbSQL.Id = 42
		}
		return nil
	}
	return errors.New("record not found")
}

func (s *saveSQLStub) UpdateById(_ context.Context, e *entity.DbSQL) error {
	s.updated = e
	return s.updateErr
}

func (s *saveSQLStub) Insert(_ context.Context, e *entity.DbSQL) error {
	s.inserted = e
	return s.insertErr
}

func saveSQLReqCtx(t *testing.T) *req.Ctx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/api/dbs/7/sql",
		strings.NewReader(`{"name":"n","sql":"select 1","type":1,"db":"d"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "dbCode", Value: "db_7"}}

	rc := req.NewCtxWithGin(c)
	rc.MetaCtx = contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 9, Username: "tester"})
	return rc
}

// panicErr 捕获 biz.ErrIsNil 抛出的业务错误；无异常则返回 nil
func panicErr(fn func()) (thrown error) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok {
				thrown = err
			} else {
				thrown = errors.New("non-error panic")
			}
		}
	}()
	fn()
	return nil
}

func TestSaveSQLUpdateFailurePropagates(t *testing.T) {
	stub := &saveSQLStub{existing: true, updateErr: errors.New("update failed: disk full")}
	d := &DbSQL{dbSQLApp: stub}

	err := panicErr(func() { d.SaveSQL(saveSQLReqCtx(t)) })
	require.Error(t, err, "更新失败必须上抛，不能静默吞掉让用户以为保存成功")
	assert.Contains(t, err.Error(), "disk full")
}

func TestSaveSQLInsertFailurePropagates(t *testing.T) {
	stub := &saveSQLStub{existing: false, insertErr: errors.New("insert failed: locked")}
	d := &DbSQL{dbSQLApp: stub}

	err := panicErr(func() { d.SaveSQL(saveSQLReqCtx(t)) })
	require.Error(t, err, "新增失败必须上抛")
	assert.Contains(t, err.Error(), "locked")
}

func TestSaveSQLSuccessKeepsOwnerIsolation(t *testing.T) {
	stub := &saveSQLStub{existing: true}
	d := &DbSQL{dbSQLApp: stub}

	require.NotPanics(t, func() { d.SaveSQL(saveSQLReqCtx(t)) })
	require.NotNil(t, stub.updated)
	assert.Equal(t, uint64(42), stub.updated.Id, "已有记录必须按查得的 id 更新")
	assert.Equal(t, uint64(9), stub.updated.CreatorId, "写入必须绑定当前登录账号，属主隔离不可丢")
	assert.Equal(t, "select 1", stub.updated.SQL)
	assert.Nil(t, stub.inserted)
}
