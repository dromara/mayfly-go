package application

// 实例连接池失效的语义与接线守卫。
//
// 连接语义变化（host/port/类型/参数/SSH/凭证/TLS）必须失效旧池；名称/备注等展示字段
// 不应打断活跃会话。池键是 locator，逐个关池枚举不全，因此统一走实例索引。
//
// 运行：cd server && go test -count=1 -run TestInstancePoolInvalidationWiring ./internal/db/application/

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

func TestInstancePoolInvalidationWiring(t *testing.T) {
	src, err := os.ReadFile("db_instance.go")
	if err != nil {
		t.Fatalf("read db_instance.go: %v", err)
	}
	body := string(src)

	// 定位保存（新增/编辑共用）函数：以 SaveDbInstance 方法签名到下一个顶层函数为界
	start := strings.Index(body, "func (app *instanceAppImpl) SaveDbInstance(")
	if start == -1 {
		t.Fatal("instanceAppImpl.SaveDbInstance 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}

	txPos := strings.Index(fn, "app.Tx(")
	closePos := strings.Index(fn, "dbm.CloseInstanceConns(oldInstance.Id)")
	guardPos := strings.Index(fn, "if dbInstanceConnectionChanged(oldInstance, instanceEntity, credentialsChanged)")
	if closePos == -1 || guardPos == -1 {
		t.Fatal("实例保存后必须按连接语义变化条件失效该实例的全部连接池")
	}
	if txPos == -1 || txPos > guardPos || guardPos > closePos {
		t.Fatal("连接语义判断与关池必须发生在保存事务之后")
	}
}

func TestDbInstanceConnectionChangedOnlyForConnectionFields(t *testing.T) {
	empty := ""
	params := "charset=utf8mb4"
	base := &entity.DbInstance{Type: "mysql", Host: "127.0.0.1", Port: 3306, Network: "tcp", Params: &params}

	if dbInstanceConnectionChanged(base, &entity.DbInstance{
		Type: base.Type, Host: base.Host, Port: base.Port, Network: base.Network, Params: &params,
		Name: "renamed", Remark: &empty,
	}, false) {
		t.Fatal("名称/备注变化不得失效连接池")
	}
	if !dbInstanceConnectionChanged(base, &entity.DbInstance{
		Type: base.Type, Host: "127.0.0.2", Port: base.Port, Network: base.Network, Params: &params,
	}, false) {
		t.Fatal("host 变化必须失效连接池")
	}
	if !dbInstanceConnectionChanged(base, &entity.DbInstance{
		Type: base.Type, Host: base.Host, Port: base.Port, Network: base.Network, Params: &empty,
	}, false) {
		t.Fatal("连接参数变化必须失效连接池")
	}
	next := &entity.DbInstance{
		Type: base.Type, Host: base.Host, Port: base.Port, Network: base.Network, Params: &params,
	}
	next.SetExtraValue(entity.ExtraKeyTLSMode, "require")
	if !dbInstanceConnectionChanged(base, next, false) {
		t.Fatal("TLS/Extra 变化必须失效连接池")
	}
	if !dbInstanceConnectionChanged(base, base, true) {
		t.Fatal("凭证变化必须失效连接池")
	}
}

func TestDbInstanceAuthCertsChanged(t *testing.T) {
	old := []*tagentity.ResourceAuthCert{{Name: "ac", Username: "u", Ciphertext: "cipher", Type: tagentity.AuthCertTypePrivate}}
	unchanged := []*tagentity.ResourceAuthCert{{Name: "ac", Username: "u", Ciphertext: "", Type: tagentity.AuthCertTypePrivate}}
	if dbInstanceAuthCertsChanged(old, unchanged) {
		t.Fatal("前端不回显密码时不得误判凭证变化")
	}
	if !dbInstanceAuthCertsChanged(old, []*tagentity.ResourceAuthCert{{Name: "ac", Username: "u2", Type: tagentity.AuthCertTypePrivate}}) {
		t.Fatal("用户名变化必须判为连接变化")
	}
	if !dbInstanceAuthCertsChanged(old, []*tagentity.ResourceAuthCert{{Name: "ac", Username: "u", Ciphertext: "new", Type: tagentity.AuthCertTypePrivate}}) {
		t.Fatal("显式修改密码必须判为连接变化")
	}
}

// TestInstanceDeleteInvalidatesPools 删除实例必须按实例索引回收它名下全部连接池。
//
// 级联的 dbApp.Delete 只盖得到还有库配置行的连接；按实例直连产生的池（取库名、元数据）
// 没有任何配置可反推键，不在这里兜底就会留在内存里直到进程重启。
// 关池必须排在删除事务成功之后：事务失败时配置仍在，不该把活跃会话的池拆掉
func TestInstanceDeleteInvalidatesPools(t *testing.T) {
	src, err := os.ReadFile("db_instance.go")
	if err != nil {
		t.Fatalf("read db_instance.go: %v", err)
	}
	body := string(src)

	start := strings.Index(body, "func (app *instanceAppImpl) Delete(")
	if start == -1 {
		t.Fatal("instanceAppImpl.Delete 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}

	closePos := strings.Index(fn, "dbm.CloseInstanceConns(")
	if closePos == -1 {
		t.Fatal("删除实例必须按实例索引回收全部连接池，否则按库建立的池全部残留")
	}
	txPos := strings.Index(fn, "app.Tx(")
	if txPos == -1 || txPos > closePos {
		t.Fatal("关池必须发生在删除事务之后，事务失败不得拆池")
	}
}

// TestCloseDbTakesNoDerivedLocator 关池不得再从库配置的授权允许列表反推池键。
//
// t_db.Database 在「全部库」模式下是空串，按它拼出的键恒为 `db-<id>:`，与真实键
// （`db-<id>:<用户实际打开的库位>`）无交集，于是删库配置后一条池也关不到，只能等对端空闲超时。
// 键清单的唯一真源是实例反向索引，所以 CloseDb 只能接库 id
func TestCloseDbTakesNoDerivedLocator(t *testing.T) {
	src, err := os.ReadFile("db.go")
	if err != nil {
		t.Fatalf("read db.go: %v", err)
	}
	body := string(src)

	calls := regexp.MustCompile(`dbm\.CloseDb\([^)]*\)`).FindAllString(body, -1)
	if len(calls) == 0 {
		t.Fatal("库配置的保存/删除必须回收其连接池")
	}
	for _, call := range calls {
		if strings.Contains(call, ",") {
			t.Fatalf("CloseDb 不得再接收反推的库位参数（键清单来自索引）：%s", call)
		}
	}
}

// TestCloseDbAfterTxCommit 删改库配置的关池必须排在事务提交成功之后：
// 事务失败时配置没变，提前拆池会让在跑的会话白白重建连接；
// 提交成功后再失效，旧池里缓存的 TagPath/凭证才不会与新配置错位
func TestCloseDbAfterTxCommit(t *testing.T) {
	src, err := os.ReadFile("db.go")
	if err != nil {
		t.Fatalf("read db.go: %v", err)
	}
	body := string(src)

	for name, sig := range map[string]string{
		"SaveDb": "func (d *dbAppImpl) SaveDb(",
		"Delete": "func (d *dbAppImpl) Delete(",
	} {
		start := strings.Index(body, sig)
		if start == -1 {
			t.Fatalf("%s 应存在", name)
		}
		fn := body[start:]
		if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
			fn = fn[:end+1]
		}
		closePos := strings.Index(fn, "dbm.CloseDb(")
		if closePos == -1 {
			t.Fatalf("%s 必须回收该库配置的连接池", name)
		}
		// 取最后一个 d.Tx(：SaveDb 有新建/编辑两条分支，关池要排在编辑分支提交之后
		txPos := strings.LastIndex(fn, "d.Tx(")
		if txPos == -1 || txPos > closePos {
			t.Fatalf("%s 的关池必须排在事务提交之后（txPos=%d, closePos=%d）", name, txPos, closePos)
		}
	}
}
