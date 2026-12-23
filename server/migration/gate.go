package migration

import (
	"fmt"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/migration/migrations/v1_13"
	"strings"

	"gorm.io/gorm"
)

// legacyResourceTables 统一资源模型迁移完成后必须消失的 8 张旧资源表。
var legacyResourceTables = []string{
	"t_machine", "t_db_instance", "t_redis", "t_mongo",
	"t_es_instance", "t_container", "t_kafka", "t_milvus",
}

// VerifyUpgradeReady 启动门禁：迁移完成后才允许实例对外提供服务。
//
// 检查三类条件（任一不满足即拒绝启动并输出明确错误）：
//  1. 8 张旧资源表已删除，新资源表存在；
//  2. v1.13.0 批次迁移全部记账；
//  3. t_resource_type_state 中不存在非 ready 的类型状态（无记录视为默认 ready）。
//
// 迁移在 Redis 初始化之前执行，分布式锁不可用，多实例升级时必须由本门禁兜底，
// 防止带着半迁移状态对外服务。
func VerifyUpgradeReady(db *gorm.DB) error {
	var problems []string

	// 1) 旧表残留 / 新表缺失
	var remaining []string
	for _, table := range legacyResourceTables {
		if db.Migrator().HasTable(table) {
			remaining = append(remaining, table)
		}
	}
	if len(remaining) > 0 {
		problems = append(problems, fmt.Sprintf("legacy tables still exist: %s", strings.Join(remaining, ",")))
	}
	if !db.Migrator().HasTable("t_resource") {
		problems = append(problems, "new table t_resource is missing")
	}
	if !db.Migrator().HasTable("t_resource_type_state") {
		problems = append(problems, "new table t_resource_type_state is missing")
	}

	// 2) v1.13.0 批次迁移记账完整性
	expectedIds := make([]string, 0)
	for _, m := range v1_13.Migrations() {
		expectedIds = append(expectedIds, m.ID)
	}
	recorded := map[string]bool{}
	if db.Migrator().HasTable("migrations") {
		var ids []string
		if err := db.Table("migrations").Pluck("id", &ids).Error; err != nil {
			return fmt.Errorf("upgrade gate: read migration records failed: %w", err)
		}
		for _, id := range ids {
			recorded[id] = true
		}
	}
	var missingIds []string
	for _, id := range expectedIds {
		if !recorded[id] {
			missingIds = append(missingIds, id)
		}
	}
	if len(missingIds) > 0 {
		problems = append(problems, fmt.Sprintf("v1.13.0 migrations not fully recorded: %s", strings.Join(missingIds, ",")))
	}

	// 3) 资源类型维护状态必须全部 ready
	if db.Migrator().HasTable("t_resource_type_state") {
		var bad []struct {
			ResourceType int8 `gorm:"column:resource_type"`
			State        int8 `gorm:"column:state"`
		}
		if err := db.Table("t_resource_type_state").
			Select("resource_type, state").
			Where("state <> ?", resentity.TypeStateReady).
			Order("resource_type ASC").
			Find(&bad).Error; err != nil {
			return fmt.Errorf("upgrade gate: read resource type state failed: %w", err)
		}
		if len(bad) > 0 {
			parts := make([]string, 0, len(bad))
			for _, b := range bad {
				parts = append(parts, fmt.Sprintf("type=%d state=%d", b.ResourceType, b.State))
			}
			problems = append(problems, fmt.Sprintf("resource type state not ready: %s", strings.Join(parts, ", ")))
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("upgrade gate rejected startup: %s", strings.Join(problems, "; "))
	}
	return nil
}
