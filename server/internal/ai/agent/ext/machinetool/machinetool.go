// Package machinetoolext 机器工具扩展
//
// 实现 ToolContributor 通道：贡献机器命令执行工具（MachineCommandExec）。
// 业务插件注册同名工具即可覆盖（后注册胜出），或经配置按 Id（machine_tools）裁剪。
package machinetoolext

import (
	"context"

	"mayfly-go/internal/ai/agent/contributor"
	machinetool "mayfly-go/internal/ai/tools/machinetool"

	"github.com/cloudwego/eino/components/tool"
)

// Install 注册机器工具扩展到 Builder
func Install(b *contributor.Builder) {
	b.RegisterTool(contributor.NewStaticToolContributor("machine_tools", func(context.Context, *contributor.ToolContributionContext) ([]tool.BaseTool, error) {
		return machinetool.Tools()
	}))
}
