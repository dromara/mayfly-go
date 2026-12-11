package oracle

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 不连库校验 meta.sql 新增段落被正确解析且查询就位（真实结果校验留给连库 itest / 本地验证）
func TestOracleMetaSQLNavigatorTemplates(t *testing.T) {
	views := metaSQL.Get(ORACLE_VIEWS_KEY)
	assert.NotEmpty(t, views, "ORACLE_VIEWS 未被解析")
	assert.Contains(t, views, "ALL_VIEWS")
	// owner 谓词由 Go 侧 ownerExpr 下推（schema 空时才回退当前模式），模板自身不得依赖会话态
	assert.Contains(t, views, "v.OWNER = %s")
	assert.NotContains(t, strings.ToUpper(views), "SYS_CONTEXT", "视图内省不得写死会话级 CURRENT_SCHEMA")

	seqs := metaSQL.Get(ORACLE_SEQUENCES_KEY)
	assert.NotEmpty(t, seqs, "ORACLE_SEQUENCES 未被解析")
	assert.Contains(t, seqs, "ALL_SEQUENCES")
	assert.Contains(t, seqs, "s.SEQUENCE_OWNER = %s")
	assert.NotContains(t, strings.ToUpper(seqs), "SYS_CONTEXT", "序列内省不得写死会话级 CURRENT_SCHEMA")
}
