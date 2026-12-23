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
	const instanceCode = "db_987654321"

	RegisterInstanceConn("", "ignored")    // 实例为空不登记
	RegisterInstanceConn(instanceCode, "") // 空 connId 不登记
	assert.Empty(t, GetConnIdsByInstance(instanceCode), "非法输入不得进入索引")

	RegisterInstanceConn(instanceCode, "db:dbname_1:fp:localhost:3306:a")
	RegisterInstanceConn(instanceCode, "db:dbname_2:fp:localhost:3306:a")
	assert.ElementsMatch(t, []string{"db:dbname_1:fp:localhost:3306:a", "db:dbname_2:fp:localhost:3306:a"}, GetConnIdsByInstance(instanceCode))

	// 返回的是副本：调用方改切片不得影响索引（关闭池时会遍历它）
	got := GetConnIdsByInstance(instanceCode)
	got[0] = "tampered"
	assert.NotContains(t, GetConnIdsByInstance(instanceCode), "tampered", "GetConnIdsByInstance 必须返回副本")

	// Forget：一次摘掉全部并返回被摘掉的清单（CloseInstanceConns 据此关池）
	forgotten := ForgetInstanceConns(instanceCode)
	assert.ElementsMatch(t, []string{"db:dbname_1:fp:localhost:3306:a", "db:dbname_2:fp:localhost:3306:a"}, forgotten)
	assert.Empty(t, GetConnIdsByInstance(instanceCode), "摘除后索引必须清空，否则残留死 connId")
	assert.Empty(t, ForgetInstanceConns(instanceCode), "重复摘除必须幂等")
	assert.Nil(t, ForgetInstanceConns(""), "实例为空时不得动索引")
}

// TestInstanceConnIndexDeduplicates 同一 connId 重复注册只保留一份。
//
// 池被健康检查回收后再次建连会重复注册，不去重会让索引随回收次数无界增长
// （GetDbConnByInstanceCode 每次都要遍历它）
func TestInstanceConnIndexDeduplicates(t *testing.T) {
	const instanceCode = "db_987654322"
	defer ForgetInstanceConns(instanceCode)

	for i := 0; i < 5; i++ {
		RegisterInstanceConn(instanceCode, "db:dbname_3:fp:localhost:3306:b")
	}
	assert.Equal(t, []string{"db:dbname_3:fp:localhost:3306:b"}, GetConnIdsByInstance(instanceCode))

	// 重复注册不改变去重语义：摘一次即彻底移除
	ForgetInstanceConns(instanceCode)
	assert.Empty(t, GetConnIdsByInstance(instanceCode))
}

// TestForgetDbConnsTakesExactlyOneDb 按库配置摘除池键：同一个库的连接可能挂在不同实例
// 映射下（改挂实例后重建过连接），必须跨实例一次摘全；前缀判定必须带键分隔符，
// 否则 `db-2:` 会误伤 `db-26:`、`db-26:` 会误伤 `db-260:`
func TestForgetDbConnsTakesExactlyOneDb(t *testing.T) {
	const instA = "db_987654323"
	const instB = "db_987654324"
	defer ForgetInstanceConns(instA)
	defer ForgetInstanceConns(instB)

	RegisterInstanceConn(instA, "db:dbname_2:fp:mayfly_go")
	RegisterInstanceConn(instA, "db:dbname_26:fp:mayfly_go")
	RegisterInstanceConn(instB, "db:dbname_26:fp:e2e_acl")
	RegisterInstanceConn(instB, "db:dbname_260:fp:x")

	assert.ElementsMatch(t,
		[]string{"db:dbname_26:fp:mayfly_go", "db:dbname_26:fp:e2e_acl"},
		ForgetDbConns("dbname_26"),
		"必须跨实例摘掉该库全部键，且不误伤 dbname_2 与 dbname_260")

	assert.Equal(t, []string{"db:dbname_2:fp:mayfly_go"}, GetConnIdsByInstance(instA), "其他库的登记必须原样保留")
	assert.Equal(t, []string{"db:dbname_260:fp:x"}, GetConnIdsByInstance(instB), "其他库的登记必须原样保留")

	assert.Empty(t, ForgetDbConns("dbname_26"), "重复摘除必须幂等")
	assert.Nil(t, ForgetDbConns(""), "库为空时不得动索引")
}
