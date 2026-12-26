// Package resourcetoolext 资源清单工具扩展
//
// 实现 ToolContributor 通道：贡献资源清单查询工具（ListResources），
// 数据源为 ai/application/resource 统一资源查询服务。业务插件注册同名
// 工具即可覆盖（后注册胜出），或经配置按 Id（resource_tools）裁剪。
package resourcetoolext

import (
	"context"

	"mayfly-go/internal/ai/agent/contributor"
	resourcetool "mayfly-go/internal/ai/tools/resourcetool"

	"github.com/cloudwego/eino/components/tool"
)

// Install 注册资源清单工具扩展到 Builder
func Install(b *contributor.Builder) {
	b.RegisterTool(contributor.NewStaticToolContributor("resource_tools", func(context.Context, *contributor.ToolContributionContext) ([]tool.BaseTool, error) {
		t, err := resourcetool.GetResourceList()
		if err != nil {
			return nil, err
		}
		return []tool.BaseTool{t}, nil
	}))
}
