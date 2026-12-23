package migration

import (
	"fmt"

	"gorm.io/gorm"
)

// postMigrateHook 是元数据库方言在整条迁移链执行后的收尾动作。
// 键与 GORM Dialector.Name() 一致；迁移编排按方言查表，新增方言在此登记必要的收尾逻辑，
// 不在迁移主流程里写方言分支。
var postMigrateHooks = map[string]func(*gorm.DB) error{
	"mysql":    func(*gorm.DB) error { return nil },
	"sqlite":   func(*gorm.DB) error { return nil },
	"postgres": alignPostgresSequences,
}

func runPostMigrateHooks(db *gorm.DB) error {
	if db == nil || db.Config == nil || db.Dialector == nil {
		return fmt.Errorf("migration database is not initialized")
	}
	name := db.Dialector.Name()
	hook, ok := postMigrateHooks[name]
	if !ok {
		return fmt.Errorf("unsupported metadata database dialect for migrations: %s", name)
	}
	return hook(db)
}
