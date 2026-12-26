package application

// 实例/库连接池失效的语义与接线守卫。
//
// 统一资源模型下实例的保存/删除由资源模块承接，db 模块通过 ChangeListener 在提交后
// 按实例 code 回收名下全部连接池（含旧指纹池与按实例直连产生的池）；库配置的保存/删除
// 仍由 dbApp 在事务提交后按库 code 关池。

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"os"
	"regexp"
	"strings"
	"testing"
)

func readSource(t *testing.T, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(src)
}

// TestInstancePoolInvalidationWiring 实例保存/删除必须按实例 code 回收全部连接池。
func TestInstancePoolInvalidationWiring(t *testing.T) {
	body := readSource(t, "resource_type.go")

	if !strings.Contains(body, "resourceapp.WithPoolEvictListener(closeInstanceConns)") {
		t.Fatal("数据库实例类型必须注册连接池回收监听器，否则保存/删除后不会失效连接池")
	}
	start := strings.Index(body, "func closeInstanceConns(instanceCode string) {")
	if start == -1 {
		t.Fatal("closeInstanceConns 应存在")
	}
	fn := body[start:]
	if !strings.Contains(fn, "dbm.CloseInstanceConns(instanceCode)") {
		t.Fatal("closeInstanceConns 必须委托 dbm.CloseInstanceConns 按实例索引回收")
	}

	// 回调不得修改资源实体或 panic（无连接池时回收是空操作）
	l := resourceapp.NewPoolEvictListener(closeInstanceConns)
	r := &resentity.Resource{Type: consts.ResourceTypeDbInstance, Code: "db_none"}
	l.AfterSave(context.Background(), r)
	l.AfterDelete(context.Background(), r)
}

// TestInstanceDeleteInvalidatesPools 删除实例必须级联清理名下库配置，并回收它名下全部连接池。
//
// 统一资源模型下实例删除由资源模块承接：db 模块通过 DeleteCleaner 在删除事务内级联删除
// 名下库配置（及其从属数据），不再以「仍有库」拒绝删除；保存与删除共用资源核心的
// WithPoolEvictListener（AfterSave/AfterDelete 一对回调），因此删除路径的关池由注册项本身保证，
// 不会与保存路径分叉。
func TestInstanceDeleteInvalidatesPools(t *testing.T) {
	body := readSource(t, "resource_type.go")

	if !strings.Contains(body, "resourceapp.WithDeleteCleaner(func() resourceapp.DeleteCleaner { return dbDeleteCleaner{} })") {
		t.Fatal("数据库实例必须注册 DeleteCleaner 级联清理名下库配置")
	}
	if strings.Contains(body, "NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrDbInstanceHasDatabases") {
		t.Fatal("删除实例不得再因名下仍有库配置而报错拒绝")
	}
	start := strings.Index(body, "func (dbDeleteCleaner) CleanupDelete(")
	if start == -1 {
		t.Fatal("dbDeleteCleaner.CleanupDelete 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}
	if !strings.Contains(fn, `Eq("instance_code", r.Code)`) {
		t.Fatal("删除实例必须按实例 code 清理名下库配置，避免悬空引用")
	}
	for _, repo := range []string{"repository.DbSQL]", "repository.DbSQLExec]"} {
		if !strings.Contains(fn, repo) {
			t.Fatalf("删除实例必须级联清理库配置的从属数据（缺 %s）", repo)
		}
	}

	if !strings.Contains(body, "resourceapp.WithPoolEvictListener(closeInstanceConns)") {
		t.Fatal("删除实例必须按实例 code 回收全部连接池，否则按库建立的池全部残留")
	}
}

// TestCloseDbTakesNoDerivedLocator 关池不得再从库配置的授权允许列表反推池键。
//
// t_db.Database 在「全部库」模式下是空串，按它拼出的键恒为 `db-<id>:`，与真实键
// （`db-<id>:<用户实际打开的库位>`）无交集，于是删库配置后一条池也关不到，只能等对端空闲超时。
// 库配置的池按 dbCode 前缀统一回收（含未建成连接的空池），因此 CloseDb 只能接库 code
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
