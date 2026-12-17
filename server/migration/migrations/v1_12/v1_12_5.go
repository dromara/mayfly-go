package v112

import (
	"fmt"

	dbentity "mayfly-go/internal/db/domain/entity"
	"mayfly-go/migration/migrations/migrationx"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// v1125 v1.12.5 批次迁移。
func v1125() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{
			// 基线显式记录覆盖范围，并以 (库, 库名, 表名) 唯一约束防止并发刷新产生重复行。
			// 存量行默认按整库基线处理，保留历史“新增表也算漂移”的行为；显式表范围由用户下次刷新写入。
			ID: "v1.12.5-db-schema-baseline-scope",
			Migrate: func(tx *gorm.DB) error {
				if !tx.Migrator().HasTable(&dbentity.DbSchemaBaseline{}) {
					return tx.AutoMigrate(&dbentity.DbSchemaBaseline{})
				}
				if !tx.Migrator().HasColumn(&dbentity.DbSchemaBaseline{}, "scope_all") {
					if err := tx.Migrator().AddColumn(&dbentity.DbSchemaBaseline{}, "ScopeAll"); err != nil {
						return err
					}
				}
				var rows []dbentity.DbSchemaBaseline
				if err := tx.Order("id").Find(&rows).Error; err != nil {
					return err
				}
				seen := make(map[string]struct{}, len(rows))
				duplicates := make([]uint64, 0)
				for _, row := range rows {
					key := fmt.Sprintf("%d\x00%s\x00%s", row.DbId, row.Db, row.Table)
					if _, ok := seen[key]; ok {
						duplicates = append(duplicates, row.Id)
						continue
					}
					seen[key] = struct{}{}
				}
				if len(duplicates) > 0 {
					if err := tx.Unscoped().Delete(&dbentity.DbSchemaBaseline{}, duplicates).Error; err != nil {
						return err
					}
				}
				return tx.AutoMigrate(&dbentity.DbSchemaBaseline{})
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 迁移日志记录本次执行 runId，启动收尾据此区分其他实例仍在运行的日志。
			ID: "v1.12.5-db-transfer-log-run-id",
			Migrate: func(tx *gorm.DB) error {
				if !tx.Migrator().HasTable(&dbentity.DbTransferLog{}) {
					return tx.AutoMigrate(&dbentity.DbTransferLog{})
				}
				if !tx.Migrator().HasColumn(&dbentity.DbTransferLog{}, "run_id") {
					if err := tx.Migrator().AddColumn(&dbentity.DbTransferLog{}, "RunId"); err != nil {
						return err
					}
				}
				return tx.AutoMigrate(&dbentity.DbTransferLog{})
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 迁移断点检查点补配置指纹：表清单一致不代表配置一致，
			// 改了名称大小写规则/目标库/删除重建策略后沿用旧检查点，
			// 会把「按旧规则已迁完」的表当成完成而跳过。
			ID: "v1.12.5-db-transfer-checkpoint-fingerprint",
			Migrate: func(tx *gorm.DB) error {
				if !tx.Migrator().HasTable(&dbentity.DbTransferCheckpoint{}) {
					return tx.AutoMigrate(&dbentity.DbTransferCheckpoint{})
				}
				if !tx.Migrator().HasColumn(&dbentity.DbTransferCheckpoint{}, "config_fingerprint") {
					if err := tx.Migrator().AddColumn(&dbentity.DbTransferCheckpoint{}, "ConfigFingerprint"); err != nil {
						return err
					}
				}
				return tx.AutoMigrate(&dbentity.DbTransferCheckpoint{})
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 同步/迁移任务补稳定资源 code，存量数据按 dbId 从 t_db 回填；path 仍不落任务表。
			ID: "v1.12.5-db-task-backfill-resource-codes",
			Migrate: func(tx *gorm.DB) error {
				return backfillDbTaskResourceCodes(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 脱敏列标签补稳定数据库 code，存量按实例与库名匹配资源记录；实例级标签保持空 code。
			ID: "v1.12.5-db-mask-column-backfill-resource-code",
			Migrate: func(tx *gorm.DB) error {
				return backfillMaskColumnDbCodes(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 资源路径/实例名/源库类型都是可变展示快照，任务执行只依赖稳定 dbId、code 与库名。
			// 删除物理列，避免资源迁移后列表继续展示旧路径；code 已由任务表保存。
			ID: "v1.12.5-db-task-drop-resource-display-snapshots",
			Migrate: func(tx *gorm.DB) error {
				return dropDbTaskDisplaySnapshots(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 历史命令规则状态字段从未正确绑定，0 代表未启用表单但 规则一直生效；迁移为启用态保留既有治理。
			// 实体与表已在 v1.12.7 退役（规则并入授权策略）：表不存在时直接跳过，保持幂等。
			ID: "v1.12.5-machine-cmd-conf-status-backfill",
			Migrate: func(tx *gorm.DB) error {
				if !tx.Migrator().HasTable("t_machine_cmd_conf") {
					return nil
				}
				return tx.Exec("UPDATE t_machine_cmd_conf SET status = 1 WHERE status = 0").Error
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 机器服务管理权限：与现有机器菜单授权角色保持同步，已记账条目不修改。
			ID: "v1.12.5-machine-service-manage-resource",
			Migrate: func(tx *gorm.DB) error {
				resource := migrationx.Resource(1795923684, 3, "12sSjal1/lskeiql1/SvcMng01/", 2, "menu.machineServiceManage", "machine:service:manage", 150000000, "null")
				if err := migrationx.InsertResource(tx, resource); err != nil {
					return err
				}
				return migrationx.GrantResourceToParentRoles(tx, 3, resource.Id)
			},
			Rollback: migrationx.NoopRollback,
		},
	}
}

// backfillDbTaskResourceCodes 补稳定 code 列并按 dbId 回填，幂等；code 是资源身份，不随 tag path 变化。
func backfillDbTaskResourceCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&dbentity.DataSyncTask{}) {
		if err := tx.AutoMigrate(&dbentity.DataSyncTask{}); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&dbentity.DataSyncTask{}, "src_db_code") {
		if err := tx.Migrator().AddColumn(&dbentity.DataSyncTask{}, "SrcDbCode"); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&dbentity.DataSyncTask{}, "target_db_code") {
		if err := tx.Migrator().AddColumn(&dbentity.DataSyncTask{}, "TargetDbCode"); err != nil {
			return err
		}
	}

	if !tx.Migrator().HasTable(&dbentity.DbTransferTask{}) {
		if err := tx.AutoMigrate(&dbentity.DbTransferTask{}); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&dbentity.DbTransferTask{}, "src_db_code") {
		if err := tx.Migrator().AddColumn(&dbentity.DbTransferTask{}, "SrcDbCode"); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&dbentity.DbTransferTask{}, "target_db_code") {
		if err := tx.Migrator().AddColumn(&dbentity.DbTransferTask{}, "TargetDbCode"); err != nil {
			return err
		}
	}

	statements := []string{
		`UPDATE t_db_data_sync_task SET src_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_data_sync_task.src_db_id), '') WHERE src_db_id > 0 AND (src_db_code IS NULL OR src_db_code = '')`,
		`UPDATE t_db_data_sync_task SET target_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_data_sync_task.target_db_id), '') WHERE target_db_id > 0 AND (target_db_code IS NULL OR target_db_code = '')`,
		`UPDATE t_db_transfer_task SET src_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_transfer_task.src_db_id), '') WHERE src_db_id > 0 AND (src_db_code IS NULL OR src_db_code = '')`,
		`UPDATE t_db_transfer_task SET target_db_code = COALESCE((SELECT code FROM t_db WHERE t_db.id = t_db_transfer_task.target_db_id), '') WHERE mode = 1 AND target_db_id > 0 AND (target_db_code IS NULL OR target_db_code = '')`,
		`UPDATE t_db_transfer_task SET target_db_code = '' WHERE mode = 2 AND (target_db_code IS NULL OR target_db_code <> '')`,
	}
	for _, statement := range statements {
		if err := tx.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

// backfillMaskColumnDbCodes 补数据库稳定 code 并按当前资源关系回填，幂等且不覆盖已有值。
func backfillMaskColumnDbCodes(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&dbentity.DbMaskColumn{}) {
		if err := tx.AutoMigrate(&dbentity.DbMaskColumn{}); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasColumn(&dbentity.DbMaskColumn{}, "db_code") {
		if err := tx.Migrator().AddColumn(&dbentity.DbMaskColumn{}, "DbCode"); err != nil {
			return err
		}
	}

	var tags []dbentity.DbMaskColumn
	if err := tx.Where("db_name <> ? AND (db_code IS NULL OR db_code = '')", "").Find(&tags).Error; err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}

	type codeUpdate struct {
		id   uint64
		code string
	}
	updates := make([]codeUpdate, 0, len(tags))
	unresolved := make([]uint64, 0)
	instanceIds := make(map[uint64]struct{})
	for _, tag := range tags {
		instanceIds[tag.InstanceId] = struct{}{}
	}
	for instanceId := range instanceIds {
		var dbs []dbentity.Db
		if err := tx.Table("t_db").Where("instance_id = ?", instanceId).Find(&dbs).Error; err != nil {
			return err
		}
		for _, tag := range tags {
			if tag.InstanceId != instanceId {
				continue
			}
			code := matchMaskColumnDbCode(tag.DbName, dbs)
			if code == "" {
				unresolved = append(unresolved, tag.Id)
				continue
			}
			updates = append(updates, codeUpdate{id: tag.Id, code: code})
		}
	}
	if len(unresolved) > 0 {
		// 静默留下空 code 会让旧标签在运行时失效并可能导致明文返回，必须要求人工明确资源身份。
		return fmt.Errorf("cannot uniquely backfill db_code for mask column tags %v; set db_code manually before upgrading", unresolved)
	}
	for _, update := range updates {
		if err := tx.Model(&dbentity.DbMaskColumn{}).Where("id = ? AND (db_code IS NULL OR db_code = '')", update.id).Update("db_code", update.code).Error; err != nil {
			return err
		}
	}
	return nil
}

func matchMaskColumnDbCode(dbName string, dbs []dbentity.Db) string {
	// 自动获取模式无法从存量行反推具体物理库属于哪个资源；同实例存在多个资源时必须保持空 code。
	for _, db := range dbs {
		if db.GetDatabaseMode == dbentity.DbGetDatabaseModeAuto && len(dbs) > 1 {
			return ""
		}
	}

	matchedCode := ""
	for _, db := range dbs {
		if !db.AllowsDatabase(dbName) {
			continue
		}
		if matchedCode != "" {
			return ""
		}
		matchedCode = db.Code
	}
	return matchedCode
}

// dropDbTaskDisplaySnapshots 按真实 schema 删列，幂等；裸 ALTER 兼容 MySQL/PostgreSQL/SQLite。
func dropDbTaskDisplaySnapshots(tx *gorm.DB) error {
	specs := []struct {
		table   string
		columns []string
	}{
		{table: "t_db_data_sync_task", columns: []string{"src_tag_path", "target_tag_path"}},
		{table: "t_db_transfer_task", columns: []string{"src_tag_path", "target_tag_path", "src_inst_name", "target_inst_name", "src_db_type"}},
	}
	for _, spec := range specs {
		for _, column := range spec.columns {
			if !tx.Migrator().HasColumn(spec.table, column) {
				continue
			}
			if err := tx.Exec("ALTER TABLE ? DROP COLUMN ?", clause.Table{Name: spec.table}, clause.Column{Name: column}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
