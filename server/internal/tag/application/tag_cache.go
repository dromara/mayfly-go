package application

import (
	"errors"
	"fmt"
	"time"

	global_cache "mayfly-go/pkg/cache"
)

const (
	// accountTagsKey 账号可见标签路径缓存 key
	accountTagsKey = "mayfly:tag:account:%d"
	// resourceTagPathsKey 资源标签路径短缓存 key：CanAccessByCode 每次资源操作鉴权都会查资源标签路径，
	// 加短 TTL 缓存减少 DB 往返；资源标签变更时须主动失效
	resourceTagPathsKey = "mayfly:tag:resource-paths:%d:%s"
)

func saveAccountTagPaths(accountId uint64, tags []string) error {
	return global_cache.Set(fmt.Sprintf(accountTagsKey, accountId), tags, 2*time.Minute)
}

func getAccountTagPaths(accountId uint64) ([]string, error) {
	var res []string
	if !global_cache.Get(fmt.Sprintf(accountTagsKey, accountId), &res) {
		return nil, errors.New("不存在该值")
	}
	return res, nil
}

func delAccountTagPaths(accountId uint64) {
	global_cache.Del(fmt.Sprintf(accountTagsKey, accountId))
}

func saveResourceTagPaths(resourceType int8, resourceCode string, paths []string) error {
	return global_cache.Set(fmt.Sprintf(resourceTagPathsKey, resourceType, resourceCode), paths, 30*time.Second)
}

func getResourceTagPaths(resourceType int8, resourceCode string) ([]string, error) {
	var res []string
	if !global_cache.Get(fmt.Sprintf(resourceTagPathsKey, resourceType, resourceCode), &res) {
		return nil, errors.New("不存在该值")
	}
	return res, nil
}

func delResourceTagPaths(resourceType int8, resourceCode string) {
	global_cache.Del(fmt.Sprintf(resourceTagPathsKey, resourceType, resourceCode))
}
