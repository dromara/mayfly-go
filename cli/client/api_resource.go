package client

import (
	"fmt"
)

// 资源类型编号，与服务端 internal/pkg/consts 中的 ResourceType* 常量保持一致。
// 统一资源接口（/resources）按数值类型分页查询，返回的每条记录以 code 作为唯一标识。
const (
	ResourceTypeMachine int8 = 1
	ResourceTypeDb      int8 = 2
	ResourceTypeRedis   int8 = 3
	ResourceTypeMongo   int8 = 4
)

// ListResources 分页拉取某类型的全部资源（GET /resources?type=）。
// 统一资源接口以 code 标识资源、不再返回数字 id，CLI 的列表与解析统一走这里。
func (c *ApiClient) ListResources(resourceType int8) (*PageResult, error) {
	return c.listAllPages(fmt.Sprintf("/resources?type=%d", resourceType))
}
