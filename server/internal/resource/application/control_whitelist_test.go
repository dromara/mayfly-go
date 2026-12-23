package application

import (
	"fmt"
	"strings"

	"mayfly-go/internal/resource/domain/entity"
	"testing"
)

// 特殊控件白名单契约（平台级共享控件 sharedControls）：
//
// 后端下发的控件名只认 sharedControls 里的三个（password / tlsMaterial / machineSelector）。
// 属性声明的 Control 不在白名单内就在注册期 panic——避免后端下了个前端没实现的控件名、
// 只在界面上才暴露（前端也有同名白名单 simpleControlRegistry，新增控件两边各加一行）。
func TestSharedControlWhitelist(t *testing.T) {
	resetRegistryForTest()
	defer resetRegistryForTest()

	// 断言必须带上原因：只判「有没有 panic」会让别的前置校验冒充控件拦截，用例假绿
	expectPanic := func(name, wantSubstr string, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("%s: expected panic containing %q, got none", name, wantSubstr)
			}
			msg := fmt.Sprint(r)
			if !strings.Contains(msg, wantSubstr) {
				t.Fatalf("%s: panic = %q, want substring %q", name, msg, wantSubstr)
			}
		}()
		fn()
	}

	// 白名单外的控件名：顶层属性注册期 panic
	expectPanic("unknown control at top level", "control \"kubeconfig\" is not a platform shared control", func() {
		RegisterType(TypeDef{
			Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "ctl_",
			IdentityAttrs: []string{"kubeconfig"},
			Attrs:         []AttrDef{{Key: "kubeconfig", Label: "k8s.kubeconfig", DataType: entity.AttrTypeText, Control: "kubeconfig"}},
			Perm:          Perm{Save: "a", Delete: "b"},
		})
	})

	// 白名单外的控件名：嵌套对象子属性同样在注册期拦下
	expectPanic("unknown control in nested field", "control \"kubeconfig\" is not a platform shared control", func() {
		RegisterType(TypeDef{
			Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "ctl_",
			IdentityAttrs: []string{"host"},
			Attrs: []AttrDef{
				{Key: "host", Label: "resource.host", DataType: entity.AttrTypeString, Searchable: true},
				{
					Key: "auth", Label: "auth", DataType: entity.AttrTypeObject,
					Fields: []AttrDef{{Key: "token", Label: "token", DataType: entity.AttrTypeString, Control: "kubeconfig"}},
				},
			},
			Perm: Perm{Save: "a", Delete: "b"},
		})
	})

	// 白名单内可用：顶层与嵌套子属性都能引用，敏感属性必须显式下发 secret 标志
	RegisterType(TypeDef{
		Type: 7, ModelVersion: 1, Label: "x", CodePrefix: "ctl_",
		IdentityAttrs: []string{"tls"},
		Attrs: []AttrDef{
			{Key: "proxyPassword", Label: "proxy.password", DataType: entity.AttrTypeSecret, Control: "password"},
			// 敏感属性配共享控件：schema 必须显式下发 secret 标志，
			// 否则前端按 type/control 启发式判定会把密文当普通字段写进 extra
			{Key: "token", Label: "k8s.token", DataType: entity.AttrTypeSecret, Control: "password"},
			{Key: "tls", Label: "tls", DataType: entity.AttrTypeString, Control: "tlsMaterial"},
			{
				Key: "auth", Label: "k8s.auth", DataType: entity.AttrTypeObject, Control: "tlsMaterial",
				Fields: []AttrDef{{Key: "token", Label: "k8s.token", DataType: entity.AttrTypeString, Control: "password"}},
			},
		},
		Perm: Perm{Save: "a", Delete: "b"},
	})

	rt, err := getRuntime(7)
	if err != nil {
		t.Fatalf("getRuntime: %v", err)
	}
	schema := BuildFormSchema(rt, nil)
	byProp := map[string]SchemaField{}
	for _, f := range schema.Fields {
		byProp[f.Prop] = f
	}
	for _, c := range []struct {
		prop    string
		control string
		secret  bool
	}{
		{"proxyPassword", "password", true},
		{"token", "password", true},
		{"tls", "tlsMaterial", false},
		{"auth", "tlsMaterial", false},
	} {
		f, ok := byProp[c.prop]
		if !ok {
			t.Fatalf("属性 %s 未出现在表单 schema 中", c.prop)
		}
		if f.Control != c.control {
			t.Fatalf("%s control = %q, want %q", c.prop, f.Control, c.control)
		}
		if f.Secret != c.secret {
			t.Fatalf("%s secret = %v, want %v", c.prop, f.Secret, c.secret)
		}
	}
}
