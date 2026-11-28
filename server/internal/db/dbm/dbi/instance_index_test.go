package dbi

// 实例 → 连接 ID 索引的语义守卫。
//
// 这张索引是「改配置后失效旧连接池」的唯一完整清单：池键是调用方传入的 locator
// （`库` 或 `库/schema`），按 (dbId, locator) 逐个关池永远枚举不全，只有一个实例下
// 全部 connId 被登记过，才能在配置变更时一次清干净（见 dbm.CloseInstanceConns）。
//
// 运行：cd server && go test -count=1 -run TestInstanceConnIndex ./internal/db/dbm/dbi/

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInstanceConnIndexRegisterForgetAndCopy(t *testing.T) {
	const instanceId = uint64(987654321)

	RegisterInstanceConn(0, "ignored")   // 实例为 0 不登记
	RegisterInstanceConn(instanceId, "") // 空 connId 不登记
	assert.Empty(t, GetConnIdsByInstance(instanceId), "非法输入不得进入索引")

	RegisterInstanceConn(instanceId, "db:1/localhost:3306:a")
	RegisterInstanceConn(instanceId, "db:2/localhost:3306:a")
	assert.ElementsMatch(t, []string{"db:1/localhost:3306:a", "db:2/localhost:3306:a"}, GetConnIdsByInstance(instanceId))

	// 返回的是副本：调用方改切片不得影响索引（关闭池时会遍历它）
	got := GetConnIdsByInstance(instanceId)
	got[0] = "tampered"
	assert.NotContains(t, GetConnIdsByInstance(instanceId), "tampered", "GetConnIdsByInstance 必须返回副本")

	// Unregister 只摘掉指定的一条
	UnregisterInstanceConn(instanceId, "db:1/localhost:3306:a")
	assert.Equal(t, []string{"db:2/localhost:3306:a"}, GetConnIdsByInstance(instanceId))

	// Forget：一次摘掉全部并返回被摘掉的清单（CloseInstanceConns 据此关池）
	forgotten := ForgetInstanceConns(instanceId)
	assert.Equal(t, []string{"db:2/localhost:3306:a"}, forgotten)
	assert.Empty(t, GetConnIdsByInstance(instanceId), "摘除后索引必须清空，否则残留死 connId")
	assert.Empty(t, ForgetInstanceConns(instanceId), "重复摘除必须幂等")
	assert.Nil(t, ForgetInstanceConns(0), "实例为 0 时不得动索引")
}
