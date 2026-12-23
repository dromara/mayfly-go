package migration

import (
	"mayfly-go/migration/migrations"
	"mayfly-go/pkg/logx"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// RunMigrations 数据库迁移操作。
// 迁移在 Redis 初始化之前执行，无法依赖 Redis 分布式锁；多实例并发由迁移表记录与启动门禁兜底。
func RunMigrations(db *gorm.DB) error {
	logx.Info("start to run migrations")

	// 迁移链的顺序与批次清单以 migrations.All() 为唯一真源，本文件不再逐个点名
	if err := run(db, migrations.All()...); err != nil {
		return err
	}

	// 各方言迁移收尾动作统一在注册表中按方言执行（PostgreSQL 为序列校准）
	if err := runPostMigrateHooks(db); err != nil {
		return err
	}

	// 启动门禁：迁移未完成或类型状态非 ready 时拒绝对外服务
	if err := VerifyUpgradeReady(db); err != nil {
		return err
	}
	logx.Info("migrations run success")
	return nil
}

func run(db *gorm.DB, batches ...migrations.Batch) error {
	var ms []*gormigrate.Migration
	for _, batch := range batches {
		ms = append(ms, batch()...)
	}

	m := gormigrate.New(db, &gormigrate.Options{
		TableName:                 "migrations",
		IDColumnName:              "id",
		IDColumnSize:              300,
		UseTransaction:            true,
		ValidateUnknownMigrations: false,
	}, ms)
	if err := m.Migrate(); err != nil {
		return err
	}
	return nil
}
