// Package scaffold 为「新增资源类型」提供可检查的接入脚手架：
//
//   - 前后端模板（内嵌 templates/*.tmpl）：后端 resource_type.go、前端 resource/index.ts；
//   - 接入清单（Checklist）：把中心元数据、i18n、菜单权限、指标、测试、契约生成等
//     多点同步步骤变成逐项可勾选的清单；
//   - 命令入口 server/cmd/resourcegen 按清单生成骨架文件并输出待办。
//
// 清单中每一项都有对应的自动守卫（见 consts_test / contractgen_test / resource/init
// 的 onboarding_test 与前端 resourceTypeManifest.test），漏做一步会在测试期报红。
package scaffold

import (
	"bytes"
	"embed"
	"fmt"
	"path"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// Spec 一个待接入资源类型的声明（来自中心元数据或命令行参数）。
type Spec struct {
	// Value 资源类型数值（前后端协议，唯一）
	Value int8
	// Key 稳定字符串键（权限码/告警/AI 工具/菜单 i18n 共用）
	Key string
	// ConstName consts 包里的类型常量名（如 ResourceTypeK8s）
	ConstName string
	// EnumName 前端 ResourceTypeEnum 键名（如 K8s）
	EnumName string
	// Name 展示名（注释与默认文案用）
	Name string
	// LabelKey 类型显示名 i18n key（默认 tag.<key>）
	LabelKey string
	// Icon 图标名
	Icon string
	// IconColor 前端图标颜色 token
	IconColor string
	// TagType 标签配色（success/warning/info/danger/primary，可空）
	TagType string
	// CodePrefix 资源 code 前缀（默认 <key>_）
	CodePrefix string
	// Module 前端模块目录（views/ops/<Module>/resource/index.ts）
	Module string
	// GoModule 后端模块目录（server/internal/<GoModule>/application/resource_type.go），缺省同 Module
	GoModule string
	// Order 前端注册排序（列表/类型切换条展示顺序）
	Order float64
}

// File 生成的一份骨架文件。
type File struct {
	// RelPath 相对仓库根的路径
	RelPath string
	// Content 文件内容
	Content string
}

// Step 接入清单的一步。
type Step struct {
	Title  string
	Detail string
	// Command 可执行的校验/生成命令（可空）
	Command string
}

// Normalize 补齐缺省值并做基本校验。
func (s Spec) Normalize() (Spec, error) {
	s.Key = strings.TrimSpace(s.Key)
	if s.Value <= 0 {
		return s, fmt.Errorf("value 必须为正整数资源类型码")
	}
	if s.Key == "" {
		return s, fmt.Errorf("key 不能为空（权限码/告警/AI 工具/菜单 i18n 均按它索引）")
	}
	if !isLowerIdent(s.Key) {
		return s, fmt.Errorf("key %q 必须为小写字母/数字（^[a-z][a-z0-9]*$）", s.Key)
	}
	if s.ConstName == "" {
		s.ConstName = "ResourceType" + upperFirst(s.Key)
	}
	if s.EnumName == "" {
		s.EnumName = upperFirst(s.Key)
	}
	if s.Name == "" {
		s.Name = s.Key
	}
	if s.LabelKey == "" {
		s.LabelKey = "tag." + s.Key
	}
	if s.Icon == "" {
		s.Icon = "icon " + s.Key + "/" + s.Key
	}
	if s.IconColor == "" {
		s.IconColor = "var(--el-color-primary)"
	}
	if s.CodePrefix == "" {
		s.CodePrefix = s.Key + "_"
	}
	if s.Module == "" {
		s.Module = s.Key
	}
	if s.GoModule == "" {
		s.GoModule = s.Module
	}
	if s.Order == 0 {
		s.Order = 10
	}
	return s, nil
}

// PackageName 后端 Go 包名：取后端模块目录末段并去掉非法字符。
func (s Spec) PackageName() string {
	base := path.Base(strings.TrimSuffix(s.GoModule, "/"))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "application"
	}
	return b.String()
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func isLowerIdent(s string) bool {
	for i, r := range s {
		if r >= 'a' && r <= 'z' {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// Render 渲染前后端骨架文件。
func Render(spec Spec) ([]File, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return nil, err
	}
	backend, err := renderTemplate("templates/resource_type.go.tmpl", spec)
	if err != nil {
		return nil, err
	}
	frontend, err := renderTemplate("templates/resource_index.ts.tmpl", spec)
	if err != nil {
		return nil, err
	}
	return []File{
		{
			RelPath: path.Join("server", "internal", spec.GoModule, "application", "resource_type.go"),
			Content: backend,
		},
		{
			RelPath: path.Join("frontend", "src", "views", "ops", spec.Module, "resource", "index.ts"),
			Content: frontend,
		},
	}, nil
}

func renderTemplate(name string, spec Spec) (string, error) {
	raw, err := templateFS.ReadFile(name)
	if err != nil {
		return "", err
	}
	tpl, err := template.New(path.Base(name)).Parse(string(raw))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, spec); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// ManifestSnippet 返回应登记到中心元数据表的 Go 片段（人工粘贴到 consts manifest）。
func ManifestSnippet(spec Spec) string {
	spec, err := spec.Normalize()
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`	{
		Value: %s, Key: %q, EnumName: %q,
		LabelKey: %q, Icon: %q, IconColor: %q, TagType: %q,
		Category: "ops", CodePrefix: %q, PermSave: %q, PermDelete: %q,
		Module: %q, Subject: true,
	},`, spec.ConstName, spec.Key, spec.EnumName, spec.LabelKey, spec.Icon, spec.IconColor, spec.TagType,
		spec.CodePrefix, "resource:"+spec.Key+":save", "resource:"+spec.Key+":del", spec.Module)
}

// I18nSnippet 返回前端需要补充的 i18n 片段（zh-cn / en 各自翻译）。
func I18nSnippet(spec Spec) string {
	spec, err := spec.Normalize()
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`// frontend/src/i18n/{zh-cn,en}/tag.ts
%s: '<显示名>',
// frontend/src/i18n/{zh-cn,en}/menu.ts（menu.resource.%s.save / menu.resource.%s.del）
resource: {
    %s: { save: '<显示名>-保存', del: '<显示名>-删除' },
}`, spec.LabelKey, spec.Key, spec.Key, spec.Key)
}

// Checklist 返回「新增资源类型」接入清单（顺序即建议操作顺序）。
func Checklist(spec Spec) []Step {
	spec, err := spec.Normalize()
	if err != nil {
		return nil
	}
	key := spec.Key
	return []Step{
		{
			Title:  "1. 登记中心元数据",
			Detail: fmt.Sprintf("在 server/internal/pkg/consts/consts.go 声明常量 %s，并在 resource_type_manifest.go 登记一行（值唯一、key=%s、权限码/前缀/前端模块目录）；KnownResourceTypes、resourceTypeKeys、权限种子均由 manifest 派生", spec.ConstName, key),
		},
		{
			Title:   "2. 后端类型声明",
			Detail:  fmt.Sprintf("新建 server/internal/%s/application/resource_type.go（已由脚手架生成）：只声明 ModelVersion 与类型专属 Attrs/Capabilities/能力接口选项，静态元数据由 manifest 补齐；指标接入用 WithMetricProvider", spec.GoModule),
			Command: "cd server && go test ./internal/resource/init/",
		},
		{
			Title:  "3. 前端模块入口",
			Detail: fmt.Sprintf("新建 frontend/src/views/ops/%s/resource/index.ts（已由脚手架生成）：声明 resourceType=%s、rowActions/liveColumns/toolbarActions；工作区动作标 scope: 'workspace' 并提供 needs/locateCode", spec.Module, spec.EnumName),
		},
		{
			Title:  "4. i18n 文案",
			Detail: fmt.Sprintf("zh-cn/en 的 tag.ts 补 %s，menu.ts 补 menu.resource.%s.save 与 menu.resource.%s.del（守卫 resourceTypeManifest.test 会校验中英成对）", spec.LabelKey, key, key),
		},
		{
			Title:   "5. 菜单与权限种子",
			Detail:  fmt.Sprintf("新版本迁移中调用 migrationx.EnsureResourceTypePermissions(tx, %q) 幂等补齐 resource:%s:save/del 按钮；如需新菜单/路由，在迁移中登记 ui_path 与 component", key, key),
			Command: "cd server && go test ./migration/...",
		},
		{
			Title:   "6. 重新生成契约与前端清单",
			Detail:  "生成 api-types.ts / resource-openapi.json / frontend/src/common/resourceTypes.generated.ts（前端 ResourceTypeEnum 与按需加载映射都读它）",
			Command: "cd server && go run ./cmd/contractgen",
		},
		{
			Title:   "7. 补齐测试并跑守卫",
			Detail:  "后端补类型专属单测（能力/校验/权限码断言），前端补模块声明测试；manifest/onboarding/noTypeBranch/workspaceContract 等守卫自动覆盖新类型",
			Command: "cd server && go test ./internal/resource/... ./internal/pkg/consts/... ./migration/... && cd ../frontend && pnpm vitest run",
		},
	}
}
