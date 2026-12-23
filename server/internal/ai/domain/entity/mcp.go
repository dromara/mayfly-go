package entity

import "encoding/json"

// McpToolInfo MCP 工具元信息（工具发现回显与运行期适配共用）。
type McpToolInfo struct {
	// Name 工具名
	Name string `json:"name"`
	// Description 工具描述
	Description string `json:"description"`
	// InputSchema 参数 JSON Schema
	InputSchema json.RawMessage `json:"inputSchema"`
	// ReadOnly 服务器自报该工具为只读（MCP annotations.readOnlyHint=true）。
	// 它是「外部工具能否进入只读诊断档」的唯一事实来源：没带注解即按写能力处理（fail-closed）
	ReadOnly bool `json:"readOnly"`
}

// McpServerConfig MCP 连接配置（由 t_ai_plugin_instance.config 内联配置解析产出）
type McpServerConfig struct {
	// Id 实例 ID（连接缓存键）
	Id uint64
	// Code 实例唯一标识（工具名前缀）
	Code string
	// Url MCP 服务器地址（Streamable HTTP / SSE）
	Url string
	// Headers 请求头 JSON
	Headers string
	// TimeoutSec 请求超时秒数
	TimeoutSec int
}
