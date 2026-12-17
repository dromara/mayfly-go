package application

import (
	"testing"

	tagapp "mayfly-go/internal/tag/application"
)

// 编译期契约：标签树的判定接口必须满足 access 的 ScopeChecker。
//
// 装配期才发现方法集不匹配，表现为服务起不来（或注入为空导致全站拒绝），代价远大于
// 编译期报错；这里用接口赋值把契约钉在编译期，标签树侧删改判定方法会直接构建失败。
var _ ScopeChecker = tagapp.TagTreeChecker(nil)

func TestScopeCheckerContractWithTagTree(t *testing.T) {
	// 运行时再确认一次：接口本身可赋值（防止将来有人把断言改成 var _ = 之类的空断言）
	var checker tagapp.TagTreeChecker
	var scopeChecker ScopeChecker = checker
	if scopeChecker != nil {
		t.Fatal("nil 判定接口应保持 nil，避免空实现被误认为可用")
	}
}
