package scaffold

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestRenderProducesValidSkeletons(t *testing.T) {
	spec := Spec{Value: 10, Key: "k8s", Name: "Kubernetes", Module: "k8s"}
	files, err := Render(spec)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("应生成前后端两份骨架，实际 %d", len(files))
	}
	byPath := map[string]string{}
	for _, f := range files {
		byPath[f.RelPath] = f.Content
	}
	backend := byPath["server/internal/k8s/application/resource_type.go"]
	if backend == "" {
		t.Fatalf("缺少后端骨架: %v", files)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "resource_type.go", backend, parser.AllErrors); err != nil {
		t.Fatalf("后端模板不是合法 Go 代码: %v\n%s", err, backend)
	}
	for _, want := range []string{"consts.ResourceTypeK8s", "resourceapp.RegisterType", "ModelVersion: 1"} {
		if !strings.Contains(backend, want) {
			t.Errorf("后端骨架缺少 %q", want)
		}
	}
	frontend := byPath["frontend/src/views/ops/k8s/resource/index.ts"]
	for _, want := range []string{"defineResourceConfig", "resourceType: ResourceTypeEnum.K8s.value", "rowActions", "liveColumns", "toolbarActions"} {
		if !strings.Contains(frontend, want) {
			t.Errorf("前端骨架缺少 %q", want)
		}
	}
	// 静态元数据（label/icon/prefix/perm）不再出现在后端骨架里：由 manifest 单一真源派生
	for _, forbidden := range []string{"Label:", "Icon:", "CodePrefix:", "Perm:"} {
		if strings.Contains(backend, forbidden) {
			t.Errorf("后端骨架不应重复声明 %q（应由中心元数据 manifest 派生）", forbidden)
		}
	}
}

func TestRenderRejectsInvalidSpec(t *testing.T) {
	if _, err := Render(Spec{Value: 10, Key: ""}); err == nil {
		t.Fatal("缺少 key 应报错")
	}
	if _, err := Render(Spec{Value: 0, Key: "k8s"}); err == nil {
		t.Fatal("缺少 value 应报错")
	}
	if _, err := Render(Spec{Value: 10, Key: "K8s"}); err == nil {
		t.Fatal("非法 key 应报错")
	}
}

func TestChecklistCoversAllOnboardingSteps(t *testing.T) {
	steps := Checklist(Spec{Value: 10, Key: "k8s", Name: "Kubernetes"})
	if len(steps) < 6 {
		t.Fatalf("接入清单步骤过少: %d", len(steps))
	}
	var all strings.Builder
	for _, step := range steps {
		all.WriteString(step.Title)
		all.WriteString(step.Detail)
		all.WriteString(step.Command)
	}
	text := all.String()
	// 清单必须覆盖：类型常量、i18n、菜单权限、指标、测试、契约生成
	for _, keyword := range []string{"中心元数据", "resource_type.go", "resource/index.ts", "i18n", "EnsureResourceTypePermissions", "contractgen", "WithMetricProvider", "go test", "vitest"} {
		if !strings.Contains(text, keyword) {
			t.Errorf("接入清单缺少关键步骤/关键词 %q", keyword)
		}
	}
	snippet := ManifestSnippet(Spec{Value: 10, Key: "k8s"})
	for _, want := range []string{"ResourceTypeK8s", `Key: "k8s"`, `PermSave: "resource:k8s:save"`, `Module: "k8s"`} {
		if !strings.Contains(snippet, want) {
			t.Errorf("manifest 片段缺少 %q:\n%s", want, snippet)
		}
	}
	i18n := I18nSnippet(Spec{Value: 10, Key: "k8s"})
	for _, want := range []string{"tag.k8s", "menu.resource", "k8s: { save:"} {
		if !strings.Contains(i18n, want) {
			t.Errorf("i18n 片段缺少 %q:\n%s", want, i18n)
		}
	}
}
