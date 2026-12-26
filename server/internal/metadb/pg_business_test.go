package metadb

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	accessentity "mayfly-go/internal/access/domain/entity"
	accessrepo "mayfly-go/internal/access/domain/repository"
	accesspersistence "mayfly-go/internal/access/infra/persistence"
	agentopspersistence "mayfly-go/internal/agentops/infra/persistence"
	aipersi "mayfly-go/internal/ai/infra/persistence"
	alertentity "mayfly-go/internal/alert/domain/entity"
	alertrepo "mayfly-go/internal/alert/domain/repository"
	alertpersistence "mayfly-go/internal/alert/infra/persistence"
	authpersistence "mayfly-go/internal/auth/infra/persistence"
	dbpersistence "mayfly-go/internal/db/infra/persistence"
	filepersistence "mayfly-go/internal/file/infra/persistence"
	flowpersistence "mayfly-go/internal/flow/infra/persistence"
	labelpersistence "mayfly-go/internal/label/infra/persistence"
	machinepersistence "mayfly-go/internal/machine/infra/persistence"
	msgpersistence "mayfly-go/internal/msg/infra/persistence"
	resourceentity "mayfly-go/internal/resource/domain/entity"
	resourcerepo "mayfly-go/internal/resource/domain/repository"
	resourcepersistence "mayfly-go/internal/resource/infra/persistence"
	sysentity "mayfly-go/internal/sys/domain/entity"
	sysrepo "mayfly-go/internal/sys/domain/repository"
	syspersistence "mayfly-go/internal/sys/infra/persistence"
	tagpersistence "mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/migration"
	"mayfly-go/migration/migrations/migtest"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var registerIOCOnce sync.Once

// setupPostgresBusinessDB 在真实 PostgreSQL 临时库上跑完生产同款迁移，注册全部元数据仓储。
func setupPostgresBusinessDB(t *testing.T) *gorm.DB {
	t.Helper()
	adminDSN := os.Getenv(migtest.ItPostgresDSNEnv)
	if adminDSN == "" {
		t.Skipf("set %s to run postgres metadata business tests", migtest.ItPostgresDSNEnv)
	}

	// 将进程与数据库会话的时区都固定为 Asia/Shanghai，覆盖告警小时分桶等依赖本地时区的聚合。
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	previousLocal := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = previousLocal })

	db, drop := migtest.OpenPostgresTempDB(t, appendPostgresOption(adminDSN, "TimeZone=Asia/Shanghai"))
	t.Cleanup(func() {
		drop()
		global.Db = nil
	})
	require.NoError(t, migration.RunMigrations(db))

	previous := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = previous })

	registerIOCOnce.Do(func() {
		syspersistence.InitIoc()
		alertpersistence.InitIoc()
		accesspersistence.InitIoc()
		resourcepersistence.InitIoc()
		tagpersistence.InitIoc()
		aipersi.InitIoc()
		agentopspersistence.InitIoc()
		dbpersistence.InitIoc()
		flowpersistence.InitIoc()
		msgpersistence.InitIoc()
		machinepersistence.InitIoc()
		labelpersistence.InitIoc()
		authpersistence.InitIoc()
		filepersistence.InitIoc()
	})
	return db
}

func appendPostgresOption(dsn, option string) string {
	if strings.Contains(strings.ToLower(dsn), "timezone=") {
		return dsn
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "TimeZone=Asia/Shanghai"
	}
	return dsn + " " + option
}

func TestPostgresMetadataBusinessOperations(t *testing.T) {
	db := setupPostgresBusinessDB(t)
	ctx := context.Background()

	t.Run("sys", func(t *testing.T) {
		roleRepo := ioc.Get[sysrepo.Role]()
		accountRepo := ioc.Get[sysrepo.Account]()
		configRepo := ioc.Get[sysrepo.Config]()
		resourceRepo := ioc.Get[sysrepo.Resource]()
		accountRoleRepo := ioc.Get[sysrepo.AccountRole]()
		roleResourceRepo := ioc.Get[sysrepo.RoleResource]()
		syslogRepo := ioc.Get[sysrepo.Syslog]()

		role := &sysentity.Role{Name: "OpsTeam", Code: "OPS_TEAM", Status: 1, Type: int8(sysentity.RoleTypeSpecial)}
		role.FillBaseInfo(nil)
		require.NoError(t, roleRepo.Insert(ctx, role))
		require.NotZero(t, role.Id)

		// 模糊检索跨方言统一不区分大小写（MySQL/SQLite 既有行为，PostgreSQL 也必须一致）
		page, err := roleRepo.GetPageList(ctx, &sysentity.RoleQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "opsteam",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)
		require.Equal(t, role.Id, page.List[0].Id)

		page, err = roleRepo.GetPageList(ctx, &sysentity.RoleQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Code:      "ops_",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)

		account := &sysentity.Account{
			Name: "Postgres Tester", Username: "PgTester", Password: "x", Status: sysentity.AccountEnable,
		}
		account.FillBaseInfo(nil)
		require.NoError(t, accountRepo.Insert(ctx, account))
		accountPage, err := accountRepo.GetPageList(ctx, &sysentity.AccountQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Username:  "pgtester",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, accountPage.Total)
		require.Equal(t, account.Id, accountPage.List[0].Id)

		accountRole := &sysentity.AccountRole{
			AccountId: account.Id, RoleId: role.Id, CreateTime: ptrTime(time.Now()),
			CreatorId: 1, Creator: "admin",
		}
		accountRole.FillBaseInfo(nil)
		require.NoError(t, accountRoleRepo.Insert(ctx, accountRole))
		roleAccounts, err := accountRoleRepo.GetPageList(ctx, &sysentity.RoleAccountQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			RoleId:    role.Id,
			Username:  "PGTEST",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, roleAccounts.Total)
		require.Equal(t, account.Id, roleAccounts.List[0].AccountId)
		require.Equal(t, "Postgres Tester", roleAccounts.List[0].AccountName)
		require.Equal(t, sysentity.AccountEnable, roleAccounts.List[0].AccountStatus)

		loginProbe := new(sysentity.Account)
		require.NoError(t, accountRepo.GetByCond(ctx, model.NewModelCond(&sysentity.Account{Username: "admin"}).
			Columns("Id", "Username", "Status").Dest(loginProbe)))
		require.NotZero(t, loginProbe.Id)
		require.Equal(t, "admin", loginProbe.Username)

		var roleResources []struct {
			Id         uint64     `gorm:"column:id"`
			Name       string     `gorm:"column:name"`
			Creator    string     `gorm:"column:creator"`
			CreateTime *time.Time `gorm:"column:create_time"`
		}
		require.NoError(t, roleResourceRepo.GetRoleResources(ctx, 1, &roleResources))
		require.NotEmpty(t, roleResources)
		require.NotEmpty(t, roleResources[0].Creator)
		require.NotNil(t, roleResources[0].CreateTime, "raw SQL 别名统一 snake_case，PostgreSQL 折叠后仍可正确扫描")
		require.False(t, roleResources[0].CreateTime.IsZero())

		cfg := &sysentity.Config{
			Name: "Pg Test Config", Key: "PgCaseKey", Value: "v", Permission: "sys:config:edit,sys:config:query",
		}
		require.NoError(t, configRepo.Insert(ctx, cfg))
		cfgPage, err := configRepo.GetPageList(ctx, &sysentity.Config{
			Key: "pgcase", Permission: "sys:config:edit",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, cfgPage.Total)

		parent := &sysentity.Resource{
			Pid: 0, UiPath: "/pgtest/Parent", Type: 1, Status: 1, Code: "pgtest:parent", Name: "PGBusinessParent",
		}
		parent.FillBaseInfo(nil)
		require.NoError(t, resourceRepo.Insert(ctx, parent))
		child := &sysentity.Resource{
			Pid: int64(parent.Id), UiPath: "/pgtest/Parent/Child", Type: 2, Status: 1, Code: "pgtest:child", Name: "child",
		}
		child.FillBaseInfo(nil)
		require.NoError(t, resourceRepo.Insert(ctx, child))

		children, err := resourceRepo.GetChildren(ctx, "/PGTEST/parent")
		require.NoError(t, err)
		require.Len(t, children, 2, "ui_path 前缀查询必须与 MySQL/SQLite 一样大小写不敏感")

		require.NoError(t, resourceRepo.UpdateByUiPathLike(ctx, &sysentity.Resource{
			UiPath: "/PGTEST/PARENT", Status: -1,
		}))
		var disabled int64
		require.NoError(t, db.Model(&sysentity.Resource{}).
			Where("id IN ? AND status = -1", []uint64{parent.Id, child.Id}).Count(&disabled).Error)
		require.EqualValues(t, 2, disabled)

		var accountResources []sysentity.Resource
		require.NoError(t, resourceRepo.GetAccountResources(ctx, 1, &accountResources))
		require.NotEmpty(t, accountResources, "admin 的内置角色资源必须能通过联表查询返回")

		log := &sysentity.SysLog{Type: sysentity.SyslogTypeSuccess, Description: "PgStartedService", ReqParam: "{}", Resp: "ok"}
		require.NoError(t, syslogRepo.Insert(ctx, log))
		logPage, err := syslogRepo.GetPageList(ctx, &sysentity.SysLogQuery{
			PageParam:   model.PageParam{PageNum: 1, PageSize: 10},
			Description: "pgstarted",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, logPage.Total)
	})

	t.Run("alert", func(t *testing.T) {
		ruleRepo := ioc.Get[alertrepo.AlertRule]()
		eventRepo := ioc.Get[alertrepo.AlertEvent]()
		notifyPolicyRepo := ioc.Get[alertrepo.AlertNotifyPolicy]()
		escalationRepo := ioc.Get[alertrepo.AlertEscalation]()
		silenceRepo := ioc.Get[alertrepo.AlertSilence]()
		inhibitionRepo := ioc.Get[alertrepo.AlertInhibition]()
		notifyLogRepo := ioc.Get[alertrepo.AlertNotifyLog]()

		rule := &alertentity.AlertRule{
			Name: "CPU High PG", Status: alertentity.AlertRuleStatusEnable,
			Priority: alertentity.AlertPriorityCritical, Remark: "Prod Alert",
			ResourceType: 1, ScopeType: alertentity.AlertScopeResource, ScopeValue: "pg-res",
			Condition: &alertentity.AlertCondition{
				Operator: alertentity.ConditionOperatorAnd,
				Items:    []alertentity.ConditionItem{{Metric: "cpu_rate", Compare: "gt", Value: 80}},
			},
			NotifyConfig: &alertentity.AlertNotifyConfig{GroupWait: 30},
			EvalInterval: 60, TriggerCount: 1, RecoveryCount: 1,
			Labels: `{"env":"prod"}`,
		}
		rule.FillBaseInfo(nil)
		require.NoError(t, ruleRepo.Insert(ctx, rule))
		require.NotZero(t, rule.Id)

		gotRule := new(alertentity.AlertRule)
		require.NoError(t, db.First(gotRule, rule.Id).Error)
		require.Equal(t, alertentity.AlertPriorityCritical, gotRule.Priority)
		require.NotNil(t, gotRule.Condition)
		require.Equal(t, "cpu_rate", gotRule.Condition.Items[0].Metric)
		require.NotNil(t, gotRule.NotifyConfig)
		require.Equal(t, 30, gotRule.NotifyConfig.GroupWait)

		rulePage, err := ruleRepo.GetAlertRuleList(ctx, &alertentity.AlertRuleQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "cpu high",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, rulePage.Total)

		rule.Priority = alertentity.AlertPriorityCritical
		rule.Remark = ""
		require.NoError(t, ruleRepo.UpdateAllColumns(ctx, rule))
		gotRule = new(alertentity.AlertRule)
		require.NoError(t, db.First(gotRule, rule.Id).Error)
		require.Empty(t, gotRule.Remark)

		policy := &alertentity.AlertNotifyPolicy{
			Name: "Policy PG", Status: alertentity.AlertNotifyPolicyStatusEnable,
			ChannelIds: []uint64{1, 2}, ReceiverIds: []int64{10, 20}, RepeatInterval: 300, Remark: "Route Alerts",
		}
		policy.FillBaseInfo(nil)
		require.NoError(t, notifyPolicyRepo.Insert(ctx, policy))
		gotPolicy := new(alertentity.AlertNotifyPolicy)
		require.NoError(t, db.First(gotPolicy, policy.Id).Error)
		require.Equal(t, []uint64{1, 2}, gotPolicy.ChannelIds)
		require.Equal(t, []int64{10, 20}, gotPolicy.ReceiverIds)
		policyPage, err := notifyPolicyRepo.GetAlertNotifyPolicyList(ctx, &alertentity.AlertNotifyPolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "policy pg",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, policyPage.Total)

		escalation := &alertentity.AlertEscalation{
			Name: "Escalation PG", Status: alertentity.AlertEscalationStatusEnable, Remark: "Night Escalate",
			Rules: alertentity.EscalationRuleList{
				{DelayMinutes: 5, ChannelIds: []uint64{1}, ReceiverIds: []int64{2}},
			},
		}
		escalation.FillBaseInfo(nil)
		require.NoError(t, escalationRepo.Insert(ctx, escalation))
		gotEsc := new(alertentity.AlertEscalation)
		require.NoError(t, db.First(gotEsc, escalation.Id).Error)
		require.Len(t, gotEsc.Rules, 1)
		require.Equal(t, 5, gotEsc.Rules[0].DelayMinutes)

		now := time.Now()
		silence := &alertentity.AlertSilence{
			Name: "Silence PG", Status: alertentity.AlertSilenceStatusEnable,
			StartTime: model.NewJsonTime(now.Add(-time.Hour)), EndTime: model.NewJsonTime(now.Add(time.Hour)), Remark: "Maint Window",
		}
		silence.FillBaseInfo(nil)
		require.NoError(t, silenceRepo.Insert(ctx, silence))
		activeSilences, err := silenceRepo.ListActive(ctx)
		require.NoError(t, err)
		require.NotEmpty(t, activeSilences)

		inhibition := &alertentity.AlertInhibition{
			Name: "Inhibition PG", Status: alertentity.AlertInhibitionStatusEnable,
			Remark: "Suppress Child", SourceMatch: `{"role":"source"}`, TargetMatch: `{"role":"target"}`, Equal: `["host"]`,
		}
		inhibition.FillBaseInfo(nil)
		require.NoError(t, inhibitionRepo.Insert(ctx, inhibition))
		gotInh := new(alertentity.AlertInhibition)
		require.NoError(t, db.First(gotInh, inhibition.Id).Error)
		require.Equal(t, `{"role":"source"}`, gotInh.SourceMatch)

		first := now.Add(-2 * time.Hour)
		recoverTime := first.Add(90 * time.Second)
		recovered := &alertentity.AlertEvent{
			RuleId: rule.Id, RuleName: "CPU High PG", Priority: alertentity.AlertPriorityHigh,
			ResourceType: 1, ResourceCode: "pg-res", ResourceName: "PG Host",
			Status: alertentity.AlertEventStatusRecovered, Metric: "cpu_rate",
			FirstTriggerTime: first, LastTriggerTime: first, RecoverTime: &recoverTime,
			Labels: `{"env":"prod"}`,
		}
		recovered.FillBaseInfo(nil)
		require.NoError(t, eventRepo.Insert(ctx, recovered))

		firingFirst := now.Add(-90 * time.Minute)
		firing := &alertentity.AlertEvent{
			RuleId: rule.Id, RuleName: "CPU High PG", Priority: alertentity.AlertPriorityCritical,
			ResourceType: 1, ResourceCode: "pg-res", ResourceName: "PG Host",
			Status: alertentity.AlertEventStatusFiring, Metric: "cpu_rate",
			FirstTriggerTime: firingFirst, LastTriggerTime: firingFirst,
			Labels: `{"env":"prod"}`,
		}
		firing.FillBaseInfo(nil)
		require.NoError(t, eventRepo.Insert(ctx, firing))

		eventPage, err := eventRepo.GetAlertEventList(ctx, &alertentity.AlertEventQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "pg host",
		}, "id asc")
		require.NoError(t, err)
		require.EqualValues(t, 2, eventPage.Total)

		p0 := alertentity.AlertPriorityCritical
		eventPage, err = eventRepo.GetAlertEventList(ctx, &alertentity.AlertEventQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Priority:  &p0,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, eventPage.Total)
		require.Equal(t, firing.Id, eventPage.List[0].Id)

		statusCounts, err := eventRepo.CountGroupByStatus(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 1, statusCounts[alertentity.AlertEventStatusRecovered])
		require.EqualValues(t, 1, statusCounts[alertentity.AlertEventStatusFiring])

		require.NoError(t, notifyLogRepo.Create(ctx, &alertentity.AlertNotifyLog{
			EventId: firing.Id, ChannelId: 1, ChannelName: "email", Status: 1, SendTime: now,
		}))
		require.NoError(t, notifyLogRepo.Create(ctx, &alertentity.AlertNotifyLog{
			EventId: firing.Id, ChannelId: 1, ChannelName: "email", Status: 2, ErrorMsg: "smtp boom", SendTime: now,
		}))

		avgRecovery, err := eventRepo.GetAvgRecoveryTime(ctx)
		require.NoError(t, err)
		require.InDelta(t, 90, avgRecovery, 1)

		avgDelay, maxDelay, err := notifyLogRepo.GetSendDelay(ctx)
		require.NoError(t, err)
		require.InDelta(t, 5400, avgDelay, 2)
		require.InDelta(t, 5400, maxDelay, 2)

		trend, err := notifyLogRepo.GetHourlyTrend(ctx, now.Add(-time.Hour))
		require.NoError(t, err)
		wantHour := now.Truncate(time.Hour).Format("15:04")
		foundHour := false
		for _, point := range trend {
			if point.Hour == wantHour && point.Sent == 2 {
				require.EqualValues(t, 1, point.Success)
				require.EqualValues(t, 1, point.Failed)
				foundHour = true
			}
		}
		require.True(t, foundHour, "本地小时分桶 %s 必须包含当前发送记录", wantHour)

		rate, err := notifyLogRepo.GetSuccessRateSince(ctx, now.Add(-time.Hour))
		require.NoError(t, err)
		require.InDelta(t, 50, rate, 0.01)

		// 失败原因分组：列别名 reason/count 在 PostgreSQL 下可被正常扫描
		failReasons, err := notifyLogRepo.GetFailReasons(ctx, 10)
		require.NoError(t, err)
		require.Len(t, failReasons, 1)
		require.Equal(t, "smtp boom", failReasons[0].Reason)
		require.EqualValues(t, 1, failReasons[0].Count)

		// ORDER BY 中的 CASE WHEN + 方言秒差表达式在 PostgreSQL 下必须合法
		topByDuration, err := eventRepo.GetTopByDuration(ctx, 10)
		require.NoError(t, err)
		require.Len(t, topByDuration, 2)

		maxLvl, err := eventRepo.GetMaxEscalationLevel(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 0, maxLvl)

		// 活跃事件去重：同 rule+resource 已有 firing，应返回既有事件而非重复插入
		foundActive, err := eventRepo.FindActive(ctx, rule.Id, "pg-res")
		require.NoError(t, err)
		require.NotNil(t, foundActive)
		require.Equal(t, firing.Id, foundActive.Id)

		existing, alreadyActive, err := eventRepo.CreateIfNotActive(ctx, &alertentity.AlertEvent{
			RuleId: rule.Id, RuleName: "CPU High PG", Priority: alertentity.AlertPriorityCritical,
			ResourceType: 1, ResourceCode: "pg-res", ResourceName: "PG Host",
			Status: alertentity.AlertEventStatusFiring, Metric: "cpu_rate",
			FirstTriggerTime: now, LastTriggerTime: now, Labels: `{}`,
		})
		require.NoError(t, err)
		require.True(t, alreadyActive, "已存在活跃事件时第二个返回值必须为 true（命中既有事件）")
		require.NotNil(t, existing)
		require.Equal(t, firing.Id, existing.Id)

		activeEvents, err := eventRepo.FindActiveByRuleId(ctx, rule.Id)
		require.NoError(t, err)
		require.Len(t, activeEvents, 1)
		require.Equal(t, firing.Id, activeEvents[0].Id)

		// 保留期内不清理仍在保留窗口的已恢复事件（软删）
		cleaned, err := eventRepo.CleanupTerminal(ctx, 1)
		require.NoError(t, err)
		require.EqualValues(t, 0, cleaned)
	})

	t.Run("access", func(t *testing.T) {
		policyRepo := ioc.Get[accessrepo.Policy]()

		policy := &accessentity.PolicyRecord{
			ScopeType: 2, ScopeRef: "db_pg_1", ScopeGroup: "pg-group-1", ScopeHead: 1,
			ObjectKind: "table", Pattern: accessentity.PatternFields{"table": "t_order", "column": "phone"},
			Matcher: accessentity.MatchGlob, SubjectType: string(accessentity.SubjectAccount),
			SubjectIds: []uint64{1, 2}, Actions: []accessentity.Action{"query", "export"},
			Effect: accessentity.EffectDeny, Remark: "敏感列保护", Status: accessentity.PolicyStatusEnabled,
		}
		policy.FillBaseInfo(nil)
		require.NoError(t, policyRepo.Insert(ctx, policy))
		require.NotZero(t, policy.Id)

		got := new(accessentity.PolicyRecord)
		require.NoError(t, db.First(got, policy.Id).Error)
		require.Equal(t, []uint64{1, 2}, got.SubjectIds)
		require.Equal(t, []accessentity.Action{"query", "export"}, got.Actions)
		require.Equal(t, "t_order", got.Pattern["table"])

		page, err := policyRepo.PageRules(ctx, &accessentity.PolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "T_ORDER.GLOB",
		})
		require.NoError(t, err)
		require.EqualValues(t, 0, page.Total, "模式值 t_order 与 phone 同时命中才匹配，大小写不敏感")

		page, err = policyRepo.PageRules(ctx, &accessentity.PolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "T_ORDER.PHONE",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)

		page, err = policyRepo.PageRules(ctx, &accessentity.PolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Keyword:   "敏感列",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)

		candidates, err := policyRepo.ListCandidates(ctx, 2, "table", []string{"db_pg_1"})
		require.NoError(t, err)
		require.Len(t, candidates, 1)
	})

	t.Run("resource", func(t *testing.T) {
		resourceRepo := ioc.Get[resourcerepo.Resource]()
		attrDefRepo := ioc.Get[resourcerepo.AttrDef]()
		attrIndexRepo := ioc.Get[resourcerepo.AttrIndex]()
		typeStateRepo := ioc.Get[resourcerepo.TypeState]()

		res := &resourceentity.Resource{
			ResourcePublic: resourceentity.ResourcePublic{
				Type: 1, Code: "pg_res_1", Name: "Primary Pg DB", Variant: "postgres",
				Host: "10.0.0.1", Port: 5432, Status: resourceentity.StatusEnable,
				IdentityKey: "pg-identity-1", Remark: "业务库",
				ExtraData: model.ExtraData{Extra: map[string]any{"custom": map[string]any{"owner": "ops"}}},
			},
			SecretAttrs: `{"password":"cipher"}`,
		}
		res.FillBaseInfo(nil)
		require.NoError(t, resourceRepo.Insert(ctx, res))
		require.NotZero(t, res.Id)
		require.NoError(t, resourceRepo.UpdateStatus(ctx, res.Code, resourceentity.StatusDisable))

		list, total, err := resourceRepo.PageList(ctx, &resourcerepo.ResourceListCond{Keyword: "PRIMARY PG", PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, total)
		require.Len(t, list, 1)
		require.Equal(t, res.Code, list[0].Code)

		require.NoError(t, resourceRepo.SoftDelete(ctx, res.Code))
		var deleted resourceentity.Resource
		require.NoError(t, db.Where("code = ?", res.Code).First(&deleted).Error)
		require.Equal(t, model.ModelDeleted, deleted.IsDeleted)
		require.Equal(t, res.Id, deleted.AliveToken, "软删必须写 alive_token=id 退出身份唯一索引")
		require.Empty(t, deleted.SecretAttrs)

		// 同身份资源在软删后可重新录入（唯一索引冲突语义在 PostgreSQL 下可用）
		recreated := &resourceentity.Resource{
			ResourcePublic: resourceentity.ResourcePublic{
				Type: 1, Code: "pg_res_2", Name: "Recreated PG DB", Variant: "postgres",
				Host: "10.0.0.2", Port: 5432, Status: resourceentity.StatusEnable,
				IdentityKey: "pg-identity-1",
			},
		}
		recreated.FillBaseInfo(nil)
		require.NoError(t, resourceRepo.Insert(ctx, recreated))

		// 重复身份必须撞唯一索引，且 PostgreSQL 约束名可被识别
		duplicate := &resourceentity.Resource{
			ResourcePublic: resourceentity.ResourcePublic{
				Type: 1, Code: "pg_res_3", Name: "Duplicate", Variant: "postgres",
				Status: resourceentity.StatusEnable, IdentityKey: "pg-identity-1",
			},
		}
		duplicate.FillBaseInfo(nil)
		err = resourceRepo.Insert(ctx, duplicate)
		require.Error(t, err)
		require.Contains(t, err.Error(), "uniq_resource_identity")

		attrDef := &resourceentity.ResourceAttrDef{
			ResourceType: 1, AttrKey: "cpuCores", Label: "CPU Cores", DataType: resourceentity.AttrTypeDecimal,
			Required: true, Searchable: true, ListVisible: true,
		}
		attrDef.FillBaseInfo(nil)
		require.NoError(t, attrDefRepo.Insert(ctx, attrDef))

		attrIdx := &resourceentity.ResourceAttrIndex{
			ResourceCode: recreated.Code, ResourceType: 1, AttrKey: "cpuCores", StrVal: "8.5", NumVal: 8.5,
		}
		require.NoError(t, attrIndexRepo.Insert(ctx, attrIdx))
		var gotIdx resourceentity.ResourceAttrIndex
		require.NoError(t, db.First(&gotIdx, attrIdx.Id).Error)
		require.InDelta(t, 8.5, gotIdx.NumVal, 1e-6, "decimal(24,6) 必须能无损/按精度扫描为 float64")

		_, total, err = resourceRepo.PageList(ctx, &resourcerepo.ResourceListCond{
			Type: 1, AttrKey: "cpuCores", AttrValue: "8.5", PageNum: 1, PageSize: 10,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, total)

		state := &resourceentity.ResourceTypeState{
			ResourceType: 1, SchemaVersion: 1, State: 1, TaskKey: "task-pg",
		}
		require.NoError(t, typeStateRepo.Save(ctx, state))
		state.SchemaVersion = 2
		state.State = 2
		require.NoError(t, typeStateRepo.Save(ctx, state))
		gotState, err := typeStateRepo.Get(ctx, 1)
		require.NoError(t, err)
		require.EqualValues(t, 2, gotState.SchemaVersion)
		require.EqualValues(t, 2, gotState.State)
	})
}

func ptrTime(t time.Time) *time.Time { return &t }
