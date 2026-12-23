// resourcegen 为「新增资源类型」生成前后端骨架并打印接入清单。
//
// 用法（在 server 目录下）：
//
//	go run ./cmd/resourcegen -value 10 -key k8s -name Kubernetes -module k8s
//	go run ./cmd/resourcegen -value 10 -key k8s -name Kubernetes -module k8s -write
//
// 默认只打印清单与待生成路径；-write 时仅在文件不存在时写入，不覆盖已有实现。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"mayfly-go/internal/resource/scaffold"
)

func main() {
	var spec scaffold.Spec
	value := flag.Int("value", 0, "资源类型数值（必填，唯一）")
	flag.StringVar(&spec.Key, "key", "", "稳定字符串键（必填，如 k8s）")
	flag.StringVar(&spec.ConstName, "const", "", "consts 常量名（默认 ResourceType<Key>）")
	flag.StringVar(&spec.EnumName, "enum", "", "前端 ResourceTypeEnum 键名（默认 <Key>）")
	flag.StringVar(&spec.Name, "name", "", "展示名（注释用）")
	flag.StringVar(&spec.LabelKey, "label", "", "显示名 i18n key（默认 tag.<key>）")
	flag.StringVar(&spec.Icon, "icon", "", "图标名（默认 icon <key>/<key>）")
	flag.StringVar(&spec.IconColor, "icon-color", "", "图标颜色（默认 var(--el-color-primary)）")
	flag.StringVar(&spec.TagType, "tag-type", "", "标签配色 success/warning/info/danger/primary")
	flag.StringVar(&spec.CodePrefix, "prefix", "", "资源 code 前缀（默认 <key>_）")
	flag.StringVar(&spec.Module, "module", "", "前端模块目录（默认 <key>）")
	flag.StringVar(&spec.GoModule, "go-module", "", "后端模块目录（默认同 module）")
	flag.Float64Var(&spec.Order, "order", 10, "前端注册排序")
	write := flag.Bool("write", false, "写入骨架文件（不覆盖已有文件）")
	flag.Parse()

	spec.Value = int8(*value)
	spec, err := spec.Normalize()
	if err != nil {
		fmt.Fprintln(os.Stderr, "参数错误:", err)
		os.Exit(1)
	}
	files, err := scaffold.Render(spec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "渲染模板失败:", err)
		os.Exit(1)
	}
	// 默认以当前目录为 server/，仓库根为其上一级
	root, err := filepath.Abs("..")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Println("== 中心元数据片段（粘贴到 server/internal/pkg/consts/resource_type_manifest.go）==")
	fmt.Println(scaffold.ManifestSnippet(spec))
	fmt.Println("== i18n 片段 ==")
	fmt.Println(scaffold.I18nSnippet(spec))
	fmt.Println("== 接入清单 ==")
	for _, step := range scaffold.Checklist(spec) {
		fmt.Printf("%s\n    %s\n", step.Title, step.Detail)
		if step.Command != "" {
			fmt.Printf("    命令: %s\n", step.Command)
		}
	}
	fmt.Println("== 骨架文件 ==")
	for _, f := range files {
		full := filepath.Join(root, f.RelPath)
		if *write {
			if _, statErr := os.Stat(full); statErr == nil {
				fmt.Println("skip (已存在):", full)
				continue
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("wrote", full)
		} else {
			fmt.Println("would write", full)
		}
	}
}
