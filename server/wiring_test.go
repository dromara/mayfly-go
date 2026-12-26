package main

import (
	"mayfly-go/pkg/starter"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAllModulesIocWiring 全模块装配门禁：main.go 引入的全部模块 init 注册后，
// 所有跨模块端口（如 access.RoleResolver、resourceAuthCertApp）都必须能完成注入。
// 单测里用替身只测了局部装配，方法签名漂移或端口漏注册会在这里直接暴露。
func TestAllModulesIocWiring(t *testing.T) {
	require.NoError(t, starter.InitIoc())
}
