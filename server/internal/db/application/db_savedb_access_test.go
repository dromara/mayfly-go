package application

// SaveDb 的资源可达双轨接线守卫。
//
// 新建分支曾无任何资源校验（任何登录账号可把库挂进任意凭证下），编辑分支换挂凭证
// 也不判新凭证可达。校验逻辑依赖 IOC 装配的 access 门面/repo，单测起不了完整 handler，
// 按本仓既有范式（db_instance_pool_invalidation_test.go）用源码接线断言钉住：
// 校验必须存在、必须在写入/副作用之前。结构变了请同步检查本守卫。
//
// 判定一律经 access 门面（accessApp.CheckByCode）；直接调 tagApp.CanAccess* 属于
// 绕过统一授权入口，同样判红。
//
// 运行：cd server && go test -count=1 -run TestSaveDbAccessWiring ./internal/db/application/

import (
	"os"
	"strings"
	"testing"
)

func saveDbFnBody(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("db.go")
	if err != nil {
		t.Fatalf("read db.go: %v", err)
	}
	body := string(src)
	start := strings.Index(body, "func (d *dbAppImpl) SaveDb(")
	if start == -1 {
		t.Fatal("dbAppImpl.SaveDb 应存在")
	}
	fn := body[start:]
	if end := strings.Index(fn[1:], "\nfunc "); end != -1 {
		fn = fn[:end+1]
	}
	return fn
}

func TestSaveDbAccessWiring(t *testing.T) {
	fn := saveDbFnBody(t)

	certCheck := `d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Name)`
	if strings.Contains(fn, "d.tagApp.CanAccessByCode(") {
		t.Fatal("资源判定必须经 access 门面，不得直接调标签树的方法绕过统一授权入口")
	}

	// 新建分支：凭证可达校验必须先于 Insert/Tx（被拒时不得落任何行）
	createStart := strings.Index(fn, "if dbEntity.Id == 0 {")
	if createStart == -1 {
		t.Fatal("SaveDb 新建分支应存在")
	}
	createSeg := fn[createStart:]
	if end := strings.Index(createSeg, "// 如果存在该库"); end != -1 {
		createSeg = createSeg[:end]
	}
	certPos := strings.Index(createSeg, certCheck)
	insertPos := strings.Index(createSeg, "d.Insert(")
	if certPos == -1 {
		t.Fatal("新建分支必须校验目标授权凭证的资源可达性，否则任何登录账号可把库挂进他人凭证下")
	}
	if insertPos == -1 || certPos > insertPos {
		t.Fatal("凭证可达校验必须先于 Insert")
	}

	// 编辑分支：换挂凭证必须判新凭证可达，且先于关连接等副作用
	moveGuard := "if authCert.Name != old.AuthCertName {"
	movePos := strings.Index(fn, moveGuard)
	if movePos == -1 {
		t.Fatal("编辑分支换挂凭证时必须校验新凭证可达，否则可把库挪进他人凭证下改变授权面")
	}
	moveSeg := fn[movePos:]
	if !strings.Contains(moveSeg[:strings.Index(moveSeg, "}")+1], "TagTypeAuthCert") {
		t.Fatal("换挂凭证分支内必须出现对新凭证的 CanAccessByCode 校验")
	}
	closePos := strings.Index(fn, "dbm.CloseDb(")
	if closePos == -1 || movePos > closePos {
		t.Fatal("换挂凭证校验必须先于关连接副作用，被拒时不留半截状态")
	}

	// 编辑分支对旧资源的可达校验不得丢失
	if !strings.Contains(fn, "d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), old.Code)") {
		t.Fatal("编辑分支必须保留对旧库资源的可达校验")
	}
}
