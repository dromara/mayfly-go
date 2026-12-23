package entity

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDbMaskRuleQueryBindsKeyword(t *testing.T) {
	req := httptest.NewRequest("GET", "/?name=phone&keyword=mobile&pageNum=2&pageSize=20", nil)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	var query DbMaskRuleQuery
	require.NoError(t, ctx.ShouldBindQuery(&query))
	assert.Equal(t, "phone", query.Name)
	assert.Equal(t, "mobile", query.Keyword)
	assert.Equal(t, 2, query.PageNum)
	assert.Equal(t, 20, query.PageSize)
}

func TestDbMaskColumnQueryBindsInstanceAndScope(t *testing.T) {
	req := httptest.NewRequest("GET", "/?instanceCode=inst_7&dbName=app&tableName=t_user&columnName=phone", nil)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	var query DbMaskColumnQuery
	require.NoError(t, ctx.ShouldBindQuery(&query))
	assert.Equal(t, "inst_7", query.InstanceCode)
	assert.Equal(t, "app", query.DbName)
	assert.Equal(t, "t_user", query.TableName)
	assert.Equal(t, "phone", query.ColumnName)
}
