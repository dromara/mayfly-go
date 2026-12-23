package rediscli

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var cli *redis.Client

func SetCli(client *redis.Client) {
	cli = client
}

func GetCli() *redis.Client {
	return cli
}

// Get 获取 key 对应的值
func Get(key string) (string, error) {
	return cli.Get(context.Background(), key).Result()
}

// Set 设置 key 的值，expiration < 0 视为永不过期
func Set(key string, val string, expiration time.Duration) error {
	if expiration < 0 {
		expiration = 0
	}
	return cli.Set(context.Background(), key, val, expiration).Err()
}

// Del 删除 key，返回实际删除的数量
func Del(key string) (int64, error) {
	return cli.Del(context.Background(), key).Result()
}
