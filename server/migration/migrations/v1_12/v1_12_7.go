package v112

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	accessentity "mayfly-go/internal/access/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/migration/migrations/migrationx"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// v1127 v1.12.7 批次：对象级授权策略落地，并把 db 表/列 ACL 与机器命令规则统一到该策略表。
//
// 迁移包括：建表（含行级谓词列）、存量 ACL 与命令规则搬迁并退役旧权限、作用域分组与启用/禁用状态列、
// 策略配置页菜单（挂「资源」顶层目录，存量库从「系统管理」挪过去）。
// 行级谓词列随建表一次到位，不再单开一条「补列」迁移——同一个实体两次 AutoMigrate
// 是纯冗余，而批次内多一条 ID 就多一条要长期记账的记录。
//
// 授权策略菜单的落点：菜单目录结构与页面语义保持一致——策略的作用域就是资源树节点、对象种类来自
// 机器/DB/集合等资源域，同目录还有团队（策略主体之一）与授权凭证，故挂「资源」（menu.tag, id=93）下。
const (
	accessPolicyMenuId = 1789210000

	// 资源顶层菜单（menu.tag）与其 ui_path 前缀：子菜单 ui_path 必须落在父前缀下，
	// 父节点停用/移动时按 ui_path 前缀级联整棵子树的逻辑才认得到这条菜单
	resourceMenuId     = 93
	resourceMenuUiPath = "Tag3fhad/AclPo1cy/"
	resourceMenuWeight = 20000001

	// 上一版菜单种子落在「系统管理」下的旧位置：存量库升级时按这组旧值精确匹配后再挪
	legacySystemMenuId           = 4
	legacyAccessPolicyMenuUiPath = "Xlqig32x/AclPo1cy/"

	// 菜单 meta.component 声明的页面路径：种子直接写当前目录 views/ops/tag/access-policy。
	// 早期种子曾写成旧目录 views/system/access-policy，故保留下面的 component 迁移
	// 把已按旧种子装过的存量库改到当前目录。
	legacyAccessPolicyMenuComponent = "system/access-policy/AccessPolicyList"
	accessPolicyMenuComponent       = "ops/tag/access-policy/AccessPolicyList"
)

func v1127() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{
			// 对象级授权策略：表/列/集合等子资源没有自己的实体表与稳定 code，不能挂资源树，
			// 由本表按「作用域 + 对象种类 + 名字模式 + 主体」承载。首次建表由 AutoMigrate 完成，
			// 对已存在表幂等；策略行由配置面写入，迁移不预置任何规则（预置规则会在升级瞬间
			// 改变存量环境的授权面）。
			ID: "v1.12.7-access-resource-policy",
			Migrate: func(tx *gorm.DB) error {
				return tx.AutoMigrate(&accessentity.PolicyRecord{})
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// db 表/列 ACL 统一到对象级策略：存量规则按库编码展开成 db.table / db.column 策略，
			// 随后删除两张 ACL 表——规则不再有第二份存储，判定只剩 access 门面一条链。
			// 幂等：ACL 表不存在（新装或已迁过）直接跳过；同模式策略已存在则不重复插入。
			ID:       "v1.12.7-db-acl-into-access-policy",
			Migrate:  unifyDbAclIntoAccessPolicy,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 机器命令规则并入对象级策略：旧「命令过滤规则」（按标签挂机器/凭证的 regex 列表）
			// 每条启用规则按其关联标签路径展开成 machine.command deny 策略，随后删除旧表与关联行。
			// 幂等：旧表不存在（新装或已迁过）直接跳过；同作用域同模式的策略已存在则不重复插入。
			ID:       "v1.12.7-machine-cmd-into-access-policy",
			Migrate:  unifyMachineCmdIntoAccessPolicy,
			Rollback: migrationx.NoopRollback,
		},
		{
			// 旧命令配置的按钮权限退役：与上面的数据搬迁拆成两条——权限资源的存在与否不取决于旧表
			// 还在不在（旧表可能已被更早的升级删掉），收在同一事务里会让这种库永不清理。
			ID: "v1.12.7-retire-machine-cmd-permissions",
			Migrate: func(tx *gorm.DB) error {
				return retireCmdConfPermissions(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 策略表支持「一条规则挂多个资源节点」：加作用域分组与组代表行两列，
			// 并把已写入的策略回填成各自一组（必须排在两条数据搬迁之后，否则它们插的行拿不到组标识）。
			ID: "v1.12.7-policy-scope-group",
			Migrate: func(tx *gorm.DB) error {
				return addPolicyScopeGroup(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 策略启用/禁用状态列：本批首条迁移的 AutoMigrate 只会给「新装库建表」或「同一进程重跑该迁移」
			// 的库补列，而 gormigrate 按 ID 记账，已跑过建表迁移的库不会再跑一次 AutoMigrate——
			// 因此新列必须在这里显式补，否则升级后所有策略查询都会因缺列报错。
			ID: "v1.12.7-access-policy-status",
			Migrate: func(tx *gorm.DB) error {
				return addPolicyStatus(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 授权策略配置页挂到「资源」顶层菜单：策略的作用域是资源树节点、对象种类来自各资源域，
			// 同目录下还放着团队（策略主体之一）与授权凭证。菜单行不向任何角色授予（故不走
			// InsertResourcesWithRole）：页面由专用权限码控制、默认不授 COMMON 基线，管理员按需
			// 在授权树显式分配给普通角色。
			ID: "v1.12.7-access-policy-menu",
			Migrate: func(tx *gorm.DB) error {
				return migrationx.InsertResource(tx, migrationx.Resource(
					accessPolicyMenuId, resourceMenuId, resourceMenuUiPath, 1, "menu.accessPolicy", "access-policies", resourceMenuWeight,
					fmt.Sprintf(`{"component":%q,"icon":"Lock","isKeepAlive":true,"routeName":"AccessPolicyList"}`, accessPolicyMenuComponent),
				))
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 已跑过上一版菜单种子的存量库：gormigrate 按 ID 记账不会重跑种子，必须按旧位置精确匹配后
			// 把菜单从「系统管理」挪到「资源」下。只挪「仍在旧种子位置且未删除」的行——管理员手工挪走
			// 或删掉（软删）的已经是用户的选择，不替用户改回去。
			ID: "v1.12.7-access-policy-menu-relocate",
			Migrate: func(tx *gorm.DB) error {
				return tx.Table("t_sys_resource").
					Where("id = ? AND pid = ? AND ui_path = ? AND is_deleted = 0",
						accessPolicyMenuId, legacySystemMenuId, legacyAccessPolicyMenuUiPath).
					UpdateColumns(map[string]any{
						"pid": resourceMenuId, "ui_path": resourceMenuUiPath, "weight": resourceMenuWeight,
						"modifier_id": 1, "modifier": "admin", "update_time": time.Now(),
					}).Error
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 对象名模式结构化 JSON 化：v1.12.7 早期版本（含本批前几条数据搬迁）把 pattern 存成扁平字符串
			// （如 t_order.phone / rm\s+-rf）。配置面与判定链已改为结构化字段（见 PatternFields / PatternCodec）：
			// 这里把 pattern 列扩为 text（JSON 可能超过 255）并把存量串按 object_kind 拆成 JSON 对象。
			// 幂等：已是合法 JSON 对象的行跳过；空模式跳过；重跑不改任何行。
			ID: "v1.12.7-policy-pattern-json",
			Migrate: func(tx *gorm.DB) error {
				return convertPolicyPatternsToJSON(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 授权策略页面源码目录与菜单归属对齐（views/system → views/ops/tag/access-policy）：
			// 前端按 meta.routeName 取组件，meta.component 只是声明，但留着指向已不存在目录的路径
			// 会让后来人按它找不到页面，故按旧值精确匹配后改写。
			// 幂等：只改仍是旧路径的行，管理员手工改过或已删除的行不动，重跑不再命中。
			ID: "v1.12.7-access-policy-menu-component",
			Migrate: func(tx *gorm.DB) error {
				return rewriteAccessPolicyMenuComponent(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
	}
}

// rewriteAccessPolicyMenuComponent 把授权策略菜单的 meta.component 改到源码当前所在目录。
//
// meta 在各方言都是文本列：读出后在 Go 侧改 JSON 再写回，不用任何方言的 JSON 函数。
// 只认精确旧值：菜单可被管理员改过（换组件、加字段），整串覆盖会抹掉这些改动。
func rewriteAccessPolicyMenuComponent(tx *gorm.DB) error {
	var rows []struct {
		Id   int64  `gorm:"column:id"`
		Meta string `gorm:"column:meta"`
	}
	if err := tx.Table("t_sys_resource").Select("id, meta").
		Where("id = ? AND is_deleted = 0", accessPolicyMenuId).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		meta := map[string]any{}
		// 空值或非法 JSON 不是本次要修的对象：迁移不该把存量脏数据当成自己的故障
		if row.Meta == "" || json.Unmarshal([]byte(row.Meta), &meta) != nil {
			continue
		}
		if meta["component"] != legacyAccessPolicyMenuComponent {
			continue
		}
		meta["component"] = accessPolicyMenuComponent
		next, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		if err := tx.Table("t_sys_resource").Where("id = ?", row.Id).UpdateColumns(map[string]any{
			"meta": string(next), "modifier_id": 1, "modifier": "admin", "update_time": time.Now(),
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// tableAclRow 旧表级 ACL 行。
//
// 必须与 columnAclRow 分开声明：两张表列不同构（表级有 effect、列级有 column_name），
// 共用一个结构体会让 GORM 对缺失的列也发进 SELECT，升级时直接报 Unknown column。
type tableAclRow struct {
	DbId    uint64 `gorm:"column:db_id"`
	Table   string `gorm:"column:table_name"`
	Effect  int8   `gorm:"column:effect"`
	RoleIds string `gorm:"column:role_ids"`
	Remark  string `gorm:"column:remark"`
}

// columnAclRow 旧列级 ACL 行（无 effect 列：列级只有 deny 一种语义）
type columnAclRow struct {
	DbId    uint64 `gorm:"column:db_id"`
	Table   string `gorm:"column:table_name"`
	Column  string `gorm:"column:column_name"`
	RoleIds string `gorm:"column:role_ids"`
	Remark  string `gorm:"column:remark"`
}

// machineCmdConfRow 旧机器命令过滤规则行。
//
// Cmds 按库里的存储形态取原文（JSON 数组字符串）：迁移不得依赖会被改写的实体，
// 也不能假设 serializer 已经拆包。
type machineCmdConfRow struct {
	Id     uint64 `gorm:"column:id"`
	Name   string `gorm:"column:name"`
	Cmds   []byte `gorm:"column:cmds"`
	Status int8   `gorm:"column:status"`
	Remark string `gorm:"column:remark"`
}

// inactiveCmdPattern 不可编译的历史表达式迁成「全命中」正则：
// 旧 RunCmd 链路对编不动的规则按命中处理（宁拦不放），迁移必须保留这个方向，
// 不能因为表达式坏了就把整条管控规则丢掉。
const inactiveCmdPattern = `(?s).*`

// policyRecordExists 迁移幂等判据：同作用域/对象/模式/效果/主体是否已有策略行。
//
// 效果与主体必须参与判等：同一模式既可能配 deny(all) 也可能配 allow(role)，
// 只按 pattern 去重会在升级时把其中一条吞掉，静默改变存量授权面。
func policyRecordExists(tx *gorm.DB, scopeType int8, scopeRef, objectKind, patternJSON, effect, subjectType string, subjectIds []uint64) (bool, error) {
	var rows []struct {
		SubjectIds sql.NullString `gorm:"column:subject_ids"`
	}
	if err := tx.Table("t_resource_policy").
		Select("subject_ids").
		Where("scope_type = ? AND scope_ref = ? AND object_kind = ? AND pattern = ? AND effect = ? AND subject_type = ? AND is_deleted = 0",
			scopeType, scopeRef, objectKind, patternJSON, effect, subjectType).
		Find(&rows).Error; err != nil {
		return false, err
	}
	if subjectType == string(accessentity.SubjectAll) {
		return len(rows) > 0, nil
	}
	for _, row := range rows {
		var existing []uint64
		if jobErr := json.Unmarshal([]byte(row.SubjectIds.String), &existing); jobErr != nil {
			continue
		}
		if sameUint64Set(existing, subjectIds) {
			return true, nil
		}
	}
	return false, nil
}

func sameUint64Set(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	sa, sb := slices.Clone(a), slices.Clone(b)
	slices.Sort(sa)
	slices.Sort(sb)
	return slices.Equal(sa, sb)
}

// unifyMachineCmdIntoAccessPolicy 把机器命令过滤规则迁移成 machine.command 策略并删除旧表。
//
// 迁移口径（与本批 db ACL 一致）：
//   - 作用域：规则关联的标签路径（机器节点 / 凭证节点 / 标签），沿子树覆盖；多个路径展开成多行
//     并共享一个作用域分组（旧 UI 就是一条规则勾选多台机器/凭证，不能迁成互不相干的几条）；
//   - 对象名模式：每条命令正则一行策略，匹配器 = regex；
//   - 效果固定 deny（旧语义命中即拒绝），主体固定全员（旧规则没有主体维度）；
//   - 禁用规则不迁（旧语义下本就不生效），无关联标签的规则不迁（旧统计口径下也不会命中）。
func unifyMachineCmdIntoAccessPolicy(tx *gorm.DB) error {
	migrator := tx.Migrator()
	if !migrator.HasTable("t_machine_cmd_conf") {
		return nil
	}
	// 早期 v1.12.7 开发库可能已记录首条建表迁移却缺后续新增列（scope_group/scope_head/status）：
	// 本迁移写入的记录带分组列，且后续分组/状态迁移排在其后，先对齐表结构再搬迁，避免缺列失败。
	if err := tx.AutoMigrate(&accessentity.PolicyRecord{}); err != nil {
		return err
	}

	// 关联关系不在时就只剩空载表，仍然执行删表，避免留下无主的旧面
	var confs []machineCmdConfRow
	if err := tx.Table("t_machine_cmd_conf").Where("is_deleted = 0").Find(&confs).Error; err != nil {
		return err
	}

	insertPolicy := func(scopeRef, pattern, remark, group string, head int8) error {
		patternFields := accessentity.PatternFields{"regex": pattern}
		patternJSON, err := json.Marshal(patternFields)
		if err != nil {
			return err
		}
		exists, err := policyRecordExists(tx, int8(tagentity.TagTypeMachine), scopeRef, "machine.command", string(patternJSON),
			string(accessentity.EffectDeny), string(accessentity.SubjectAll), nil)
		if err != nil {
			return err
		}
		if exists {
			return nil
		}
		record := &accessentity.PolicyRecord{
			ScopeType:   int8(tagentity.TagTypeMachine),
			ScopeRef:    scopeRef,
			ScopeGroup:  group,
			ScopeHead:   head,
			ObjectKind:  "machine.command",
			Pattern:     patternFields,
			Matcher:     accessentity.MatchRegex,
			SubjectType: string(accessentity.SubjectAll),
			Actions:     []accessentity.Action{accessentity.ActionExec},
			Effect:      accessentity.EffectDeny,
			Remark:      remark,
		}
		// 审计字段不由 GORM hook 填充（FillBaseInfo 是应用层显式调用）：传 nil 即「无操作者上下文」
		record.FillBaseInfo(nil)
		return tx.Create(record).Error
	}

	for _, conf := range confs {
		if conf.Status != 1 {
			continue
		}
		var patterns []string
		if err := json.Unmarshal(conf.Cmds, &patterns); err != nil || len(patterns) == 0 {
			continue
		}
		scopeRefs, err := machineCmdConfTagPaths(tx, conf.Id)
		if err != nil {
			return err
		}
		if len(scopeRefs) == 0 {
			continue
		}
		for patternIdx, raw := range patterns {
			pattern, remark := raw, conf.Name
			if err := accessentity.ValidateRegexPattern(raw); err != nil {
				// 旧链路对不可编译表达式按命中处理，这里保留同方向并注明原表达式
				pattern = inactiveCmdPattern
				remark = conf.Name + " (inactive legacy pattern: " + raw + ")"
			}
			if len(remark) > 250 {
				remark = remark[:250]
			}
			// 同一条旧规则的同一个模式 = 新模型里的一条规则，作域取全部关联节点
			group := fmt.Sprintf("mc%d-%d", conf.Id, patternIdx)
			for scopeIdx, scopeRef := range scopeRefs {
				head := int8(0)
				if scopeIdx == 0 {
					head = 1
				}
				if err := insertPolicy(scopeRef, pattern, remark, group, head); err != nil {
					return err
				}
			}
		}
	}

	// 旧关联行先清再删表：判断其它模块是否还引用 relate_type=2 时不应该再命中机器命令
	if err := tx.Exec("DELETE FROM t_tag_tree_relate WHERE relate_type = ?", int(tagentity.TagRelateTypeMachineCmd)).Error; err != nil {
		return err
	}
	// DDL 等元数据锁在 MySQL 上没有超时（同 unifyDbAclIntoAccessPolicy）
	if tx.Dialector.Name() == "mysql" {
		if err := tx.Exec("SET SESSION lock_wait_timeout = 10").Error; err != nil {
			return err
		}
	}
	// 删表必须走事务连接（tx.Exec）：Migrator 的 DDL 会在独立连接执行，
	// 而本迁移在事务内 SELECT 过旧表，同表 DROP 会在两条连接间等自己的元数据锁
	return tx.Exec("DROP TABLE IF EXISTS t_machine_cmd_conf").Error
}

// addPolicyScopeGroup 给策略表加「作用域分组 + 组代表行」两列并回填历史数据。
//
// 一条规则要能挂多个资源节点，但判定侧靠 `scope_ref IN (对象祖先路径)` 走复合索引取候选，
// 因此存储必须拆成 N 行，配置面再按组聚合。历史数据每条自成一组（它们本来就只挂一个节点）。
//
// 回填后还要修一次组不变式（每组恰好一行 scope_head=1）：同批的数据搬迁迁移是幂等的，
// 重跑时部分行会因“已存在”跳过插入，若只靠插入时的 head 标记，会出现整组无代表行而在
// 按规则分页的列表里看不见。
func addPolicyScopeGroup(tx *gorm.DB) error {
	migrator := tx.Migrator()
	for _, column := range []string{"ScopeGroup", "ScopeHead"} {
		if migrationx.ModelHasColumn(tx, &accessentity.PolicyRecord{}, column) {
			continue
		}
		// 本批首条迁移已 AutoMigrate 建表，新列在这里一次补齐（不拆成两条迁移 ID）
		if err := migrator.AddColumn(&accessentity.PolicyRecord{}, column); err != nil {
			return err
		}
	}

	// 软删行不参与分组回填与代表行计算：已删行若拿到较小编号会被选成 head，
	// 使同组仍存活的策略在按代表行分页的列表里整体消失
	var blankIds []uint64
	if err := tx.Model(&accessentity.PolicyRecord{}).Where("scope_group = '' AND is_deleted = 0").Pluck("id", &blankIds).Error; err != nil {
		return err
	}
	for _, id := range blankIds {
		if err := tx.Model(&accessentity.PolicyRecord{}).Where("id = ?", id).
			Updates(map[string]any{"scope_group": fmt.Sprintf("g%d", id), "scope_head": 1}).Error; err != nil {
			return err
		}
	}

	var groups []string
	if err := tx.Model(&accessentity.PolicyRecord{}).Where("is_deleted = 0").Distinct().Pluck("scope_group", &groups).Error; err != nil {
		return err
	}
	for _, group := range groups {
		if group == "" {
			continue
		}
		// 先清后置而不是写 CASE WHEN：把同表子查询嵌进 UPDATE 在 MySQL 上是 1093 错误，
		// 而派生表包装又要逐方言调；取回最小 id 再按主键更新是最短且全方言一致的做法。
		var headId uint64
		if err := tx.Model(&accessentity.PolicyRecord{}).Where("scope_group = ? AND is_deleted = 0", group).
			Select("MIN(id)").Scan(&headId).Error; err != nil {
			return err
		}
		if headId == 0 {
			continue
		}
		if err := tx.Model(&accessentity.PolicyRecord{}).Where("scope_group = ? AND is_deleted = 0", group).
			Update("scope_head", 0).Error; err != nil {
			return err
		}
		if err := tx.Model(&accessentity.PolicyRecord{}).Where("id = ?", headId).
			Update("scope_head", 1).Error; err != nil {
			return err
		}
	}
	return nil
}

// addPolicyStatus 补 status 列并把「未指定」(0) 回填成启用。
//
// 回填而不是留着 0：判定侧把 0 读成启用（见 PolicyRecord.Enabled），但配置面的状态列要按
// 显式取值渲染，「只看启用」的筛选也按取值匹配；库里留着 0 会让一条实际生效的规则在界面上
// 显示成空白项。幂等：列已存在则跳过加列，UPDATE 只命中 status=0 的行，重跑影响 0 行。
func addPolicyStatus(tx *gorm.DB) error {
	migrator := tx.Migrator()
	if !migrationx.ModelHasColumn(tx, &accessentity.PolicyRecord{}, "Status") {
		if err := migrator.AddColumn(&accessentity.PolicyRecord{}, "Status"); err != nil {
			return err
		}
	}
	return tx.Model(&accessentity.PolicyRecord{}).Where("status = ?", 0).
		Update("status", accessentity.PolicyStatusEnabled).Error
}

// cmdConfPermissionCodes 旧「命令配置」的按钮权限码（新装 seed 已不再包含，存量库由迁移退役）
var cmdConfPermissionCodes = []string{"cmdconf:save", "cmdconf:del"}

// retireCmdConfPermissions 逻辑删除旧命令配置的按钮权限及其角色关联。
//
// 接口与页面都已删除，权限资源留着就是角色授权树里两个永不生效的幽灵按钮（授权面与能力面分叉）。
// 删除方式与基座一致走逻辑删除（资源实体 LogicDelete=true）：这里的差异只在「谁执行删除」，
// 改成物理删会让同一张表存在两种删除语义，而配置面查询本就自动附加 is_deleted = 0，
// 软删同样能把幽灵节点从授权树里消掉。
// 先收角色关联再删资源：只删资源会留下指向不存在资源的授权行，
// 角色授权保存时会被当成非法资源 id 报错。资源不存在或已软删时影响 0 行，幂等。
func retireCmdConfPermissions(tx *gorm.DB) error {
	var resourceIds []uint64
	if err := tx.Table("t_sys_resource").
		Where("code IN ? AND is_deleted = 0", cmdConfPermissionCodes).
		Pluck("id", &resourceIds).Error; err != nil {
		return err
	}
	if len(resourceIds) == 0 {
		return nil
	}
	now := time.Now()
	if err := tx.Table("t_sys_role_resource").
		Where("resource_id IN ? AND is_deleted = 0", resourceIds).
		Updates(map[string]any{"is_deleted": 1, "delete_time": now}).Error; err != nil {
		return err
	}
	return tx.Table("t_sys_resource").
		Where("code IN ? AND is_deleted = 0", cmdConfPermissionCodes).
		Updates(map[string]any{"is_deleted": 1, "delete_time": now, "update_time": now, "modifier_id": 1, "modifier": "admin"}).Error
}

// machineCmdConfTagPaths 命令规则关联的标签路径（过滤软删行：已删挂载不应再生成策略）
func machineCmdConfTagPaths(tx *gorm.DB, confId uint64) ([]string, error) {
	var paths []string
	err := tx.Table("t_tag_tree_relate AS r").
		Joins("JOIN t_tag_tree AS t ON t.id = r.tag_id").
		Where("r.relate_type = ? AND r.relate_id = ? AND r.is_deleted = 0 AND t.is_deleted = 0", int(tagentity.TagRelateTypeMachineCmd), confId).
		Order("t.code_path").
		Pluck("t.code_path", &paths).Error
	if err != nil {
		return nil, err
	}
	return paths, nil
}

// unifyDbAclIntoAccessPolicy 把 db 表/列 ACL 迁移成对象级策略并删除旧表。
//
// 迁移口径（与数据面判定一致）：
//   - 作用域：库记录编码（tag 资源类型 22）+ 精确匹配；
//   - 表策略：模式 = 归一化表名；列策略：模式 = 表名.列名；
//   - 主体：RoleIds 为空 = 全员（all），否则 = 角色（role）；
//   - 效果：表级 2 → allow（触发白名单作用域），其余 → deny；列级只有 deny。
func unifyDbAclIntoAccessPolicy(tx *gorm.DB) error {
	migrator := tx.Migrator()
	hasTableAcl := migrator.HasTable("t_db_table_acl")
	hasColumnAcl := migrator.HasTable("t_db_column_acl")
	if !hasTableAcl && !hasColumnAcl {
		return nil
	}
	// 早期 v1.12.7 开发库可能已记录首条建表迁移却缺后续新增列或 pattern 仍为窄字符列：
	// 数据搬迁排在新列/列扩容迁移之前，先对齐表结构再搬迁，避免写入失败或截断。
	if err := tx.AutoMigrate(&accessentity.PolicyRecord{}); err != nil {
		return err
	}

	// 标识符两侧可剥离的空白与引用符集合（与数据面 aclTableKey / aclColumnKey 同口径）
	const identifierTrim = " \t\r\n`\"'[]"
	normalizeTable := func(name string) string {
		name = strings.Trim(name, identifierTrim)
		if idx := strings.LastIndex(name, "."); idx >= 0 {
			name = name[idx+1:]
		}
		return strings.ToLower(strings.Trim(name, identifierTrim))
	}
	normalizeColumn := func(name string) string {
		return strings.ToLower(strings.Trim(name, identifierTrim))
	}
	// parseRoleIds 解析旧规则的角色主体清单：空值/空数组表示全员（ok=true, ids=nil）；
	// 解析失败返回 ok=false，由调用方按效果保守处理，不能把坏数据当成全员放宽。
	parseRoleIds := func(raw string) (ids []uint64, ok bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "null" {
			return nil, true
		}
		var parsed []uint64
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, false
		}
		return parsed, true
	}
	dbCode := func(dbId uint64) (string, error) {
		var codes []string
		if err := tx.Table("t_db").Where("id = ? AND is_deleted = 0", dbId).Limit(1).Pluck("code", &codes).Error; err != nil {
			return "", err
		}
		if len(codes) == 0 {
			return "", nil
		}
		return codes[0], nil
	}
	insertPolicy := func(scopeRef, kind string, pattern accessentity.PatternFields, effect string, roleIds []uint64, remark string) error {
		patternJSON, err := json.Marshal(pattern)
		if err != nil {
			return err
		}
		subjectType := string(accessentity.SubjectAll)
		if len(roleIds) > 0 {
			subjectType = string(accessentity.SubjectRole)
		}
		exists, err := policyRecordExists(tx, int8(tagentity.TagTypeDb), scopeRef, kind, string(patternJSON), effect, subjectType, roleIds)
		if err != nil {
			return err
		}
		if exists {
			return nil
		}
		record := &accessentity.PolicyRecord{
			ScopeType:   int8(tagentity.TagTypeDb),
			ScopeRef:    scopeRef,
			ObjectKind:  kind,
			Pattern:     pattern,
			Matcher:     accessentity.MatchExact,
			Effect:      accessentity.Effect(effect),
			SubjectType: subjectType,
			Remark:      remark,
		}
		if len(roleIds) > 0 {
			record.SubjectIds = roleIds
		}
		// 审计字段不由 GORM hook 填充（FillBaseInfo 是应用层显式调用）：迁移里直接 Create
		// 会让 create_time 为 NULL 撞 NOT NULL。传 nil 即「无操作者上下文」，创建人回落系统账号。
		record.FillBaseInfo(nil)
		return tx.Create(record).Error
	}

	if hasTableAcl {
		var rows []tableAclRow
		if err := tx.Table("t_db_table_acl").Where("is_deleted = 0").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			code, err := dbCode(row.DbId)
			if err != nil {
				return err
			}
			if code == "" {
				continue
			}
			effect := "deny"
			if row.Effect == 2 {
				effect = "allow"
			}
			roleIds, ok := parseRoleIds(row.RoleIds)
			if !ok {
				if effect == "allow" {
					// 主体清单读不出来时不能把白名单扩成全员：跳过该 allow 行（fail-closed）
					continue
				}
				// deny 规则主体读不出来时按全员拒绝迁移，宁严勿松
				roleIds = nil
			}
			if err := insertPolicy(code, "db.table", accessentity.PatternFields{"table": normalizeTable(row.Table)}, effect, roleIds, row.Remark); err != nil {
				return err
			}
		}
	}
	if hasColumnAcl {
		var rows []columnAclRow
		if err := tx.Table("t_db_column_acl").Where("is_deleted = 0").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			code, err := dbCode(row.DbId)
			if err != nil {
				return err
			}
			if code == "" {
				continue
			}
			roleIds, ok := parseRoleIds(row.RoleIds)
			if !ok {
				// 列级只有 deny 语义：主体读不出来时按全员拒绝迁移（fail-closed）
				roleIds = nil
			}
			pattern := accessentity.PatternFields{"table": normalizeTable(row.Table), "column": normalizeColumn(row.Column)}
			if err := insertPolicy(code, "db.column", pattern, "deny", roleIds, row.Remark); err != nil {
				return err
			}
		}
	}

	// DDL 等元数据锁在 MySQL 上没有超时：旧版本实例还在跑时 DROP 会无限等待、
	// 启动静默卡死。给一个短超时，让升级失败变成一条可操作的错误（先停旧进程）。
	if tx.Dialector.Name() == "mysql" {
		if err := tx.Exec("SET SESSION lock_wait_timeout = 10").Error; err != nil {
			return err
		}
	}
	if hasTableAcl {
		// 删表必须走事务连接（tx.Exec）：Migrator 的 DDL 会在独立连接执行，
		// 而本迁移在事务内 SELECT 过旧表，同表 DROP 会在两条连接间等自己的元数据锁
		if err := tx.Exec("DROP TABLE IF EXISTS t_db_table_acl").Error; err != nil {
			return err
		}
	}
	if hasColumnAcl {
		if err := tx.Exec("DROP TABLE IF EXISTS t_db_column_acl").Error; err != nil {
			return err
		}
	}
	return nil
}

// convertPolicyPatternsToJSON 把存量扁平模式串按 object_kind 转成结构化 JSON 字段，并把列扩为 text。
//
// 迁移执行在 IOC 初始化之前（starter 先跑 OnDbReady 迁移再 InitIoc），资源模块的种类 codec
// 尚未注册：这里的拆分规则是历史形态的固定快照（不是对注册表的第二份实现）。
// 幂等：已是合法 JSON 对象的行跳过；空串跳过；重跑不改任何行。
func convertPolicyPatternsToJSON(tx *gorm.DB) error {
	migrator := tx.Migrator()
	if !migrator.HasTable("t_resource_policy") {
		return nil
	}
	// 列类型从 varchar(255) 扩为 text（JSON 可能超过 255）：SQLite 动态类型不会截断，无需改写。
	if tx.Dialector.Name() != "sqlite" {
		if err := migrator.AlterColumn(&accessentity.PolicyRecord{}, "Pattern"); err != nil {
			return err
		}
	}
	var rows []struct {
		Id         uint64
		ObjectKind string
		Pattern    string
	}
	if err := tx.Table("t_resource_policy").
		Select("id, object_kind, pattern").
		Order("id asc").
		Scan(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		raw := strings.TrimSpace(row.Pattern)
		if raw == "" {
			continue
		}
		// 已是合法 JSON 对象（含 {}）的行保持原样：只看能否解码，不要求非空，
		// 否则空对象会被当成旧扁平串重新包装。
		if strings.HasPrefix(raw, "{") {
			var existing map[string]string
			if json.Unmarshal([]byte(raw), &existing) == nil && existing != nil {
				continue
			}
		}
		fields := legacyPatternFields(row.ObjectKind, row.Pattern)
		if len(fields) == 0 {
			continue
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		if err := tx.Table("t_resource_policy").Where("id = ?", row.Id).
			UpdateColumn("pattern", string(encoded)).Error; err != nil {
			return err
		}
	}
	return nil
}

// legacyPatternFields 旧版扁平模式串 → 结构化字段（按已知历史种类的固定拆分规则）。
func legacyPatternFields(kind, raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	switch kind {
	case "db.table", "db.row":
		return map[string]string{"table": raw}
	case "db.column":
		return splitLegacyPatternPair(raw, "table", "column", false)
	case "mongo.collection":
		// Mongo 库名不能包含 '.'，集合名可以：必须按第一个点拆，
		// 按最后一个点拆会把 app.events.2024 错拆成 database=app.events
		return splitLegacyPatternPair(raw, "database", "collection", true)
	case "machine.command":
		return map[string]string{"regex": raw}
	default:
		return map[string]string{"value": raw}
	}
}

// splitLegacyPatternPair 把「上层.下层」旧串拆成两个字段；没有点或下层为空时整串归入下层字段。
// splitAtFirst=true 时按第一个点拆（下层可含点），否则按最后一个点拆（上层可含点）。
func splitLegacyPatternPair(raw, firstKey, secondKey string, splitAtFirst bool) map[string]string {
	idx := strings.LastIndex(raw, ".")
	if splitAtFirst {
		idx = strings.Index(raw, ".")
	}
	if idx >= 0 {
		first := strings.TrimSpace(raw[:idx])
		second := strings.TrimSpace(raw[idx+1:])
		if second != "" {
			fields := map[string]string{secondKey: second}
			if first != "" {
				fields[firstKey] = first
			}
			return fields
		}
	}
	return map[string]string{secondKey: raw}
}
