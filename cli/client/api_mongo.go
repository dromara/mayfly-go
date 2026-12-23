package client

import (
	"fmt"
	"net/url"
)

// --- MongoDB 相关 API ---

// ListMongo 获取 MongoDB 实例列表（统一资源接口，type=mongo）
func (c *ApiClient) ListMongo() (*PageResult, error) {
	return c.ListResources(ResourceTypeMongo)
}

// GetMongoDatabases 获取 MongoDB 数据库列表
func (c *ApiClient) GetMongoDatabases(mongoCode string) (interface{}, error) {
	path := fmt.Sprintf("/mongos/%s/databases", url.PathEscape(mongoCode))
	var result interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// GetMongoCollections 获取 MongoDB 集合列表
func (c *ApiClient) GetMongoCollections(mongoCode string, database string) (interface{}, error) {
	path := fmt.Sprintf("/mongos/%s/databases/%s/collections", url.PathEscape(mongoCode), url.PathEscape(database))
	var result interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// MongoRunCommand 执行 MongoDB 命令
func (c *ApiClient) MongoRunCommand(mongoCode string, database string, command map[string]interface{}) (interface{}, error) {
	body := map[string]interface{}{
		"database": database,
		"command":  command,
	}
	var result interface{}
	path := fmt.Sprintf("/mongos/%s/run-command", url.PathEscape(mongoCode))
	if err := c.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// MongoFind 执行 MongoDB 查询
func (c *ApiClient) MongoFind(mongoCode string, database, collection string, filter map[string]interface{}, limit int64, skip int64) (interface{}, error) {
	body := map[string]interface{}{
		"database":   database,
		"collection": collection,
		"filter":     filter,
		"limit":      limit,
		"skip":       skip,
		"withCount":  true,
	}
	var result interface{}
	path := fmt.Sprintf("/mongos/%s/query", url.PathEscape(mongoCode))
	if err := c.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}
