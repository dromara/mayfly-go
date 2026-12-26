package init

import (
	"testing"

	_ "mayfly-go/internal/db/application"
	_ "mayfly-go/internal/docker/application"
	_ "mayfly-go/internal/es/application"
	_ "mayfly-go/internal/machine/application"
	_ "mayfly-go/internal/milvus/application"
	_ "mayfly-go/internal/mongo/application"
	_ "mayfly-go/internal/mq/kafka/application"
	"mayfly-go/internal/pkg/consts"
	_ "mayfly-go/internal/redis/application"
	resourceapp "mayfly-go/internal/resource/application"
)

// 资源类型接入清单（onboarding）守卫：
// 真实模块的 TypeDef 必须与 consts 中心元数据一致（显示名/图标/分类/前缀/权限码），
// 且所有可统一管理的资源主体都已注册；新增类型漏登记 manifest 或字段写漂移会在这里失败。
func TestRegisteredTypesMatchManifest(t *testing.T) {
	if err := resourceapp.ValidateStartup(); err != nil {
		t.Fatalf("启动自检失败（资源类型未全部注册或注册声明不合规）: %v", err)
	}
	registered := map[int8]bool{}
	for _, typ := range resourceapp.RegisteredTypes() {
		registered[typ] = true
		meta, ok := consts.ResourceTypeMetaOf(typ)
		if !ok || !meta.Subject {
			t.Errorf("已注册资源类型 %d 未在 consts 中心元数据登记为主体", typ)
		}
	}
	for _, meta := range consts.ResourceTypeMetas() {
		if !meta.Subject {
			continue
		}
		if !registered[meta.Value] {
			t.Errorf("中心元数据声明的资源主体 %d(%s) 未注册 TypeDef", meta.Value, meta.Key)
			continue
		}
		def, err := resourceapp.GetTypeDef(meta.Value)
		if err != nil {
			t.Errorf("GetTypeDef(%d): %v", meta.Value, err)
			continue
		}
		if def.Label != meta.LabelKey {
			t.Errorf("类型 %d Label = %q, manifest = %q", meta.Value, def.Label, meta.LabelKey)
		}
		if def.Icon != meta.Icon {
			t.Errorf("类型 %d Icon = %q, manifest = %q", meta.Value, def.Icon, meta.Icon)
		}
		if def.Category != meta.Category {
			t.Errorf("类型 %d Category = %q, manifest = %q", meta.Value, def.Category, meta.Category)
		}
		if def.CodePrefix != meta.CodePrefix {
			t.Errorf("类型 %d CodePrefix = %q, manifest = %q", meta.Value, def.CodePrefix, meta.CodePrefix)
		}
		if def.Perm.Save != meta.PermSave || def.Perm.Delete != meta.PermDelete {
			t.Errorf("类型 %d Perm = %+v, manifest = %s/%s", meta.Value, def.Perm, meta.PermSave, meta.PermDelete)
		}
	}
}

// 启动可观测性：类型装配摘要覆盖全部已注册类型、按类型值升序，且能反映实际挂载的能力钩子
// （各模块 init 隐式注册 + With* 选项，日志一眼说清谁挂了什么）；启动时 LogRegistrySummary 就打这份清单。
func TestRegistrySummaryReflectsHooks(t *testing.T) {
	summary := resourceapp.RegistrySummary()
	types := resourceapp.RegisteredTypes()
	if len(summary) != len(types) {
		t.Fatalf("摘要条数 %d 与已注册类型数 %d 不一致", len(summary), len(types))
	}
	hasConnTester := false
	hasDbTagNodes := false
	for i, s := range summary {
		if s.Type != types[i] {
			t.Errorf("摘要未按类型值升序: 第 %d 条 type=%d, want %d", i, s.Type, types[i])
		}
		if s.Label == "" {
			t.Errorf("类型 %d 摘要缺 Label", s.Type)
		}
		for _, h := range s.Hooks {
			if h == "connTester" {
				hasConnTester = true
			}
			if s.Type == consts.ResourceTypeDbInstance && h == "tagNodes(db.dbs@10)" {
				hasDbTagNodes = true
			}
		}
	}
	if !hasConnTester {
		t.Fatal("摘要未反映任何 connTester 钩子（钩子采集失效）")
	}
	if !hasDbTagNodes {
		t.Fatal("摘要未反映 db 的 tagNodes(db.dbs@10)（provider 摘要失效）")
	}
}
