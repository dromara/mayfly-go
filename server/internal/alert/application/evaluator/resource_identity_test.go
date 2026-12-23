package evaluator

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var (
	blockPattern = regexp.MustCompile(`(?s)/\*.*?\*/`)
	linePattern  = regexp.MustCompile(`(?m)//[^\n]*`)
)

// 资源存在性与展示名的取数口径守卫。
//
// 停用资源仍是一个合法规则目标（告警范围展开不按状态筛），历史事件也必须能还原资源名，
// 因此两者一律走只判「是否已删除」的存活读取。改用快照入口会把停用资源判成不存在：
// 规则改不动（报「范围值非法」）、事件丢名，两处都是静默降级，运行期看不出来。
func TestEvaluatorResourceIdentityUsesLiveLookup(t *testing.T) {
	readCode := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		// 剥注释：解释「为什么不能用快照入口」的注释里会原样引用被禁写法
		body := blockPattern.ReplaceAllString(string(data), "")
		return linePattern.ReplaceAllString(body, "")
	}

	// 判定入口单源：三个文件都不得直连快照读取
	for _, name := range []string{"machine.go", "db.go", "evaluate_common.go"} {
		if strings.Contains(readCode(name), "GetSnapshotByCode") {
			t.Errorf("%s must not resolve resource existence/name via the snapshot gate", name)
		}
	}

	// 两个评估器各自的存在性与名称入口都必须走同一实现（各 2 处调用）
	for _, name := range []string{"machine.go", "db.go"} {
		if got := strings.Count(readCode(name), "lookupResourceName("); got != 2 {
			t.Errorf("%s lookupResourceName call sites = %d, want 2 (ResourceExists + ResourceName)", name, got)
		}
	}

	// 共用实现必须真的读存活资源名（而不是又落回另一个带停用闸门的面）
	if !strings.Contains(readCode("evaluate_common.go"), "resourceapp.LookupNames(") {
		t.Error("lookupResourceName must resolve names via resourceapp.LookupNames")
	}
}
