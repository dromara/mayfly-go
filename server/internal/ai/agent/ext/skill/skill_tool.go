package skillext

import (
	"context"

	"mayfly-go/internal/ai/agent/contributor"
	"mayfly-go/internal/ai/tools"

	"github.com/cloudwego/eino/components/tool"
)

// InstallTools 注册技能读取工具扩展（skill_read，渐进式披露 L3 内容层）到 Builder。
// 业务插件注册同名工具即可覆盖（后注册胜出），或经配置按 Id（skill_tools）裁剪。
func InstallTools(b *contributor.Builder) {
	b.RegisterTool(contributor.NewStaticToolContributor("skill_tools", func(context.Context, *contributor.ToolContributionContext) ([]tool.BaseTool, error) {
		t, err := tools.GetSkillRead()
		if err != nil {
			return nil, err
		}
		return []tool.BaseTool{t}, nil
	}))
}
