// Package v1_13 运维资源统一建模（v1.13.0）数据迁移。
//
// 本包只使用私有冻结行结构（legacy.go），不引用业务模块实体；
// 去重指纹/哈希/加解密统一调用 internal/pkg/resmodel，与运行时共用同一实现。
//
// 迁移步骤（已接入 migrations.All() 的 v1.13.0 批次，顺序与 v1130 列表一致）：
//  1. 建新表；2. 合并 8 类资源；3. 检索索引；4. 引用表改 code；
//  5. 权限码；6. 删旧表；7. 告警事件删除权限；8. 清历史权限码残留；
//  9. 角色分配权限去歧义（重挂孤儿按钮 / 归一 mongo 码 / 改名 / 删死分组）；
//  10. 统一资源按钮归入类型分组（补容器分组 / 移入 resource:<key>:save|del / 容器操作迁位）；
//  11. 清理死权限码 team:tag:save（无后端强制点、无前端引用）；
//  12. 数据脱敏 / 授权策略纳入统一权限码：去掉 adminOnly 标记、补齐按钮码、清理 COMMON 基线授权；
//  13. PostgreSQL t_ai_turn_item.extra 扩为 text；
//  14. t_resource_auth_cert 补建 (resource_code, resource_type) 联合索引；
//  15. t_resource_auth_cert 历史凭证缺省枚举回填（type NULL/0 → 1，ciphertext_type NULL/0 → 1）；
//  16. 授权凭证 name 概念统一为 code（改列名与引用列，索引收敛为 idx_auth_cert_code）；
//  17. 统一资源身份码与 codePath 为小写并删除 code_path_lower 派生列；
//  18. t_resource_op_log.code_path 扩为 varchar(700)（与标签 codePath 上限对齐）；
//  19. 小写化隧道编码后重算存量 ssh 隧道身份指纹并按唯一索引口径去重；
//  20. 清理数据库资源 extra 中已下线的 network 键（网络协议不再可配置）；
//  21. JSON 引用列资源/凭证编码小写化与历史 legacy 键清理（含在途 Run）。
package v1_13

import (
	"mayfly-go/migration/migrations/migrationx"

	"github.com/go-gormigrate/gormigrate/v2"
)

// Migrations 返回 v1.13.0 批次的迁移步骤
func Migrations() []*gormigrate.Migration {
	return v1130()
}

func v1130() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{
			ID:       "v1.13.0-resource-tables",
			Migrate:  migrateResourceTables,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-resource-merge",
			Migrate:  migrateResourceMerge,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-resource-attr-index",
			Migrate:  migrateAttrIndex,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-resource-ref-code",
			Migrate:  migrateResourceRefCode,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-resource-permissions",
			Migrate:  migrateResourcePermissions,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-resource-drop-legacy",
			Migrate:  migrateDropLegacy,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-alert-event-del-perm",
			Migrate:  migrateAlertEventDeletePerm,
			Rollback: migrationx.NoopRollback,
		},
		{
			ID:       "v1.13.0-legacy-permission-codes",
			Migrate:  migrateDropLegacyPermissionCodes,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 统一资源建模后收口角色分配权限的歧义：重挂孤儿按钮、删除旧 tagTree 冗余分组码、
			// 归一 mongo 码、把裸英文/硬编码中文按钮名改为 i18n key。
			// 必须新开 ID 而不是改上面的已记账步骤——gormigrate 按 ID 记账，已应用库不会重跑旧函数体。
			ID:       "v1.13.0-resource-perm-consolidate",
			Migrate:  migrateConsolidateResourcePermissions,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 把平铺在「我的资源」下的 16 个 resource:<key>:save/del 归入各自类型分组节点，
			// 补齐容器分组节点，并将容器操作权限迁入容器分组（见 migrateGroupResourcePermissions）。
			ID:       "v1.13.0-resource-perm-group",
			Migrate:  migrateGroupResourcePermissions,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 清理确认无后端强制点、无前端引用的死权限 team:tag:save 及其角色授权（见 migrateRemoveDeadTeamTagSave）。
			ID:       "v1.13.0-dead-team-tag-save",
			Migrate:  migrateRemoveDeadTeamTagSave,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 数据脱敏 / 授权策略纳入统一权限码：去掉 adminOnly 标记、补齐菜单下按钮码、
			// 从 COMMON 基线撤销两页授权（见 migrateConfigPagePermissionCodes）。
			ID:       "v1.13.0-config-page-perms",
			Migrate:  migrateConfigPagePermissionCodes,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 补齐 PostgreSQL 侧 v1.12.2 只对 MySQL 执行的扩列：t_ai_turn_item.extra
			// 从 varchar(2000) 扩为 text（中断事件完整选项列表会超过 varchar 上限）。
			ID:       "v1.13.0-pg-turn-item-extra-text",
			Migrate:  migratePostgresTurnItemExtraText,
			Rollback: migrationx.NoopRollback,
		},
		{
			// t_resource_auth_cert 按 (resource_code, resource_type) 批量/单资源查凭证时的覆盖索引：
			// 旧表缺少任何非主键索引，资源列表逐行渲染与凭证查询都会全表扫描。
			ID:       "v1.13.0-auth-cert-resource-index",
			Migrate:  migrateAuthCertResourceIndex,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 历史凭证行缺省枚举回填：type 为 NULL/0 统一补为普通私有凭证(1)、
			// ciphertext_type 为 NULL/0 统一补为密码(1)，与新增凭证默认口径一致；已设置的值不动，重跑幂等。
			ID:       "v1.13.0-auth-cert-default-values",
			Migrate:  migrateAuthCertDefaultValues,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 授权凭证 name 概念统一为 code：重命名字段列与引用列（t_resource_auth_cert.name→code、
			// t_db/t_machine_exec_task.auth_cert_name→auth_cert_code），索引收敛为 idx_auth_cert_code。
			ID:       "v1.13.0-auth-cert-code-rename",
			Migrate:  migrateAuthCertCodeRename,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 资源身份码与 codePath（含凭证 code）统一小写：小写成为 code_path 协议唯一规范形态，
			// 同步归一所有引用列并删除 code_path_lower 派生列与索引。
			ID:       "v1.13.0-identity-code-lowercase",
			Migrate:  migrateIdentityCodeLowercase,
			Rollback: migrationx.NoopRollback,
		},
		{
			// t_resource_op_log.code_path 按标签 codePath 上限（700 字符）扩列，与实体列宽一致。
			ID:       "v1.13.0-op-log-code-path-size",
			Migrate:  migrateOpLogCodePathSize,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 步骤 2 写入 identity_key 时隧道编码尚未小写化，步骤 17 小写化了 tunnel 列但未重算指纹；
			// 按当前规范值重算受影响类型行的 identity_key，并对重算后同身份存活行按最小 id 保留、其余软删。
			ID:       "v1.13.0-tunnel-identity-recompute",
			Migrate:  migrateTunnelIdentityRecompute,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 数据库资源不再提供「网络协议」配置项（直连固定 tcp，SSH 隧道由隧道字段表达），
			// 清掉历史迁移写入 extra 的 network 键（含 {proto}+ssh:{code} 旧值）。
			ID:       "v1.13.0-db-network-extra-drop",
			Migrate:  migrateDbNetworkExtraDrop,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 步骤 17 只小写化了 SQL 列，不覆盖 JSON 引用列；且历史版本步骤 4 可能已按
			// 旧逻辑记账（只改键未小写/未清理旧键）。本步幂等补齐 match_cond、指令段、
			// 流程表单、轮次快照、提案参数及在途 Run 的 code 小写与 legacy 键清理。
			ID:       "v1.13.0-json-ref-code-lowercase",
			Migrate:  migrateJSONRefCodeLowercase,
			Rollback: migrationx.NoopRollback,
		},
	}
}
