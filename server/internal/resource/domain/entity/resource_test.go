package entity

import (
	"encoding/json"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm/schema"
)

// ResourcePublic 是公开列投影的唯一声明处：它必须恰好覆盖 Resource 除密文列 secret_attrs
// 之外的全部列。新增字段若只加在 Resource 上（忘记放进 ResourcePublic），列表/详情投影查询
// 会静默漏列；本测试把这条约束固化下来。
func TestResourcePublicCoversAllNonSecretColumns(t *testing.T) {
	var cache sync.Map
	full, err := schema.Parse(&Resource{}, &cache, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse Resource: %v", err)
	}
	pub, err := schema.Parse(&ResourcePublic{}, &cache, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse ResourcePublic: %v", err)
	}
	pubCols := map[string]bool{}
	for _, name := range pub.DBNames {
		pubCols[name] = true
	}
	if pubCols["secret_attrs"] {
		t.Fatal("ResourcePublic must not contain secret_attrs")
	}
	want := map[string]bool{}
	for _, name := range full.DBNames {
		if name != "secret_attrs" {
			want[name] = true
		}
	}
	for name := range want {
		if !pubCols[name] {
			t.Fatalf("column %q missing from ResourcePublic", name)
		}
	}
	for name := range pubCols {
		if !want[name] {
			t.Fatalf("column %q in ResourcePublic is not a Resource column", name)
		}
	}
}

// 持久化实体直接序列化不得泄漏内部列：
// identity_key、alive_token、密文列与逻辑删除列一律 json:"-"。
// 内部代理主键 id 允许序列化（对外接口走 VO，不会把实体直接回给前端）。
func TestResourceJSONHidesInternalColumns(t *testing.T) {
	now := time.Now()
	r := &Resource{
		Type: 1, Code: "mc-1", Name: "m1", Variant: "ssh", Host: "10.0.0.1", Port: 22,
		Status: StatusEnable, IdentityKey: "ik", AliveToken: 99, Remark: "r",
		ExtraData:   model.ExtraData{Extra: collx.M{"enableRecorder": true, ExtraCustomKey: map[string]any{"env": "prod"}}},
		SecretAttrs: `{"proxyPassword":"cipher"}`,
		SecretKeys:  `["proxyPassword"]`,
	}
	r.Id = 7
	r.IsDeleted = 0
	r.CreateTime = &now
	r.Creator = "admin"
	r.UpdateTime = &now
	r.Modifier = "admin"

	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, forbidden := range []string{"identityKey", "identity_key", "aliveToken", "alive_token", "secretAttrs", "secret_attrs", "secretKeys", "secret_keys", "isDeleted", "is_deleted", "deleteTime", "delete_time", "rev"} {
		if _, ok := m[forbidden]; ok {
			t.Fatalf("internal column %q must not be serialized: %s", forbidden, string(b))
		}
	}
	if m["id"] != float64(7) {
		t.Fatalf("内部代理主键 id 允许序列化: %s", string(b))
	}
	if m["code"] != "mc-1" || m["name"] != "m1" {
		t.Fatalf("business fields must be serialized: %s", string(b))
	}
	// 扩展属性复用基座 model.ExtraData，JSON 键保持 extra
	extra, ok := m["extra"].(map[string]any)
	if !ok || extra["enableRecorder"] != true {
		t.Fatalf("extra must be serialized as top-level object: %s", string(b))
	}
}

func TestExtraDataReuseScanValueAndCustom(t *testing.T) {
	// 扩展属性列直接复用基座 model.ExtraData（Extra 为 collx.M），
	// 这里验证驱动以 []byte 与 string 两种形态返回时都能正确还原，且 CustomExtra 读取 custom 命名空间。
	var e model.ExtraData
	if err := e.Extra.Scan([]byte(`{"a":1,"custom":{"env":"prod"}}`)); err != nil {
		t.Fatalf("scan bytes: %v", err)
	}
	if e.Extra["a"] != float64(1) {
		t.Fatalf("scan value = %v", e.Extra["a"])
	}
	if c := CustomExtra(e.Extra); c == nil || c["env"] != "prod" {
		t.Fatalf("custom = %+v", c)
	}
	v, err := e.Extra.Value()
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if b, ok := v.([]byte); !ok || len(b) == 0 {
		t.Fatalf("value = %#v", v)
	}

	var fromStr model.ExtraData
	if err := fromStr.Extra.Scan(`{"custom":{"env":"dev"}}`); err != nil {
		t.Fatalf("scan string: %v", err)
	}
	if c := CustomExtra(fromStr.Extra); c == nil || c["env"] != "dev" {
		t.Fatalf("scan string custom = %+v", c)
	}

	// Clone 深拷贝：修改副本不影响原值
	clone := e.Clone()
	clone.Extra[ExtraCustomKey].(map[string]any)["env"] = "changed"
	if CustomExtra(e.Extra)["env"] != "prod" {
		t.Fatal("Clone must deep copy nested values")
	}

	// nil / 空值安全
	var nilMap collx.M
	if err := nilMap.Scan(nil); err != nil {
		t.Fatalf("scan nil: %v", err)
	}
	if CustomExtra(nilMap) != nil {
		t.Fatal("nil map custom must be nil")
	}
	if v, err := nilMap.Value(); err != nil || v != nil {
		t.Fatalf("nil value = %#v, err = %v", v, err)
	}
	if got := nilMap.Clone(); got == nil || len(got) != 0 {
		t.Fatalf("nil clone must be empty non-nil map, got %#v", got)
	}
}
