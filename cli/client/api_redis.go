package client

import (
	"fmt"
	"net/url"
)

// --- Redis 相关 API ---

// ListRedis 获取 Redis 实例列表（统一资源接口，type=redis）
func (c *ApiClient) ListRedis() (*PageResult, error) {
	return c.ListResources(ResourceTypeRedis)
}

// ExecRedisCmd 执行 Redis 命令
// cmd 为完整的命令字符串，如 "PING" 或 "SET key value"，会自动解析为数组格式
func (c *ApiClient) ExecRedisCmd(redisCode string, db int, cmd string) (interface{}, error) {
	cmdArgs := parseRedisCmdString(cmd)

	body := map[string]interface{}{
		"db":  db,
		"cmd": cmdArgs,
	}

	var result interface{}
	path := fmt.Sprintf("/redis/%s/%d/run-cmd", url.PathEscape(redisCode), db)
	if err := c.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// ScanRedisKeys 扫描 Redis Key 列表
func (c *ApiClient) ScanRedisKeys(redisCode string, db int, match string, count int64, cursor map[string]uint64) (interface{}, error) {
	if cursor == nil {
		cursor = make(map[string]uint64)
	}
	body := map[string]interface{}{
		"cursor": cursor,
		"match":  match,
		"count":  count,
	}
	var result interface{}
	path := fmt.Sprintf("/redis/%s/%d/scan", url.PathEscape(redisCode), db)
	if err := c.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// parseRedisCmdString 将命令字符串解析为参数数组（支持引号）
func parseRedisCmdString(cmd string) []string {
	var args []string
	var current string
	inSingleQuote := false
	inDoubleQuote := false

	for _, ch := range cmd {
		switch {
		case ch == '\'' && !inDoubleQuote:
			inSingleQuote = !inSingleQuote
		case ch == '"' && !inSingleQuote:
			inDoubleQuote = !inDoubleQuote
		case ch == ' ' && !inSingleQuote && !inDoubleQuote:
			if current != "" {
				args = append(args, current)
				current = ""
			}
		default:
			current += string(ch)
		}
	}
	if current != "" {
		args = append(args, current)
	}
	return args
}

// GetKeyMeta 获取 Redis Key 的元信息（类型、编码、TTL、内存、成员数、可用视角）
func (c *ApiClient) GetKeyMeta(redisCode string, db int, key string) (map[string]interface{}, error) {
	path := fmt.Sprintf("/redis/%s/%d/key-meta?key=%s", url.PathEscape(redisCode), db, url.QueryEscape(key))
	var result map[string]interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// --- Dashboard API ---

// GetAssetStats 获取资产统计信息
func (c *ApiClient) GetAssetStats() (map[string]int, error) {
	stats := make(map[string]int)

	if dbs, err := c.ListDbs(); err == nil && dbs != nil {
		stats["dbs"] = int(dbs.Total)
	}

	if machines, err := c.ListMachines(); err == nil && machines != nil {
		stats["machines"] = int(machines.Total)
		onlineCount := 0
		for _, m := range machines.List {
			if status, ok := m["status"].(float64); ok && status == 1 {
				onlineCount++
			}
		}
		stats["machines_online"] = onlineCount
	}

	if redisList, err := c.ListRedis(); err == nil && redisList != nil {
		stats["redis"] = int(redisList.Total)
	}

	return stats, nil
}

// CheckAuth 检查认证是否有效
func (c *ApiClient) CheckAuth() bool {
	_, err := c.ListDbs()
	return err == nil
}
