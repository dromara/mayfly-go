package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/config"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type projectorCall struct {
	resourceType int8
	resourceCode string
}

type fakeTagProjector struct {
	calls []projectorCall
	err   error
}

// fakeTagTreeChecker 资源级鉴权桩：allowAll 放行全部，否则按 "type|code" 白名单放行
type fakeTagTreeChecker struct {
	TagTreeChecker
	allowAll bool
	allowed  map[string]bool
}

func (f *fakeTagTreeChecker) CanAccessByCode(_ context.Context, resourceType int8, resourceCode string) error {
	if f.allowAll || f.allowed[fmt.Sprintf("%d|%s", resourceType, resourceCode)] {
		return nil
	}
	return errorx.NewBiz("no permission")
}

func (f *fakeTagProjector) ReconcileResource(_ context.Context, resourceType int8, resourceCode string) error {
	f.calls = append(f.calls, projectorCall{resourceType: resourceType, resourceCode: resourceCode})
	return f.err
}

func newAuthCertTestApp(t *testing.T, projector ResourceTagProjector) *resourceAuthCertAppImpl {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		NamingStrategy:       gormx.MetaNamingStrategy(),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&entity.ResourceAuthCert{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	oldDb := global.Db
	global.Db = db
	oldConf := config.Conf
	config.Conf = &config.Config{Aes: config.Aes{Key: "1234567890123456"}}
	oldContainer := ioc.DefaultContainer
	ioc.DefaultContainer = ioc.NewContainer()
	persistence.InitIoc()
	t.Cleanup(func() {
		global.Db = oldDb
		config.Conf = oldConf
		ioc.DefaultContainer = oldContainer
	})

	app := &resourceAuthCertAppImpl{tagTreeChecker: &fakeTagTreeChecker{allowAll: true}, tagProjector: projector}
	app.Repo = ioc.Get[repository.ResourceAuthCert]()
	return app
}

// TestRelateAuthCertReconcilesHost 凭证关联（含清空）与宿主重投影同事务：
// 任一分支（新增/删除/清空/全删）都触发宿主重投影，投影失败时凭证行变更整体回滚。
func TestRelateAuthCertReconcilesHost(t *testing.T) {
	ctx := context.Background()
	projector := &fakeTagProjector{}
	app := newAuthCertTestApp(t, projector)

	const resourceType entity.TagType = 8
	const resourceCode = "kafka_1"
	wantHost := projectorCall{resourceType: int8(resourceType), resourceCode: resourceCode}
	newCert := func(name, username string) *entity.ResourceAuthCert {
		return &entity.ResourceAuthCert{
			Code: name, Username: username, Ciphertext: "pwd",
			CiphertextType: entity.AuthCertCiphertextTypePassword,
		}
	}

	// 首次关联两个凭证：落库后触发一次宿主重投影
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{newCert("a", "u1"), newCert("b", "u2")},
	}); err != nil {
		t.Fatalf("relate auth certs: %v", err)
	}
	if len(projector.calls) != 1 || projector.calls[0] != wantHost {
		t.Fatalf("relate must reconcile host once: %v", projector.calls)
	}
	certs, err := app.ListResourceAuthCerts(ctx, resourceType, resourceCode)
	if err != nil {
		t.Fatalf("list resource auth certs: %v", err)
	}
	if len(certs) != 2 {
		t.Fatalf("cert count = %d, want 2", len(certs))
	}
	for _, ac := range certs {
		if ac.ResourceCode != resourceCode || ac.ResourceType != int8(resourceType) || ac.Ciphertext == "pwd" {
			t.Fatalf("cert must be persisted & encrypted: %#v", ac)
		}
	}

	// 缩减并修改既有凭证：删除 b、更新 a 的 username，再次触发宿主重投影
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{newCert("a", "u1-new")},
	}); err != nil {
		t.Fatalf("shrink auth certs: %v", err)
	}
	if len(projector.calls) != 2 || projector.calls[1] != wantHost {
		t.Fatalf("shrink must reconcile host: %v", projector.calls)
	}
	certs, err = app.ListResourceAuthCerts(ctx, resourceType, resourceCode)
	if err != nil {
		t.Fatalf("reload resource auth certs: %v", err)
	}
	if len(certs) != 1 || certs[0].Code != "a" || certs[0].Username != "u1-new" {
		t.Fatalf("certs after shrink = %#v", certs)
	}

	// 清空关联（空数组）：删除全部凭证行并触发宿主重投影，收敛掉凭证标签节点
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{},
	}); err != nil {
		t.Fatalf("clear auth certs: %v", err)
	}
	if len(projector.calls) != 3 || projector.calls[2] != wantHost {
		t.Fatalf("clear must reconcile host: %v", projector.calls)
	}
	certs, err = app.ListResourceAuthCerts(ctx, resourceType, resourceCode)
	if err != nil {
		t.Fatalf("reload cleared certs: %v", err)
	}
	if len(certs) != 0 {
		t.Fatalf("clear must remove all certs: %#v", certs)
	}

	// 重投影失败：凭证行变更与重投影同事务回滚（新增分支）
	projector.err = errors.New("reconcile boom")
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{newCert("c", "u3")},
	}); err == nil {
		t.Fatal("relate must fail when host reconcile fails")
	}
	if certs, err = app.ListResourceAuthCerts(ctx, resourceType, resourceCode); err != nil || len(certs) != 0 {
		t.Fatalf("failed relate must roll back cert rows: %#v err=%v", certs, err)
	}

	// 重投影失败：清空分支也必须回滚（已存在凭证不丢）
	projector.err = nil
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{newCert("d", "u4")},
	}); err != nil {
		t.Fatalf("relate for clear rollback: %v", err)
	}
	projector.err = errors.New("reconcile boom")
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{},
	}); err == nil {
		t.Fatal("clear must fail when host reconcile fails")
	}
	if certs, err = app.ListResourceAuthCerts(ctx, resourceType, resourceCode); err != nil || len(certs) != 1 || certs[0].Code != "d" {
		t.Fatalf("failed clear must keep existing certs: %#v err=%v", certs, err)
	}
	projector.err = nil
}

// TestSyncResourceAuthCertsSkipsHostReconcile 资源保存/删除自有统一投影流程只调同步凭证入口，
// 不触发宿主重投影；公开 RelateAuthCert 仍保持同步 + 重投影语义。
func TestSyncResourceAuthCertsSkipsHostReconcile(t *testing.T) {
	ctx := context.Background()
	projector := &fakeTagProjector{}
	app := newAuthCertTestApp(t, projector)
	const resourceType entity.TagType = 8
	const resourceCode = "kafka_1"

	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{Code: "a", Username: "u1", Ciphertext: "pwd"}},
	}); err != nil {
		t.Fatalf("sync auth certs: %v", err)
	}
	if len(projector.calls) != 0 {
		t.Fatalf("SyncResourceAuthCerts must not reconcile host: %v", projector.calls)
	}
	if certs, err := app.ListResourceAuthCerts(ctx, resourceType, resourceCode); err != nil || len(certs) != 1 || certs[0].Code != "a" {
		t.Fatalf("synced certs = %#v err=%v", certs, err)
	}

	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{Code: "a", Username: "u1", Ciphertext: "pwd"}},
	}); err != nil {
		t.Fatalf("relate auth certs: %v", err)
	}
	if len(projector.calls) != 1 {
		t.Fatalf("RelateAuthCert must reconcile host once: %v", projector.calls)
	}
}

// TestRelateAuthCertRejectsDuplicateCodeAcrossResources 凭证编码全局唯一校验（批量查重路径）不丢语义。
func TestRelateAuthCertRejectsDuplicateCodeAcrossResources(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	const resourceType entity.TagType = 8
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_1", ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{Code: "dup", Username: "u1", Ciphertext: "pwd"}},
	}); err != nil {
		t.Fatalf("sync first resource certs: %v", err)
	}
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_2", ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{Code: "dup", Username: "u2", Ciphertext: "pwd"}},
	}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("duplicate cert code across resources = %v, want exist error", err)
	}
}

// TestAuthCertCreateDefaults 新增凭证统一补齐缺省枚举：调用方未显式传 type/ciphertextType 时，
// RelateAuthCert（资源保存关联）与 SaveAuthCert（单凭证新增）都落库普通私有凭证 + 密码密文；
// 已显式指定的类型不被覆盖，更新既有凭证时缺省字段保留旧值不被降级。
func TestAuthCertCreateDefaults(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	const resourceType entity.TagType = 8
	const resourceCode = "kafka_1"
	byName := func() map[string]*entity.ResourceAuthCert {
		t.Helper()
		certs, err := app.ListResourceAuthCerts(ctx, resourceType, resourceCode)
		if err != nil {
			t.Fatalf("list resource auth certs: %v", err)
		}
		out := make(map[string]*entity.ResourceAuthCert, len(certs))
		for _, ac := range certs {
			out[ac.Code] = ac
		}
		return out
	}

	// RelateAuthCert 新增：缺省 Type/CiphertextType 落库默认值且密文照常加密；显式类型保持不变
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{
			{Code: "defaulted", Username: "u1", Ciphertext: "pwd"},
			{Code: "privileged", Username: "u2", Ciphertext: "pwd", Type: entity.AuthCertTypePrivileged, CiphertextType: entity.AuthCertCiphertextTypePrivateKey},
		},
	}); err != nil {
		t.Fatalf("relate auth certs: %v", err)
	}
	certs := byName()
	if got := certs["defaulted"]; got == nil || got.Type != entity.AuthCertTypePrivate || got.CiphertextType != entity.AuthCertCiphertextTypePassword || got.Ciphertext == "" || got.Ciphertext == "pwd" {
		t.Fatalf("defaulted cert = %#v, want private/password with encrypted ciphertext", got)
	}
	if got := certs["privileged"]; got == nil || got.Type != entity.AuthCertTypePrivileged || got.CiphertextType != entity.AuthCertCiphertextTypePrivateKey {
		t.Fatalf("explicit cert = %#v, want privileged/privateKey", got)
	}

	// SaveAuthCert 新增：同样补默认值
	single := &entity.ResourceAuthCert{
		Code: "single", ResourceCode: resourceCode, ResourceType: int8(resourceType),
		Username: "u3", Ciphertext: "pwd",
	}
	if err := app.SaveAuthCert(ctx, single); err != nil {
		t.Fatalf("add single auth cert: %v", err)
	}
	if single.Type != entity.AuthCertTypePrivate || single.CiphertextType != entity.AuthCertCiphertextTypePassword {
		t.Fatalf("single auth cert defaults = type:%d ciphertextType:%d, want 1/1", single.Type, single.CiphertextType)
	}

	// 更新既有凭证未传类型：保留旧值（Privileged/PrivateKey 不被默认值覆盖为 Private）
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{
			{Code: "privileged", Username: "u2-new", Ciphertext: "pwd-new"},
		},
	}); err != nil {
		t.Fatalf("update auth cert without type: %v", err)
	}
	certs = byName()
	if len(certs) != 1 {
		t.Fatalf("certs after update = %d, want 1", len(certs))
	}
	if got := certs["privileged"]; got == nil || got.Type != entity.AuthCertTypePrivileged || got.CiphertextType != entity.AuthCertCiphertextTypePrivateKey || got.Username != "u2-new" {
		t.Fatalf("updated cert = %#v, want preserved privileged/privateKey and new username", got)
	}
}

// TestAuthCertLifecycleReconcilesHost 凭证增/改/删只维护凭证行事实，标签子树由宿主资源重投影统一收敛：
// 新增/del 与宿主重投影同事务（投影失败整体回滚），username 变更触发重投影、其他字段变更不触发。
func TestAuthCertLifecycleReconcilesHost(t *testing.T) {
	ctx := context.Background()
	projector := &fakeTagProjector{}
	app := newAuthCertTestApp(t, projector)

	const resourceType int8 = 8
	const resourceCode = "kafka_1"
	wantHost := projectorCall{resourceType: resourceType, resourceCode: resourceCode}

	// 新增：落库后触发宿主重投影
	ac := &entity.ResourceAuthCert{
		Code: "root", ResourceCode: resourceCode, ResourceType: resourceType,
		Username: "u1", Ciphertext: "p1", CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, ac); err != nil {
		t.Fatalf("add auth cert: %v", err)
	}
	if ac.Id == 0 || ac.Ciphertext == "p1" {
		t.Fatalf("added auth cert must be persisted & encrypted: %#v", ac)
	}
	if len(projector.calls) != 1 || projector.calls[0] != wantHost {
		t.Fatalf("add must reconcile host once: %v", projector.calls)
	}

	// 新增第二个凭证：仅落库与重投影
	second := &entity.ResourceAuthCert{
		Code: "reader", ResourceCode: resourceCode, ResourceType: resourceType,
		Username: "u2", Ciphertext: "p2", CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, second); err != nil {
		t.Fatalf("add second auth cert: %v", err)
	}
	if len(projector.calls) != 2 {
		t.Fatalf("second add must reconcile host: %v", projector.calls)
	}

	// 更新 username：触发宿主重投影（凭证显示名是标签节点名）
	latest, err := app.GetById(ctx, ac.Id)
	if err != nil {
		t.Fatalf("reload auth cert: %v", err)
	}
	latest.Username = "u1-renamed"
	latest.Ciphertext = "p1-new"
	if err := app.SaveAuthCert(ctx, latest); err != nil {
		t.Fatalf("update username: %v", err)
	}
	if len(projector.calls) != 3 || projector.calls[2] != wantHost {
		t.Fatalf("username change must reconcile host: %v", projector.calls)
	}

	// 仅改备注/密文（username 不变）：不触发重投影
	again, err := app.GetById(ctx, ac.Id)
	if err != nil {
		t.Fatalf("reload auth cert: %v", err)
	}
	again.Remark = "rotated"
	again.Ciphertext = "p1-rotated"
	if err := app.SaveAuthCert(ctx, again); err != nil {
		t.Fatalf("update password only: %v", err)
	}
	if len(projector.calls) != 3 {
		t.Fatalf("non-username update must not reconcile host: %v", projector.calls)
	}

	// 删除一个凭证（仍有剩余）：触发宿主重投影
	if err := app.DeleteAuthCert(ctx, ac.Id); err != nil {
		t.Fatalf("delete auth cert: %v", err)
	}
	if len(projector.calls) != 4 || projector.calls[3] != wantHost {
		t.Fatalf("delete must reconcile host: %v", projector.calls)
	}
	if exists, err := app.Exists(ctx, &entity.ResourceAuthCert{Id: ac.Id}); err != nil || exists {
		t.Fatalf("deleted auth cert must be gone: exists=%v err=%v", exists, err)
	}

	// 最后一个凭证不允许删除，也不触发重投影
	if err := app.DeleteAuthCert(ctx, second.Id); err == nil {
		t.Fatal("deleting the last auth cert must fail")
	}
	if len(projector.calls) != 4 {
		t.Fatalf("rejected delete must not reconcile host: %v", projector.calls)
	}

	// 宿主重投影失败：凭证行与标签树变更同事务回滚，不留孤儿凭证
	projector.err = errors.New("reconcile boom")
	rollback := &entity.ResourceAuthCert{
		Code: "rollback", ResourceCode: resourceCode, ResourceType: resourceType,
		Username: "u3", Ciphertext: "p3", CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, rollback); err == nil {
		t.Fatal("add must fail when host reconcile fails")
	}
	exists, err := app.Exists(ctx, &entity.ResourceAuthCert{Code: "rollback"})
	if err != nil {
		t.Fatalf("check rollback row: %v", err)
	}
	if exists {
		t.Fatal("auth cert row must be rolled back when host reconcile fails")
	}
	projector.err = nil

	// 事务内读：ListResourceAuthCerts 走 ctx 连接能读到当前凭证集合
	certs, err := app.ListResourceAuthCerts(ctx, entity.TagType(resourceType), resourceCode)
	if err != nil {
		t.Fatalf("list resource auth certs: %v", err)
	}
	if len(certs) != 1 || certs[0].Code != "reader" {
		t.Fatalf("list resource auth certs = %#v", certs)
	}
}

// TestAuthCertUpdateClearsFieldsAndPreservesSecrets 凭证更新走显式补丁：空备注/空用户名必须真实清空，
// 未提交的密文与敏感扩展键（passphrase/redis 哨兵口令）不得被误清；SyncResourceAuthCerts 同样支持清空备注。
func TestAuthCertUpdateClearsFieldsAndPreservesSecrets(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})

	ac := &entity.ResourceAuthCert{
		Code: "single_clear", ResourceCode: "kafka_1", ResourceType: 8,
		Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
		Username: "u1", Ciphertext: "key", Remark: "init",
	}
	ac.SetExtraValue(entity.ExtraKeyPassphrase, "secret")
	if err := app.SaveAuthCert(ctx, ac); err != nil {
		t.Fatalf("add auth cert: %v", err)
	}
	loaded, err := app.GetById(ctx, ac.Id)
	if err != nil {
		t.Fatalf("reload auth cert: %v", err)
	}
	storedCipher, storedPassphrase := loaded.Ciphertext, loaded.GetExtraString(entity.ExtraKeyPassphrase)
	if storedCipher == "" || storedPassphrase == "" || storedPassphrase == "secret" {
		t.Fatalf("secret fields must be encrypted on insert: cipher=%q passphrase=%q", storedCipher, storedPassphrase)
	}

	// 更新：清空用户名与备注；留空密文 / 空扩展字段表示不修改
	loaded.Username = ""
	loaded.Remark = ""
	loaded.Ciphertext = ""
	loaded.Extra = nil
	if err := app.SaveAuthCert(ctx, loaded); err != nil {
		t.Fatalf("update auth cert: %v", err)
	}
	updated, err := app.GetById(ctx, ac.Id)
	if err != nil {
		t.Fatalf("reload updated auth cert: %v", err)
	}
	if updated.Username != "" || updated.Remark != "" {
		t.Fatalf("username/remark must be cleared, got username=%q remark=%q", updated.Username, updated.Remark)
	}
	if updated.Ciphertext != storedCipher {
		t.Fatalf("blank ciphertext must keep stored value, got %q want %q", updated.Ciphertext, storedCipher)
	}
	if got := updated.GetExtraString(entity.ExtraKeyPassphrase); got != storedPassphrase {
		t.Fatalf("passphrase must be preserved, got %q want %q", got, storedPassphrase)
	}

	// SyncResourceAuthCerts：既有凭证清空备注/用户名，同时保留密文与类型
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sync_clear", Username: "u2", Remark: "r1", Ciphertext: "pwd",
			Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
		}},
	}); err != nil {
		t.Fatalf("sync add: %v", err)
	}
	listBefore, err := app.ListResourceAuthCerts(ctx, 8, "kafka_1")
	if err != nil {
		t.Fatalf("list certs: %v", err)
	}
	var before *entity.ResourceAuthCert
	for _, ac := range listBefore {
		if ac.Code == "sync_clear" {
			before = ac
		}
	}
	if before == nil || before.Ciphertext == "" || before.Remark != "r1" {
		t.Fatalf("seeded sync cert = %#v", before)
	}
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sync_clear", Username: "", Remark: "", Ciphertext: "",
		}},
	}); err != nil {
		t.Fatalf("sync clear: %v", err)
	}
	listAfter, err := app.ListResourceAuthCerts(ctx, 8, "kafka_1")
	if err != nil {
		t.Fatalf("list certs after sync: %v", err)
	}
	var after *entity.ResourceAuthCert
	for _, ac := range listAfter {
		if ac.Code == "sync_clear" {
			after = ac
		}
	}
	if after == nil {
		t.Fatal("sync_clear cert must exist")
	}
	if after.Username != "" || after.Remark != "" {
		t.Fatalf("sync must clear username/remark, got username=%q remark=%q", after.Username, after.Remark)
	}
	if after.Ciphertext != before.Ciphertext || after.Type != before.Type || after.CiphertextType != before.CiphertextType {
		t.Fatalf("sync must preserve ciphertext/type when omitted: before=%#v after=%#v", before, after)
	}
}

// TestAuthCertResourcePermission 凭证新增/修改/删除必须校验资源归属：
// 无权资源上的凭证操作被拒且不落库/不重投影；公共凭证不按资源归属限制
func TestAuthCertResourcePermission(t *testing.T) {
	ctx := context.Background()
	projector := &fakeTagProjector{}
	app := newAuthCertTestApp(t, projector)
	app.tagTreeChecker = &fakeTagTreeChecker{allowed: map[string]bool{"8|kafka_1": true}}

	newCert := func(name, code string) *entity.ResourceAuthCert {
		return &entity.ResourceAuthCert{
			Code: name, ResourceCode: code, ResourceType: 8,
			Username: "u", Ciphertext: "p", CiphertextType: entity.AuthCertCiphertextTypePassword,
		}
	}

	// 无权资源新增：拒绝且不落库、不重投影
	if err := app.SaveAuthCert(ctx, newCert("denied", "kafka_2")); err == nil {
		t.Fatal("adding cert to unauthorized resource must be rejected")
	}
	if len(projector.calls) != 0 {
		t.Fatalf("rejected add must not reconcile host: %v", projector.calls)
	}
	if exists, err := app.Exists(ctx, &entity.ResourceAuthCert{Code: "denied"}); err != nil || exists {
		t.Fatalf("rejected cert must not be persisted: exists=%v err=%v", exists, err)
	}

	// 无权资源上的既有凭证：修改/删除同样被拒
	foreign := newCert("foreign", "kafka_2")
	if err := app.Insert(ctx, foreign); err != nil {
		t.Fatalf("seed unauthorized resource cert: %v", err)
	}
	foreign.Username = "hacked"
	if err := app.SaveAuthCert(ctx, foreign); err == nil {
		t.Fatal("updating cert of unauthorized resource must be rejected")
	}
	if err := app.DeleteAuthCert(ctx, foreign.Id); err == nil {
		t.Fatal("deleting cert of unauthorized resource must be rejected")
	}
	if len(projector.calls) != 0 {
		t.Fatalf("rejected update/delete must not reconcile host: %v", projector.calls)
	}

	// 有权资源：新增、改名、删除均正常并触发宿主重投影
	allowed := newCert("allowed", "kafka_1")
	if err := app.SaveAuthCert(ctx, allowed); err != nil {
		t.Fatalf("add cert to authorized resource: %v", err)
	}
	second := newCert("allowed2", "kafka_1")
	if err := app.SaveAuthCert(ctx, second); err != nil {
		t.Fatalf("add second cert to authorized resource: %v", err)
	}
	allowed.Username = "u-renamed"
	if err := app.SaveAuthCert(ctx, allowed); err != nil {
		t.Fatalf("update cert of authorized resource: %v", err)
	}
	if err := app.DeleteAuthCert(ctx, allowed.Id); err != nil {
		t.Fatalf("delete cert of authorized resource: %v", err)
	}
	if len(projector.calls) != 4 {
		t.Fatalf("authorized cert ops must reconcile host each time: %v", projector.calls)
	}

	// 公共凭证：不走资源归属校验，新增/删除均正常
	public := &entity.ResourceAuthCert{
		Code: "public_cert", Username: "pub", Ciphertext: "p", Type: entity.AuthCertTypePublic,
	}
	if err := app.SaveAuthCert(ctx, public); err != nil {
		t.Fatalf("add public cert: %v", err)
	}
	if err := app.DeleteAuthCert(ctx, public.Id); err != nil {
		t.Fatalf("delete public cert: %v", err)
	}
}

// stubAuthCertTagReader 凭证可见性测试桩：按账号返回注册的可见凭证标签节点（带真实形态的 CodePath）
type stubAuthCertTagReader struct {
	TagTreeReader
	tagsByAccount map[uint64][]*dto.SimpleTagTree
}

func (s *stubAuthCertTagReader) GetAccountTags(ctx context.Context, accountId uint64, _ *entity.TagTreeQuery) dto.SimpleTagTrees {
	tags := s.tagsByAccount[accountId]
	return dto.SimpleTagTrees(tags)
}

func (s *stubAuthCertTagReader) GetVisibleAuthCertHosts(ctx context.Context, accountId uint64, _ ...entity.TagType) map[string][]string {
	return s.GetAccountTags(ctx, accountId, nil).GetAuthCertHosts()
}

func authCertPageNames(page *model.PageResult[*entity.ResourceAuthCert]) []string {
	if page == nil {
		return nil
	}
	names := make([]string, 0, len(page.List))
	for _, ac := range page.List {
		names = append(names, ac.Code)
	}
	sort.Strings(names)
	return names
}

// TestListVisibleAuthCertQuery 凭证分页查询按账号可见范围收窄：
// 公共凭证全局可见，私有凭证只返回账号标签树可达的凭证编码；管理员/无登录账号不裁剪。
func TestListVisibleAuthCertQuery(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	app.tagTreeReader = &stubAuthCertTagReader{tagsByAccount: map[uint64][]*dto.SimpleTagTree{
		9001: {{Type: entity.TagTypeAuthCert, Code: "a", CodePath: "default/8|kafka_1/5|a/"}},
	}}

	// 资源下两个私有凭证 + 一个公共凭证
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{
			{Code: "a", Username: "ua", Ciphertext: "p", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword},
			{Code: "b", Username: "ub", Ciphertext: "p", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword},
		},
	}); err != nil {
		t.Fatalf("relate auth certs: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "pub", Username: "up", Ciphertext: "p", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("add public cert: %v", err)
	}

	pageParam := model.PageParam{PageNum: 1, PageSize: 50}
	query := func(c context.Context, cond *entity.ResourceAuthCert) []string {
		t.Helper()
		page, err := app.ListVisibleByQuery(c, cond, pageParam)
		if err != nil {
			t.Fatalf("list visible auth certs: %v", err)
		}
		if int(page.Total) != len(page.List) {
			t.Fatalf("total=%d list=%d inconsistent", page.Total, len(page.List))
		}
		return authCertPageNames(page)
	}

	userCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9001, Username: "u9001"})
	otherCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9002, Username: "u9002"})
	adminCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	if got := query(userCtx, &entity.ResourceAuthCert{ResourceCode: "kafka_1", ResourceType: 8}); fmt.Sprint(got) != "[a]" {
		t.Fatalf("user resource query = %v, want [a]", got)
	}
	if got := query(userCtx, nil); fmt.Sprint(got) != "[a pub]" {
		t.Fatalf("user global query = %v, want [a pub]", got)
	}
	if got := query(userCtx, &entity.ResourceAuthCert{Type: entity.AuthCertTypePrivate}); fmt.Sprint(got) != "[a]" {
		t.Fatalf("user private query = %v, want [a]", got)
	}
	if got := query(userCtx, &entity.ResourceAuthCert{Type: entity.AuthCertTypePublic}); fmt.Sprint(got) != "[pub]" {
		t.Fatalf("user public query = %v, want [pub]", got)
	}
	if got := query(userCtx, &entity.ResourceAuthCert{Code: "b"}); len(got) != 0 {
		t.Fatalf("user sibling name query = %v, want empty", got)
	}
	if got := query(otherCtx, nil); fmt.Sprint(got) != "[pub]" {
		t.Fatalf("account without cert grants = %v, want [pub]", got)
	}
	if got := query(adminCtx, nil); fmt.Sprint(got) != "[a b pub]" {
		t.Fatalf("admin query = %v, want all", got)
	}
	if got := query(ctx, nil); fmt.Sprint(got) != "[a b pub]" {
		t.Fatalf("system query = %v, want all", got)
	}
}

// TestGetCompleteAuthCertVisibility 凭证明文详情按账号可见性校验：
// 公共凭证全局可见，私有凭证仅账号可见集合内可读；管理员/无登录账号不裁剪。
func TestGetCompleteAuthCertVisibility(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	app.tagTreeReader = &stubAuthCertTagReader{tagsByAccount: map[uint64][]*dto.SimpleTagTree{
		9001: {{Type: entity.TagTypeAuthCert, Code: "a", CodePath: "default/8|kafka_1/5|a/"}},
	}}

	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "kafka_1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{
			{Code: "a", Username: "ua", Ciphertext: "p-ca", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword},
			{Code: "b", Username: "ub", Ciphertext: "p-cb", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword},
		},
	}); err != nil {
		t.Fatalf("relate auth certs: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "pub", Username: "up", Ciphertext: "p-pub", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("add public cert: %v", err)
	}

	userCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9001, Username: "u9001"})
	otherCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9002, Username: "u9002"})
	adminCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	if got, err := app.GetCompleteAuthCert(userCtx, "a"); err != nil || got == nil || got.Ciphertext != "p-ca" {
		t.Fatalf("granted cert detail = (%v, %v), want plaintext p-ca", got, err)
	}
	if got, err := app.GetCompleteAuthCert(userCtx, "b"); err == nil || !strings.Contains(err.Error(), "无权") || got != nil {
		t.Fatalf("sibling cert detail = (%v, %v), want no permission", got, err)
	}
	if got, err := app.GetCompleteAuthCert(userCtx, "pub"); err != nil || got == nil || got.Ciphertext != "p-pub" {
		t.Fatalf("public cert detail = (%v, %v), want plaintext p-pub", got, err)
	}
	if _, err := app.GetCompleteAuthCert(otherCtx, "a"); err == nil {
		t.Fatal("account without cert grant must not read private cert detail")
	}
	if got, err := app.GetCompleteAuthCert(otherCtx, "pub"); err != nil || got == nil {
		t.Fatalf("public cert detail for other account = (%v, %v)", got, err)
	}
	if got, err := app.GetCompleteAuthCert(adminCtx, "b"); err != nil || got == nil || got.Ciphertext != "p-cb" {
		t.Fatalf("admin cert detail = (%v, %v), want plaintext p-cb", got, err)
	}
	if got, err := app.GetCompleteAuthCert(ctx, "b"); err != nil || got == nil || got.Ciphertext != "p-cb" {
		t.Fatalf("system cert detail = (%v, %v), want plaintext p-cb", got, err)
	}
	if _, err := app.GetCompleteAuthCert(adminCtx, "missing"); err == nil {
		t.Fatal("missing cert detail must return error")
	}
}

// TestGetCompleteAuthCertPublicRefResolvesByCode 引用公共凭证的行：密文列存公共凭证编码（归一小写），
// 查看密文须解析到真实公共凭证并解密其密文，而不是把引用编码本身当密文解密。
func TestGetCompleteAuthCertPublicRefResolvesByCode(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})

	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "PubCode", Username: "root", Ciphertext: "PubPwd123", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("add public cert: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "refac", ResourceCode: "m1", ResourceType: 1, Username: "u",
		Ciphertext: "PUBCODE", CiphertextType: entity.AuthCertCiphertextTypePublic, Type: entity.AuthCertTypePrivate,
	}); err != nil {
		t.Fatalf("add ref cert: %v", err)
	}

	stored, err := app.getUniqueByCode(context.Background(), "refac")
	if err != nil {
		t.Fatalf("load stored ref cert: %v", err)
	}
	if stored.Ciphertext != "pubcode" {
		t.Fatalf("stored public ref code = %q, want lowercase pubcode", stored.Ciphertext)
	}

	got, err := app.GetCompleteAuthCert(ctx, "refac")
	if err != nil || got.Ciphertext != "PubPwd123" {
		t.Fatalf("GetCompleteAuthCert public ref = (%v, %v), want plaintext PubPwd123", got, err)
	}

	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "refempty", ResourceCode: "m1", ResourceType: 1,
		Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePublic, Type: entity.AuthCertTypePrivate,
	}); err == nil {
		t.Fatal("empty public ref code must be rejected on save")
	}
}

// TestDuplicateAuthCertCodeFailsClosedAndIsolated 库中存在跨资源重复编码（如历史脏数据）时：
// 单条解析/读密文必须 fail-closed 而不是盲取首行；列表裁剪须按 (编码, 宿主) 精确隔离不串出他人行。
func TestDuplicateAuthCertCodeFailsClosedAndIsolated(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	app.tagTreeReader = &stubAuthCertTagReader{tagsByAccount: map[uint64][]*dto.SimpleTagTree{
		9001: {{Type: entity.TagTypeAuthCert, Code: "shared", CodePath: "default/8|host_a/5|shared/"}},
	}}

	for _, row := range []*entity.ResourceAuthCert{
		{Code: "shared", ResourceCode: "host_a", ResourceType: 8, Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword, Ciphertext: "secret-a"},
		{Code: "shared", ResourceCode: "host_b", ResourceType: 8, Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword, Ciphertext: "secret-b"},
	} {
		if err := row.CiphertextEncrypt(); err != nil {
			t.Fatal(err)
		}
		if err := app.Insert(ctx, row); err != nil {
			t.Fatalf("seed duplicate code row: %v", err)
		}
	}

	if got, err := app.GetAuthCert("shared"); err == nil {
		t.Fatalf("GetAuthCert on duplicate code must fail closed, got %+v", got)
	}
	adminCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId})
	if got, err := app.GetCompleteAuthCert(adminCtx, "shared"); err == nil {
		t.Fatalf("GetCompleteAuthCert on duplicate code must fail closed even for admin, got %+v", got)
	}

	userCtx := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9001})
	page, err := app.ListVisibleByQuery(userCtx, nil, model.PageParam{PageNum: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("ListVisibleByQuery: %v", err)
	}
	if len(page.List) != 1 || page.List[0].ResourceCode != "host_a" {
		t.Fatalf("visible list must only contain visible host_a row, got %+v", page.List)
	}
}

// TestPublicRefCiphertextBlankHandling 公共引用密文列（引用编码）留空语义：
// 同为引用旧行时留空沿用旧引用编码；从密码/私密切入引用时留空必须报错（不得继承密码密文冒充引用编码）。
func TestPublicRefCiphertextBlankHandling(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})

	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "pubcode", Username: "root", Ciphertext: "PubPwd123", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("add public cert: %v", err)
	}

	// RelateAuthCert 对账路径
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "M1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "c1", Username: "u1", Ciphertext: "oldpwd", CiphertextType: entity.AuthCertCiphertextTypePassword,
		}},
	}); err != nil {
		t.Fatalf("seed c1: %v", err)
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "C1", Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePublic,
		}},
	}); err == nil {
		t.Fatal("switching password cert to public ref with blank ciphertext must fail (must not inherit password ciphertext)")
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "c1", Ciphertext: "PUBCODE", CiphertextType: entity.AuthCertCiphertextTypePublic,
		}},
	}); err != nil {
		t.Fatalf("switch c1 to public ref: %v", err)
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m1", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "c1", Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePublic,
		}},
	}); err != nil {
		t.Fatalf("existing public ref with blank ciphertext should inherit old ref code, got %v", err)
	}
	storedC1, err := app.getUniqueByCode(context.Background(), "c1")
	if err != nil || storedC1.Ciphertext != "pubcode" {
		t.Fatalf("c1 stored ciphertext = (%v, %v), want pubcode", storedC1, err)
	}

	// SaveAuthCert 单条编辑路径
	c2 := &entity.ResourceAuthCert{
		Code: "c2", ResourceCode: "m1", ResourceType: 8, Username: "u2",
		Ciphertext: "pwd2", CiphertextType: entity.AuthCertCiphertextTypePassword, Type: entity.AuthCertTypePrivate,
	}
	if err := app.SaveAuthCert(ctx, c2); err != nil {
		t.Fatalf("add c2: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: c2.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePublic,
	}); err == nil {
		t.Fatal("updateAuthCert switching to public ref with blank ciphertext must fail")
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: c2.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "PubCode", CiphertextType: entity.AuthCertCiphertextTypePublic,
	}); err != nil {
		t.Fatalf("updateAuthCert set public ref: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: c2.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePublic,
	}); err != nil {
		t.Fatalf("updateAuthCert blank ciphertext on existing public ref should keep old ref code, got %v", err)
	}
	storedC2, err := app.getUniqueByCode(context.Background(), "c2")
	if err != nil || storedC2.Ciphertext != "pubcode" {
		t.Fatalf("c2 stored ciphertext = (%v, %v), want pubcode", storedC2, err)
	}
}

// TestDecryptAuthCertPublicRefNeverResolvesPrivateCert 引用公共凭证解析必须限定公共凭证类型且唯一：
// 即使库中脏数据存在同编码私有凭证（id 更小），也绝不能把私有凭证的密码当公共凭证密码解出。
func TestDecryptAuthCertPublicRefNeverResolvesPrivateCert(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})

	encRow := func(code string, typ entity.AuthCertType, plain string) *entity.ResourceAuthCert {
		r := &entity.ResourceAuthCert{
			Code: code, ResourceCode: "hostx", ResourceType: 8, Type: typ,
			CiphertextType: entity.AuthCertCiphertextTypePassword, Ciphertext: plain,
		}
		if err := r.CiphertextEncrypt(); err != nil {
			t.Fatal(err)
		}
		if err := app.Insert(ctx, r); err != nil {
			t.Fatalf("seed row %s: %v", code, err)
		}
		return r
	}

	// 同码私有凭证先落库（id 更小），公共凭证后落库
	encRow("duppub", entity.AuthCertTypePrivate, "private-secret")
	encRow("duppub", entity.AuthCertTypePublic, "public-secret")
	encRow("onlypriv", entity.AuthCertTypePrivate, "private-secret-2")
	for _, ref := range []struct{ code, target string }{{"refok", "duppub"}, {"refmiss", "onlypriv"}} {
		row := &entity.ResourceAuthCert{
			Code: ref.code, ResourceCode: "hostx", ResourceType: 8, Type: entity.AuthCertTypePrivate,
			CiphertextType: entity.AuthCertCiphertextTypePublic, Ciphertext: ref.target,
		}
		if err := app.Insert(ctx, row); err != nil {
			t.Fatalf("seed ref row %s: %v", ref.code, err)
		}
	}

	got, err := app.GetAuthCert("refok")
	if err != nil || got.Ciphertext != "public-secret" {
		t.Fatalf("GetAuthCert(refok) = (%+v, %v), want decrypted public-secret (must not resolve same-code private cert)", got, err)
	}
	if got, err := app.GetAuthCert("refmiss"); err == nil {
		t.Fatalf("GetAuthCert(refmiss) must fail when only a private cert has that code, got %+v", got)
	}
}

// TestAuthCertCiphertextTypeSwitchAndPublicBind 密文类型切换不得沿用旧密文、公共凭证不得绑定公共凭证，
// 且私钥口令不得在切离私钥类型后残留；覆盖 RelateAuthCert 对账与 SaveAuthCert 单条编辑两条路径。
func TestAuthCertCiphertextTypeSwitchAndPublicBind(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})

	// 公共凭证不允许绑定其他公共凭证（新增路径）
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "pubbind_new", Username: "u", Ciphertext: "pubcode", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePublic,
	}); err == nil {
		t.Fatal("adding public cert with public-ref ciphertext type must be rejected")
	}

	// RelateAuthCert：Password -> PrivateKey 且密文留空必须拒绝，不能沿用旧密码密文
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sw1", Username: "u1", Ciphertext: "oldpwd", CiphertextType: entity.AuthCertCiphertextTypePassword,
		}},
	}); err != nil {
		t.Fatalf("seed sw1: %v", err)
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sw1", Username: "u1", Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
		}},
	}); err == nil {
		t.Fatal("relate switching ciphertext type with blank ciphertext must fail")
	}
	if stored, err := app.getUniqueByCode(context.Background(), "sw1"); err != nil || stored.CiphertextType != entity.AuthCertCiphertextTypePassword {
		t.Fatalf("rejected switch must keep old row: (%+v, %v)", stored, err)
	}

	// 提供新密文（含私钥口令）后切换成功
	keyCert := &entity.ResourceAuthCert{
		Code: "sw1", Username: "u1", Ciphertext: "new-key", CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
	}
	keyCert.SetExtraValue(entity.ExtraKeyPassphrase, "pp1")
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8, AuthCerts: []*entity.ResourceAuthCert{keyCert},
	}); err != nil {
		t.Fatalf("switch to private key with new ciphertext: %v", err)
	}
	stored, err := app.getUniqueByCode(context.Background(), "sw1")
	if err != nil || stored.CiphertextType != entity.AuthCertCiphertextTypePrivateKey ||
		stored.GetExtraString(entity.ExtraKeyPassphrase) == "" || stored.GetExtraString(entity.ExtraKeyPassphrase) == "pp1" {
		t.Fatalf("switched private key row invalid: (%+v, %v)", stored, err)
	}
	if got, err := app.GetAuthCert("sw1"); err != nil || got.Ciphertext != "new-key" || got.GetExtraString(entity.ExtraKeyPassphrase) != "pp1" {
		t.Fatalf("GetAuthCert(sw1) = (%+v, %v), want decrypted new-key/pp1", got, err)
	}

	// 切回 Password：留空拒绝；提供新密文成功且旧私钥口令被清理
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sw1", Username: "u1", Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePassword,
		}},
	}); err == nil {
		t.Fatal("relate switching back to password with blank ciphertext must fail")
	}
	backCert := &entity.ResourceAuthCert{
		Code: "sw1", Username: "u1", Ciphertext: "newpwd", CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	backCert.SetExtraValue(entity.ExtraKeyPassphrase, "leftover")
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8, AuthCerts: []*entity.ResourceAuthCert{backCert},
	}); err != nil {
		t.Fatalf("switch back to password with new ciphertext: %v", err)
	}
	stored, err = app.getUniqueByCode(context.Background(), "sw1")
	if err != nil || stored.CiphertextType != entity.AuthCertCiphertextTypePassword || stored.GetExtraString(entity.ExtraKeyPassphrase) != "" {
		t.Fatalf("password row must clear passphrase: (%+v, %v)", stored, err)
	}

	// 公共引用 -> Password 且留空必须拒绝（不得把公共凭证编码当密码密文继承）
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Code: "pubcode", Username: "pub", Ciphertext: "pubpwd", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("seed public cert: %v", err)
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sw1", Username: "u1", Ciphertext: "PUBCODE", CiphertextType: entity.AuthCertCiphertextTypePublic,
		}},
	}); err != nil {
		t.Fatalf("switch sw1 to public ref: %v", err)
	}
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "m_switch", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "sw1", Username: "u1", Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePassword,
		}},
	}); err == nil {
		t.Fatal("relate switching public ref to password with blank ciphertext must fail")
	}
	if stored, err := app.getUniqueByCode(context.Background(), "sw1"); err != nil ||
		stored.CiphertextType != entity.AuthCertCiphertextTypePublic || stored.Ciphertext != "pubcode" {
		t.Fatalf("rejected switch from public ref must keep old row: (%+v, %v)", stored, err)
	}

	// SaveAuthCert 单条编辑路径：切换类型留空拒绝，提供新密文成功并清理旧口令；仅改备注保留旧密文/口令
	single := &entity.ResourceAuthCert{
		Code: "sw2", ResourceCode: "m_switch", ResourceType: 8, Username: "u2",
		Ciphertext: "oldpwd", CiphertextType: entity.AuthCertCiphertextTypePassword, Type: entity.AuthCertTypePrivate,
	}
	if err := app.SaveAuthCert(ctx, single); err != nil {
		t.Fatalf("add sw2: %v", err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: single.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "", CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
	}); err == nil {
		t.Fatal("updateAuthCert switching ciphertext type with blank ciphertext must fail")
	}
	singleKey := &entity.ResourceAuthCert{
		Id: single.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "newkey", CiphertextType: entity.AuthCertCiphertextTypePrivateKey,
	}
	singleKey.SetExtraValue(entity.ExtraKeyPassphrase, "pp2")
	if err := app.SaveAuthCert(ctx, singleKey); err != nil {
		t.Fatalf("updateAuthCert switch with new ciphertext: %v", err)
	}
	stored, err = app.getUniqueByCode(context.Background(), "sw2")
	if err != nil || stored.CiphertextType != entity.AuthCertCiphertextTypePrivateKey || stored.GetExtraString(entity.ExtraKeyPassphrase) == "" {
		t.Fatalf("sw2 switch row invalid: (%+v, %v)", stored, err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: single.Id, Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePrivateKey, Remark: "only-remark",
	}); err != nil {
		t.Fatalf("updateAuthCert remark only: %v", err)
	}
	stored, err = app.getUniqueByCode(context.Background(), "sw2")
	if err != nil || stored.Remark != "only-remark" || stored.Ciphertext == "" || stored.GetExtraString(entity.ExtraKeyPassphrase) == "" {
		t.Fatalf("remark-only update must keep ciphertext & passphrase: (%+v, %v)", stored, err)
	}
	if err := app.SaveAuthCert(ctx, &entity.ResourceAuthCert{
		Id: single.Id, Type: entity.AuthCertTypePrivate, Ciphertext: "newpwd2", CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err != nil {
		t.Fatalf("updateAuthCert switch back to password: %v", err)
	}
	stored, err = app.getUniqueByCode(context.Background(), "sw2")
	if err != nil || stored.CiphertextType != entity.AuthCertCiphertextTypePassword || stored.GetExtraString(entity.ExtraKeyPassphrase) != "" {
		t.Fatalf("sw2 password row must clear passphrase: (%+v, %v)", stored, err)
	}
}

// TestPublicAuthCertDisplayResolutionAndRefHostReproject 公共凭证可读名解析与引用宿主联动：
// 批量解析仅返回公共类型（编码归一、username 优先、空则备注）；公共凭证可读名变化触发所有引用宿主重投影，
// 可读名未变（如仅改备注但 username 非空）不重投影；重投影失败时公共凭证更新整体回滚。
func TestPublicAuthCertDisplayResolutionAndRefHostReproject(t *testing.T) {
	ctx := context.Background()
	projector := &fakeTagProjector{}
	app := newAuthCertTestApp(t, projector)

	pub := &entity.ResourceAuthCert{
		Code: "PubCode", Username: "共享用户", Remark: "初始备注", Ciphertext: "pwd",
		Type: entity.AuthCertTypePublic, CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, pub); err != nil {
		t.Fatalf("add public cert: %v", err)
	}
	remarkOnly := &entity.ResourceAuthCert{
		Code: "pubremark", Remark: "仅备注", Ciphertext: "pwd",
		Type: entity.AuthCertTypePublic, CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, remarkOnly); err != nil {
		t.Fatalf("add remark-only public cert: %v", err)
	}
	priv := &entity.ResourceAuthCert{
		Code: "privcode", ResourceCode: "kafka_1", ResourceType: 8, Username: "私有",
		Ciphertext: "pwd", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(ctx, priv); err != nil {
		t.Fatalf("add private cert: %v", err)
	}
	projector.calls = nil

	names, err := app.GetPublicAuthCertNames(ctx, []string{" PUBCODE ", "pubcode", "pubremark", "privcode", "missing", ""})
	if err != nil {
		t.Fatalf("GetPublicAuthCertNames: %v", err)
	}
	if len(names) != 2 || names["pubcode"] != "共享用户" || names["pubremark"] != "仅备注" {
		t.Fatalf("public names = %v, want pubcode/共享用户 + pubremark/仅备注", names)
	}

	// 两个资源引用同一公共凭证
	const resourceType entity.TagType = 8
	for i, code := range []string{"kafka_1", "kafka_2"} {
		if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
			ResourceCode: code, ResourceType: resourceType,
			AuthCerts: []*entity.ResourceAuthCert{{
				Code: fmt.Sprintf("ref%d", i+1), Username: "pubcode", Ciphertext: "pubcode",
				Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextTypePublic,
			}},
		}); err != nil {
			t.Fatalf("relate public ref on %s: %v", code, err)
		}
	}
	projector.calls = nil

	// 公共凭证仅改备注（username 非空，可读名不变）：不重投影引用宿主
	latest, err := app.GetById(ctx, pub.Id)
	if err != nil {
		t.Fatalf("reload public cert: %v", err)
	}
	latest.Remark = "只改备注"
	if err := app.SaveAuthCert(ctx, latest); err != nil {
		t.Fatalf("update public remark: %v", err)
	}
	if len(projector.calls) != 0 {
		t.Fatalf("non-display remark change must not reconcile ref hosts: %v", projector.calls)
	}

	// 公共凭证 username 变化（可读名变化）：触发所有引用宿主重投影
	latest, err = app.GetById(ctx, pub.Id)
	if err != nil {
		t.Fatalf("reload public cert again: %v", err)
	}
	latest.Username = "改名用户"
	if err := app.SaveAuthCert(ctx, latest); err != nil {
		t.Fatalf("update public username: %v", err)
	}
	if len(projector.calls) != 2 {
		t.Fatalf("public display change must reconcile all ref hosts: %v", projector.calls)
	}
	seenHosts := map[string]bool{}
	for _, call := range projector.calls {
		if call.resourceType != int8(resourceType) {
			t.Fatalf("unexpected reconcile call: %v", call)
		}
		seenHosts[call.resourceCode] = true
	}
	if !seenHosts["kafka_1"] || !seenHosts["kafka_2"] {
		t.Fatalf("reconcile hosts = %v, want kafka_1 & kafka_2", projector.calls)
	}

	// 重投影失败：公共凭证更新与宿主重投影同事务回滚
	projector.calls = nil
	projector.err = errors.New("reconcile boom")
	latest, err = app.GetById(ctx, pub.Id)
	if err != nil {
		t.Fatalf("reload public cert for rollback: %v", err)
	}
	latest.Username = "回滚用户名"
	if err := app.SaveAuthCert(ctx, latest); err == nil {
		t.Fatal("public display change must fail when host reconcile fails")
	}
	projector.err = nil
	rolled, err := app.GetById(ctx, pub.Id)
	if err != nil {
		t.Fatalf("reload rolled back public cert: %v", err)
	}
	if rolled.Username != "改名用户" {
		t.Fatalf("public cert username after failed reconcile = %q, want 改名用户", rolled.Username)
	}

	// 被引用公共凭证不允许删除
	if err := app.DeleteAuthCert(ctx, pub.Id); err == nil {
		t.Fatal("referenced public cert must not be deleted")
	}
}

// TestAuthCertPublicWritePermissionAndInputIsolation 公共凭证仅管理员可写、公共引用目标必须存在、
// RelateAuthCert 不修改调用方入参且公共引用行不保留敏感扩展键。
func TestAuthCertPublicWritePermissionAndInputIsolation(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	nonAdmin := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: 9301, Username: "u9301"})
	admin := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	// 非管理员不得新增/修改/删除公共凭证
	if err := app.SaveAuthCert(nonAdmin, &entity.ResourceAuthCert{
		Code: "pub_denied", Username: "u", Ciphertext: "p", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}); err == nil || !strings.Contains(err.Error(), "无权") {
		t.Fatalf("non-admin add public cert err = %v, want no-permission error", err)
	}
	pub := &entity.ResourceAuthCert{
		Code: "pubx", Username: "pu", Ciphertext: "public-pwd", Type: entity.AuthCertTypePublic,
		CiphertextType: entity.AuthCertCiphertextTypePassword,
	}
	if err := app.SaveAuthCert(admin, pub); err != nil {
		t.Fatalf("admin add public cert: %v", err)
	}
	if err := app.SaveAuthCert(nonAdmin, &entity.ResourceAuthCert{Id: pub.Id, Type: entity.AuthCertTypePublic, Username: "hacked"}); err == nil || !strings.Contains(err.Error(), "无权") {
		t.Fatalf("non-admin update public cert err = %v, want no-permission error", err)
	}
	if err := app.DeleteAuthCert(nonAdmin, pub.Id); err == nil || !strings.Contains(err.Error(), "无权") {
		t.Fatalf("non-admin delete public cert err = %v, want no-permission error", err)
	}

	// 公共引用目标不存在：拒绝且不落库
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{
		ResourceCode: "host_ref", ResourceType: 8,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "badref", Ciphertext: "missing_pub", CiphertextType: entity.AuthCertCiphertextTypePublic,
		}},
	}); err == nil || !strings.Contains(err.Error(), "公共授权凭证") || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing public ref err = %v, want public-not-exist error", err)
	}
	if certs, err := app.ListResourceAuthCerts(ctx, 8, "host_ref"); err != nil || len(certs) != 0 {
		t.Fatalf("rejected public ref must not persist rows: %#v err=%v", certs, err)
	}

	// RelateAuthCert 不修改入参：原实体保持调用前的内容，归一化结果只在返回值与落库行体现
	inline := &entity.ResourceAuthCert{Code: " MixedID ", Username: "u", Ciphertext: "plain-pwd", CiphertextType: entity.AuthCertCiphertextTypePassword}
	normalized, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{ResourceCode: " Host_ISO ", ResourceType: 8, AuthCerts: []*entity.ResourceAuthCert{inline}})
	if err != nil {
		t.Fatalf("relate inline cert: %v", err)
	}
	if inline.Code != " MixedID " || inline.Ciphertext != "plain-pwd" || inline.ResourceCode != "" {
		t.Fatalf("input cert must not be mutated in place: %#v", inline)
	}
	if len(normalized) != 1 || normalized[0].Code != "mixedid" || normalized[0].ResourceCode != "host_iso" || normalized[0].Ciphertext != "plain-pwd" {
		t.Fatalf("normalized copy = %#v, want lowercased code/host with plaintext ciphertext", normalized)
	}
	stored, err := app.getUniqueByCode(context.Background(), "mixedid")
	if err != nil || stored.ResourceCode != "host_iso" || stored.Ciphertext == "" || stored.Ciphertext == "plain-pwd" {
		t.Fatalf("stored inline cert = (%+v, %v), want encrypted ciphertext under host_iso", stored, err)
	}

	// 缺省编码只生成在副本上，入参编码仍为空，返回值编码与落库一致
	gen := &entity.ResourceAuthCert{Username: "g", Ciphertext: "p", CiphertextType: entity.AuthCertCiphertextTypePassword}
	generated, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{ResourceCode: "host_gen", ResourceType: 8, AuthCerts: []*entity.ResourceAuthCert{gen}})
	if err != nil || len(generated) != 1 || generated[0].Code == "" {
		t.Fatalf("generated normalize = %#v, err=%v", generated, err)
	}
	if gen.Code != "" {
		t.Fatalf("input generated code must stay empty, got %q", gen.Code)
	}
	if storedGen, err := app.getUniqueByCode(context.Background(), generated[0].Code); err != nil || storedGen.ResourceCode != "host_gen" {
		t.Fatalf("stored generated cert = (%+v, %v), want code %s", storedGen, err, generated[0].Code)
	}

	// 公共引用行的敏感扩展键不落库（运行期 Extra 由被引用公共凭证覆盖）
	refRow := &entity.ResourceAuthCert{Code: "refclear", Ciphertext: "pubx", CiphertextType: entity.AuthCertCiphertextTypePublic}
	refRow.SetExtraValue(entity.ExtraKeyPassphrase, "plain-pass")
	refRow.SetExtraValue(entity.ExtraKeyRedisNodePassword, "plain-node")
	if _, err := app.RelateAuthCert(ctx, &dto.RelateAuthCert{ResourceCode: "host_ref", ResourceType: 8, AuthCerts: []*entity.ResourceAuthCert{refRow}}); err != nil {
		t.Fatalf("save public ref row: %v", err)
	}
	storedRef, err := app.getUniqueByCode(context.Background(), "refclear")
	if err != nil {
		t.Fatalf("load public ref row: %v", err)
	}
	if storedRef.GetExtraString(entity.ExtraKeyPassphrase) != "" || storedRef.GetExtraString(entity.ExtraKeyRedisNodePassword) != "" {
		t.Fatalf("public ref row must not keep sensitive extras: %#v", storedRef.Extra)
	}
}

// TestResourceAuthCertSyncRejectsPublicAndInvalidEnums 资源保存/关联路径只允许挂载私有类凭证：
// 禁止注入公共凭证（Type=Public）或把既有私有凭证改为公共凭证；凭证/密文类型非法枚举均拒绝，
// 且失败时不得落库或改动既有行。
func TestResourceAuthCertSyncRejectsPublicAndInvalidEnums(t *testing.T) {
	ctx := context.Background()
	app := newAuthCertTestApp(t, &fakeTagProjector{})
	const resourceType entity.TagType = 8
	const resourceCode = "kafka_sync_guard"

	// 经资源挂载路径注入公共凭证：无登录账号/非管理员/管理员均拒绝
	for _, c := range []struct {
		name string
		ctx  context.Context
	}{
		{"background", context.Background()},
		{"non-admin", contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 9302, Username: "u9302"})},
		{"admin", contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: consts.AdminId, Username: "admin"})},
	} {
		_, err := app.SyncResourceAuthCerts(c.ctx, &dto.RelateAuthCert{
			ResourceCode: resourceCode, ResourceType: resourceType,
			AuthCerts: []*entity.ResourceAuthCert{{
				Code: "pub_injected", Username: "u", Ciphertext: "pwd",
				Type: entity.AuthCertTypePublic, CiphertextType: entity.AuthCertCiphertextTypePassword,
			}},
		})
		if err == nil || !strings.Contains(err.Error(), "公共") {
			t.Fatalf("%s: public cert injection err = %v, want public rejection", c.name, err)
		}
	}
	if certs, err := app.ListResourceAuthCerts(ctx, resourceType, resourceCode); err != nil || len(certs) != 0 {
		t.Fatalf("rejected public injection must not persist rows: %#v err=%v", certs, err)
	}

	// 非法枚举：凭证类型 / 密文类型在 Sync 与 Save 入口均拒绝
	badType := &entity.ResourceAuthCert{Code: "badtype", Ciphertext: "pwd", CiphertextType: entity.AuthCertCiphertextTypePassword, Type: entity.AuthCertType(99)}
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{ResourceCode: resourceCode, ResourceType: resourceType, AuthCerts: []*entity.ResourceAuthCert{badType}}); err == nil || !strings.Contains(err.Error(), "类型不合法") {
		t.Fatalf("sync invalid type err = %v, want invalid type", err)
	}
	badCipher := &entity.ResourceAuthCert{Code: "badcipher", Ciphertext: "pwd", Type: entity.AuthCertTypePrivate, CiphertextType: entity.AuthCertCiphertextType(99)}
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{ResourceCode: resourceCode, ResourceType: resourceType, AuthCerts: []*entity.ResourceAuthCert{badCipher}}); err == nil || !strings.Contains(err.Error(), "密文类型不合法") {
		t.Fatalf("sync invalid ciphertext type err = %v, want invalid ciphertext type", err)
	}
	admin := contextx.WithLoginAccount(ctx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})
	if err := app.SaveAuthCert(admin, badType); err == nil || !strings.Contains(err.Error(), "类型不合法") {
		t.Fatalf("save invalid type err = %v, want invalid type", err)
	}
	if err := app.SaveAuthCert(admin, badCipher); err == nil || !strings.Contains(err.Error(), "密文类型不合法") {
		t.Fatalf("save invalid ciphertext type err = %v, want invalid ciphertext type", err)
	}

	// 既有私有凭证经 Sync 改为公共类型必须拒绝，旧行保持不变
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{Code: "priv1", Username: "u1", Ciphertext: "pwd", CiphertextType: entity.AuthCertCiphertextTypePassword}},
	}); err != nil {
		t.Fatalf("save private cert: %v", err)
	}
	if _, err := app.SyncResourceAuthCerts(ctx, &dto.RelateAuthCert{
		ResourceCode: resourceCode, ResourceType: resourceType,
		AuthCerts: []*entity.ResourceAuthCert{{
			Code: "priv1", Username: "u1", Ciphertext: "pwd",
			Type: entity.AuthCertTypePublic, CiphertextType: entity.AuthCertCiphertextTypePassword,
		}},
	}); err == nil || !strings.Contains(err.Error(), "公共") {
		t.Fatalf("promote private to public err = %v, want rejection", err)
	}
	certs, err := app.ListResourceAuthCerts(ctx, resourceType, resourceCode)
	if err != nil || len(certs) != 1 || certs[0].Code != "priv1" || certs[0].Type != entity.AuthCertTypePrivate {
		t.Fatalf("existing private cert after rejected promote = %#v err=%v", certs, err)
	}
}
