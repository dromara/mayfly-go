package form

import (
	"encoding/json"
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/pkg/utils/jsonx"

	"github.com/stretchr/testify/require"
)

// TestPolicySaveAcceptsStringEncodedIds 前端 json-bigint(storeAsString) 会把超 2^53 的
// 角色/账号 id 回传成字符串：绑定必须接受，否则这类主体的保存/编辑在绑定阶段直接 500。
func TestPolicySaveAcceptsStringEncodedIds(t *testing.T) {
	var f PolicySave
	err := json.Unmarshal([]byte(`{
		"id": "7",
		"scopeType": 22,
		"scopeRef": "db1",
		"objectKind": "db.table",
		"patterns": [{"table": "t_*"}],
		"subjectType": "role",
		"subjectIds": ["9876543210987654348", 2],
		"actions": ["access"],
		"effect": "deny"
	}`), &f)
	require.NoError(t, err)
	require.EqualValues(t, 7, f.Id)
	require.Equal(t, jsonx.Uint64List{9876543210987654348, 2}, f.SubjectIds)
	require.Equal(t, []accessentity.PatternFields{{"table": "t_*"}}, f.Patterns, "结构化模式列表按字段绑定")
}
