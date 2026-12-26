package metadb

import (
	"context"
	"testing"
	"time"

	authentity "mayfly-go/internal/auth/domain/entity"
	authrepo "mayfly-go/internal/auth/domain/repository"
	dbentity "mayfly-go/internal/db/domain/entity"
	dbrepo "mayfly-go/internal/db/domain/repository"
	fileentity "mayfly-go/internal/file/domain/entity"
	filerepo "mayfly-go/internal/file/domain/repository"
	flowentity "mayfly-go/internal/flow/domain/entity"
	flowrepo "mayfly-go/internal/flow/domain/repository"
	labelentity "mayfly-go/internal/label/domain/entity"
	labelrepo "mayfly-go/internal/label/domain/repository"
	machineentity "mayfly-go/internal/machine/domain/entity"
	machinerepo "mayfly-go/internal/machine/domain/repository"
	msgentity "mayfly-go/internal/msg/domain/entity"
	msgrepo "mayfly-go/internal/msg/domain/repository"
	"mayfly-go/internal/msg/msgx"
	pkgconsts "mayfly-go/internal/pkg/consts"
	resourceentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"

	"github.com/stretchr/testify/require"
)

// TestPostgresRemainingModulesBusiness 覆盖 db / flow / msg / machine / label / auth / file 模块在真实 PostgreSQL 上的业务链路。
func TestPostgresRemainingModulesBusiness(t *testing.T) {
	db := setupPostgresBusinessDB(t)
	ctx := context.Background()
	now := time.Now()

	t.Run("db", func(t *testing.T) {
		dbRepo := ioc.Get[dbrepo.Db]()
		sqlExecRepo := ioc.Get[dbrepo.DbSQLExec]()
		maskRuleRepo := ioc.Get[dbrepo.MaskRule]()
		maskColumnRepo := ioc.Get[dbrepo.MaskColumn]()
		schemaBaseRepo := ioc.Get[dbrepo.SchemaBaseline]()
		aiTermRepo := ioc.Get[dbrepo.DbAiTerm]()
		metricRepo := ioc.Get[dbrepo.DbMetricSample]()
		transferTaskRepo := ioc.Get[dbrepo.DbTransferTask]()
		transferCPRepo := ioc.Get[dbrepo.DbTransferCheckpoint]()
		transferLogRepo := ioc.Get[dbrepo.DbTransferLog]()
		transferFileRepo := ioc.Get[dbrepo.DbTransferFile]()
		syncTaskRepo := ioc.Get[dbrepo.DataSyncTask]()
		syncLogRepo := ioc.Get[dbrepo.DataSyncLog]()

		dbRes := &dbentity.Db{
			Code: "pg-db-1", Name: "PG DB Resource", GetDatabaseMode: dbentity.DbGetDatabaseModeAssign,
			Database: "mydb", InstanceCode: "inst-1", AuthCertCode: "cert-1", Remark: "db remark",
		}
		dbRes.FillBaseInfo(nil)
		require.NoError(t, dbRepo.Insert(ctx, dbRes))

		gotDb, err := dbRepo.GetByCode(ctx, "pg-db-1")
		require.NoError(t, err)
		require.NotNil(t, gotDb)
		require.Equal(t, dbRes.Id, gotDb.Id)

		dbPage, err := dbRepo.GetPageList(ctx, &dbentity.DbQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, InstanceCode: "inst-1",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, dbPage.Total)
		require.Equal(t, "PG DB Resource", *dbPage.List[0].Name)

		// 审计表含 PostgreSQL 保留字列 "table"/"sql"：QueryCond 的 LOWER + QuoteIdent 组合必须生成合法 SQL
		exec := &dbentity.DbSQLExec{
			DbCode: "pg-db-1", Db: "MyDb", Table: "T_Order", Type: dbentity.DbSQLExecTypeUpdate,
			SQL: "UPDATE t_order SET status = 1", Status: dbentity.DbSQLExecStatusSuccess,
			Res: "1 row affected", Remark: "audit",
		}
		exec.FillBaseInfo(nil)
		require.NoError(t, sqlExecRepo.Insert(ctx, exec))

		execPage, err := sqlExecRepo.GetPageList(ctx, &dbentity.DbSQLExecQuery{
			PageParam:    model.PageParam{PageNum: 1, PageSize: 10},
			ScopeDbCodes: []string{"pg-db-1"}, Table: "t_order", Keyword: "update", Db: "mydb",
			StartTime: "2000-01-01 00:00:00", Status: []int8{int8(dbentity.DbSQLExecStatusSuccess)},
		}, "id desc")
		require.NoError(t, err)
		require.EqualValues(t, 1, execPage.Total)
		require.Equal(t, "T_Order", execPage.List[0].Table)
		require.Equal(t, "UPDATE t_order SET status = 1", execPage.List[0].SQL)

		// 按表 ACL 拒绝后分页应为 0
		deniedPage, err := sqlExecRepo.GetPageList(ctx, &dbentity.DbSQLExecQuery{
			PageParam:    model.PageParam{PageNum: 1, PageSize: 10},
			ScopeDbCodes: []string{"pg-db-1"},
			DeniedTables: map[string][]string{"pg-db-1": {"T_ORDER"}},
		})
		require.NoError(t, err)
		require.EqualValues(t, 0, deniedPage.Total)

		auditTables, err := sqlExecRepo.ListAuditTables(ctx, []string{"pg-db-1"})
		require.NoError(t, err)
		require.Len(t, auditTables, 1)
		require.Equal(t, "T_Order", auditTables[0].Table)
		require.Equal(t, "pg-db-1", auditTables[0].DbCode)

		oldExec := &dbentity.DbSQLExec{
			DbCode: "pg-db-1", Db: "MyDb", Table: "T_Old", Type: dbentity.DbSQLExecTypeQuery,
			SQL: "SELECT 1", Status: dbentity.DbSQLExecStatusSuccess,
		}
		oldExec.FillBaseInfo(nil)
		require.NoError(t, sqlExecRepo.Insert(ctx, oldExec))
		// Insert 会由基座填当前 create_time，测试需回溯时间后再验证保留期清理
		require.NoError(t, db.Model(&dbentity.DbSQLExec{}).
			Where("id = ?", oldExec.Id).Update("create_time", now.Add(-2*time.Hour)).Error)
		deleted, err := sqlExecRepo.DeleteBefore(ctx, now.Add(-time.Hour))
		require.NoError(t, err)
		require.EqualValues(t, 1, deleted)

		// 脱敏规则：整表单保存，零值（停用、清空备注/参数）必须真实落库
		rule := &dbentity.DbMaskRule{
			Name: "PG Mask Rule", MatchType: dbentity.MaskMatchTypeExact, Pattern: "phone",
			Algorithm: "mobile", Params: `{"keep":3}`, Status: dbentity.MaskRuleStatusEnabled, Weight: 100, Remark: "r",
		}
		rule.FillBaseInfo(nil)
		require.NoError(t, maskRuleRepo.SaveAllColumns(ctx, rule))
		require.NotZero(t, rule.Id)

		// 迁移自带内置启用规则，列表只断言包含刚插入的规则
		enabledRules, err := maskRuleRepo.ListEnabled(ctx)
		require.NoError(t, err)
		require.True(t, hasMaskRule(enabledRules, rule.Id), "启用列表应包含刚插入的规则")

		rule.Status = dbentity.MaskRuleStatusDisabled
		rule.Remark = ""
		rule.Params = ""
		require.NoError(t, maskRuleRepo.SaveAllColumns(ctx, rule))
		gotRule := new(dbentity.DbMaskRule)
		require.NoError(t, db.First(gotRule, rule.Id).Error)
		require.Equal(t, dbentity.MaskRuleStatusDisabled, gotRule.Status)
		require.Empty(t, gotRule.Remark)
		require.Empty(t, gotRule.Params)

		enabledRules, err = maskRuleRepo.ListEnabled(ctx)
		require.NoError(t, err)
		require.False(t, hasMaskRule(enabledRules, rule.Id), "停用后不应再出现在启用列表")

		// 重新启用再验证大小写不敏感的 name / pattern 搜索
		rule.Status = dbentity.MaskRuleStatusEnabled
		require.NoError(t, maskRuleRepo.SaveAllColumns(ctx, rule))
		enabledStatus := int8(dbentity.MaskRuleStatusEnabled)
		rulePage, err := maskRuleRepo.GetPageList(ctx, &dbentity.DbMaskRuleQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "pg mask", Keyword: "PHONE", Status: &enabledStatus,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, rulePage.Total)

		col := &dbentity.DbMaskColumn{
			InstanceCode: "inst-1", DbCode: "pg-db-1", DbName: "mydb", MatchTable: "t_order",
			ColumnName: "phone", Action: dbentity.MaskColumnActionBind, RuleId: rule.Id,
		}
		col.FillBaseInfo(nil)
		require.NoError(t, maskColumnRepo.SaveAllColumns(ctx, col))

		colPage, err := maskColumnRepo.GetPageList(ctx, &dbentity.DbMaskColumnQuery{
			PageParam:    model.PageParam{PageNum: 1, PageSize: 10},
			InstanceCode: "inst-1", TableName: "t_order", ColumnName: "phone",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, colPage.Total)

		emptyScope, err := maskColumnRepo.GetPageList(ctx, &dbentity.DbMaskColumnQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
		})
		require.NoError(t, err)
		require.EqualValues(t, 0, emptyScope.Total)

		scopedPage, err := maskColumnRepo.GetPageList(ctx, &dbentity.DbMaskColumnQuery{
			PageParam:               model.PageParam{PageNum: 1, PageSize: 10},
			AccessibleInstanceCodes: []string{"inst-1"},
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, scopedPage.Total)

		// 更新为「直接指定算法」：rule_id 归零、库/表名放宽为空串必须生效
		col.Action = dbentity.MaskColumnActionExempt
		col.RuleId = 0
		col.DbName = ""
		col.MatchTable = ""
		col.Algorithm = "default"
		require.NoError(t, maskColumnRepo.SaveAllColumns(ctx, col))
		gotCol := new(dbentity.DbMaskColumn)
		require.NoError(t, db.First(gotCol, col.Id).Error)
		require.Zero(t, gotCol.RuleId)
		require.Empty(t, gotCol.DbName)
		require.Empty(t, gotCol.MatchTable)
		require.Equal(t, "default", gotCol.Algorithm)

		byInst, err := maskColumnRepo.ListByInstance(ctx, "inst-1")
		require.NoError(t, err)
		require.Len(t, byInst, 1)

		// 结构基线：GORM 结构体条件 + 保留字列 table + 投影列 + bool 漂移计数
		baseline := &dbentity.DbSchemaBaseline{
			DbCode: "pg-db-1", InstanceCode: "inst-1", Db: "mydb", Table: "t_order",
			ScopeAll: true, Fingerprint: "fp-1", ColumnCount: 8, PrimaryKeys: "id", IndexCount: 2,
			Drifted: true, DriftDetail: "列数 8→9",
		}
		baseline.FillBaseInfo(nil)
		require.NoError(t, schemaBaseRepo.Insert(ctx, baseline))

		baselines, err := schemaBaseRepo.ListByDb(ctx, "pg-db-1", "mydb")
		require.NoError(t, err)
		require.Len(t, baselines, 1)
		require.Equal(t, "t_order", baselines[0].Table)

		keys, err := schemaBaseRepo.ListDbKeys(ctx)
		require.NoError(t, err)
		require.Len(t, keys, 1)
		require.Equal(t, "mydb", keys[0].Db)
		require.Equal(t, "inst-1", keys[0].InstanceCode)

		baseRows, driftedRows, err := schemaBaseRepo.DriftStat(ctx, "inst-1")
		require.NoError(t, err)
		require.EqualValues(t, 1, baseRows)
		require.EqualValues(t, 1, driftedRows)

		require.NoError(t, schemaBaseRepo.DeleteByDb(ctx, "pg-db-1", "mydb"))
		baselines, err = schemaBaseRepo.ListByDb(ctx, "pg-db-1", "mydb")
		require.NoError(t, err)
		require.Empty(t, baselines)

		term := &dbentity.DbAiTerm{
			DbCode: "pg-db-1", Schema: "mydb", Term: "GMV",
			Tables: []string{"t_order", "t_order_item"}, Details: "成交总额",
		}
		term.FillBaseInfo(nil)
		require.NoError(t, aiTermRepo.Insert(ctx, term))
		terms, err := aiTermRepo.ListByDb(ctx, "pg-db-1")
		require.NoError(t, err)
		require.Len(t, terms, 1)
		require.Equal(t, []string{"t_order", "t_order_item"}, terms[0].Tables)

		// 指标采样：时间窗查询 + 物理清理
		oldSample := &dbentity.DbMetricSample{InstanceCode: "inst-1", Metric: "cpu", Value: 1.5, SampleTime: now.Add(-2 * time.Hour)}
		oldSample.FillBaseInfo(nil)
		require.NoError(t, metricRepo.Insert(ctx, oldSample))
		newSample := &dbentity.DbMetricSample{InstanceCode: "inst-1", Metric: "cpu", Value: 8.5, SampleTime: now}
		newSample.FillBaseInfo(nil)
		require.NoError(t, metricRepo.Insert(ctx, newSample))

		series, err := metricRepo.Series(ctx, "inst-1", "cpu", now.Add(-time.Hour))
		require.NoError(t, err)
		require.Len(t, series, 1)
		require.InDelta(t, 8.5, series[0].Value, 1e-6)

		purged, err := metricRepo.DeleteBefore(ctx, now.Add(-time.Hour))
		require.NoError(t, err)
		require.EqualValues(t, 1, purged)

		// 迁移任务：可访问库范围 + 断点 + 日志列表列投影
		transferTask := &dbentity.DbTransferTask{
			TaskName: "PG Transfer", TaskKey: "key-pg-transfer", CronEnabled: dbentity.DbTransferTaskCronDisabled,
			Mode: dbentity.DbTransferTaskModeDb, Status: dbentity.DbTransferTaskStatusEnable,
			SrcDbCode: "pg-db-1", SrcDbName: "mydb", TargetDbCode: "pg_db_2", TargetDbName: "mydb2", TargetDbType: "mysql",
		}
		transferTask.FillBaseInfo(nil)
		require.NoError(t, transferTaskRepo.Insert(ctx, transferTask))

		transferPage, err := transferTaskRepo.GetPageList(ctx, &dbentity.DbTransferTaskQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "pg transfer", AccessibleDbCodes: []string{"pg-db-1"},
		})
		require.NoError(t, err)
		require.EqualValues(t, 0, transferPage.Total, "目标库不在可访问集合内，DB→DB 任务应不可见")

		transferPage, err = transferTaskRepo.GetPageList(ctx, &dbentity.DbTransferTaskQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "PG TRANSFER", AccessibleDbCodes: []string{"pg-db-1", "pg_db_2"},
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, transferPage.Total)

		cp := &dbentity.DbTransferCheckpoint{
			TaskId: transferTask.Id, PlannedTables: `["t_order"]`, DoneTables: `["t_order"]`,
			ConfigFingerprint: "fp", CreateTime: ptrTime(now), UpdateTime: ptrTime(now),
		}
		require.NoError(t, transferCPRepo.Insert(ctx, cp))
		gotCP, err := transferCPRepo.GetByTaskId(ctx, transferTask.Id)
		require.NoError(t, err)
		require.NotNil(t, gotCP)
		require.Equal(t, `["t_order"]`, gotCP.DoneTables)

		transferLog := &dbentity.DbTransferLog{
			CreateTime: ptrTime(now), TaskId: transferTask.Id, Mode: dbentity.DbTransferTaskModeDb,
			Purpose: dbentity.DbTransferLogPurposeTransfer, Status: dbentity.DbTransferLogStatusSuccess,
			DurationMs: 120, TotalRows: 500, TableCount: 2, RunLog: "verbose run log",
		}
		require.NoError(t, transferLogRepo.Insert(ctx, transferLog))
		transferLogPage, err := transferLogRepo.GetPageList(ctx, &dbentity.DbTransferLogQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, TaskId: transferTask.Id,
		}, "id desc")
		require.NoError(t, err)
		require.EqualValues(t, 1, transferLogPage.Total)
		require.Empty(t, transferLogPage.List[0].RunLog, "列表投影不应读取大字段 run_log")
		require.EqualValues(t, 500, transferLogPage.List[0].TotalRows)

		transferFile := &dbentity.DbTransferFile{
			TaskId: transferTask.Id, CreateTime: ptrTime(now), Status: dbentity.DbTransferFileStatusSuccess,
			FileDbType: "mysql", FileKey: "file-pg-1",
		}
		require.NoError(t, transferFileRepo.Insert(ctx, transferFile))
		filePage, err := transferFileRepo.GetPageList(ctx, &dbentity.DbTransferFileQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, TaskId: transferTask.Id,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, filePage.Total)

		// 数据同步任务/日志
		syncTask := &dbentity.DataSyncTask{
			TaskName: "PG Sync", TaskCron: "0 * * * *", Status: dbentity.DataSyncTaskStatusEnable,
			TaskKey: "sync-pg", SyncMode: dbentity.DataSyncModeFullRefresh,
			SrcDbCode: "pg-db-1", SrcDbName: "mydb", DataSQL: "select * from t_order", PageSize: 100,
			UpdField: "id", TargetDbCode: "pg_db_2", TargetDbName: "mydb2", TargetTableName: "t_order",
			DuplicateStrategy: -1,
		}
		syncTask.FillBaseInfo(nil)
		require.NoError(t, syncTaskRepo.Insert(ctx, syncTask))

		syncPage, err := syncTaskRepo.GetPageList(ctx, &dbentity.DataSyncTaskQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "pg sync", AccessibleDbCodes: []string{"pg-db-1", "pg_db_2"},
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, syncPage.Total)

		syncLog := &dbentity.DataSyncLog{
			CreateTime: ptrTime(now), TaskId: syncTask.Id, DataSQLFull: "select * from t_order",
			ResNum: 3, Status: 1, DurationMs: 50, InsertCount: 3, RunLog: "sync run log",
		}
		require.NoError(t, syncLogRepo.Insert(ctx, syncLog))
		syncLogPage, err := syncLogRepo.GetPageList(ctx, &dbentity.DataSyncLogQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, TaskId: syncTask.Id,
		}, "id desc")
		require.NoError(t, err)
		require.EqualValues(t, 1, syncLogPage.Total)
		require.Empty(t, syncLogPage.List[0].RunLog)
		require.Empty(t, syncLogPage.List[0].DataSQLFull)
		require.EqualValues(t, 3, syncLogPage.List[0].InsertCount)
	})

	t.Run("flow", func(t *testing.T) {
		procdefRepo := ioc.Get[flowrepo.Procdef]()
		procinstRepo := ioc.Get[flowrepo.Procinst]()
		taskRepo := ioc.Get[flowrepo.ProcinstTask]()
		candidateRepo := ioc.Get[flowrepo.ProcinstTaskCandidate]()
		execRepo := ioc.Get[flowrepo.Execution]()
		ruleSegRepo := ioc.Get[flowrepo.RuleSegment]()
		policyHisRepo := ioc.Get[flowrepo.ProcdefPolicyHis]()

		procdef := &flowentity.Procdef{
			Name: "PG Audit Flow", DefKey: "pg_audit_flow", FlowDef: `{"nodes":[]}`,
			Status:        flowentity.ProcdefStatusEnable,
			TriggerPolicy: &flowentity.TriggerPolicy{Version: 1, DefaultSeverity: flowentity.SeverityWarning},
		}
		procdef.FillBaseInfo(nil)
		require.NoError(t, procdefRepo.Insert(ctx, procdef))

		procdefPage, err := procdefRepo.GetPageList(ctx, &flowentity.Procdef{Name: "pg audit"}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, procdefPage.Total)
		require.NotNil(t, procdefPage.List[0].TriggerPolicy, "JSON serializer 列必须正确扫描")
		require.Equal(t, 1, procdefPage.List[0].TriggerPolicy.Version)

		procinst := &flowentity.Procinst{
			ProcdefId: procdef.Id, ProcdefName: procdef.Name, FlowDef: procdef.FlowDef,
			Vars: collx.M{"amount": 100, "owner": "admin"}, BizType: "biz_pg", BizKey: "biz-key-pg",
			Status: flowentity.ProcinstStatusActive,
		}
		procinst.FillBaseInfo(nil)
		require.NoError(t, procinstRepo.Insert(ctx, procinst))

		gotInst := new(flowentity.Procinst)
		require.NoError(t, db.First(gotInst, procinst.Id).Error)
		require.Equal(t, "biz-key-pg", gotInst.BizKey)
		require.EqualValues(t, 100, gotInst.Vars["amount"])

		instPage, err := procinstRepo.GetPageList(ctx, &flowentity.ProcinstQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, BizKey: "biz-key-pg",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, instPage.Total)

		task := &flowentity.ProcinstTask{
			ProcinstId: procinst.Id, ExecutionId: 1, NodeKey: "audit", NodeName: "审批",
			NodeType: "userTask", Vars: collx.M{"k": "v"}, Status: flowentity.ProcinstTaskStatusProcess,
		}
		task.FillBaseInfo(nil)
		require.NoError(t, taskRepo.Insert(ctx, task))

		handler := "admin"
		candidate := &flowentity.ProcinstTaskCandidate{
			ProcinstId: procinst.Id, TaskId: task.Id, Candidate: "admin", Handler: &handler,
			Status: flowentity.ProcinstTaskStatusProcess, Duration: 15, Remark: "waiting",
		}
		candidate.FillBaseInfo(nil)
		require.NoError(t, candidateRepo.Insert(ctx, candidate))

		// 多表 JOIN + DISTINCT(t.id) 列投影 + 别名列在 PostgreSQL 下必须合法
		taskPage, err := taskRepo.GetPageList(ctx, &flowentity.ProcinstTaskQuery{
			PageParam:  model.PageParam{PageNum: 1, PageSize: 10},
			ProcinstId: procinst.Id, BizKey: "biz-key-pg",
			Candidates: []string{"admin"}, Status: flowentity.ProcinstTaskStatusProcess,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, taskPage.Total)
		require.Equal(t, task.Id, taskPage.List[0].Id)
		require.Equal(t, "biz-key-pg", taskPage.List[0].BizKey)
		require.Equal(t, "admin", taskPage.List[0].Candidate)
		require.EqualValues(t, 15, taskPage.List[0].Duration)

		execution := &flowentity.Execution{
			ProcinstId: procinst.Id, NodeKey: "start", NodeName: "开始", NodeType: "start",
			Vars: collx.M{"x": 1}, State: flowentity.ExectionStateActive,
		}
		execution.FillBaseInfo(nil)
		require.NoError(t, execRepo.Insert(ctx, execution))

		seg := &flowentity.RuleSegment{
			Ref: "seg-pg", Name: "PG Segment", BizType: "biz_pg", Remark: "r",
			RuleNode: &flowentity.RuleNode{Kind: flowentity.NodeKindGroup, Logic: flowentity.LogicAll},
		}
		seg.FillBaseInfo(nil)
		require.NoError(t, ruleSegRepo.Insert(ctx, seg))

		gotSeg := ruleSegRepo.GetByRef(ctx, "seg-pg")
		require.NotNil(t, gotSeg)
		require.NotNil(t, gotSeg.RuleNode)
		require.Equal(t, flowentity.LogicAll, gotSeg.RuleNode.Logic)

		segPage, err := ruleSegRepo.GetPageList(ctx, &flowentity.RuleSegmentQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10}, BizType: "biz_pg", Name: "pg seg",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, segPage.Total)

		his := &flowentity.ProcdefPolicyHis{
			ProcdefId: procdef.Id, ProcdefName: procdef.Name, Action: flowentity.ProcdefPolicyActionCreate,
			After: &flowentity.TriggerPolicy{Version: 1, DefaultSeverity: flowentity.SeverityWarning},
		}
		his.FillBaseInfo(nil)
		require.NoError(t, policyHisRepo.Insert(ctx, his))
		histories, err := policyHisRepo.ListByProcdef(ctx, procdef.Id, 10)
		require.NoError(t, err)
		require.Len(t, histories, 1)
		require.NotNil(t, histories[0].After)
		require.Equal(t, 1, histories[0].After.Version)
	})

	t.Run("msg", func(t *testing.T) {
		msgRepo := ioc.Get[msgrepo.Msg]()
		channelRepo := ioc.Get[msgrepo.MsgChannel]()
		tmplRepo := ioc.Get[msgrepo.MsgTmpl]()
		tmplChannelRepo := ioc.Get[msgrepo.MsgTmplChannel]()
		tmplBizRepo := ioc.Get[msgrepo.MsgTmplBiz]()

		msg := &msgentity.Msg{
			Type: msgentity.MsgTypeNotify, Subtype: msgentity.MsgSubtypeUserLogin,
			Status: msgentity.MsgStatusUnRead, Msg: "hello pg", RecipientId: 1,
		}
		msg.FillBaseInfo(nil)
		require.NoError(t, msgRepo.Insert(ctx, msg))

		msgPage, err := msgRepo.GetPageList(ctx, &msgentity.Msg{
			Subtype: msgentity.MsgSubtypeUserLogin, RecipientId: 1,
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, msgPage.Total)

		remark := "channel remark"
		channel := &msgentity.MsgChannel{
			Name: "PG Email", Code: "PG_EMAIL", Type: msgx.ChannelTypeEmail,
			Url: "smtp://127.0.0.1", Status: msgentity.ChannelStatusEnable, Remark: &remark,
		}
		channel.FillBaseInfo(nil)
		require.NoError(t, channelRepo.Insert(ctx, channel))

		channelPage, err := channelRepo.GetPageList(ctx, &msgentity.MsgChannel{
			Code: "pg_", Name: "email",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, channelPage.Total)
		require.Equal(t, "PG Email", channelPage.List[0].Name)

		tmpl := &msgentity.MsgTmpl{
			Name: "PG Tmpl", Code: "pg_tmpl", Title: "Hello", Tmpl: "Hi {{.name}}",
			MsgType: msgx.MsgTypeText, Status: msgentity.TmplStatusEnable,
		}
		tmpl.FillBaseInfo(nil)
		require.NoError(t, tmplRepo.Insert(ctx, tmpl))

		tmplPage, err := tmplRepo.GetPageList(ctx, &msgentity.MsgTmpl{Code: "PG_TMPL"}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, tmplPage.Total)

		tmplChannel := &msgentity.MsgTmplChannel{TmplId: tmpl.Id, ChannelId: channel.Id}
		tmplChannel.FillBaseInfo(nil)
		require.NoError(t, tmplChannelRepo.Insert(ctx, tmplChannel))
		gotTC, err := tmplChannelRepo.GetById(ctx, tmplChannel.Id)
		require.NoError(t, err)
		require.Equal(t, channel.Id, gotTC.ChannelId)

		tmplBiz := &msgentity.MsgTmplBiz{TmplId: tmpl.Id, BizId: msg.Id, BizType: "pg_biz"}
		tmplBiz.FillBaseInfo(nil)
		require.NoError(t, tmplBizRepo.Insert(ctx, tmplBiz))
		gotTB, err := tmplBizRepo.GetById(ctx, tmplBiz.Id)
		require.NoError(t, err)
		require.Equal(t, "pg_biz", gotTB.BizType)
	})

	t.Run("machine", func(t *testing.T) {
		probeRepo := ioc.Get[machinerepo.MachineProbe]()
		probeCheckRepo := ioc.Get[machinerepo.MachineProbeCheck]()
		metricRepo := ioc.Get[machinerepo.MachineMetric]()
		cronRepo := ioc.Get[machinerepo.MachineCronJob]()
		cronExecRepo := ioc.Get[machinerepo.MachineCronJobExec]()
		execTaskRepo := ioc.Get[machinerepo.MachineExecTask]()
		termOpRepo := ioc.Get[machinerepo.MachineTermOp]()
		fileRepo := ioc.Get[machinerepo.MachineFile]()
		hostKeyRepo := ioc.Get[machinerepo.MachineHostKey]()
		scriptRepo := ioc.Get[machinerepo.MachineScript]()

		machineRes := &resourceentity.Resource{
			ResourcePublic: resourceentity.ResourcePublic{
				Type: pkgconsts.ResourceTypeMachine, Code: "pg-machine-1", Name: "PG Machine",
				Variant: "ssh", Host: "10.0.0.9", Port: 22, Status: resourceentity.StatusEnable,
				IdentityKey: "pg-machine-identity-1",
			},
		}
		machineRes.FillBaseInfo(nil)
		require.NoError(t, db.Create(machineRes).Error)

		probe := &machineentity.MachineProbe{
			MachineCode: "pg-machine-1", Name: "PG Probe", Type: machineentity.MachineProbeTypeTCP,
			Target: "127.0.0.1", Port: 22, IntervalSeconds: 30, TimeoutSeconds: 5,
			Enabled: machineentity.MachineProbeEnabled, Status: machineentity.MachineProbeStatusUnknown,
			NextCheckTime: ptrTime(now.Add(-time.Minute)),
		}
		probe.FillBaseInfo(nil)
		require.NoError(t, probeRepo.Insert(ctx, probe))

		// ListDue 走原生 JOIN t_resource，按机器资源类型过滤到期探测
		dueProbes, err := probeRepo.ListDue(ctx, now)
		require.NoError(t, err)
		require.Len(t, dueProbes, 1)
		require.Equal(t, probe.Id, dueProbes[0].Id)

		probePage, err := probeRepo.GetPageList(ctx, &machineentity.MachineProbe{
			Name: "pg probe", MachineCode: "pg-machine-1",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, probePage.Total)

		check := &machineentity.MachineProbeCheck{
			ProbeId: probe.Id, Success: true, LatencyMs: 12, CheckTime: now,
			NotifyStatus: 1, NotifyTmplCode: "t", NotifyParams: `{"a":1}`,
		}
		check.FillBaseInfo(nil)
		require.NoError(t, probeCheckRepo.Insert(ctx, check))

		pendingChecks, err := probeCheckRepo.ListPendingNotifications(ctx, 10)
		require.NoError(t, err)
		require.Len(t, pendingChecks, 1)
		require.Equal(t, probe.Id, pendingChecks[0].ProbeId)

		checkPage, err := probeCheckRepo.GetPageList(ctx, &machineentity.MachineProbeCheck{
			ProbeId: probe.Id, Success: true,
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, checkPage.Total)
		require.True(t, checkPage.List[0].Success)

		require.NoError(t, probeCheckRepo.DeleteBefore(ctx, now.Add(time.Minute)))
		checkPage, err = probeCheckRepo.GetPageList(ctx, &machineentity.MachineProbeCheck{ProbeId: probe.Id}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 0, checkPage.Total)

		oldMetric := &machineentity.MachineMetric{
			MachineCode: "pg-machine-1", CollectTime: now.Add(-time.Minute),
			CpuUsage: 1, MemUsage: 10, DiskUsage: 20, Status: 1,
		}
		oldMetric.FillBaseInfo(nil)
		require.NoError(t, metricRepo.Insert(ctx, oldMetric))
		newMetric := &machineentity.MachineMetric{
			MachineCode: "pg-machine-1", CollectTime: now,
			CpuUsage: 12.5, MemUsage: 40, DiskUsage: 50, Status: 1,
		}
		newMetric.FillBaseInfo(nil)
		require.NoError(t, metricRepo.Insert(ctx, newMetric))

		latest, err := metricRepo.LatestPerMachine(ctx)
		require.NoError(t, err)
		require.Len(t, latest, 1)
		require.InDelta(t, 12.5, latest[0].CpuUsage, 1e-6)

		cronJob := &machineentity.MachineCronJob{
			Name: "PG CronJob", Key: "pg-cronjob", Cron: "0 * * * *", Script: "echo 1",
			Status: machineentity.MachineCronJobStatusEnable, Remark: "r",
		}
		cronJob.FillBaseInfo(nil)
		require.NoError(t, cronRepo.Insert(ctx, cronJob))

		cronPage, err := cronRepo.GetPageList(ctx, &machineentity.MachineCronJob{
			Name: "pg cron", Status: machineentity.MachineCronJobStatusEnable, Ids: []uint64{cronJob.Id},
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, cronPage.Total)

		cronExec := &machineentity.MachineCronJobExec{
			CronJobId: cronJob.Id, MachineCode: "pg-machine-1",
			Status: machineentity.MachineCronJobExecStatusSuccess, Res: "ok", ExecTime: now,
		}
		cronExec.FillBaseInfo(nil)
		require.NoError(t, cronExecRepo.Insert(ctx, cronExec))
		cronExecPage, err := cronExecRepo.GetPageList(ctx, &machineentity.MachineCronJobExec{
			CronJobId: cronJob.Id, MachineCode: "pg-machine-1",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, cronExecPage.Total)

		execTask := &machineentity.MachineExecTask{
			MachineCode: "pg-machine-1", AuthCertCode: "cert-1", Name: "PG Exec",
			Cmd: "uptime", Status: machineentity.MachineExecTaskPending, TimeoutSeconds: 10,
		}
		execTask.FillBaseInfo(nil)
		require.NoError(t, execTaskRepo.Insert(ctx, execTask))

		staleTask := &machineentity.MachineExecTask{
			MachineCode: "pg-machine-1", AuthCertCode: "cert-1", Name: "PG Stale",
			Cmd: "sleep 100", Status: machineentity.MachineExecTaskRunning, TimeoutSeconds: 10,
			StartTime: ptrTime(now.Add(-time.Hour)),
		}
		staleTask.FillBaseInfo(nil)
		require.NoError(t, execTaskRepo.Insert(ctx, staleTask))

		pendingTasks, err := execTaskRepo.ListPending(ctx, 10)
		require.NoError(t, err)
		require.Len(t, pendingTasks, 1)
		require.Equal(t, execTask.Id, pendingTasks[0].Id)

		staleTasks, err := execTaskRepo.ListStaleRunning(ctx, now.Add(-time.Minute), 10)
		require.NoError(t, err)
		require.Len(t, staleTasks, 1)
		require.Equal(t, staleTask.Id, staleTasks[0].Id)

		execTaskPage, err := execTaskRepo.GetPageList(ctx, &machineentity.MachineExecTask{
			Name: "pg exec", MachineCode: "pg-machine-1",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, execTaskPage.Total)

		termOp := &machineentity.MachineTermOp{
			MachineCode: "pg-machine-1", Username: "root", ExecCmds: "ls", CreateTime: ptrTime(now),
		}
		termOp.FillBaseInfo(nil)
		require.NoError(t, termOpRepo.Insert(ctx, termOp))

		termOpPage, err := termOpRepo.GetPageList(ctx, &machineentity.MachineTermOp{
			MachineCode: "pg-machine-1",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, termOpPage.Total)

		ops, err := termOpRepo.SelectByQuery(ctx, &machineentity.MachineTermOpQuery{StartCreateTime: ptrTime(now.Add(time.Minute))})
		require.NoError(t, err)
		require.Len(t, ops, 1)

		machineFile := &machineentity.MachineFile{
			MachineCode: "pg-machine-1", Name: "nginx.conf", Type: 2, Path: "/etc/nginx/nginx.conf",
		}
		machineFile.FillBaseInfo(nil)
		require.NoError(t, fileRepo.Insert(ctx, machineFile))

		hostKey := &machineentity.MachineHostKey{
			HostAddr: "10.0.0.9:22", KeyType: "ssh-ed25519", Fingerprint: "SHA256:pg",
		}
		hostKey.FillBaseInfo(nil)
		require.NoError(t, hostKeyRepo.Insert(ctx, hostKey))

		script := &machineentity.MachineScript{
			Name: "PG Script", MachineCode: "pg-machine-1", Type: 1, Category: "ops", Script: "echo ok",
		}
		script.FillBaseInfo(nil)
		require.NoError(t, scriptRepo.Insert(ctx, script))
		scriptPage, err := scriptRepo.GetPageList(ctx, &machineentity.MachineScript{
			Name: "PG Script", MachineCode: "pg-machine-1",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, scriptPage.Total)
	})

	t.Run("label", func(t *testing.T) {
		labelRepo := ioc.Get[labelrepo.Label]()
		bindingRepo := ioc.Get[labelrepo.LabelBinding]()

		label := &labelentity.Label{LabelKey: "env", LabelValue: "pg-prod"}
		label.FillBaseInfo(nil)
		require.NoError(t, labelRepo.Insert(ctx, label))

		got, err := labelRepo.GetByKey(ctx, "env", "pg-prod")
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, label.Id, got.Id)

		keys, err := labelRepo.ListKeys(ctx)
		require.NoError(t, err)
		require.Contains(t, keys, "env")

		values, err := labelRepo.ListValuesByKey(ctx, "env")
		require.NoError(t, err)
		require.Contains(t, values, "pg-prod")

		require.NoError(t, labelRepo.DeleteById(ctx, label.Id))
		missing, err := labelRepo.GetByKey(ctx, "env", "pg-prod")
		require.NoError(t, err)
		require.Nil(t, missing)

		// IncludeDeleted 必须读到墓碑行
		tombstone, err := labelRepo.GetByKeyIncludingDeleted(ctx, "env", "pg-prod")
		require.NoError(t, err)
		require.NotNil(t, tombstone)
		require.Equal(t, label.Id, tombstone.Id)

		// 回收站恢复：IncludeDeleted 声明下 Restore 必须命中墓碑并把 is_deleted 复位
		restored, err := labelRepo.RestoreByCond(ctx, model.NewCond().IncludeDeleted().Eq(model.IdColumn, label.Id))
		require.NoError(t, err)
		require.EqualValues(t, 1, restored)
		back, err := labelRepo.GetByKey(ctx, "env", "pg-prod")
		require.NoError(t, err)
		require.NotNil(t, back)
		require.Equal(t, label.Id, back.Id)

		label2 := &labelentity.Label{LabelKey: "tier", LabelValue: "pg-core"}
		label2.FillBaseInfo(nil)
		require.NoError(t, labelRepo.Insert(ctx, label2))

		binding := &labelentity.LabelBinding{
			LabelId: label2.Id, TargetType: labelentity.LabelTargetResource, TargetCode: "pg-res-1",
		}
		binding.FillBaseInfo(nil)
		require.NoError(t, bindingRepo.Insert(ctx, binding))

		byTarget, err := bindingRepo.ListByTarget(ctx, labelentity.LabelTargetResource, "pg-res-1")
		require.NoError(t, err)
		require.Len(t, byTarget, 1)

		byCodes, err := bindingRepo.ListByTargetCodes(ctx, labelentity.LabelTargetResource, []string{"pg-res-1", "absent"})
		require.NoError(t, err)
		require.Len(t, byCodes, 1)

		labelIds, err := bindingRepo.ListLabelIdsByTarget(ctx, labelentity.LabelTargetResource, "pg-res-1")
		require.NoError(t, err)
		require.Equal(t, []uint64{label2.Id}, labelIds)

		count, err := bindingRepo.CountByLabelId(ctx, label2.Id)
		require.NoError(t, err)
		require.EqualValues(t, 1, count)

		// 解绑后：活跃列表为空，墓碑列表必须能识别被删绑定（唯一索引对墓碑行同样生效）
		require.NoError(t, bindingRepo.DeleteByLabelId(ctx, label2.Id))
		labelIds, err = bindingRepo.ListLabelIdsByTarget(ctx, labelentity.LabelTargetResource, "pg-res-1")
		require.NoError(t, err)
		require.Empty(t, labelIds)

		deletedIds, err := bindingRepo.ListDeletedLabelIds(ctx, labelentity.LabelTargetResource, "pg-res-1", []uint64{label2.Id})
		require.NoError(t, err)
		require.Equal(t, []uint64{label2.Id}, deletedIds)
	})

	t.Run("auth", func(t *testing.T) {
		oauthRepo := ioc.Get[authrepo.Oauth2Account]()

		oauth := &authentity.Oauth2Account{
			AccountId: 1, Identity: "pg-identity", CreateTime: ptrTime(now), UpdateTime: ptrTime(now),
		}
		oauth.FillBaseInfo(nil)
		require.NoError(t, oauthRepo.Insert(ctx, oauth))
		require.NotZero(t, oauth.Id)

		got, err := oauthRepo.GetById(ctx, oauth.Id)
		require.NoError(t, err)
		require.Equal(t, "pg-identity", got.Identity)
		require.Equal(t, uint64(1), got.AccountId)
	})

	t.Run("file", func(t *testing.T) {
		fileRepo := ioc.Get[filerepo.File]()

		file := &fileentity.File{
			FileKey: "file-pg-1", Filename: "a.txt", Path: "/tmp/a.txt", Size: 10,
			StorageType: "local", AccessMode: fileentity.FileAccessModePrivate,
		}
		file.FillBaseInfo(nil)
		require.NoError(t, fileRepo.Insert(ctx, file))
		require.NotZero(t, file.Id)

		got, err := fileRepo.GetById(ctx, file.Id)
		require.NoError(t, err)
		require.Equal(t, "a.txt", got.Filename)
		require.False(t, got.IsPublic())
	})
}

func hasMaskRule(rules []*dbentity.DbMaskRule, id uint64) bool {
	for _, rule := range rules {
		if rule.Id == id {
			return true
		}
	}
	return false
}
