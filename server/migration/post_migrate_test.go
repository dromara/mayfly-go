package migration

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type namedDialector struct {
	gorm.Dialector
	name string
}

func (d namedDialector) Name() string { return d.name }

func TestRunPostMigrateHooksDispatchesByDialect(t *testing.T) {
	if err := runPostMigrateHooks(nil); err == nil {
		t.Error("runPostMigrateHooks(nil) should fail")
	}
	if err := runPostMigrateHooks(&gorm.DB{}); err == nil {
		t.Error("runPostMigrateHooks without dialector should fail")
	}

	unknown := &gorm.DB{Config: &gorm.Config{Dialector: namedDialector{name: "oracle"}}}
	if err := runPostMigrateHooks(unknown); err == nil {
		t.Error("未知方言必须报错而不是静默跳过收尾动作")
	}

	noopDb := &gorm.DB{Config: &gorm.Config{Dialector: sqlite.Open(":memory:")}}
	if err := runPostMigrateHooks(noopDb); err != nil {
		t.Errorf("sqlite 的迁移收尾应为空操作: %v", err)
	}
	for _, name := range []string{"mysql", "sqlite", "postgres"} {
		if _, ok := postMigrateHooks[name]; !ok {
			t.Errorf("方言 %s 未登记迁移收尾 hook", name)
		}
	}
}
