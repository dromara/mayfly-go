package application

import (
	"fmt"
	"time"

	"mayfly-go/internal/machine/mcm"
	global_cache "mayfly-go/pkg/cache"
	"mayfly-go/pkg/utils/jsonx"
)

// machineStatCacheKey 机器运行态统计缓存 key（按机器 code）
const machineStatCacheKey = "mayfly:machine:%s:stat"

// saveMachineStats 写入机器运行态统计缓存（定时采集端写，告警评估与监控面板读）
func saveMachineStats(machineCode string, stat *mcm.Stats) error {
	return global_cache.Set(fmt.Sprintf(machineStatCacheKey, machineCode), stat, 10*time.Minute)
}

// getMachineStats 读取机器运行态统计缓存，未命中返回错误
func getMachineStats(machineCode string) (*mcm.Stats, error) {
	cacheKey := fmt.Sprintf(machineStatCacheKey, machineCode)
	cacheStr := global_cache.GetStr(cacheKey)
	if cacheStr == "" {
		return nil, fmt.Errorf("machine stats cache miss, key=%s", cacheKey)
	}
	return jsonx.ToByStr[mcm.Stats](cacheStr)
}
