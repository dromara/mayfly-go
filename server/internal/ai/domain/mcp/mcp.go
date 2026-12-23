// Package mcp 定义 MCP 的领域端口：application 层只依赖这里的抽象接口获取工具清单，
// 具体连接握手与清单拉取由 infra/mcpclient 实现并经 IOC 注入。
package mcp

import (
	"context"
	"time"

	"mayfly-go/internal/ai/domain/entity"
)

// ToolDiscoverer MCP 工具发现端口。
type ToolDiscoverer interface {
	// DiscoverTools 连接 MCP 服务器并拉取全部工具清单（一次连接，返回前关闭）。
	DiscoverTools(ctx context.Context, url string, headers map[string]string, timeout time.Duration) ([]entity.McpToolInfo, error)
}
