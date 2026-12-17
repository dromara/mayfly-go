package v112

import (
	"strings"
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// createMachineCmdTables 建旧命令过滤规则所需的三张表 + 策略表。
//
// 旧表按幸存环境里的真实列建（与 initdb 退役前的实体一致）：迁移读的是库里的
// 存储形态而不是当前实体，列漂移必须在本测试里直接暴露。
func createMachineCmdTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	createMachineCmdOldTables(t, db)
	require.NoError(t, db.AutoMigrate(&accessentity.PolicyRecord{}))
}

// createMachineCmdOldTables 只建旧命令配置与标签相关表，不预先创建策略表（供早期 schema 升级用例自建策略表）。
func createMachineCmdOldTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE t_machine_cmd_conf (
		id bigint PRIMARY KEY, is_deleted integer default 0, delete_time datetime,
		create_time datetime, creator_id integer, creator text,
		update_time datetime, modifier_id integer, modifier text,
		name text, cmds text, status integer, remark text
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_tag_tree (
		id bigint PRIMARY KEY, is_deleted integer default 0, code_path text, type integer, code text, name text
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_tag_tree_relate (
		id bigint PRIMARY KEY, is_deleted integer default 0, relate_type integer, relate_id integer, tag_id integer
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_resource (
		id bigint PRIMARY KEY, is_deleted integer default 0, delete_time datetime,
		create_time datetime, creator_id integer, creator text,
		update_time datetime, modifier_id integer, modifier text,
		pid integer, ui_path text, type integer, status integer, code text, name text, weight integer, meta text
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE t_sys_role_resource (
		id integer PRIMARY KEY, is_deleted integer default 0, delete_time datetime,
		role_id integer, resource_id integer, create_time datetime, creator_id integer, creator text
	)`).Error)
}

func insertMachineCmdConf(t *testing.T, db *gorm.DB, id uint64, cmds string, status int8) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO t_machine_cmd_conf (id, is_deleted, name, cmds, status, remark, create_time, update_time) VALUES (?, 0, ?, ?, ?, '', datetime('now'), datetime('now'))`,
		id, "conf-"+cmds, cmds, status,
	).Error)
}

func insertMachineRelate(t *testing.T, db *gorm.DB, id, confId, tagId uint64) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO t_tag_tree_relate (id, is_deleted, relate_type, relate_id, tag_id) VALUES (?, 0, 2, ?, ?)`,
		id, confId, tagId,
	).Error)
}

func insertMachineTag(t *testing.T, db *gorm.DB, id uint64, codePath string) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO t_tag_tree (id, is_deleted, code_path, type, code, name) VALUES (?, 0, ?, 1, ?, ?)`,
		id, codePath, "code", "machine",
	).Error)
}

// 旧命令规则按关联标签路径展开为 machine.command deny 策略：作用域、正则、主体、动作
// 四个维度都要落到策略行上；随后旧表与旧关联行必须消失，不能留下第二份规则存储。
func TestV1127MachineCmdRulesMigrated(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createMachineCmdTables(t, db)

	insertMachineTag(t, db, 1, "default/1|hostA/")
	insertMachineTag(t, db, 2, "default/1|hostB/")
	insertMachineCmdConf(t, db, 10, `["rm\\s+-rf","shutdown"]`, 1)
	insertMachineRelate(t, db, 100, 10, 1)
	insertMachineRelate(t, db, 101, 10, 2)

	migration := v1127Migration(t, "v1.12.7-machine-cmd-into-access-policy")
	require.NoError(t, migration.Migrate(db))

	var policies []accessentity.PolicyRecord
	require.NoError(t, db.Find(&policies).Error)
	require.Len(t, policies, 4, "两条正则 × 两个挂载路径")

	seen := map[string]bool{}
	for _, policy := range policies {
		require.EqualValues(t, 1, policy.ScopeType, "作用域类型必须是机器")
		require.Equal(t, "machine.command", policy.ObjectKind)
		require.Equal(t, accessentity.MatchRegex, policy.Matcher)
		require.Equal(t, accessentity.EffectDeny, policy.Effect)
		require.Equal(t, string(accessentity.SubjectAll), policy.SubjectType, "旧规则没有主体维度，必须保留全员语义")
		require.Equal(t, []accessentity.Action{accessentity.ActionExec}, policy.Actions)
		seen[policy.ScopeRef+"|"+policy.Pattern.Get("regex")] = true
	}
	for _, want := range []string{
		"default/1|hostA/|rm\\s+-rf", "default/1|hostA/|shutdown",
		"default/1|hostB/|rm\\s+-rf", "default/1|hostB/|shutdown",
	} {
		require.True(t, seen[want], "缺少迁移后的策略 %s", want)
	}

	require.False(t, db.Migrator().HasTable("t_machine_cmd_conf"), "旧规则表必须删除")
	var relateCount int64
	require.NoError(t, db.Table("t_tag_tree_relate").Where("relate_type = 2").Count(&relateCount).Error)
	require.Zero(t, relateCount, "旧关联行必须清理")

	// 二次执行：表已不存在，必须直接跳过而不是报错
	require.NoError(t, migration.Migrate(db))
}

// 旧命令配置的按钮权限必须随接口一起退役：留在资源树里就是两个永不生效的幽灵按钮，
// 而只删资源不收角色关联会让之后的角色保存撞非法资源 id。
// 它必须是独立一条迁移：旧表已被更早升级删掉的库同样需要清掉权限行。
func TestV1127MachineCmdRetiresPermissions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createMachineCmdTables(t, db)

	require.NoError(t, db.Exec(`INSERT INTO t_sys_resource (id, is_deleted, pid, type, code, name, create_time) VALUES
		(1714031981, 0, 1713875842, 2, 'cmdconf:save', 'menu.machineSecurityCmdSvae', datetime('now')),
		(1714032002, 0, 1713875842, 2, 'cmdconf:del', 'menu.machineSecurityCmdDelete', datetime('now')),
		(1713875842, 0, 2, 1, 'security', 'menu.machineSecurityConfig', datetime('now'))`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_sys_role_resource (id, is_deleted, role_id, resource_id, create_time, creator_id, creator)
		VALUES (1, 0, 3, 1714031981, datetime('now'), 1, 'admin')`).Error)

	migration := v1127Migration(t, "v1.12.7-retire-machine-cmd-permissions")
	require.NoError(t, migration.Migrate(db))
	// 幂等：旧表不存在、资源已软删的库上重跑不得报错
	require.NoError(t, migration.Migrate(db))

	var liveCount int64
	require.NoError(t, db.Table("t_sys_resource").Where("code IN ? AND is_deleted = 0", []string{"cmdconf:save", "cmdconf:del"}).Count(&liveCount).Error)
	require.Zero(t, liveCount, "按钮权限必须不再有效")
	// 与基座一致走逻辑删除：行必须还在（物理删会让同一张表出现两种删除语义）
	var softCount int64
	require.NoError(t, db.Table("t_sys_resource").Where("code IN ? AND is_deleted = 1 AND delete_time IS NOT NULL", []string{"cmdconf:save", "cmdconf:del"}).Count(&softCount).Error)
	require.EqualValues(t, 2, softCount, "必须软删并留下删除时间")
	var bindCount int64
	require.NoError(t, db.Table("t_sys_role_resource").Where("resource_id IN ? AND is_deleted = 0", []uint64{1714031981, 1714032002}).Count(&bindCount).Error)
	require.Zero(t, bindCount, "角色关联必须一并收掉")

	// 机器安全页本身保留（主机密钥仍在）
	var menuCount int64
	require.NoError(t, db.Table("t_sys_resource").Where("code = 'security' AND is_deleted = 0").Count(&menuCount).Error)
	require.EqualValues(t, 1, menuCount)
}

// 早期 v1.12.7 开发库可能已跑过建表迁移（表结构缺分组/状态列）：
// 命令规则搬迁写入带分组列，必须在搬迁前补齐表结构，否则启动升级直接失败。
func TestV1127MachineCmdMigrationWorksOnEarlierSchema(t *testing.T) {
	db := newScopeGroupDb(t)
	createLegacyPolicyTable(t, db)
	createMachineCmdOldTables(t, db)

	insertMachineTag(t, db, 1, "default/1|hostA/")
	insertMachineCmdConf(t, db, 10, `["rm\\s+-rf"]`, 1)
	insertMachineRelate(t, db, 100, 10, 1)

	require.NoError(t, v1127Migration(t, "v1.12.7-machine-cmd-into-access-policy").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-policy-scope-group").Migrate(db))
	require.NoError(t, v1127Migration(t, "v1.12.7-access-policy-status").Migrate(db))

	var record accessentity.PolicyRecord
	require.NoError(t, db.Where("object_kind = ?", "machine.command").First(&record).Error)
	require.Equal(t, "default/1|hostA/", record.ScopeRef)
	require.NotEmpty(t, record.ScopeGroup)
	require.EqualValues(t, 1, record.ScopeHead)
	require.Equal(t, accessentity.PolicyStatusEnabled, record.Status)
}

// 禁用规则与无挂载规则在旧语义下本就不生效，迁移不能把它们变成有效规则
func TestV1127MachineCmdSkipsDisabledAndUnbound(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createMachineCmdTables(t, db)

	insertMachineTag(t, db, 1, "default/1|hostA/")
	insertMachineCmdConf(t, db, 10, `["rm -rf"]`, -1) // 禁用
	insertMachineRelate(t, db, 100, 10, 1)
	insertMachineCmdConf(t, db, 11, `["rm -rf"]`, 1) // 未挂任何标签

	migration := v1127Migration(t, "v1.12.7-machine-cmd-into-access-policy")
	require.NoError(t, migration.Migrate(db))

	var count int64
	require.NoError(t, db.Model(&accessentity.PolicyRecord{}).Count(&count).Error)
	require.Zero(t, count, "禁用与未挂载的规则不得迁移成策略")
	require.False(t, db.Migrator().HasTable("t_machine_cmd_conf"))
}

// 编不动的历史表达式必须迁成「全命中」而不是丢弃：旧链路对坏规则的方向是宁拦不放，
// 迁移把它变成更宽/不存在等于静默放开一条管控。
func TestV1127MachineCmdKeepsInactivePatternAsMatchAll(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createMachineCmdTables(t, db)

	insertMachineTag(t, db, 1, "default/1|hostA/")
	insertMachineCmdConf(t, db, 10, `["([unclosed"]`, 1)
	insertMachineRelate(t, db, 100, 10, 1)

	migration := v1127Migration(t, "v1.12.7-machine-cmd-into-access-policy")
	require.NoError(t, migration.Migrate(db))

	var policies []accessentity.PolicyRecord
	require.NoError(t, db.Find(&policies).Error)
	require.Len(t, policies, 1)
	require.Equal(t, inactiveCmdPattern, policies[0].Pattern.Get("regex"))
	require.Contains(t, policies[0].Remark, "inactive legacy pattern")
	require.NoError(t, accessentity.ValidateRegexPattern(policies[0].Pattern.Get("regex")), "保留下来的模式必须可编译")
}

// 迁移出的策略必须能通过保存自检：新链路对历史脏表达式零容忍，落库前先验一遍
func TestV1127MigratedPoliciesPassValidate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	createMachineCmdTables(t, db)

	insertMachineTag(t, db, 1, "default/1|hostA/")
	insertMachineCmdConf(t, db, 10, `["rm\\s+-rf"]`, 1)
	insertMachineRelate(t, db, 100, 10, 1)

	migration := v1127Migration(t, "v1.12.7-machine-cmd-into-access-policy")
	require.NoError(t, migration.Migrate(db))

	// 种类注册是应用启动行为；这里补注册以保证 Serve 校验口径一致
	require.NoError(t, registerMachineCmdKindForTest())
	var policies []accessentity.PolicyRecord
	require.NoError(t, db.Find(&policies).Error)
	require.Len(t, policies, 1)
	require.NoError(t, policies[0].Validate())
}

// migrationCmdPatternCodec 迁移测试用的 machine.command 编解码（等价于 machine 模块注册的 codec）。
// 迁移包不能 import machine/application（装配依赖会在 init 期拉起重依赖），
// 这里按同一契约实现最小解码/编译；两边行为漂移由 machine 包的单测兜底。
type migrationCmdPatternCodec struct{}

func (migrationCmdPatternCodec) Decode(fields accessentity.PatternFields) (accessentity.PatternValue, error) {
	cleaned, err := accessentity.DecodePatternFields(fields, "regex")
	if err != nil {
		return nil, err
	}
	regex := cleaned["regex"]
	if strings.TrimSpace(regex) == "" {
		return nil, accessentity.PatternFieldRequiredError("regex")
	}
	return regex, nil
}

func (migrationCmdPatternCodec) Encode(value accessentity.PatternValue) accessentity.PatternFields {
	regex, _ := value.(string)
	if regex == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"regex": regex}
}

func (migrationCmdPatternCodec) Compile(_ *accessentity.ObjectKind, value accessentity.PatternValue) accessentity.CompiledPattern {
	regex, _ := value.(string)
	return accessentity.CompiledPattern{Display: regex, Normalized: regex, Tail: regex}
}

func (migrationCmdPatternCodec) Legacy(raw string) accessentity.PatternFields {
	if raw == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"regex": raw}
}

// registerMachineCmdKindForTest 按机器模块的声明注册种类（等价于装配期 RegisterAccessKinds）。
//
// 迁移包不能 import machine/application（装配依赖会在 init 期拉起重依赖），
// 这里按同一契约手动声明；两边声明漂移由 machine 包的注册测试兜底。
func registerMachineCmdKindForTest() error {
	accessentity.EnsureKind(&accessentity.ObjectKind{
		Key:           "machine.command",
		Parent:        []int8{1},
		Actions:       []accessentity.Action{accessentity.ActionExec},
		DefaultEffect: accessentity.DefaultDefer,
		Matcher:       accessentity.MatchRegex,
		FilterMode:    accessentity.FilterNone,
		Pattern: accessentity.PatternSpec{
			Fields:        []accessentity.PatternField{{Key: "regex"}},
			MatcherLocked: true,
			Codec:         migrationCmdPatternCodec{},
			CodecKey:      "machine.command",
		},
	})
	return nil
}
