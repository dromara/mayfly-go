// contractgen 把资源 API 契约（OpenAPI + 前端 TS 类型）从后端 DTO 重新生成到仓库。
//
// 用法（在 server 目录下）：go run ./cmd/contractgen
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"mayfly-go/internal/resource/contractgen"
)

func main() {
	ts, openapi := contractgen.Generate()
	resourceTypesTS := contractgen.GenerateResourceTypesTS()

	// 默认以当前目录为 server/，仓库根为其上一级
	root, err := filepath.Abs("..")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	tsPath := filepath.Join(root, "frontend", "src", "views", "ops", "resource", "generated", "api-types.ts")
	apiPath := filepath.Join(root, "docs", "api", "resource-openapi.json")
	resourceTypesPath := filepath.Join(root, "frontend", "src", "common", "resourceTypes.generated.ts")

	for _, item := range []struct {
		path string
		data []byte
	}{
		{tsPath, []byte(ts)},
		{apiPath, openapi},
		{resourceTypesPath, []byte(resourceTypesTS)},
	} {
		if err := os.MkdirAll(filepath.Dir(item.path), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(item.path, item.data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", item.path)
	}
}
