package application

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 能力钩子不得只声明不消费。
//
// registry.go 里的每个 `With*` 选项函数都在向业务模块开放一种能力接缝；如果某个钩子
// 在生产代码里零调用，它就是「预埋但没人用」的扩展面——读代码的人分不清哪个是常态、
// 哪个是废弃路径，且极易腐成死代码。
//
// 判据：除 registry.go 自身与测试文件外，`server/internal` 下至少有一处 `WithXxx(` 调用；
// 确实需要先预留的，必须在 hookAllowlist 写清理由（而不是静默放行）。
var hookAllowlist = map[string]string{
	"ChangeListener": "由 WithPoolEvictListener 在资源核心内组合消费，业务模块不直接声明原始监听器",
}

var withHookPattern = regexp.MustCompile(`(?m)^func With([A-Za-z0-9]+)\(`)

func TestWithOptionHooksHaveConsumers(t *testing.T) {
	// 本测试文件的包目录即 server/internal/resource/application
	appDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	internalDir := filepath.Clean(filepath.Join(appDir, "..", ".."))
	registryPath := filepath.Join(appDir, "registry.go")

	regSrc, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read registry.go: %v", err)
	}
	hooks := map[string]bool{}
	for _, m := range withHookPattern.FindAllStringSubmatch(string(regSrc), -1) {
		hooks[m[1]] = true
	}
	// 防空转：钩子清单数量明显少于当前规模时说明正则已漂移
	if len(hooks) < 8 {
		t.Fatalf("只解析出 %d 个 With* 钩子，判据可能已失效", len(hooks))
	}

	// 收集生产代码（排除测试与 registry.go 自身）
	usage := map[string]int{}
	err = filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.Clean(path) == filepath.Clean(registryPath) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(src)
		for name := range hooks {
			if strings.Contains(text, "With"+name+"(") {
				usage[name]++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal: %v", err)
	}

	for name := range hooks {
		if usage[name] > 0 {
			continue
		}
		if reason, ok := hookAllowlist[name]; ok && strings.TrimSpace(reason) != "" {
			continue
		}
		t.Errorf("钩子 With%s 在生产代码中零调用：要么在模块里用起来，要么删掉；确需预留请写入 hookAllowlist 并说明理由", name)
	}
}
