package application

// 实例连接池失效的语义与接线守卫。
//
// 连接语义变化（host/port/类型/参数/SSH/凭证/TLS）必须失效旧池；名称/备注等展示字段
// 不应打断活跃会话。池键是 locator，逐个关池枚举不全，因此统一走实例索引。
//
// 运行：cd server && go test -count=1 -run TestInstancePoolInvalidationWiring ./internal/db/application/

import (
	"os"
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
