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

	certCheck := `d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Code)`
	if strings.Contains(fn, "d.tagApp.CanAccessByCode(") {
		t.Fatal("资源判定必须经 access 门面，不得直接调标签树的方法绕过统一授权入口")
	}

	// 新建分支：凭证可达校验必须先于 Insert/Tx（被拒时不得落任何行）
	createStart := strings.Index(fn, "if isCreate {")
	if createStart == -1 {
		t.Fatal("SaveDb 新建分支应存在")
	}
	createSeg := fn[createStart:]
	if end := strings.Index(createSeg, "// 如果存在该库"); end != -1 {
		createSeg = createSeg[:end]
	}
	certPos := strings.Index(createSeg, certCheck)
	insertPos := strings.Index(createSeg, "d.Tx(")
	if certPos == -1 {
		t.Fatal("新建分支必须校验目标授权凭证的资源可达性，否则任何登录账号可把库挂进他人凭证下")
	}
	if insertPos == -1 || certPos > insertPos {
		t.Fatal("凭证可达校验必须先于写入事务")
	}

	// 编辑分支：换挂凭证必须判新凭证可达，且先于关连接等副作用
	moveGuard := "if authCert.Code != old.AuthCertCode {"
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

// TestDbConfigTagsProjectedByHost 库配置的标签子树变化唯一经宿主投影器收敛：
//
// 新建/编辑/删除只改 t_db 事实，标签节点由 d.reconcileInstanceTags 在事务内触发实例重投影整树对账；
// 挂载凭证必须归属当前实例（跨实例/公共凭证直接拒绝），否则会把库节点挂到别的实例下污染资源树。
func TestDbConfigTagsProjectedByHost(t *testing.T) {
	src, err := os.ReadFile("db.go")
	if err != nil {
		t.Fatalf("read db.go: %v", err)
	}
	body := string(src)

	// 凭证归属校验先于任何写入/副作用
	saveFn := saveDbFnBody(t)
	ownerCheck := "authCert.ResourceType != consts.ResourceTypeDbInstance || authCert.ResourceCode != dbEntity.InstanceCode"
	ownerPos := strings.Index(saveFn, ownerCheck)
	if ownerPos == -1 || !strings.Contains(saveFn[ownerPos:ownerPos+200], "ErrDbAuthCertMismatch") {
		t.Fatal("SaveDb 必须校验挂载凭证归属当前实例并返回 ErrDbAuthCertMismatch")
	}
	firstTxPos := strings.Index(saveFn, "d.Tx(")
	if firstTxPos == -1 || ownerPos > firstTxPos {
		t.Fatal("凭证归属校验必须先于写入事务")
	}

	// 新建分支：库行落库后由投影器重算实例整树
	createStart := strings.Index(saveFn, "if isCreate {")
	createSeg := saveFn[createStart:]
	if end := strings.Index(createSeg, "// 如果存在该库"); end != -1 {
		createSeg = createSeg[:end]
	}
	if !strings.Contains(createSeg, "d.reconcileInstanceTags(ctx, dbEntity.InstanceCode)") {
		t.Fatal("新建库配置后必须由投影器重算实例标签子树")
	}

	// 编辑分支：改名/换凭证/换实例都在事务内重算实例整树（换实例时旧实例也重算）
	editSeg := saveFn[strings.Index(saveFn, "// 如果存在该库"):]
	if !strings.Contains(editSeg, "d.reconcileInstanceTags(ctx, old.InstanceCode)") ||
		!strings.Contains(editSeg, "d.reconcileInstanceTags(ctx, dbEntity.InstanceCode)") {
		t.Fatal("编辑库配置必须由投影器重算新旧实例的标签子树")
	}

	// 删除分支：删库行后在事务内重算所属实例标签子树
	deleteStart := strings.Index(body, "func (d *dbAppImpl) Delete(")
	if deleteStart == -1 {
		t.Fatal("dbAppImpl.Delete 应存在")
	}
	deleteFn := body[deleteStart:]
	if end := strings.Index(deleteFn[1:], "\nfunc "); end != -1 {
		deleteFn = deleteFn[:end+1]
	}
	if !strings.Contains(deleteFn, "d.reconcileInstanceTags(ctx, db.InstanceCode)") {
		t.Fatal("删除库配置后必须由投影器重算所属实例标签子树")
	}

	// 旧写入口彻底移除（标签树写操作只能经统一投影器）
	for _, legacy := range []string{"RelateTagsByCodeAndType", "UpdateTagName", "ChangeParentTag", "DeleteTagByParam"} {
		if strings.Contains(saveFn, legacy) || strings.Contains(deleteFn, legacy) {
			t.Fatalf("库配置不得再直调旧标签写入口 %s", legacy)
		}
	}
}
