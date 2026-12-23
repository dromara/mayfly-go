package application

import (
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	"testing"
)

// TestMachineSshPresetOptions 机器 SSH 算法属性必须带候选项（可发现、免手拼），且标签为原文
// 不做 i18n 翻译；录屏开关半宽占位（窄字段不整行空转）
func TestMachineSshPresetOptions(t *testing.T) {
	def, err := resourceapp.GetTypeDef(consts.ResourceTypeMachine)
	if err != nil {
		t.Fatalf("get machine typedef: %v", err)
	}
	byKey := map[string]resourceapp.AttrDef{}
	for _, a := range def.Attrs {
		byKey[a.Key] = a
	}
	for _, key := range []string{"ciphers", "keyExchanges"} {
		a, ok := byKey[key]
		if !ok {
			t.Fatalf("attr %s not registered", key)
		}
		if len(a.Options) == 0 {
			t.Fatalf("attr %s must carry preset options", key)
		}
		for _, o := range a.Options {
			if !o.Raw {
				t.Fatalf("attr %s option %v label must be raw (algorithm name is not an i18n key)", key, o.Value)
			}
			if o.Label != o.Value {
				t.Fatalf("attr %s option label must equal algorithm name: %v vs %v", key, o.Label, o.Value)
			}
		}
	}
	if rec, ok := byKey["enableRecorder"]; !ok || rec.Span != 12 {
		t.Fatalf("enableRecorder span = %v, want 12", ok)
	}
}
