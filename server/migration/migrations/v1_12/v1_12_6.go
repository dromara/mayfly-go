package v112

import (
	"encoding/json"
	"time"

	flowapp "mayfly-go/internal/flow/application"
	machineentity "mayfly-go/internal/machine/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/migration/migrations/migrationx"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// danglingMenuRedirect 指向已下线子菜单的分组跳转：子菜单改名/下线后父级 redirect 会悬空，
// 前端解析出的绝对路径落不到任何路由，只能靠兜底改写并持续告警（界面不报错，没人会发现）。
// 分组本身没有页面时「不配 redirect」才是正常形态，所以这里直接清掉该 key。
type danglingMenuRedirect struct {
	// 菜单资源 id
	ResourceId int64
	// 需要清掉的 redirect 原值：只有当前值与它完全一致才改写，避免抹掉用户配的有效跳转
	Redirect string
}

// v1.12 下线了机器列表菜单（machines），/machine 分组的 redirect 因此悬空
var danglingMenuRedirects = []danglingMenuRedirect{
	{ResourceId: 2, Redirect: "machine/list"},
}

// dropDanglingMenuRedirects 清理悬空的分组 redirect，本身幂等：已清理过、被改成其它值或菜单行不存在的都跳过。
// meta 在各方言都是文本列，这里读出后在 Go 侧改 JSON 再写回，不使用任何方言的 JSON 函数。
func dropDanglingMenuRedirects(tx *gorm.DB) error {
	for _, dangling := range danglingMenuRedirects {
		var rows []struct{ Meta string }
		if err := tx.Table("t_sys_resource").Select("meta").Where("id = ? AND is_deleted = 0", dangling.ResourceId).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}

		meta := map[string]any{}
		// 空值或非法 JSON 不是本次要修的对象，跳过而不是报错：迁移不该把存量脏数据当成自己的故障
		if rows[0].Meta == "" || json.Unmarshal([]byte(rows[0].Meta), &meta) != nil {
			continue
		}
		if meta["redirect"] != dangling.Redirect {
			continue
		}
		delete(meta, "redirect")

		next, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		if err = tx.Table("t_sys_resource").Where("id = ?", dangling.ResourceId).UpdateColumns(map[string]any{
			"meta": string(next), "modifier_id": 1, "modifier": "admin", "update_time": time.Now(),
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// v1126 v1.12.6 批次迁移。
func v1126() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{
			// 机器探测配置与历史；仅基础查看权限随机器菜单继承，写操作必须显式授权。
			ID: "v1.12.6-machine-probes",
			Migrate: func(tx *gorm.DB) error {
				if err := tx.AutoMigrate(&machineentity.MachineProbe{}, &machineentity.MachineProbeCheck{}); err != nil {
					return err
				}
				resources := []migrationx.ResourceDef{
					migrationx.Resource(1795923686, 3, "12sSjal1/lskeiql1/ProbeBase/", 2, "menu.machineProbe", "machine:probe", 160000000, "null"),
					migrationx.Resource(1795923687, 3, "12sSjal1/lskeiql1/ProbeSave/", 2, "menu.machineProbeSave", "machine:probe:save", 161000000, "null"),
					migrationx.Resource(1795923688, 3, "12sSjal1/lskeiql1/ProbeDel/", 2, "menu.machineProbeDelete", "machine:probe:del", 162000000, "null"),
					migrationx.Resource(1795923689, 3, "12sSjal1/lskeiql1/ProbeRun/", 2, "menu.machineProbeRun", "machine:probe:run", 163000000, "null"),
				}
				for _, resource := range resources {
					if err := migrationx.InsertResource(tx, resource); err != nil {
						return err
					}
					if resource.Code == "machine:probe" {
						if err := migrationx.GrantResourceToParentRoles(tx, 3, resource.Id); err != nil {
							return err
						}
					}
				}
				return nil
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 一次性命令执行任务与独立权限；仅基础查看权限随机器菜单继承。
			ID: "v1.12.6-machine-exec-tasks",
			Migrate: func(tx *gorm.DB) error {
				if err := tx.AutoMigrate(&machineentity.MachineExecTask{}); err != nil {
					return err
				}
				resources := []migrationx.ResourceDef{
					migrationx.Resource(1795923690, 3, "12sSjal1/lskeiql1/TaskBase/", 2, "menu.machineTask", "machine:task", 170000000, "null"),
					migrationx.Resource(1795923691, 3, "12sSjal1/lskeiql1/TaskRun/", 2, "menu.machineTaskRun", "machine:task:run", 171000000, "null"),
					migrationx.Resource(1795923692, 3, "12sSjal1/lskeiql1/TaskDel/", 2, "menu.machineTaskDelete", "machine:task:del", 172000000, "null"),
				}
				for _, resource := range resources {
					if err := migrationx.InsertResource(tx, resource); err != nil {
						return err
					}
					if resource.Code == "machine:task" {
						if err := migrationx.GrantResourceToParentRoles(tx, 3, resource.Id); err != nil {
							return err
						}
					}
				}
				return nil
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// v1.12.5 把服务管理权限自动授给了机器菜单角色；原资源与授权降级为查看，
			// 写操作改用独立资源且不再继承，已升级库执行本迁移后同样收口。
			ID: "v1.12.6-machine-service-permission-split",
			Migrate: func(tx *gorm.DB) error {
				const (
					viewResourceId   = int64(1795923684)
					manageResourceId = int64(1795923693)
				)
				view := migrationx.Resource(viewResourceId, 3, "12sSjal1/lskeiql1/SvcMng01/", 2, "menu.machineServiceView", "machine:service:view", 150000000, "null")
				if err := migrationx.InsertResource(tx, view); err != nil {
					return err
				}
				// InsertResource 对已有未删除资源会跳过，需显式把旧 manage 定义改成 view。
				if err := tx.Table("t_sys_resource").Where("id = ?", viewResourceId).UpdateColumns(map[string]any{
					"name": view.Name, "code": view.Code, "weight": view.Weight,
					"modifier_id": 1, "modifier": "admin", "update_time": time.Now(),
				}).Error; err != nil {
					return err
				}
				if err := migrationx.GrantResourceToParentRoles(tx, 3, viewResourceId); err != nil {
					return err
				}
				manage := migrationx.Resource(manageResourceId, 3, "12sSjal1/lskeiql1/SvcMng02/", 2, "menu.machineServiceManage", "machine:service:manage", 151000000, "null")
				return migrationx.InsertResource(tx, manage)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// /machine 分组的 redirect 仍指向已下线的机器列表菜单，前端每次启动都要兜底改写并告警。
			// 新装库由 initdb 直接给出干净 meta，本迁移负责把存量库对齐同一形态。
			ID: "v1.12.6-machine-menu-redirect",
			Migrate: func(tx *gorm.DB) error {
				return dropDanglingMenuRedirects(tx)
			},
			Rollback: migrationx.NoopRollback,
		},
		{
			// 流程定义删除曾漏清两类绑定，历史环境的存量悬空会让 GetProcdefByCodePath 拿悬空 id
			// 取到软删行、报 record not found，fail-closed 把该标签路径下所有执行整体拒掉。
			// 只清悬空绑定（定义已软删或定义行不存在），指向存活定义的一律不动；UPDATE 条件
			// 命中才写、软删过的行不再命中，重跑零副作用。
			ID: "v1.12.6-flow-procdef-dangling-relate",
			Migrate: func(tx *gorm.DB) error {
				now := time.Now()
				// 悬空判据两段并集：定义行不存在（NOT IN 全表，含软删行），或定义行已软删
				if err := tx.Exec("UPDATE t_tag_tree_relate SET is_deleted = 1, delete_time = ? WHERE relate_type = ? AND is_deleted = 0 AND (relate_id NOT IN (SELECT id FROM t_flow_procdef) OR relate_id IN (SELECT id FROM t_flow_procdef WHERE is_deleted = 1))",
					now, tagentity.TagRelateTypeFlowDef).Error; err != nil {
					return err
				}
				return tx.Exec("UPDATE t_msg_tmpl_biz SET is_deleted = 1, delete_time = ? WHERE biz_type = ? AND is_deleted = 0 AND (biz_id NOT IN (SELECT id FROM t_flow_procdef) OR biz_id IN (SELECT id FROM t_flow_procdef WHERE is_deleted = 1))",
					now, flowapp.FlowTaskNotifyBizKey).Error
			},
			Rollback: migrationx.NoopRollback,
		},
	}
}
