package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/internal/resource/imsg"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"strings"
	"testing"
)

func createReq(typ int8, name, host string, port int) *dto.SaveReq {
	return &dto.SaveReq{
		Type: typ, Name: name, Host: host, Port: port, Variant: "standalone",
		Extra: map[string]any{"db": "0"},
		Tags:  []string{"tag/"},
	}
}

func TestSaveCreateUpdateAndSoftDelete(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	vo, err := env.app.Save(ctx, createReq(7, "c1", "10.0.0.1", 6379))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(vo.Code, "test_") || len(vo.Code) > 32 {
		t.Fatalf("unexpected code %q", vo.Code)
	}
	if vo.Status != entity.StatusEnable {
		t.Fatalf("unexpected status: %+v", vo)
	}
	if vo.Extra["db"] != "0" {
		t.Fatalf("extra db = %v", vo.Extra["db"])
	}

	// 同身份重复创建（host+port+隧道相同）→ ErrResourceExist
	if _, err := env.app.Save(ctx, createReq(7, "dup", "10.0.0.1", 6379)); !errors.Is(err, ErrResourceExist) {
		t.Fatalf("duplicate create err = %v", err)
	}

	// 状态不能走 Save 修改
	bad := createReq(7, "c1", "10.0.0.2", 6379)
	bad.Status = int8Ptr(entity.StatusDisable)
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("save with status must fail")
	}

	// 按 code 更新：改名 + variant 切换 + 零值写入（db=""）
	upd := createReq(7, "c1-renamed", "10.0.0.1", 6379)
	upd.Code = vo.Code
	upd.Variant = "cluster"
	upd.Extra = map[string]any{"db": ""}
	vo2, err := env.app.Save(ctx, upd)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if vo2.Name != "c1-renamed" || vo2.Variant != "cluster" {
		t.Fatalf("update result: %+v", vo2)
	}
	if v, ok := vo2.Extra["db"]; !ok || v != "" {
		t.Fatalf("zero value attr should be stored, got %v (ok=%v)", v, ok)
	}

	// 过期 schemaVersion 拒绝
	outdated := createReq(7, "c1-renamed", "10.0.0.1", 6379)
	outdated.Code = vo.Code
	outdated.SchemaVersion = modelInt64Ptr(999)
	if _, err := env.app.Save(ctx, outdated); !errors.Is(err, ErrSchemaOutdated) {
		t.Fatalf("outdated schema err = %v", err)
	}

	// 修改时伪造 type 报错
	forged := createReq(7, "c1-renamed", "10.0.0.1", 6379)
	forged.Code = vo.Code
	forged.Type = 8
	if _, err := env.app.Save(ctx, forged); err == nil {
		t.Fatal("type change via body must fail")
	}

	// 启停走独立接口
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusDisable); err != nil {
		t.Fatalf("change status: %v", err)
	}
	detail, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil || detail.Status != entity.StatusDisable {
		t.Fatalf("after status: %+v err=%v", detail, err)
	}

	// 变更记录可查询（create/update/status 三条）
	changes, err := env.app.Changes(ctx, vo.Code, 1, 10)
	if err != nil || changes.Total < 3 {
		t.Fatalf("changes total=%d err=%v", changes.Total, err)
	}

	// 删除：软删写 alive_token=id 并清空密文
	if err := env.app.Delete(ctx, vo.Code); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := env.app.GetByCode(ctx, vo.Code); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("deleted get err = %v", err)
	}
	var row entity.Resource
	if err := env.db.Where("code = ?", vo.Code).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.IsDeleted != model.ModelDeleted || row.AliveToken != row.Id {
		t.Fatalf("soft delete row: isDeleted=%d aliveToken=%d id=%d", row.IsDeleted, row.AliveToken, row.Id)
	}

	// 软删后同身份可重新创建
	if _, err := env.app.Save(ctx, createReq(7, "c1-again", "10.0.0.1", 6379)); err != nil {
		t.Fatalf("recreate after soft delete: %v", err)
	}
}

func TestDeleteNotFoundAndChangeStatusIdempotent(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	vo, err := env.app.Save(ctx, createReq(7, "idem", "10.0.0.1", 6379))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	before, err := env.app.Changes(ctx, vo.Code, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	// 同状态重复启停幂等：不产生变更记录
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusEnable); err != nil {
		t.Fatalf("same status change: %v", err)
	}
	after, err := env.app.Changes(ctx, vo.Code, 1, 10)
	if err != nil || after.Total != before.Total {
		t.Fatalf("same status change must not add change record: before=%d after=%d err=%v", before.Total, after.Total, err)
	}
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusDisable); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusDisable); err != nil {
		t.Fatalf("repeat disable: %v", err)
	}
	detail, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil || detail.Status != entity.StatusDisable {
		t.Fatalf("after idempotent status: %+v err=%v", detail, err)
	}
	if err := env.app.Delete(ctx, vo.Code); err != nil {
		t.Fatalf("delete: %v", err)
	}
	// 已删除/不存在的资源：删除与启停都返回 ErrResourceNotFound
	if err := env.app.Delete(ctx, vo.Code); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("delete deleted resource err = %v", err)
	}
	if err := env.app.Delete(ctx, "missing_code"); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("delete missing resource err = %v", err)
	}
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusEnable); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("change status deleted resource err = %v", err)
	}
}

func TestSecretMergeAndClear(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	req := createReq(7, "s1", "10.0.0.1", 6379)
	req.Secrets = map[string]string{"proxyPassword": "p@ss"}
	vo, err := env.app.Save(ctx, req)
	if err != nil {
		t.Fatalf("create with secret: %v", err)
	}
	if len(vo.SecretsConfigured) != 1 || vo.SecretsConfigured[0] != "proxyPassword" {
		t.Fatalf("secretsConfigured = %v", vo.SecretsConfigured)
	}
	var row entity.Resource
	if err := env.db.Where("code = ?", vo.Code).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.SecretAttrs == "" || strings.Contains(row.SecretAttrs, "p@ss") {
		t.Fatalf("secret_attrs must be encrypted, got %q", row.SecretAttrs)
	}
	plain, err := SecretsOf(&row)
	if err != nil || plain["proxyPassword"] != "p@ss" {
		t.Fatalf("SecretsOf = %v err=%v", plain, err)
	}

	// 未知 secret key 报错
	bad := createReq(7, "s1", "10.0.0.1", 6379)
	bad.Code = vo.Code
	bad.Secrets = map[string]string{"nope": "x"}
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("unknown secret key must fail")
	}
	// 同 key 同时给值与清空报错
	both := createReq(7, "s1", "10.0.0.1", 6379)
	both.Code = vo.Code
	both.Secrets = map[string]string{"proxyPassword": "new"}
	both.SecretsClear = []string{"proxyPassword"}
	if _, err := env.app.Save(ctx, both); err == nil {
		t.Fatal("set and clear same secret must fail")
	}

	// 留空沿用旧值
	keep := createReq(7, "s1", "10.0.0.1", 6379)
	keep.Code = vo.Code
	keep.Secrets = map[string]string{"proxyPassword": ""}
	vo2, err := env.app.Save(ctx, keep)
	if err != nil {
		t.Fatalf("keep secret: %v", err)
	}
	if len(vo2.SecretsConfigured) != 1 {
		t.Fatalf("secret should be kept, got %v", vo2.SecretsConfigured)
	}
	// 显式清空
	clear := createReq(7, "s1", "10.0.0.1", 6379)
	clear.Code = vo.Code
	clear.SecretsClear = []string{"proxyPassword"}
	vo3, err := env.app.Save(ctx, clear)
	if err != nil {
		t.Fatalf("clear secret: %v", err)
	}
	if len(vo3.SecretsConfigured) != 0 {
		t.Fatalf("secret should be cleared, got %v", vo3.SecretsConfigured)
	}
}

func TestValidationMergePatchAndConditionalAttrs(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// 未知 extra 顶层键
	bad := createReq(7, "v1", "10.0.0.1", 6379)
	bad.Extra = map[string]any{"unknown": "x"}
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("unknown extra key must fail")
	}
	// 未知 custom 键
	bad = createReq(7, "v1", "10.0.0.1", 6379)
	bad.Extra = map[string]any{"custom": map[string]any{"nope": "x"}}
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("unknown custom attr must fail")
	}
	// 非法 variant / 空名称 / 端口越界 / 空 host
	bad = createReq(7, "v1", "10.0.0.1", 6379)
	bad.Variant = "nope"
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("invalid variant must fail")
	}
	bad = createReq(7, "", "10.0.0.1", 6379)
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("empty name must fail")
	}
	bad = createReq(7, "v1", "10.0.0.1", 70000)
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("port out of range must fail")
	}
	bad = createReq(7, "v1", "", 6379)
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("empty host must fail")
	}
	// 隧道指向不存在的机器
	bad = createReq(7, "v1", "10.0.0.1", 6379)
	bad.SshTunnelMachineCode = "machine_missing"
	if _, err := env.app.Save(ctx, bad); err == nil {
		t.Fatal("dangling tunnel must fail")
	}

	// 条件属性：仅 cluster 下存在 sid，切回 standalone 时清理
	RegisterType(TypeDef{
		Type: 3, ModelVersion: 1, Label: "tag.redis", CodePrefix: "redis_",
		AttrSets: []string{AttrSetHost, AttrSetVariant}, Variants: []VariantDef{{Value: "standalone"}, {Value: "cluster"}},
		Attrs:         []AttrDef{{Key: "sid", Label: "sid", DataType: entity.AttrTypeString, Variants: []string{"cluster"}}},
		IdentityAttrs: []string{AttrHost},
		Perm:          Perm{Save: "resource:redis:save", Delete: "resource:redis:del"},
	})
	// 注册机器类型用于隧道引用
	RegisterType(TypeDef{
		Type: 1, ModelVersion: 1, Label: "tag.machine", CodePrefix: "machine_",
		AttrSets:      []string{AttrSetHost, AttrSetHostPort, AttrSetTunnel},
		IdentityAttrs: []string{AttrHost, AttrPort},
		Perm:          Perm{Save: "resource:machine:save", Delete: "resource:machine:del"},
		Capabilities:  Capabilities{TunnelProvider: true},
	})
	machine, err := env.app.Save(ctx, &dto.SaveReq{Type: 1, Name: "m1", Host: "10.0.0.9", Port: 22, Tags: []string{"tag/"}})
	if err != nil {
		t.Fatalf("create machine: %v", err)
	}
	withTunnel := createReq(7, "tunneled", "10.0.0.2", 6379)
	withTunnel.SshTunnelMachineCode = machine.Code
	if _, err := env.app.Save(ctx, withTunnel); err != nil {
		t.Fatalf("create with tunnel: %v", err)
	}

	standalone := &dto.SaveReq{Type: 3, Name: "r1", Host: "10.0.0.3", Variant: "standalone", Extra: map[string]any{"sid": "x"}, Tags: []string{"tag/"}}
	vo, err := env.app.Save(ctx, standalone)
	if err != nil {
		t.Fatalf("create standalone: %v", err)
	}
	if _, ok := vo.Extra["sid"]; ok {
		t.Fatalf("conditional attr of other variant must be cleaned: %v", vo.Extra)
	}
	cluster := &dto.SaveReq{Type: 3, Name: "r2", Host: "10.0.0.4", Variant: "cluster", Extra: map[string]any{"sid": "s1"}, Tags: []string{"tag/"}}
	vo2, err := env.app.Save(ctx, cluster)
	if err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	if vo2.Extra["sid"] != "s1" {
		t.Fatalf("cluster sid = %v", vo2.Extra["sid"])
	}
	// 合并 patch：显式 null 删除
	patch := &dto.SaveReq{Type: 3, Code: vo2.Code, Name: "r2", Host: "10.0.0.4", Variant: "cluster", Extra: map[string]any{"sid": nil}}
	vo3, err := env.app.Save(ctx, patch)
	if err != nil {
		t.Fatalf("patch null: %v", err)
	}
	if _, ok := vo3.Extra["sid"]; ok {
		t.Fatalf("null should delete attr: %v", vo3.Extra)
	}
}

func TestAuthCertsTagSubtreeAndNameSync(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// kafka 要求至少一条凭证
	req := &dto.SaveReq{Type: 8, Name: "k1", Host: "10.0.0.1:9092", Tags: []string{"tag/"}}
	if _, err := env.app.Save(ctx, req); err == nil {
		t.Fatal("require auth cert must fail when none provided")
	}
	req.AuthCerts = []*tagentity.ResourceAuthCert{{Code: "cert1", Username: "u1", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}}
	vo, err := env.app.Save(ctx, req)
	if err != nil {
		t.Fatalf("create kafka: %v", err)
	}
	if env.certs.relateCall != 1 {
		t.Fatalf("RelateAuthCert calls = %d", env.certs.relateCall)
	}
	if len(env.tag.saved) != 1 {
		t.Fatalf("SaveResourceTag calls = %d", len(env.tag.saved))
	}
	root := env.tag.saved[0].ResourceTag
	if root.Code != vo.Code || len(root.Children) != 1 || root.Children[0].Code != "cert1" || root.Children[0].Type != tagentity.TagTypeAuthCert {
		t.Fatalf("tag root = %+v children=%+v", root, root.Children)
	}
	if len(vo.AuthCerts) != 1 || vo.AuthCerts[0].Ciphertext != "" {
		t.Fatalf("VO auth certs must be sanitized: %+v", vo.AuthCerts)
	}

	// 更新：authCerts/tags 缺省 → 保留（不调用 RelateAuthCert），改名为整树对账的一部分
	// （根节点新名称随投影写者下发，无独立改名入口）
	env.tag.paths[vo.Code] = []string{"tag/"}
	upd := &dto.SaveReq{Type: 8, Code: vo.Code, Name: "k1-renamed", Host: "10.0.0.1:9092"}
	if _, err := env.app.Save(ctx, upd); err != nil {
		t.Fatalf("update keep bindings: %v", err)
	}
	if env.certs.relateCall != 1 {
		t.Fatalf("nil authCerts must skip RelateAuthCert, calls=%d", env.certs.relateCall)
	}
	lastSave := env.tag.saved[len(env.tag.saved)-1]
	if lastSave.ResourceTag.Name != "k1-renamed" {
		t.Fatalf("projected root name = %q, want k1-renamed", lastSave.ResourceTag.Name)
	}
	if len(lastSave.ParentTagCodePaths) != 1 || lastSave.ParentTagCodePaths[0] != "tag/" {
		t.Fatalf("nil tags should keep existing paths, got %v", lastSave.ParentTagCodePaths)
	}

	// 仅改 remark（名称/标签/凭证均未变）：跳过标签重投影，不产生多余探测与对账查询
	savedBeforeRemark := len(env.tag.saved)
	if _, err := env.app.Save(ctx, &dto.SaveReq{Type: 8, Code: vo.Code, Name: "k1-renamed", Host: "10.0.0.1:9092", Remark: "note"}); err != nil {
		t.Fatalf("update remark: %v", err)
	}
	if len(env.tag.saved) != savedBeforeRemark {
		t.Fatalf("remark-only update must skip tag projection: %d -> %d", savedBeforeRemark, len(env.tag.saved))
	}

	// 自定义标签节点提供者：不修改资源核心（type 9 允许无凭证，便于验证空数组清空语义）
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.milvus", CodePrefix: "milvus_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:milvus:save", Delete: "resource:milvus:del"},
		Capabilities: Capabilities{UsesAuthCert: true},
	}, WithTagNodeProvider("fake.db", 10, func() TagNodeProvider {
		return &fakeTagNodeProvider{}
	}))
	m1, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "m1", Host: "10.0.0.5", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert2", Username: "u2", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("create with tag node provider: %v", err)
	}
	built := env.tag.saved[len(env.tag.saved)-1].ResourceTag
	if len(built.Children) != 2 ||
		built.Children[0].Type != tagentity.TagTypeAuthCert || built.Children[0].Code != "cert2" || built.Children[0].Name != "u2" ||
		built.Children[1].Type != tagentity.TagTypeDb || built.Children[1].Code != "db1" || built.Children[1].Name != "db1" {
		t.Fatalf("tag node provider children = %+v", built.Children)
	}
	// 空数组 = 清空凭证；清空全部标签（资源不再归属任何分组）必须被业务规则拒绝
	env.tag.paths[m1.Code] = []string{"tag/"}
	clearCerts := &dto.SaveReq{Type: 9, Code: m1.Code, Name: "m1", Host: "10.0.0.5", AuthCerts: []*tagentity.ResourceAuthCert{}, Tags: []string{"tag/"}}
	if _, err := env.app.Save(ctx, clearCerts); err != nil {
		t.Fatalf("clear auth certs: %v", err)
	}
	if len(env.certs.lastRelate) != 0 {
		t.Fatalf("empty authCerts must clear certs, calls=%d", env.certs.relateCall)
	}
	clearTags := &dto.SaveReq{Type: 9, Code: m1.Code, Name: "m1", Host: "10.0.0.5", Tags: []string{}}
	if _, err := env.app.Save(ctx, clearTags); err == nil || !errors.Is(err, ErrInvalidAttr) {
		t.Fatalf("clearing all tags err = %v, want resource group required", err)
	} else if localized := LocalizeAttrErr(ctx, err).Error(); !strings.Contains(localized, "资源分组") {
		t.Fatalf("clearing all tags localized err = %q, want resource group required", localized)
	}
	if len(env.tag.saved[len(env.tag.saved)-1].ParentTagCodePaths) != 1 {
		t.Fatal("rejected clear tags must keep existing paths")
	}
}

type fakeTagNodeProvider struct{}

func (f *fakeTagNodeProvider) BuildNodes(_ context.Context, _ *entity.Resource, host *TagNodeHost) error {
	host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{
		Code: "db1", Name: "db1", Type: int8(tagentity.TagTypeDb),
	})
	return nil
}

func TestAttrDefMaintainIndexAndCleanup(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// 内置 key 冲突
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{ResourceType: 7, AttrKey: "db", Label: "x", DataType: entity.AttrTypeString}); err == nil {
		t.Fatal("attr key conflict with builtin must fail")
	}
	// secret 能力约束
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{ResourceType: 7, AttrKey: "tok", Label: "x", DataType: entity.AttrTypeSecret, Searchable: true}); err == nil {
		t.Fatal("secret attr searchable must fail")
	}
	// 非法 key
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{ResourceType: 7, AttrKey: "BadKey", Label: "x", DataType: entity.AttrTypeString}); err == nil {
		t.Fatal("invalid attr key must fail")
	}
	// 合法自定义可检索唯一属性
	def, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString, Searchable: true, UniqueAttr: true})
	if err != nil {
		t.Fatalf("save attr def: %v", err)
	}
	// 跨作用域同名互斥
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{ResourceType: 0, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString}); err == nil {
		t.Fatal("global attr key conflict must fail")
	}

	createWithEnv := func(host, envVal string) (*dto.ResourceVO, error) {
		return env.app.Save(ctx, &dto.SaveReq{Type: 7, Name: "a-" + host, Host: host, Port: 1, Variant: "standalone", Tags: []string{"tag/"}, Extra: map[string]any{"custom": map[string]any{"env": envVal}}})
	}
	vo1, err := createWithEnv("10.0.0.1", "prod")
	if err != nil {
		t.Fatalf("create with custom attr: %v", err)
	}
	if _, err := createWithEnv("10.0.0.2", "dev"); err != nil {
		t.Fatalf("create second: %v", err)
	}
	// 唯一值重复：必须既是可判定的哨兵，又带消息号（否则 API 接缝无法本地化，界面直出英文）
	if _, err := createWithEnv("10.0.0.3", "prod"); !errors.Is(err, ErrAttrValueDuplicate) {
		t.Fatalf("duplicate unique attr err = %v", err)
	} else {
		var ae *AttrError
		if !errors.As(err, &ae) {
			t.Fatalf("duplicate unique attr err must carry msgId for i18n, got %T", err)
		}
		if ae.msgId != imsg.ErrAttrValueDuplicate {
			t.Fatalf("duplicate unique attr msgId = %v, want %v", ae.msgId, imsg.ErrAttrValueDuplicate)
		}
		// 文案模板含 {{.key}}/{{.value}}：缺参会原样吐出占位符，必须两个都带上
		if len(ae.args) != 4 {
			t.Fatalf("duplicate unique attr args = %v, want key/value pairs", ae.args)
		}
	}
	// 索引行存在且 uniq_hash 非空
	var idx entity.ResourceAttrIndex
	if err := env.db.Where("resource_code = ? AND attr_key = ?", vo1.Code, "env").First(&idx).Error; err != nil {
		t.Fatalf("index row missing: %v", err)
	}
	if idx.UniqHash == nil || *idx.UniqHash == "" {
		t.Fatal("unique attr index must carry uniq_hash")
	}

	// 关闭 unique（仍 searchable）：重建后 uniq_hash 置空，可重复写入
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{Id: model.Uint64(def.Id), AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString, Searchable: true, UniqueAttr: false}); err != nil {
		t.Fatalf("disable unique: %v", err)
	}
	var rows []entity.ResourceAttrIndex
	if err := env.db.Where("attr_key = ?", "env").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("index rows after rebuild = %d", len(rows))
	}
	for _, r := range rows {
		if r.UniqHash != nil {
			t.Fatalf("uniq_hash must be NULL after unique disabled: %+v", r)
		}
	}
	if _, err := createWithEnv("10.0.0.4", "prod"); err != nil {
		t.Fatalf("duplicate should be allowed after unique disabled: %v", err)
	}

	// 删除定义：清理 extra.custom 与索引行
	if err := env.attrApp.Delete(ctx, def.Id); err != nil {
		t.Fatalf("delete attr def: %v", err)
	}
	var left int64
	env.db.Model(&entity.ResourceAttrIndex{}).Where("attr_key = ?", "env").Count(&left)
	if left != 0 {
		t.Fatalf("index rows should be cleaned, left=%d", left)
	}
	detail, err := env.app.GetByCode(ctx, vo1.Code)
	if err != nil {
		t.Fatal(err)
	}
	if c := detail.Extra["custom"]; c != nil {
		if m, ok := c.(map[string]any); ok && len(m) > 0 {
			t.Fatalf("custom attr should be cleaned: %v", m)
		}
	}
}

func TestPaginationFilterOrderAndCounts(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	codes := make([]string, 0)
	for i, host := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5"} {
		name := "host-" + host
		if i == 2 {
			name = "special-" + host
		}
		vo, err := env.app.Save(ctx, &dto.SaveReq{Type: 7, Name: name, Host: host, Port: 1, Variant: "standalone", Tags: []string{"tag/"}})
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, vo.Code)
	}
	// 可达集合：只授权前 3 个
	env.tag.accountTags = tagdto.SimpleTagTrees{}
	for _, c := range codes[:3] {
		env.tag.accountTags = append(env.tag.accountTags, &tagdto.SimpleTagTree{
			Type: tagentity.TagType(7), Code: c, CodePath: "tag/7|" + c + "/",
		})
	}
	res, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 1, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || len(res.List) != 2 {
		t.Fatalf("filter-then-page total=%d len=%d", res.Total, len(res.List))
	}
	// 第二页应只剩 1 条（先过滤后分页，不是先分页后过滤）
	res2, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 2, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Total != 3 || len(res2.List) != 1 {
		t.Fatalf("page2 total=%d len=%d", res2.Total, len(res2.List))
	}
	// 关键字 + 可达交集
	res3, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, Keyword: "special", PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Total != 1 || res3.List[0].Name != "special-10.0.0.3" {
		t.Fatalf("keyword filter result=%+v", res3.List)
	}
	// 无可达资源返回空页，不放开条件
	env.tag.accountTags = nil
	res4, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 1, PageSize: 10})
	if err != nil || res4.Total != 0 || len(res4.List) != 0 {
		t.Fatalf("empty reachable must return empty: %+v err=%v", res4, err)
	}
	// 计数按可达集合
	env.tag.accountTags = tagdto.SimpleTagTrees{}
	for _, c := range codes[:3] {
		env.tag.accountTags = append(env.tag.accountTags, &tagdto.SimpleTagTree{Type: tagentity.TagType(7), Code: c, CodePath: "tag/7|" + c + "/"})
	}
	counts, err := env.app.Counts(ctx, 1, []int8{7}, "")
	if err != nil || counts["container"] != 3 {
		t.Fatalf("counts = %v err=%v", counts, err)
	}
	// tagPath 限定：只统计该标签路径下可达的资源
	scoped, err := env.app.Counts(ctx, 1, []int8{7}, "tag/7|"+codes[0]+"/")
	if err != nil || scoped["container"] != 1 {
		t.Fatalf("scoped counts = %v err=%v", scoped, err)
	}
}

// 统一列表：Type=0 跨类型分页（资源-资源树不按类型分页签），每行按各自 TypeDef 投影，属性筛选仅单类型可用
func TestUnifiedPageListAcrossTypes(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	c1, err := env.app.Save(ctx, createReq(7, "c1", "10.1.0.1", 1))
	if err != nil {
		t.Fatal(err)
	}
	c2, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 8, Name: "k1", Host: "10.1.0.2", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert1", Username: "u1", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatal(err)
	}
	env.tag.accountTags = tagdto.SimpleTagTrees{
		{Type: tagentity.TagType(7), Code: c1.Code, CodePath: "tag/7|" + c1.Code + "/"},
		{Type: tagentity.TagType(8), Code: c2.Code, CodePath: "tag/8|" + c2.Code + "/"},
	}
	all, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 0, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("unified list: %v", err)
	}
	if all.Total != 2 || len(all.List) != 2 {
		t.Fatalf("unified total=%d len=%d", all.Total, len(all.List))
	}
	seen := map[int8]bool{}
	for _, vo := range all.List {
		seen[vo.Type] = true
		if vo.Tags == nil {
			t.Fatalf("tags must be non-nil slice: %+v", vo)
		}
	}
	if !seen[7] || !seen[8] {
		t.Fatalf("unified list must contain both types, got %v", seen)
	}
	// 关键字过滤跨类型生效
	kw, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 0, Keyword: "k1", PageNum: 1, PageSize: 10})
	if err != nil || kw.Total != 1 || kw.List[0].Type != 8 {
		t.Fatalf("unified keyword result=%+v err=%v", kw, err)
	}
	// 属性筛选必须指定单一类型
	if _, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 0, AttrKey: "db", AttrValue: "0"}); !errors.Is(err, ErrInvalidAttr) {
		t.Fatalf("unified attr filter err = %v", err)
	}
	// 单类型查询仍只返回该类型
	one, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 1, PageSize: 10})
	if err != nil || one.Total != 1 || one.List[0].Type != 7 {
		t.Fatalf("single type result=%+v err=%v", one, err)
	}
	// 可达集合按类型收敛：只授权类型 7 时统一列表只返回该条
	env.tag.accountTags = tagdto.SimpleTagTrees{
		{Type: tagentity.TagType(7), Code: c1.Code, CodePath: "tag/7|" + c1.Code + "/"},
	}
	scoped, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 0, PageNum: 1, PageSize: 10})
	if err != nil || scoped.Total != 1 || scoped.List[0].Type != 7 {
		t.Fatalf("unified scoped result=%+v err=%v", scoped, err)
	}
}

type fakeTester struct {
	gotHost string
	gotCert *tagentity.ResourceAuthCert
}

func (f *fakeTester) TestConn(ctx context.Context, r *entity.Resource, ac *tagentity.ResourceAuthCert) (*ConnTestResult, error) {
	f.gotHost = r.Host
	f.gotCert = ac
	return &ConnTestResult{
		DurationMs: 1, Message: "ok",
		Details: []DiagnosticItem{{Key: "tls", Label: "TLS", Value: "on", Status: "ok"}},
	}, nil
}

func TestTestConnDryRunKeepsResultDetails(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	tester := &fakeTester{}
	RegisterType(TypeDef{
		Type: 6, ModelVersion: 1, Label: "tag.es", CodePrefix: "es_",
		AttrSets: []string{AttrSetHost, AttrSetHostPort}, IdentityAttrs: []string{AttrHost, AttrPort},
		Perm: Perm{Save: "resource:es:save", Delete: "resource:es:del"},
	}, WithConnTester(func() ConnTester { return tester }))

	res, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 6, Name: "es1", Host: ptr("10.0.0.1"), Port: ptr(9200)})
	if err != nil {
		t.Fatalf("test conn: %v", err)
	}
	if res.Message != "ok" || len(res.Details) != 1 || res.Details[0].Key != "tls" {
		t.Fatalf("result = %+v", res)
	}
	var count int64
	env.db.Model(&entity.Resource{}).Count(&count)
	if count != 0 {
		t.Fatalf("test-conn must not persist, rows=%d", count)
	}
	// 已有资源覆盖层 dry-run
	vo, err := env.app.Save(ctx, &dto.SaveReq{Type: 6, Name: "es1", Host: "10.0.0.1", Port: 9200, Tags: []string{"tag/"}})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 6, Code: vo.Code, Host: ptr("10.0.0.9")})
	if err != nil || res2.Message != "ok" || tester.gotHost != "10.0.0.9" {
		t.Fatalf("overlay test-conn: %+v host=%s err=%v", res2, tester.gotHost, err)
	}
	// 请求 type 与旧行不一致直接报错
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 7, Code: vo.Code}); err == nil {
		t.Fatal("type mismatch test-conn must fail")
	}
}

func TestRegistrySelfCheck(t *testing.T) {
	resetRegistryForTest()
	defer resetRegistryForTest()

	// 断言带上原因：否则别的前置校验也会 panic，用例在测「有没有炸」而不是「为什么炸」
	expectPanic := func(name, wantSubstr string, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("%s: expected panic containing %q, got none", name, wantSubstr)
			}
			if msg := fmt.Sprint(r); !strings.Contains(msg, wantSubstr) {
				t.Fatalf("%s: panic = %q, want substring %q", name, msg, wantSubstr)
			}
		}()
		fn()
	}
	expectPanic("unmanaged type", "is not a managed resource type", func() {
		RegisterType(TypeDef{Type: 5, ModelVersion: 1, Label: "x", CodePrefix: "cert_", Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("bad prefix", "CodePrefix", func() {
		RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "Bad-", IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("missing model version", "ModelVersion must be >= 1", func() {
		RegisterType(TypeDef{Type: 7, Label: "x", CodePrefix: "test_", Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("require cert without uses", "RequireAuthCert requires UsesAuthCert", func() {
		RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "test_", Attrs: []AttrDef{{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true}}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}, Capabilities: Capabilities{RequireAuthCert: true}})
	})
	expectPanic("missing identity attrs", "IdentityAttrs cannot be empty", func() {
		RegisterType(TypeDef{Type: 8, ModelVersion: 1, Label: "x", CodePrefix: "test8_", Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("bad attr key", "attr key \"BadKey\" invalid", func() {
		RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "badkey_", Attrs: []AttrDef{
			{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true},
			{Key: "BadKey", Label: "bad", DataType: entity.AttrTypeString},
		}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("invalid attr rules", "invalid rules", func() {
		RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "badrules_", Attrs: []AttrDef{
			{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true, Rules: &AttrRules{MinLength: 5, MaxLength: 2}},
		}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	})
	RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "test_", Attrs: []AttrDef{{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true}}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	expectPanic("duplicate register", "already registered", func() {
		RegisterType(TypeDef{Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "test2_", Attrs: []AttrDef{{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true}}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	})
	expectPanic("duplicate prefix", "duplicate CodePrefix", func() {
		RegisterType(TypeDef{Type: 8, ModelVersion: 1, Label: "x", CodePrefix: "test_", Attrs: []AttrDef{{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true}}, IdentityAttrs: []string{"host"}, Perm: Perm{Save: "a", Delete: "b"}})
	})
	if err := ValidateStartup(); err == nil {
		t.Fatal("startup check must fail when not all managed types registered")
	}
	// 变更记录 diff 结构校验
	if b, err := json.Marshal([]diffItem{{Key: "host", Old: "a", New: "b"}}); err != nil || !strings.Contains(string(b), `"key":"host"`) {
		t.Fatalf("diff json = %s err=%v", b, err)
	}
}

// 公开列投影读取（详情 / 列表 / 批量快照）不读取 secret_attrs 密文列，同时公开字段完整；
// 自定义属性定义的新增/删除必须刷新类型 schemaVersion（保存请求携带旧版本被拒绝）。
func TestPublicProjectionReadAndSchemaVersionRefresh(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	req := createReq(7, "s1", "10.0.0.1", 6379)
	req.Secrets = map[string]string{"proxyPassword": "p@ss"}
	vo, err := env.app.Save(ctx, req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	v1 := vo.SchemaVersion.Int64()

	// 公开列投影读取：密文列为空，公开字段（含 secret_keys / extra / 审计列）完整
	pub, err := resByCode(ctx, env.app.resourceRepo, vo.Code)
	if err != nil {
		t.Fatal(err)
	}
	if pub.SecretAttrs != "" {
		t.Fatal("public read must not load secret_attrs")
	}
	if pub.Id == 0 || pub.Name != "s1" || pub.Host != "10.0.0.1" || pub.Port != 6379 ||
		pub.Variant != "standalone" || pub.SecretKeys == "" || pub.Extra["db"] != "0" || pub.Creator == "" {
		t.Fatalf("public projection fields incomplete: %+v", pub)
	}
	// 列表分页同样按公开列投影读取
	list, total, err := env.app.resourceRepo.PageList(ctx, &repository.ResourceListCond{Type: 7, PageNum: 1, PageSize: 10})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("page list total=%d len=%d err=%v", total, len(list), err)
	}
	if list[0].SecretAttrs != "" || list[0].SecretKeys == "" || list[0].Name != "s1" {
		t.Fatalf("page list projection = %+v", list[0])
	}
	// 批量快照：不含 custom 与密文，且按类型过滤、忽略不存在的 code
	if _, err := env.app.Save(ctx, &dto.SaveReq{Type: 7, Name: "s2", Host: "10.0.0.2", Port: 6379, Variant: "standalone", Tags: []string{"tag/"}}); err != nil {
		t.Fatal(err)
	}
	snaps, err := env.app.ListSnapshotsByCodes(ctx, 7, []string{vo.Code, "missing_code"})
	if err != nil || len(snaps) != 1 || snaps[0].Code != vo.Code || snaps[0].Name != "s1" {
		t.Fatalf("snapshots = %+v err=%v", snaps, err)
	}
	if _, hasCustom := snaps[0].Extra["custom"]; hasCustom {
		t.Fatalf("snapshot extra must not contain custom: %+v", snaps[0].Extra)
	}
	// 类型不匹配时批量快照返回空
	if snaps, err := env.app.ListSnapshotsByCodes(ctx, 8, []string{vo.Code}); err != nil || len(snaps) != 0 {
		t.Fatalf("snapshots with wrong type = %+v err=%v", snaps, err)
	}

	// 新增非索引能力变化的自定义属性：schemaVersion 必须变化，旧版本保存被拒绝
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString,
	}); err != nil {
		t.Fatalf("save custom attr def: %v", err)
	}
	v2 := schemaVersionOf(t, env, 7)
	if v2 == v1 {
		t.Fatalf("schemaVersion must change after adding custom attr: %d", v2)
	}
	stale := createReq(7, "s1", "10.0.0.1", 6379)
	stale.Code = vo.Code
	stale.SchemaVersion = modelInt64Ptr(v1)
	if _, err := env.app.Save(ctx, stale); !errors.Is(err, ErrSchemaOutdated) {
		t.Fatalf("stale schemaVersion err = %v", err)
	}

	// 删除定义：schemaVersion 回到初始值，原版本可再次保存
	defs, err := env.attrApp.List(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	var defId uint64
	for _, d := range defs {
		if d.AttrKey == "env" {
			defId = d.Id
		}
	}
	if defId == 0 {
		t.Fatal("custom attr def not found")
	}
	if err := env.attrApp.Delete(ctx, defId); err != nil {
		t.Fatalf("delete custom attr def: %v", err)
	}
	if v3 := schemaVersionOf(t, env, 7); v3 != v1 {
		t.Fatalf("schemaVersion after delete = %d, want %d", v3, v1)
	}
	ok := createReq(7, "s1", "10.0.0.1", 6379)
	ok.Code = vo.Code
	ok.SchemaVersion = modelInt64Ptr(v1)
	if _, err := env.app.Save(ctx, ok); err != nil {
		t.Fatalf("save with restored schemaVersion: %v", err)
	}
}

func schemaVersionOf(t *testing.T, env *testEnv, typ int8) int64 {
	t.Helper()
	types, err := env.app.ListTypes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, td := range types {
		if td.Type == typ {
			return td.SchemaVersion.Int64()
		}
	}
	t.Fatalf("type %d not found in ListTypes", typ)
	return 0
}

// 注册期自检：复合类型（object/array）不可作为身份属性（指纹由稳定字符串序列化，复合值不稳定）
func TestRegistryRejectsCompositeIdentityAttr(t *testing.T) {
	resetRegistryForTest()
	defer resetRegistryForTest()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic when IdentityAttrs references composite attr")
		}
	}()
	RegisterType(TypeDef{
		Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "test_",
		AttrSets: []string{AttrSetHost},
		Attrs: []AttrDef{{
			Key: "endpoint", DataType: entity.AttrTypeObject,
			Fields: []AttrDef{{Key: "addr", DataType: entity.AttrTypeString}},
		}},
		IdentityAttrs: []string{"endpoint"},
		Perm:          Perm{Save: "a", Delete: "b"},
	})
}

func modelInt64Ptr(v int64) *model.Int64 { m := model.Int64(v); return &m }

// 属性筛选入口：只接受可检索属性；类型非 ready 时 fail-closed；筛选值按类型归一化后命中索引
func TestPageListAttrFilterValidationAndNormalization(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "level", Label: "等级", DataType: entity.AttrTypeInt, Searchable: true,
	}); err != nil {
		t.Fatalf("save attr def: %v", err)
	}
	v1, err := env.app.Save(ctx, &dto.SaveReq{Type: 7, Name: "a", Host: "10.0.0.1", Port: 1, Variant: "standalone", Tags: []string{"tag/"},
		Extra: map[string]any{"custom": map[string]any{"level": 1}}})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := env.app.Save(ctx, &dto.SaveReq{Type: 7, Name: "b", Host: "10.0.0.2", Port: 1, Variant: "standalone", Tags: []string{"tag/"},
		Extra: map[string]any{"custom": map[string]any{"level": 2}}})
	if err != nil {
		t.Fatal(err)
	}
	// 授权两个资源可达，专注属性筛选
	env.tag.accountTags = tagdto.SimpleTagTrees{}
	for _, c := range []string{v1.Code, v2.Code} {
		env.tag.accountTags = append(env.tag.accountTags, &tagdto.SimpleTagTree{
			Type: tagentity.TagType(7), Code: c, CodePath: "tag/7|" + c + "/",
		})
	}
	// 索引行 str_val 按 decimal(24,6) 定点化
	var idx entity.ResourceAttrIndex
	if err := env.db.Where("resource_code = ? AND attr_key = ?", v1.Code, "level").First(&idx).Error; err != nil {
		t.Fatalf("index row: %v", err)
	}
	if idx.StrVal != "1.000000" {
		t.Fatalf("numeric index str_val = %q, want 1.000000", idx.StrVal)
	}
	// 用 "1" 或 "1.0" 筛选都应命中同一个资源
	for _, val := range []string{"1", "1.0"} {
		res, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, AttrKey: "level", AttrValue: val, PageNum: 1, PageSize: 10})
		if err != nil {
			t.Fatalf("filter %q: %v", val, err)
		}
		if res.Total != 1 || len(res.List) != 1 || res.List[0].Code != v1.Code {
			t.Fatalf("filter %q result = %+v", val, res.List)
		}
	}
	// 未声明为可检索的内置属性、未知属性都必须拒绝
	for _, key := range []string{"db", "nope"} {
		if _, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, AttrKey: key, AttrValue: "1"}); !errors.Is(err, ErrInvalidAttr) {
			t.Fatalf("filter non-searchable attr %q err = %v", key, err)
		}
	}
	// 类型状态非 ready 时属性筛选 fail-closed（但普通列表仍可读）
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateFailed, SchemaVersion: 1, LastError: "boom",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, AttrKey: "level", AttrValue: "1"}); !errors.Is(err, ErrTypeStateNotReady) {
		t.Fatalf("filter during failed state err = %v", err)
	}
	if _, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 1, PageSize: 10}); err != nil {
		t.Fatalf("plain list during failed state should still work: %v", err)
	}
}

func TestComputeSchemaVersionCoversDisplayFields(t *testing.T) {
	def := TypeDef{Type: 7, ModelVersion: 1}
	base := []*entity.ResourceAttrDef{{
		ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString,
		ListVisible: true, GroupKey: "basic", Sort: 1, Description: "desc",
	}}
	v0 := ComputeSchemaVersion(&def, base)
	mutate := func(fn func(d *entity.ResourceAttrDef)) int64 {
		cp := *base[0]
		fn(&cp)
		return ComputeSchemaVersion(&def, []*entity.ResourceAttrDef{&cp})
	}
	if mutate(func(d *entity.ResourceAttrDef) { d.ListVisible = false }) == v0 {
		t.Fatal("ListVisible change must change schema version")
	}
	if mutate(func(d *entity.ResourceAttrDef) { d.GroupKey = "other" }) == v0 {
		t.Fatal("GroupKey change must change schema version")
	}
	if mutate(func(d *entity.ResourceAttrDef) { d.Sort = 2 }) == v0 {
		t.Fatal("Sort change must change schema version")
	}
	if mutate(func(d *entity.ResourceAttrDef) { d.Description = "other" }) == v0 {
		t.Fatal("Description change must change schema version")
	}
	// 相邻字段拼接不得歧义：Label="ab"+Options 与 Label="a"+Options="b..." 必须不同
	a := ComputeSchemaVersion(&def, []*entity.ResourceAttrDef{{ResourceType: 7, AttrKey: "x", Label: "ab", Options: "", DataType: entity.AttrTypeString}})
	b := ComputeSchemaVersion(&def, []*entity.ResourceAttrDef{{ResourceType: 7, AttrKey: "x", Label: "a", Options: "b", DataType: entity.AttrTypeString}})
	if a == b {
		t.Fatal("schema version hash must be length-prefixed")
	}
}

// failed 状态可通过重新保存可检索定义触发重建重试，成功后恢复 ready
func TestAttrFailedStateRetryOnResave(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	def, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString, Searchable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateFailed, SchemaVersion: 1, LastError: "dup",
	}); err != nil {
		t.Fatal(err)
	}
	// rebuilding 时拒绝保存定义
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateRebuilding, SchemaVersion: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		Id: model.Uint64(def.Id), ResourceType: 7, AttrKey: "env", Label: "环境",
		DataType: entity.AttrTypeString, Searchable: true,
	}); !errors.Is(err, ErrTypeStateNotReady) {
		t.Fatalf("save def during rebuilding err = %v", err)
	}
	if err := env.attrApp.Delete(ctx, def.Id); !errors.Is(err, ErrTypeStateNotReady) {
		t.Fatalf("delete def during rebuilding err = %v", err)
	}
	// failed 时允许保存并触发重建，恢复 ready
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateFailed, SchemaVersion: 1, LastError: "dup",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		Id: model.Uint64(def.Id), ResourceType: 7, AttrKey: "env", Label: "环境",
		DataType: entity.AttrTypeString, Searchable: true,
	}); err != nil {
		t.Fatalf("resave on failed should retry: %v", err)
	}
	st, err := env.app.stateRepo.Get(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != entity.TypeStateReady || st.LastError != "" {
		t.Fatalf("state after retry = %+v", st)
	}
}

func TestStartRebuildClaim(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	// 无状态行：插入抢占成功
	st := &entity.ResourceTypeState{ResourceType: 7, State: entity.TypeStateRebuilding, TaskKey: "t1"}
	claimed, err := env.app.stateRepo.StartRebuild(ctx, st)
	if err != nil || !claimed {
		t.Fatalf("claim on missing row = (%v, %v), want (true, nil)", claimed, err)
	}
	// 已处于 rebuilding：抢占失败且不覆盖原状态
	other := &entity.ResourceTypeState{ResourceType: 7, State: entity.TypeStateRebuilding, TaskKey: "t2"}
	claimed, err = env.app.stateRepo.StartRebuild(ctx, other)
	if err != nil || claimed {
		t.Fatalf("claim on rebuilding row = (%v, %v), want (false, nil)", claimed, err)
	}
	got, err := env.app.stateRepo.Get(ctx, 7)
	if err != nil || got.TaskKey != "t1" {
		t.Fatalf("claimed state = %+v err=%v, want taskKey t1", got, err)
	}
	// 非 rebuilding（failed）：可再次抢占
	got.State = entity.TypeStateFailed
	if err := env.app.stateRepo.Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	again := &entity.ResourceTypeState{ResourceType: 7, State: entity.TypeStateRebuilding, TaskKey: "t3"}
	claimed, err = env.app.stateRepo.StartRebuild(ctx, again)
	if err != nil || !claimed {
		t.Fatalf("claim on failed row = (%v, %v), want (true, nil)", claimed, err)
	}
	got, err = env.app.stateRepo.Get(ctx, 7)
	if err != nil || got.State != entity.TypeStateRebuilding || got.TaskKey != "t3" {
		t.Fatalf("reclaimed state = %+v err=%v", got, err)
	}
}

func TestTruncateErrUTF8Safe(t *testing.T) {
	if got := truncateErr("中文中文", 4); got != "中" {
		t.Fatalf("truncate utf8 = %q, want 中", got)
	}
	if got := truncateErr("abcdef", 3); got != "abc" {
		t.Fatalf("truncate ascii = %q", got)
	}
	if got := truncateErr("ab", 0); got != "" {
		t.Fatalf("truncate zero = %q", got)
	}
}

// 对象级可达校验：存量资源的详情/修改/启停/变更史/删除在团队不可达时一律拒绝；
// 新增不做对象校验（方案 9.2「A 团队账号修改 B 团队资源返回业务错误」的后端闸门）
func TestAccessCheckOnExistingResource(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, createReq(7, "acc1", "10.9.9.9", 6380))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	denied := errors.New("no access to resource")
	env.access.accessErr = denied

	if _, err := env.app.GetByCode(ctx, vo.Code); !errors.Is(err, denied) {
		t.Fatalf("detail must fail on unreachable, got %v", err)
	}
	upd := createReq(7, "acc1", "10.9.9.9", 6380)
	upd.Code = vo.Code
	if _, err := env.app.Save(ctx, upd); !errors.Is(err, denied) {
		t.Fatalf("update must fail on unreachable, got %v", err)
	}
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusDisable); !errors.Is(err, denied) {
		t.Fatalf("change status must fail on unreachable, got %v", err)
	}
	if _, err := env.app.Changes(ctx, vo.Code, 1, 10); !errors.Is(err, denied) {
		t.Fatalf("changes must fail on unreachable, got %v", err)
	}
	if err := env.app.Delete(ctx, vo.Code); !errors.Is(err, denied) {
		t.Fatalf("delete must fail on unreachable, got %v", err)
	}

	// 新增不受影响（无存量行不做对象可达校验）
	if _, err := env.app.Save(ctx, createReq(7, "acc2", "10.9.9.10", 6381)); err != nil {
		t.Fatalf("create should pass without existing row: %v", err)
	}
}

// 口令类 secret 变更：变更史只标实际变化的键（不记值），连接配置指纹必须随之变化
// （改名/备注不改变指纹）；防止「密文列任一变化全标 changed」与「口令改了池键不变」两处回归
func TestSecretChangeDiffAndFingerprint(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	req := createReq(7, "sec1", "10.7.0.1", 6390)
	req.Secrets = map[string]string{"proxyPassword": "p@ss-1"}
	vo, err := env.app.Save(ctx, req)
	if err != nil {
		t.Fatalf("create with secret: %v", err)
	}

	upd := createReq(7, "sec1", "10.7.0.1", 6390)
	upd.Code = vo.Code
	upd.Secrets = map[string]string{"proxyPassword": "p@ss-2"}
	if _, err := env.app.Save(ctx, upd); err != nil {
		t.Fatalf("rotate secret: %v", err)
	}

	page, err := env.app.Changes(ctx, vo.Code, 1, 10)
	if err != nil {
		t.Fatalf("changes: %v", err)
	}
	var found bool
	for _, item := range page.List {
		if item.Action != string(entity.ChangeActionUpdate) {
			continue
		}
		var items []struct {
			Key     string `json:"key"`
			Changed bool   `json:"changed"`
			Old     any    `json:"old"`
		}
		if err := json.Unmarshal([]byte(item.Diff), &items); err != nil {
			t.Fatalf("unmarshal diff: %v", err)
		}
		for _, d := range items {
			if d.Key == "proxyPassword" {
				found = true
				if d.Old != nil {
					t.Fatalf("secret diff must not carry values, got old=%v", d.Old)
				}
				if !d.Changed {
					t.Fatal("rotated secret must be marked changed")
				}
			}
		}
	}
	if !found {
		t.Fatal("proxyPassword missing from update diff")
	}

	// 指纹随口令变化；仅改名称不变指纹
	snap, err := env.app.GetSnapshotByCode(ctx, 7, vo.Code)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	fpRotated := Fingerprint(snap)
	rename := createReq(7, "sec1-renamed", "10.7.0.1", 6390)
	rename.Code = vo.Code
	if _, err := env.app.Save(ctx, rename); err != nil {
		t.Fatalf("rename: %v", err)
	}
	snap2, _ := env.app.GetSnapshotByCode(ctx, 7, vo.Code)
	if Fingerprint(snap2) != fpRotated {
		t.Fatal("rename must not change connection fingerprint")
	}
	rotate2 := createReq(7, "sec1-renamed", "10.7.0.1", 6390)
	rotate2.Code = vo.Code
	rotate2.Secrets = map[string]string{"proxyPassword": "p@ss-3"}
	if _, err := env.app.Save(ctx, rotate2); err != nil {
		t.Fatalf("rotate secret again: %v", err)
	}
	snap3, _ := env.app.GetSnapshotByCode(ctx, 7, vo.Code)
	if Fingerprint(snap3) == fpRotated {
		t.Fatal("secret rotation must change connection fingerprint")
	}
}

// 启停统一 + 停用闸门：任意类型可启停（不再按能力位拒绝），停用后快照入口拒绝被连接构建消费，
// 重新启用即恢复；列表/详情读取不受影响
func TestStatusUnifiedAndDisabledGate(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, createReq(7, "st1", "10.5.5.5", 6390))
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 停用：全类型统一放行（旧口径 container 非 Toggleable 会报 ErrInvalidAttr）
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusDisable); err != nil {
		t.Fatalf("disable container-type resource: %v", err)
	}
	// 快照入口拒绝停用资源
	if _, err := env.app.GetSnapshotByCode(ctx, 7, vo.Code); !errors.Is(err, ErrResourceDisabled) {
		t.Fatalf("snapshot on disabled err = %v, want ErrResourceDisabled", err)
	}
	// 批量快照跳过停用资源（不报错，返回集不含该条）
	snaps, err := env.app.ListSnapshotsByCodes(ctx, 7, []string{vo.Code})
	if err != nil {
		t.Fatalf("list snapshots err = %v", err)
	}
	if len(snaps) != 0 {
		t.Fatalf("disabled resource must be skipped, got %d", len(snaps))
	}
	// 详情仍可读（停用不影响查看，便于重新启用）
	if _, err := env.app.GetByCode(ctx, vo.Code); err != nil {
		t.Fatalf("detail on disabled must still read: %v", err)
	}
	// 存在性与展示名读取不走停用闸门：告警规则校验与历史事件还原名称依赖它
	// （停用资源仍是合法规则目标，因为范围展开不按状态筛）
	names, err := env.app.LookupNames(ctx, 7, []string{vo.Code, "not_exist_code"})
	if err != nil {
		t.Fatalf("lookup names on disabled: %v", err)
	}
	if names[vo.Code] != vo.Name {
		t.Fatalf("disabled resource must keep its name, got %q want %q", names[vo.Code], vo.Name)
	}
	if _, ok := names["not_exist_code"]; ok {
		t.Fatal("unknown code must not appear in lookup result")
	}
	// 类型收窄生效：同一 code 在其他类型下不得被命中
	if got, err := env.app.LookupNames(ctx, 6, []string{vo.Code}); err != nil || len(got) != 0 {
		t.Fatalf("lookup under wrong type = (%v, %v), want empty", got, err)
	}
	if got, err := env.app.LookupNames(ctx, 7, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty codes = (%v, %v), want empty map and no error", got, err)
	}

	// 重新启用后快照恢复
	if err := env.app.ChangeStatus(ctx, vo.Code, entity.StatusEnable); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if _, err := env.app.GetSnapshotByCode(ctx, 7, vo.Code); err != nil {
		t.Fatalf("snapshot after re-enable err = %v", err)
	}

	// 删除后从存在性判定里消失（与停用不同：软删行不得再被当成合法目标）
	if err := env.app.Delete(ctx, vo.Code); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got, err := env.app.LookupNames(ctx, 7, []string{vo.Code}); err != nil || len(got) != 0 {
		t.Fatalf("deleted resource must disappear from LookupNames, got %v err %v", got, err)
	}
}

type captureNormalizer struct {
	got []*SaveContext
}

func (c *captureNormalizer) NormalizeSave(ctx context.Context, old, new *entity.Resource, sc *SaveContext) error {
	c.got = append(c.got, sc)
	return nil
}

// TestConn 新建场景下，归一化器看到的 SaveContext.AuthCerts 必须与实际 resolved 凭证同口径：
// 按凭证名 / 公共凭证引用解析出的凭证也要回填，否则 mongo 等依赖 AuthCerts 做校验的类型会被误判为未提供凭证
func TestTestConnNewResourceCarriesResolvedAuthCertToNormalizer(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	tester := &fakeTester{}
	normalizer := &captureNormalizer{}
	RegisterType(TypeDef{
		Type: 4, ModelVersion: 1, Label: "tag.mongo", CodePrefix: "mongo_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:mongo:save", Delete: "resource:mongo:del"},
		Capabilities: Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	}, WithNormalizer(func() SaveNormalizer { return normalizer }),
		WithConnTester(func() ConnTester { return tester }))

	env.certs.certs["existing"] = []*tagentity.ResourceAuthCert{{
		Code: "shared", Username: "u", Ciphertext: "secret", CiphertextType: tagentity.AuthCertCiphertextTypePassword,
	}}
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 4, Name: "m1", Host: ptr("10.0.0.1"), AuthCertCode: "shared"}); err != nil {
		t.Fatalf("test conn by cert name: %v", err)
	}
	if len(normalizer.got) != 1 || len(normalizer.got[0].AuthCerts) != 1 || normalizer.got[0].AuthCerts[0].Code != "shared" {
		t.Fatalf("normalizer SaveContext.AuthCerts = %+v, want resolved cert", normalizer.got)
	}

	inline := &tagentity.ResourceAuthCert{Code: "inline", Username: "u2", Ciphertext: "p2", CiphertextType: tagentity.AuthCertCiphertextTypePassword}
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 4, Name: "m2", Host: ptr("10.0.0.2"), AuthCerts: []*tagentity.ResourceAuthCert{inline}}); err != nil {
		t.Fatalf("test conn with inline cert: %v", err)
	}
	if len(normalizer.got) != 2 || len(normalizer.got[1].AuthCerts) != 1 || normalizer.got[1].AuthCerts[0].Code != "inline" {
		t.Fatalf("normalizer SaveContext.AuthCerts = %+v, want inline cert", normalizer.got)
	}
}

// 变更记录分页必须回显实际生效的页码/页大小（零值补默认、超上限夹紧），不能丢失归一结果
func TestChangesPaginationEchoNormalized(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, createReq(7, "ch1", "10.2.0.1", 6379))
	if err != nil {
		t.Fatal(err)
	}
	upd := createReq(7, "ch1-2", "10.2.0.1", 6379)
	upd.Code = vo.Code
	if _, err := env.app.Save(ctx, upd); err != nil {
		t.Fatal(err)
	}

	page, err := env.app.Changes(ctx, vo.Code, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.PageNum != model.DefaultPageNum || page.PageSize != model.DefaultPageSize {
		t.Fatalf("echoed page = (%d,%d), want (%d,%d)", page.PageNum, page.PageSize, model.DefaultPageNum, model.DefaultPageSize)
	}
	page2, err := env.app.Changes(ctx, vo.Code, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page2.PageNum != 2 || page2.PageSize != 1 || len(page2.List) != 1 || page2.Total < 2 {
		t.Fatalf("page2 = %+v", page2)
	}
	big, err := env.app.Changes(ctx, vo.Code, 1, model.MaxPageSize+100)
	if err != nil {
		t.Fatal(err)
	}
	if big.PageSize != model.MaxPageSize {
		t.Fatalf("pageSize = %d, want clamped %d", big.PageSize, model.MaxPageSize)
	}
}

// 资源 code 统一小写存储：详情/变更史/启停/删除/测试连接接收大写 code 时必须归一命中，
// 不能因 UPDATE 条件大小写不匹配出现 0 行更新却照常清理子数据/记录变更的割裂。
func TestResourceCodeCaseInsensitiveLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, createReq(7, "c1", "10.1.0.1", 6379))
	if err != nil {
		t.Fatal(err)
	}
	upperCode := strings.ToUpper(vo.Code)

	if typ, err := env.app.GetTypeByCode(ctx, upperCode); err != nil || typ != 7 {
		t.Fatalf("GetTypeByCode(upper) = (%d, %v), want (7, nil)", typ, err)
	}
	if got, err := env.app.GetByCode(ctx, upperCode); err != nil || got.Code != vo.Code {
		t.Fatalf("GetByCode(upper) = (%+v, %v)", got, err)
	}
	if err := env.app.ChangeStatus(ctx, upperCode, entity.StatusDisable); err != nil {
		t.Fatalf("ChangeStatus(upper): %v", err)
	}
	got, err := env.app.GetByCode(ctx, vo.Code)
	if err != nil || got.Status != entity.StatusDisable {
		t.Fatalf("status after upper ChangeStatus = (%+v, %v), want disabled", got, err)
	}
	upd := createReq(7, "c1-renamed", "10.1.0.1", 6379)
	upd.Code = upperCode
	if _, err := env.app.Save(ctx, upd); err != nil {
		t.Fatalf("save with upper code: %v", err)
	}
	page, err := env.app.Changes(ctx, upperCode, 1, 10)
	if err != nil || page.Total < 2 {
		t.Fatalf("Changes(upper) = (%+v, %v), want >=2 records", page, err)
	}
	if err := env.app.Delete(ctx, upperCode); err != nil {
		t.Fatalf("Delete(upper): %v", err)
	}
	if _, err := env.app.GetByCode(ctx, vo.Code); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("resource after upper Delete err = %v, want ErrResourceNotFound", err)
	}
}

// test-conn 凭证解析必须 fail-loud 且走带可见性校验的 GetCompleteAuthCert：
// 显式指定的凭证不存在/无权限、公共引用编码为空、同码凭证查询失败都不能静默回落。
func TestTestConnAuthCertFailLoud(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	tester := &fakeTester{}
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.tc.cert", CodePrefix: "tc_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:tc:save", Delete: "resource:tc:del"},
		Capabilities: Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	}, WithConnTester(func() ConnTester { return tester }))

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "tc1", Host: "10.0.0.1", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "old", Username: "u", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("save resource: %v", err)
	}

	// 显式指定的凭证不存在必须报错，不能静默回落库中默认凭证
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code, AuthCertCode: "missing"}); err == nil {
		t.Fatal("explicit missing AuthCertCode must fail instead of falling back to resource default cert")
	}

	// 旧资源默认凭证查询失败必须上抛，不能当作无凭证返回 missing
	findErr := errors.New("find cert failed")
	env.certs.findErr = findErr
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code}); !errors.Is(err, findErr) {
		t.Fatalf("default cert query error = %v, want %v", err, findErr)
	}
	env.certs.findErr = nil
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code}); err != nil {
		t.Fatalf("test conn with default cert: %v", err)
	}

	// 公共引用编码为空直接拒绝
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{
		Type: 9, Name: "tc2", Host: ptr("10.0.0.2"),
		AuthCerts: []*tagentity.ResourceAuthCert{{CiphertextType: tagentity.AuthCertCiphertextTypePublic}},
	}); !errors.Is(err, ErrInvalidAttr) {
		t.Fatalf("empty public ref code err = %v, want ErrInvalidAttr", err)
	}

	// 同编码留空密文：必须走可见性校验读取，查无凭证时失败而非当作已提供
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{
		Type: 9, Name: "tc3", Host: ptr("10.0.0.3"),
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "ghost", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	}); err == nil {
		t.Fatal("same-code cert without ciphertext must fail when cert not found")
	}

	// 公共引用按归一编码走 GetCompleteAuthCert 解析
	env.certs.certs["pubhost"] = []*tagentity.ResourceAuthCert{{
		Code: "pub1", Username: "pubu", Ciphertext: "pubp", CiphertextType: tagentity.AuthCertCiphertextTypePassword,
	}}
	before := env.certs.completeCall
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{
		Type: 9, Name: "tc4", Host: ptr("10.0.0.4"),
		AuthCerts: []*tagentity.ResourceAuthCert{{CiphertextType: tagentity.AuthCertCiphertextTypePublic, Ciphertext: " PUB1 "}},
	}); err != nil {
		t.Fatalf("public ref test conn: %v", err)
	}
	if env.certs.completeCall != before+1 || tester.gotCert == nil || tester.gotCert.Code != "pub1" {
		t.Fatalf("public ref must resolve via GetCompleteAuthCert: calls=%d cert=%+v", env.certs.completeCall-before, tester.gotCert)
	}
}

// 列表整页批量取凭证失败必须上抛，不能静默返回空凭证集（与详情读取口径一致）
func TestPageListBatchAuthCertsErrorPropagates(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 8, Name: "k1", Host: "10.0.0.1", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "c1", Username: "u", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("save type 8: %v", err)
	}
	batchErr := errors.New("batch cert query failed")
	env.certs.listByResourcesErr = batchErr
	_, err = env.app.PageList(ctx, 1, &dto.QueryReq{Type: 8, Codes: []string{vo.Code}, PageNum: 1, PageSize: 10})
	if !errors.Is(err, batchErr) {
		t.Fatalf("PageList batch cert error = %v, want %v", err, batchErr)
	}
}

// 编辑保存未提交 tags（nil=保留）时，listTagPaths 回填的是含资源自身段的完整路径；
// syncTags 必须把它收敛为父标签路径，否则资源节点会被再挂一次（default/1|code/1|code/ 事故）
func TestSyncTagsStripsResourceSegment(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 7, Name: "tg1", Host: "10.6.6.6", Port: 6391, Variant: "standalone",
		Tags: []string{"default/"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 模拟「编辑保存未改标签」：fake 回填完整路径（含资源段，且人为叠加重复段）
	env.tag.paths[vo.Code] = []string{"default/1|" + vo.Code + "/1|" + vo.Code + "/"}
	upd := createReq(7, "tg1-renamed", "10.6.6.6", 6391)
	upd.Code = vo.Code
	upd.Tags = nil
	if _, err := env.app.Save(ctx, upd); err != nil {
		t.Fatalf("update: %v", err)
	}

	last := env.tag.saved[len(env.tag.saved)-1]
	if len(last.ParentTagCodePaths) != 1 || last.ParentTagCodePaths[0] != "default/" {
		t.Fatalf("parent tag paths = %v, want [default/]", last.ParentTagCodePaths)
	}
}

// TestConnReq 显式覆盖语义：nil=沿用旧值，非 nil=显式覆盖；显式空 authCerts 不回落旧默认凭证
func TestTestConnExplicitOverridesAndEmptyAuthCerts(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	tester := &fakeTester{}
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.tc.override", CodePrefix: "tc_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:tc:save", Delete: "resource:tc:del"},
		Capabilities: Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	}, WithConnTester(func() ConnTester { return tester }))

	vo, err := env.app.Save(ctx, &dto.SaveReq{
		Type: 9, Name: "tc1", Host: "10.0.0.1", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "old", Username: "u", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("save resource: %v", err)
	}
	// nil host/port 沿用旧值
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code}); err != nil {
		t.Fatalf("test conn with old address: %v", err)
	}
	if tester.gotHost != "10.0.0.1" {
		t.Fatalf("nil host must keep old host, got %q", tester.gotHost)
	}
	// 非 nil host 显式覆盖（含清空交由校验报错）
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code, Host: ptr("10.0.0.9")}); err != nil {
		t.Fatalf("test conn override host: %v", err)
	}
	if tester.gotHost != "10.0.0.9" {
		t.Fatalf("explicit host override = %q", tester.gotHost)
	}
	if _, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code, Host: ptr("")}); err == nil {
		t.Fatal("explicit empty host must be validated, not ignored")
	}
	// 显式空 authCerts 表示本次不用凭证，不能回落旧默认凭证
	res, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: 9, Code: vo.Code, AuthCerts: []*tagentity.ResourceAuthCert{}})
	if err != nil {
		t.Fatalf("test conn empty certs: %v", err)
	}
	if res.Message != "auth cert is required" {
		t.Fatalf("explicit empty authCerts must report missing cert, got %+v", res)
	}
}

// fakePermRegistry 权限码注册表测试桩：仅特定账号+权限码放行
type fakePermRegistry struct {
	accountId uint64
	code      string
}

func (f fakePermRegistry) SaveCodes(uint64, []string) {}

func (f fakePermRegistry) HasCode(userId uint64, code string) bool {
	return f.accountId == userId && f.code == code
}

func (f fakePermRegistry) Remove(uint64) {}

// TestTestConnStoredSecretRelayGuard 库中凭证的中继防护：无明文查看权限的账号只能把凭证用于归属宿主原地址
func TestTestConnStoredSecretRelayGuard(t *testing.T) {
	env := newTestEnv(t)
	baseCtx := context.Background()
	tester := &fakeTester{}
	RegisterType(TypeDef{
		Type: 9, ModelVersion: 1, Label: "tag.tc.relay", CodePrefix: "tc_",
		AttrSets: []string{AttrSetHost}, IdentityAttrs: []string{AttrHost},
		Perm:         Perm{Save: "resource:tc:save", Delete: "resource:tc:del"},
		Capabilities: Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	}, WithConnTester(func() ConnTester { return tester }))

	hostRes, err := env.app.Save(baseCtx, &dto.SaveReq{
		Type: 9, Name: "hostA", Host: "10.0.0.1", Tags: []string{"tag/"},
		AuthCerts: []*tagentity.ResourceAuthCert{{Code: "certA", Username: "u", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
	})
	if err != nil {
		t.Fatalf("save host resource: %v", err)
	}
	env.certs.certs["public"] = []*tagentity.ResourceAuthCert{{
		Code: "pub1", Username: "pubu", Ciphertext: "pubp", CiphertextType: tagentity.AuthCertCiphertextTypePassword,
		Type: tagentity.AuthCertTypePublic, ResourceCode: "-",
	}}

	userCtx := contextx.WithLoginAccount(baseCtx, &model.LoginAccount{Id: 9101, Username: "u9101"})
	adminCtx := contextx.WithLoginAccount(baseCtx, &model.LoginAccount{Id: consts.AdminId, Username: "admin"})

	// 私有凭证：原宿主地址放行，改用其它目标地址中继拒绝
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{Type: 9, Code: hostRes.Code}); err != nil {
		t.Fatalf("original host test-conn: %v", err)
	}
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{Type: 9, Code: hostRes.Code, Host: ptr("10.0.0.2")}); err == nil {
		t.Fatal("relay private cert to another host must be denied")
	}
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{Type: 9, Name: "new", Host: ptr("10.0.0.2"), AuthCertCode: "certA"}); err == nil {
		t.Fatal("new resource using private cert of another host must be denied")
	}

	// 公共凭证：只允许测试既有资源原地址（新建/改地址均拒绝）
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{
		Type: 9, Name: "newpub", Host: ptr("10.0.0.2"),
		AuthCerts: []*tagentity.ResourceAuthCert{{CiphertextType: tagentity.AuthCertCiphertextTypePublic, Ciphertext: "pub1"}},
	}); err == nil {
		t.Fatal("public cert secret must not be relayed to a new target")
	}
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{
		Type: 9, Code: hostRes.Code, Host: ptr("10.0.0.2"),
		AuthCerts: []*tagentity.ResourceAuthCert{{CiphertextType: tagentity.AuthCertCiphertextTypePublic, Ciphertext: "pub1"}},
	}); err == nil {
		t.Fatal("public cert secret must not be relayed to an overridden host")
	}
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{
		Type: 9, Code: hostRes.Code,
		AuthCerts: []*tagentity.ResourceAuthCert{{CiphertextType: tagentity.AuthCertCiphertextTypePublic, Ciphertext: "pub1"}},
	}); err != nil {
		t.Fatalf("public cert on existing original address should pass: %v", err)
	}

	// 管理员或拥有 authcert:showciphertext 的账号不做中继限制
	if _, err := env.app.TestConn(adminCtx, &dto.TestConnReq{Type: 9, Code: hostRes.Code, Host: ptr("10.0.0.2")}); err != nil {
		t.Fatalf("admin test-conn should bypass relay guard: %v", err)
	}
	prev := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(fakePermRegistry{accountId: 9101, code: "authcert:showciphertext"})
	t.Cleanup(func() { req.SetPermissionCodeRegistery(prev) })
	if _, err := env.app.TestConn(userCtx, &dto.TestConnReq{Type: 9, Code: hostRes.Code, Host: ptr("10.0.0.2")}); err != nil {
		t.Fatalf("showciphertext account should bypass relay guard: %v", err)
	}
}
