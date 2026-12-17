package transfer

import (
	"archive/zip"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/application/transfer/backupenc"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/export"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/db/imsg"
	fileapp "mayfly-go/internal/file/application"
	fileentity "mayfly-go/internal/file/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/scheduler"
	"mayfly-go/pkg/taskx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/cryptox"
	"mayfly-go/pkg/utils/stringx"
	"mayfly-go/pkg/utils/timex"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// DbApp 迁移链路依赖的窄接口：dump导出与按库取连接（Go惯例：消费者定义接口，
// 主包DbAppImpl天然满足，避免子包反向依赖主包造成循环）
type DbApp interface {
	DumpDb(ctx context.Context, reqParam *dto.DumpDb) error
	GetDbConn(ctx context.Context, dbId uint64, dbName string) (*dbi.DbConn, error)
	GetDbCodesByDbIds(dbIds []uint64) (map[uint64]string, error)
}

type DbTransferTask interface {
	base.App[*entity.DbTransferTask]

	// GetPageList 分页获取数据库实例
	GetPageList(condition *entity.DbTransferTaskQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferTask], error)

	Save(ctx context.Context, instanceEntity *entity.DbTransferTask) error
	// ChangeStatus 只修改启停状态，不探测源/目标连接：故障任务必须还能被停用。
	ChangeStatus(ctx context.Context, taskEntity *entity.DbTransferTask) error

	Delete(ctx context.Context, id uint64) error

	InitCronJob()

	// Run 执行迁移任务
	// return logId, error
	Run(ctx context.Context, taskId uint64) (uint64, error)

	// Verify 校验迁移任务源库与目标库数据一致性
	// return logId, error
	Verify(ctx context.Context, taskId uint64) (uint64, error)

	IsRunning(taskId uint64) (bool, error)

	Stop(ctx context.Context, taskId uint64) error

	// TimerDeleteTransferFile 定时删除迁移文件
	TimerDeleteTransferFile()

	// GetLogPageList 获取任务执行日志列表（不含运行日志内容）
	GetLogPageList(condition *entity.DbTransferLogQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferLog], error)

	// GetLogWithRunLog 按日志 id 获取单条执行日志（含运行日志内容）
	GetLogWithRunLog(logId uint64) (*entity.DbTransferLog, error)
}

var _ (DbTransferTask) = (*DbTransferAppImpl)(nil)

type DbTransferAppImpl struct {
	base.AppImpl[*entity.DbTransferTask, repository.DbTransferTask]

	dbApp           DbApp          `inject:"T"`
	transferFileApp DbTransferFile `inject:"T"`
	fileApp         fileapp.File   `inject:"T"`

	// tableAcl 表/列访问控制：迁移会在目标库建表并写入数据，
	// 目标库同样必须过 ACL（只管源库等于给写入旁路开了口子）
	tableAcl sqlexec.TableAclGate `inject:"T"`

	// runGuard 运行态原子守卫：把 IsRunning 的检查与置位合并为一次原子操作，消除检查-标记间的并发竞态
	runGuard taskx.RunGuard[uint64]

	// checkpointRepo 迁移断点检查点仓储
	checkpointRepo repository.DbTransferCheckpoint `inject:"T"`

	// transferLogRepo 迁移执行日志仓储
	transferLogRepo repository.DbTransferLog `inject:"T"`

	// cpStore 检查点存储：默认为gorm实现，测试可替换为内存实现
	cpStore checkpointStore

	// pipeline 迁移流水线（惰性初始化，策略注册表模式）；pipelineOnce 保证并发初始化安全
	pipeline     *TransferPipeline
	pipelineOnce sync.Once
}

// getCheckpointStore 获取检查点存储（惰性构建gorm实现）
func (app *DbTransferAppImpl) getCheckpointStore() checkpointStore {
	if app.cpStore != nil {
		return app.cpStore
	}
	return newGormCheckpointStore(app.checkpointRepo)
}

// getPipeline 获取迁移流水线（惰性初始化，注册所有内置策略）
func (app *DbTransferAppImpl) getPipeline() *TransferPipeline {
	// 用 sync.Once 而非裸判空：并发守卫是 per-taskId 的，两个不同任务同时启动时
	// 会并发进入这里，裸写 app.pipeline 是数据竞争（-race 可复现），
	// 且可能让其中一个 goroutine 读到半初始化的 pipeline（策略注册表为空 → 误报"模式不支持"）。
	app.pipelineOnce.Do(func() {
		app.pipeline = NewTransferPipeline(DefaultTransferStrategyRegistry(app))
	})
	return app.pipeline
}

func (app *DbTransferAppImpl) GetPageList(condition *entity.DbTransferTaskQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferTask], error) {
	return app.GetRepo().GetPageList(condition, orderBy...)
}

func (app *DbTransferAppImpl) Save(ctx context.Context, taskEntity *entity.DbTransferTask) error {
	if taskEntity.SrcDbId <= 0 || strings.TrimSpace(taskEntity.SrcDbName) == "" {
		return errorx.NewBiz("source db is required")
	}

	// 目标身份只由模式决定：文件模式不保留数据库目标，数据库模式必须指定目标库。
	switch taskEntity.Mode {
	case entity.DbTransferTaskModeFile:
		if strings.TrimSpace(taskEntity.TargetFileDbType) == "" {
			return errorx.NewBiz("target file db type is required")
		}
		taskEntity.TargetDbId = 0
		taskEntity.TargetDbCode = ""
		taskEntity.TargetDbName = ""
		taskEntity.TargetDbType = ""
	case entity.DbTransferTaskModeDb:
		if taskEntity.TargetDbId <= 0 || strings.TrimSpace(taskEntity.TargetDbName) == "" {
			return errorx.NewBiz("target db is required")
		}
	default:
		return errorx.NewBiz("unsupported transfer mode")
	}

	// 会被调度的任务先校验 cron：绑定失败只写日志，不拦下就是「保存成功但永不执行」
	if transferTaskScheduled(taskEntity) {
		if err := scheduler.ValidateSpec(taskEntity.Cron); err != nil {
			return errorx.NewBizI(ctx, imsg.ErrTaskCronInvalid, "cron", taskEntity.Cron, "reason", err.Error())
		}
	}

	// code 是稳定资源身份，保存时按 dbId 从真源补齐，不信任客户端传入值。
	dbIds := []uint64{uint64(taskEntity.SrcDbId)}
	if taskEntity.TargetDbId > 0 && uint64(taskEntity.TargetDbId) != uint64(taskEntity.SrcDbId) {
		dbIds = append(dbIds, uint64(taskEntity.TargetDbId))
	}
	dbCodes, err := app.dbApp.GetDbCodesByDbIds(dbIds)
	if err != nil {
		return err
	}
	taskEntity.SrcDbCode = dbCodes[uint64(taskEntity.SrcDbId)]
	if taskEntity.SrcDbCode == "" {
		return errorx.NewBiz("source db code not found")
	}
	if taskEntity.Mode == entity.DbTransferTaskModeDb {
		taskEntity.TargetDbCode = dbCodes[uint64(taskEntity.TargetDbId)]
		if taskEntity.TargetDbCode == "" {
			return errorx.NewBiz("target db code not found")
		}
	}

	if _, err := app.dbApp.GetDbConn(ctx, uint64(taskEntity.SrcDbId), taskEntity.SrcDbName); err != nil {
		return errorx.NewBizf("failed to connect to the source database: %s", err.Error())
	}
	if taskEntity.Mode == entity.DbTransferTaskModeDb {
		targetConn, err := app.dbApp.GetDbConn(ctx, uint64(taskEntity.TargetDbId), taskEntity.TargetDbName)
		if err != nil {
			return errorx.NewBizf("failed to connect to the target database: %s", err.Error())
		}
		if targetConn == nil || targetConn.Info == nil || targetConn.Info.Type == "" {
			return errorx.NewBiz("target db type not found")
		}
		taskEntity.TargetDbType = string(targetConn.Info.Type)
	}

	if taskEntity.Id == 0 { // 新建时生成key
		taskEntity.TaskKey = stringx.RandUUID()
		err = app.Insert(ctx, taskEntity)
	} else {
		if taskEntity.TaskKey == "" {
			task, err := app.GetById(taskEntity.Id)
			if err != nil {
				return errorx.NewBiz("db transfer task not found")
			}
			taskEntity.TaskKey = task.TaskKey
		}
		if taskEntity.Mode == entity.DbTransferTaskModeFile {
			// 结构体更新会跳过零值；文件模式必须显式清空旧数据库目标，且与任务更新同事务提交。
			err = app.Tx(ctx, func(ctx context.Context) error {
				if err := app.UpdateById(ctx, taskEntity); err != nil {
					return err
				}
				return app.UpdateColsByCond(ctx, base.NewPatch().
					Set("target_db_id", 0).
					Set("target_db_code", "").
					Set("target_db_name", "").
					Set("target_db_type", ""), model.NewCond().Eq(model.IdColumn, taskEntity.Id))
			})
		} else {
			err = app.UpdateById(ctx, taskEntity)
		}
	}
	if err != nil {
		return err
	}

	app.addCronJob(ctx, taskEntity)
	return nil
}

func (app *DbTransferAppImpl) ChangeStatus(ctx context.Context, taskEntity *entity.DbTransferTask) error {
	if err := app.UpdateById(ctx, taskEntity); err != nil {
		return err
	}
	app.addCronJob(ctx, taskEntity)
	return nil
}

func (app *DbTransferAppImpl) Delete(ctx context.Context, id uint64) error {
	task, err := app.GetById(id)
	if err != nil {
		return errorx.NewBiz("db transfer task not found")
	}
	// 删除运行中的任务必须先让执行体退出：
	// 直接释放互斥锁只是「允许别人进来」，旧执行仍会继续写目标库
	// （与新执行同时改同一批表），任务却已经查不到了。
	if err := app.requestStopAndWait(ctx, id); err != nil {
		return err
	}
	scheduler.RemoveByKey(task.TaskKey)

	// 清理关联的断点检查点，防止任务重建后加载旧检查点
	if cp, err := app.checkpointRepo.GetByTaskId(id); err == nil && cp != nil {
		if err := app.checkpointRepo.DeleteById(ctx, cp.Id); err != nil {
			logx.WarnfContext(ctx, "failed to delete transfer checkpoint for task [%d]: %s", id, err.Error())
		}
	}

	if err := app.DeleteById(ctx, id); err != nil {
		app.addCronJob(ctx, task)
		return err
	}
	return nil
}

// requestStopAndWait 请求停止并等待执行体退出。
//
// 停止信号与互斥锁是两个通道：RequestStop 只表达「请停下」，
// 真正停下的是执行体在批次边界读到停止标记后自行退出并释放锁。
// 这里等待锁被释放，避免旧执行还在写库时任务已被删除。
func (app *DbTransferAppImpl) requestStopAndWait(ctx context.Context, taskId uint64) error {
	if err := app.runGuard.RequestStop(taskId); err != nil {
		return fmt.Errorf("request stop for db transfer task [%d] failed: %w", taskId, err)
	}
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		running, err := app.runGuard.IsRunning(taskId)
		if err != nil {
			return fmt.Errorf("cannot confirm db transfer task [%d] stopped: %w", taskId, err)
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errorx.NewBizf("db transfer task [%d] did not stop in time", taskId)
		case <-ticker.C:
		}
	}
}

func (app *DbTransferAppImpl) InitCronJob() {
	ctx := contextx.WithTraceId(context.Background())
	if err := app.resetStaleRunningTasks(ctx); err != nil {
		logx.ErrorfContext(ctx, "failed to reset running transfer tasks on startup: %s", err.Error())
	}
	if err := app.resetStaleRunningFiles(ctx); err != nil {
		logx.ErrorfContext(ctx, "failed to reset running transfer files on startup: %s", err.Error())
	}
	// 把所有执行中的执行日志置为失败：进程重启/异常退出会带走执行协程，无人收尾的日志会永远停留在「执行中」
	if err := app.ResetStaleRunningLogs(ctx); err != nil {
		logx.ErrorfContext(ctx, "failed to reset running transfer logs on startup: %s", err.Error())
	}

	if err := app.CursorByCond(&entity.DbTransferTaskQuery{Status: entity.DbTransferTaskStatusEnable, CronEnabled: entity.DbTransferTaskCronEnabled}, func(dtt *entity.DbTransferTask) error {
		app.addCronJob(ctx, dtt)
		return nil
	}); err != nil {
		logx.ErrorTraceContext(ctx, "the db data transfer task failed to initialize", err)
	}
}

func (app *DbTransferAppImpl) resetStaleRunningTasks(ctx context.Context) error {
	return app.CursorByCond(&entity.DbTransferTask{RunningState: entity.DbTransferTaskRunStateRunning}, func(task *entity.DbTransferTask) error {
		running, err := app.runGuard.IsRunning(task.Id)
		if err != nil {
			logx.ErrorfContext(ctx, "cannot confirm transfer task [%d] ownership on startup, keep state: %s", task.Id, err.Error())
			return nil
		}
		if running {
			return nil
		}
		upd := &entity.DbTransferTask{Id: task.Id, RunningState: entity.DbTransferTaskRunStateStop}
		return app.UpdateById(ctx, upd)
	})
}

func (app *DbTransferAppImpl) resetStaleRunningFiles(ctx context.Context) error {
	return app.transferFileApp.CursorByCond(&entity.DbTransferFile{Status: entity.DbTransferFileStatusRunning}, func(file *entity.DbTransferFile) error {
		running, err := app.runGuard.IsRunning(file.TaskId)
		if err != nil {
			logx.ErrorfContext(ctx, "cannot confirm transfer file [%d] task ownership on startup, keep state: %s", file.Id, err.Error())
			return nil
		}
		if running {
			return nil
		}
		upd := &entity.DbTransferFile{Status: entity.DbTransferFileStatusFail}
		upd.Id = file.Id
		return app.transferFileApp.UpdateById(ctx, upd)
	})
}

func (app *DbTransferAppImpl) Run(ctx context.Context, taskId uint64) (uint64, error) {
	// 先原子占位再创建运行日志：顺序颠倒时，并发触发的失败方会留下一条永不结束（永不Flush）的Running日志
	// AcquireWithRunId 额外返回本次执行的 runId：锁 TTL 到期被其他实例接管时，
	// 旧执行的收尾不得覆盖新一轮的任务状态与日志。
	runId, ok := app.runGuard.AcquireWithRunId(taskId)
	if !ok {
		return 0, errorx.NewBizf("the db transfer task [%d] is running, please do not repeat the operation", taskId)
	}
	// runId 随 ctx 传递：收尾、批次边界与停止检查都据此判定「是否仍是同一次执行」
	ctx = withTransferRun(ctx, taskId, runId)

	task, err := app.GetById(taskId)
	if err != nil {
		app.runGuard.ReleaseWithRunId(taskId, runId)
		return 0, errorx.NewBizf("db transfer task [%d] not found", taskId)
	}

	logId, err := app.CreateLog(ctx, taskId, transferPurposeOfMode(task.Mode))
	if err != nil {
		app.runGuard.ReleaseWithRunId(taskId, runId)
		return 0, fmt.Errorf("create execution log for db transfer task [%d] failed: %w", taskId, err)
	}
	// 修改状态与关联日志id
	task.LogId = logId
	task.RunningState = entity.DbTransferTaskRunStateRunning
	if err = app.UpdateById(ctx, task); err != nil {
		// 日志行已创建（Status=Running）：这里直接 return 会让它永久停在"执行中"，
		// 前端一直显示运行中、也收不到失败通知（只有进程重启的 ResetStaleRunningLogs 才兜底）。
		// EndTransfer 负责把日志落成失败终态并释放守卫。
		app.EndTransfer(ctx, logId, taskId, "start transfer task failed", err, nil)
		return logId, err
	}

	logx.InfofContext(ctx, "start the db transfer task [%d]: %s", taskId, task.TaskKey)

	// 协程池/调度等异常兜底：任务已占位则必须由本回调释放守卫并结束日志，
	// 否则任务永久停留在Running状态且运行守卫无法恢复（只能重启服务）
	gox.Go(func() {
		// 任务在后台异步执行，需脱离请求ctx取消信号并保留链路信息，
		// 否则请求响应后ctx取消导致迁移失败
		ctx = context.WithoutCancel(ctx)
		// 停止/被接管时取消执行体：dump 与批量导入都是长耗时 IO，
		// 只靠批次边界检查无法及时中断
		stopCtx, stopCancel := app.withTransferStopCancel(ctx)
		defer stopCancel()
		ctx = stopCtx
		// 获取源库连接、目标库连接，判断连接可用性，否则记录日志：xx连接不可用
		// 获取源库表信息
		app.Log(ctx, logId, "[0/4] 连接源数据库...")
		srcConn, err := app.dbApp.GetDbConn(ctx, uint64(task.SrcDbId), task.SrcDbName)
		if err != nil {
			app.EndTransfer(ctx, logId, taskId, "failed to obtain source db connection", err, nil)
			return
		}
		app.Log(ctx, logId, fmt.Sprintf("✓ 源库连接成功: %s", task.SrcDbName))
		logx.InfofContext(ctx, "transfer task [%d]: source db connected", taskId)

		// 获取迁移表信息
		app.Log(ctx, logId, "获取源库表信息...")
		var tables []dbi.Table
		if task.CheckedKeys == "all" {
			tables, err = srcConn.Metadata().GetTables()
			if err != nil {
				app.EndTransfer(ctx, logId, taskId, "failed to get source table information", err, nil)
				return
			}
			app.Log(ctx, logId, fmt.Sprintf("✓ 获取全部表信息: %d 个表", len(tables)))
		} else {
			tableNames := strings.Split(task.CheckedKeys, ",")
			tables, err = srcConn.Metadata().GetTables(tableNames...)
			if err != nil {
				app.EndTransfer(ctx, logId, taskId, "failed to get source table information", err, nil)
				return
			}
			app.Log(ctx, logId, fmt.Sprintf("✓ 获取指定表信息: %d 个表", len(tables)))
		}

		// 通过策略注册表分派迁移模式（开闭原则：新增模式只需注册策略，无需修改此处）
		pctx := &PipelineContext{
			Task:    task,
			TaskId:  taskId,
			LogId:   logId,
			SrcConn: srcConn,
			Tables:  tables,
		}
		if err := app.getPipeline().Execute(ctx, pctx); err != nil {
			// 只有「模式未注册」才是真正的 unsupported；其余 error 是策略自己失败返回的。
			// 原实现对所有 error 都按"不支持的模式"收尾，会把真实原因覆盖成误导性文案。
			var unsupported *UnsupportedModeError
			if errors.As(err, &unsupported) {
				app.EndTransfer(ctx, logId, taskId, "unsupported transfer mode", err, nil)
				return
			}
			// 现有策略都是「void + 内部 EndTransfer」：这里再收尾一次会重复写终态、重复发通知。
			// 仅当策略改为「只返回 error、内部不收尾」（日志仍停在 Running）时才补收尾 —— 两种实现都安全。
			if log := app.getTransferLog(logId); log == nil || log.Status == entity.DbTransferLogStatusRunning {
				app.EndTransfer(ctx, logId, taskId, "transfer failed", err, nil)
			}
			return
		}
	}, func(panicErr error) {
		app.EndTransfer(ctx, logId, taskId, "db transfer task panicked", panicErr, nil)
	})

	return logId, nil
}

// transferConfigFingerprint 计算影响迁移结果的任务配置指纹。
//
// 断点续传的前提是「本次要迁的表与上次完全一致」，但表清单一致并不代表配置一致：
// 改了名称大小写规则、目标库、删除重建策略或表选择后沿用旧检查点，
// 会把「按旧规则已迁完」的表当成完成而跳过，新规则下这些表从未真正写入目标库。
// 故把关键配置一并指纹化，配置变了就作废旧检查点重新开始。
//
// 参与指纹的字段：源库、目标库、目标类型、名称大小写规则、删除重建策略、表选择。
// 并发度不参与：它只影响速度，不影响迁移结果。
func transferConfigFingerprint(task *entity.DbTransferTask) string {
	if task == nil {
		return ""
	}
	parts := []string{
		fmt.Sprintf("src=%d:%s", task.SrcDbId, task.SrcDbName),
		fmt.Sprintf("tgt=%d:%s:%s", task.TargetDbId, task.TargetDbName, task.TargetDbType),
		fmt.Sprintf("nameCase=%d", task.NameCase),
		fmt.Sprintf("deleteTable=%d", task.DeleteTable),
		fmt.Sprintf("checked=%s", task.CheckedKeys),
	}
	return cryptox.Md5(strings.Join(parts, "|"))
}

// transfer2Db 迁移库到库
func (app *DbTransferAppImpl) transfer2Db(ctx context.Context, logId uint64, task *entity.DbTransferTask, srcConn *dbi.DbConn, tables []dbi.Table) {
	startTime := time.Now()
	taskId := task.Id
	// runGuard 由 EndTransfer 统一释放，此处不重复释放

	app.Log(ctx, logId, "========================================")
	app.Log(ctx, logId, fmt.Sprintf("开始执行迁移任务: %s", task.TaskName))
	app.Log(ctx, logId, "========================================")
	app.Log(ctx, logId, "迁移模式: 数据库 -> 数据库")
	app.Log(ctx, logId, fmt.Sprintf("源库: %s", task.SrcDbName))
	app.Log(ctx, logId, fmt.Sprintf("目标库: %s", task.TargetDbName))
	app.Log(ctx, logId, fmt.Sprintf("待迁移表: %d 个", len(tables)))
	if task.Concurrency > 0 {
		app.Log(ctx, logId, fmt.Sprintf("并发度: %d", task.Concurrency))
	}

	// 获取目标库连接
	app.Log(ctx, logId, "----------------------------------------")
	app.Log(ctx, logId, "[1/4] 连接目标数据库...")
	targetConn, err := app.dbApp.GetDbConn(ctx, uint64(task.TargetDbId), task.TargetDbName)
	if err != nil {
		app.EndTransfer(ctx, logId, taskId, "failed to get target db connection", err, nil)
		return
	}
	app.Log(ctx, logId, fmt.Sprintf("✓ 目标库连接成功: %s", task.TargetDbName))

	tableNames := collx.ArrayMap(tables, func(t dbi.Table) string { return t.TableName })
	sort.Strings(tableNames)

	// 目标库同样受表/列 ACL 约束：迁移会在目标库建表并写入数据，
	// 只校验源库等于给「往受保护表里灌数据」留了旁路。
	if err := sqlexec.AssertDumpTablesAllowed(ctx, app.tableAcl, uint64(task.TargetDbId), tableNames); err != nil {
		app.EndTransfer(ctx, logId, taskId, "target db table access denied", err, nil)
		return
	}

	// 在任何目标 DDL 前检查所有表，避免迁移到一半才发现名称碰撞或表达式不兼容。
	columns, err := srcConn.Metadata().GetColumns(tableNames...)
	if err == nil {
		err = export.ValidateNameConversion(tableNames, columns, int(task.NameCase), targetConn.Info.Type)
	}
	if err != nil {
		app.EndTransfer(ctx, logId, taskId, "target name validation failed", err, nil)
		return
	}

	// 初始化/加载断点检查点（上次失败重跑时跳过已完成表，实现断点续传）
	app.Log(ctx, logId, "[2/4] 初始化断点检查点...")
	cpStore := app.getCheckpointStore()
	cp, resume, err := initCheckpoint(cpStore, taskId, tableNames, transferConfigFingerprint(task))
	if err != nil {
		app.EndTransfer(ctx, logId, taskId, "failed to init transfer checkpoint", err, nil)
		return
	}
	pending := tableNames
	if resume {
		pending = remainingTables(cp.PlannedTables, cp.DoneTables)
		app.Log(ctx, logId, fmt.Sprintf("✓ 从断点恢复: %d/%d 表已完成，%d 表待迁移",
			len(cp.DoneTables), len(cp.PlannedTables), len(pending)))
		if len(pending) == 0 {
			// 上次在收尾前中断：无待迁表，直接完成
			if err := cpStore.Clear(taskId); err != nil {
				logx.ErrorfContext(ctx, "clear transfer checkpoint of task [%d] failed: %s", taskId, err.Error())
			}
			app.EndTransfer(ctx, logId, taskId, fmt.Sprintf("execute transfer task [taskId = %d] complete, time: %v", taskId, time.Since(startTime)), nil, nil)
			return
		}
	} else {
		app.Log(ctx, logId, "✓ 断点检查点初始化完成")
	}

	concurrency := normalizeConcurrency(task.Concurrency)

	// 聚合迁移进度指标（统一使用 mutex 保护，避免 atomic + mutex 混用）
	var totalRows int64
	var completedTablesCount int
	if resume {
		completedTablesCount = len(cp.DoneTables)
	}
	var progressMu sync.Mutex
	// 只更新缓存，不保存数据库（最后统一保存）
	updateProgress := func() {
		progressMu.Lock()
		rows := totalRows
		progressMu.Unlock()
		// 与 Log 共用同一把按 logId 的锁：否则并发时后写会覆盖刚追加的运行日志行
		app.mutateTransferLog(logId, func(log *entity.DbTransferLog) {
			log.TableCount = len(tableNames)
			log.TotalRows = rows
		})
	}
	updateProgress()

	// 阶段1：DDL先行（串行）
	app.Log(ctx, logId, "[3/4] 阶段1: 迁移表结构 (DDL)...")
	if err := app.executeDDLPhase(ctx, logId, task, targetConn, pending); err != nil {
		app.EndTransfer(ctx, logId, taskId, fmt.Sprintf("transfer table [%s] ddl failed", err.Error()), err, nil)
		return
	}

	// 阶段2：数据导入（并发工作池）
	app.Log(ctx, logId, "[4/4] 阶段2: 迁移表数据...")
	finalRows, err := app.executeDataPhase(ctx, logId, task, srcConn, targetConn, tables, pending, concurrency, &totalRows, &completedTablesCount, &progressMu, updateProgress, cpStore)
	if err != nil {
		app.EndTransfer(ctx, logId, taskId, "transfer table failed", err, nil)
		return
	}
	// 最终同步 + 清除断点检查点
	updateProgress()
	if err := cpStore.Clear(taskId); err != nil {
		logx.ErrorfContext(ctx, "clear transfer checkpoint of task [%d] failed: %s", taskId, err.Error())
	}
	app.Log(ctx, logId, fmt.Sprintf("✓ 阶段2完成: %d 个表数据迁移成功", len(pending)))
	app.EndTransfer(ctx, logId, taskId, fmt.Sprintf("execute transfer task [taskId = %d] complete, time: %v, total rows: %d", taskId, time.Since(startTime), finalRows), nil, nil)
}

// executeDDLPhase 阶段1：串行迁移所有待迁表的结构（DDL含DROP重建）。
func (app *DbTransferAppImpl) executeDDLPhase(ctx context.Context, logId uint64, task *entity.DbTransferTask, targetConn *dbi.DbConn, pending []string) error {
	for i, tableName := range pending {
		// 每张表前检查存活性：DDL 阶段是串行的，被停止时不应再往下建表
		if !app.transferAlive(ctx) {
			return transferStopError()
		}
		app.Log(ctx, logId, fmt.Sprintf("  [%d/%d] 迁移表结构: %s", i+1, len(pending), tableName))
		if err := app.transferTableDDL2Db(ctx, logId, task, targetConn, tableName); err != nil {
			return fmt.Errorf("table [%s]: %s", tableName, err.Error())
		}
		app.Log(ctx, logId, fmt.Sprintf("  ✓ 表结构迁移完成: %s", tableName))
	}
	app.Log(ctx, logId, fmt.Sprintf("✓ 阶段1完成: %d 个表结构迁移成功", len(pending)))
	return nil
}

// executeDataPhase 阶段2：按主键分片规划后进并发工作池导入数据。
// 返回最终总行数。
func (app *DbTransferAppImpl) executeDataPhase(
	ctx context.Context, logId uint64, task *entity.DbTransferTask,
	srcConn *dbi.DbConn, targetConn *dbi.DbConn,
	tables []dbi.Table, pending []string,
	concurrency int,
	totalRows *int64, completedTablesCount *int,
	progressMu *sync.Mutex, updateProgress func(),
	cpStore checkpointStore,
) (int64, error) {
	taskId := task.Id
	type dataTask struct {
		table string
		where string
	}
	var dataTasks []dataTask
	tableRemaining := make(map[string]int)
	for _, tableName := range pending {
		var tableRows int
		for _, tb := range tables {
			if tb.TableName == tableName {
				tableRows = tb.TableRows
				break
			}
		}
		wheres := app.PlanTableShards(ctx, logId, srcConn, tableName, tableRows)
		if len(wheres) == 0 {
			wheres = []string{""}
		}
		tableRemaining[tableName] = len(wheres)
		if len(wheres) > 1 {
			app.Log(ctx, logId, fmt.Sprintf("  表 %s: %d 个分片, 约 %d 行", tableName, len(wheres), tableRows))
		}
		for _, w := range wheres {
			dataTasks = append(dataTasks, dataTask{table: tableName, where: w})
		}
	}
	app.Log(ctx, logId, fmt.Sprintf("共 %d 个数据迁移任务 (含分片)", len(dataTasks)))

	errGroup, gctx := errgroup.WithContext(ctx)
	errGroup.SetLimit(concurrency)
	for _, dt := range dataTasks {
		errGroup.Go(func() (taskErr error) {
			defer gox.Recover(func(e error) {
				if taskErr == nil {
					taskErr = fmt.Errorf("transfer table [%s] data panicked: %w", dt.table, e)
				}
			})
			// 停止/接管判定：本次执行是否仍归属本实例（未被抢占）+ 是否收到停止标记，与 sync 侧对齐
			if !app.transferAlive(gctx) {
				return transferStopError()
			}
			lastStmtCount := 0
			if err := app.transferTableData2Db(gctx, logId, task, targetConn, dt.table, dt.where, func(stmtCount int) {
				if stmtCount < lastStmtCount {
					lastStmtCount = 0
				}
				if stmtCount > lastStmtCount {
					progressMu.Lock()
					*totalRows += int64(stmtCount - lastStmtCount)
					progressMu.Unlock()
					lastStmtCount = stmtCount
				}
			}); err != nil {
				return err
			}
			progressMu.Lock()
			tableRemaining[dt.table]--
			last := tableRemaining[dt.table] == 0
			if last {
				*completedTablesCount++
			}
			completed := *completedTablesCount
			progressMu.Unlock()
			if last {
				updateProgress()
				app.Log(gctx, logId, fmt.Sprintf("  ✓ 表数据迁移完成: %s (%d/%d)", dt.table, completed, len(pending)))
				// 断点续传状态持久化失败必须让本次执行失败：
				// 只记日志继续跑完的话，检查点与实际进度不一致，
				// 下次重跑会把「实际未完成」的表当成已完成而跳过，数据静默缺失。
				if err := cpStore.AppendDone(taskId, dt.table); err != nil {
					return fmt.Errorf("save transfer checkpoint of table [%s] failed: %w", dt.table, err)
				}
			}
			return nil
		})
	}
	if err := errGroup.Wait(); err != nil {
		return 0, err
	}
	progressMu.Lock()
	finalRows := *totalRows
	progressMu.Unlock()
	return finalRows, nil
}

// transferTableDDL2Db 迁移单表结构：源库dump DDL → 目标库导入
func (app *DbTransferAppImpl) transferTableDDL2Db(ctx context.Context, logId uint64, task *entity.DbTransferTask, targetConn *dbi.DbConn, tableName string) error {
	return app.dumpAndImport(ctx, logId, targetConn, &dto.DumpDb{
		LogId:         logId,
		DbId:          uint64(task.SrcDbId),
		DbName:        task.SrcDbName,
		TargetDbType:  dbi.DbType(task.TargetDbType),
		Tables:        []string{tableName},
		DumpDDL:       true,
		DumpData:      false,
		SkipDropTable: task.DeleteTable == entity.DbTransferTaskDeleteTableNo,
		NameCase:      int(task.NameCase),
		Log: func(msg string) { // 记录日志
			app.Log(ctx, logId, msg)
		},
	})
}

// transferTableData2Db 迁移单表数据：源库dump（可带where分片过滤）→ 目标库批级事务导入。
// where为空表示整表导入。onRows为分片内insert行数回调（可为nil），用于上层聚合迁移进度。
// 分片导入无DDL：默认（建表前 DROP 重建）下重跑由阶段1自清理保证幂等；若任务配置为「不删除表」
// （deleteTable=否），阶段1不含 DROP，重跑可能重复插入，需由调用方保证目标表为空或不存在。
func (app *DbTransferAppImpl) transferTableData2Db(ctx context.Context, logId uint64, task *entity.DbTransferTask, targetConn *dbi.DbConn, tableName, where string, onRows func(stmtCount int)) error {
	dump := &dto.DumpDb{
		LogId:        logId,
		DbId:         uint64(task.SrcDbId),
		DbName:       task.SrcDbName,
		TargetDbType: dbi.DbType(task.TargetDbType),
		Tables:       []string{tableName},
		DumpDDL:      false,
		DumpData:     true,
		NameCase:     int(task.NameCase),
		Log: func(msg string) { // 记录日志
			app.Log(ctx, logId, msg)
		},
		Progress: func(currentTable string, stmtType dbi.DumpKind, stmtCount int, currentStmtTypeEnd bool) {
			if stmtType == dbi.DumpKindInsert {
				if onRows != nil {
					onRows(stmtCount)
				}
				if currentStmtTypeEnd {
					app.Log(ctx, logId, fmt.Sprintf("execute transfer table [%s] insert %d rows", currentTable, stmtCount))
				}
			}
		},
	}
	if where != "" {
		dump.TableFilter = map[string]string{tableName: where}
	}
	return app.dumpAndImport(ctx, logId, targetConn, dump)
}

// dumpAndImport 将dump生成的SQL产物流式导入目标库：dump侧goroutine写入管道，
// 导入侧从管道批级消费。任一侧失败即中止管道并等待对侧退出，避免goroutine与管道泄漏。
func (app *DbTransferAppImpl) dumpAndImport(ctx context.Context, logId uint64, targetConn *dbi.DbConn, dump *dto.DumpDb) error {
	pr, pw := io.Pipe()
	defer pr.Close()
	dump.Writer = pw
	dumpDone := make(chan error, 1)

	gox.Go(func() {
		defer pw.Close()
		err := app.dbApp.DumpDb(ctx, dump)
		dumpDone <- err
		if err != nil {
			app.Log(ctx, logId, fmt.Sprintf("db dump failed: %s", err.Error()))
			pr.CloseWithError(err)
		}
	}, func(panicErr error) {
		// dump协程panic时必须也投递结果并中断管道，否则消费侧<-dumpDone永久阻塞（任务挂死、守卫不释放）；
		// 用select+default防止panic发生在首次投递之后时重复发送阻塞
		select {
		case dumpDone <- fmt.Errorf("db dump panicked: %w", panicErr):
		default:
		}
		pr.CloseWithError(panicErr)
	})

	if err := app.ImportDumpStream(ctx, logId, targetConn, pr); err != nil {
		// 通知dump侧中止并等待其退出，避免goroutine与管道泄漏
		pr.CloseWithError(err)
		<-dumpDone
		return err
	}
	return <-dumpDone
}

func (app *DbTransferAppImpl) transfer2File(ctx context.Context, logId uint64, task *entity.DbTransferTask, tables []dbi.Table) {
	taskId := task.Id
	// 1、新增迁移文件数据
	nowTime := time.Now()
	tFile := &entity.DbTransferFile{
		TaskId:     taskId,
		CreateTime: &nowTime,
		Status:     entity.DbTransferFileStatusRunning,
		FileDbType: cmp.Or(task.TargetFileDbType, task.TargetDbType),
	}
	// 后续异步写入依赖tFile.Id更新状态，保存失败需直接中止迁移
	if err := app.transferFileApp.Save(ctx, tFile); err != nil {
		app.EndTransfer(ctx, logId, taskId, "failed to save transfer file record", err, nil)
		return
	}

	fileType := cmp.Or(task.GetExtraString("fileType"), "sql")
	// 文件类型白名单：Extra可被任务保存接口写入，非预期值（如含路径分隔符）会污染存储文件名与扩展名
	if fileType != "sql" && fileType != "zip" {
		app.Log(ctx, logId, fmt.Sprintf("unsupported transfer file type [%s], fallback to sql", fileType))
		fileType = "sql"
	}
	filename := fmt.Sprintf("dtf_%s.%s", timex.TimeNo(), fileType)
	// 导出文件是整库明文产物（含数据），必须声明为私有：只能经迁移模块带 db:transfer:files:down 权限码的
	// 下载入口获取，不能因为知道 fileKey 就走通用文件路由匿名拉走。恢复链路自身在路由上已校权限码，
	// 故直接走 GetReader 取流，不受该限制影响
	fileKey, writer, closeFunc, err := app.fileApp.NewWriter(ctx, "", filename, fileentity.FileAccessModePrivate)
	if err != nil {
		app.EndTransfer(ctx, logId, taskId, "create file error", err, nil)
		return
	}
	// 从tables提取表名
	tableNames := collx.ArrayMap(tables, func(t dbi.Table) string { return t.TableName })
	// 2、把源库数据迁移到文件
	app.Log(ctx, logId, fmt.Sprintf("start transfer table data to files: %s", filename))
	app.Log(ctx, logId, fmt.Sprintf("dialect type of target db file: %s", task.TargetFileDbType))

	// Run 本身已在后台协程执行，这里不能再起第二层异步协程：
	// NewWriter/closeFunc 捕获的是外层 stopCtx，内层 dump 尚未结束时 Run 返回会触发
	// defer stopCancel，文件收尾便拿到 context canceled（真实 UI 迁移稳定失败）。
	// 文件创建、dump、加密/压缩收尾与状态落库必须在同一个调用作用域内完成。
	// transfer2File的行数统计：DumpDbScript每表dataCount从0重新计数，
	// 用lastStmtCount差值法跨表累加（与transfer2Db同理）
	var fileTotalRows int64
	// 按表记录最新累计行数（并发安全、幂等），替代共享 lastStmtCount 差值法
	rowCounter := newTableRowCounter()

	// defer LIFO下注册越靠后执行越早，以下注册顺序确保实际执行顺序为：
	// panic捕获 → 关闭/保存文件 → 任务与文件状态收尾
	// runGuard 由 EndTransfer 统一释放，此处不重复释放

	// 任务状态与文件记录统一收尾：必须在closeFunc之后执行，
	// closeFunc才会真正关闭写入流并完成文件落盘/上传与记录保存，
	// 否则会出现“记录已标成功但物理文件不存在/关闭失败未反映到状态”的不一致
	defer func() {
		// 更新迁移指标
		log := app.getTransferLog(logId)
		if log != nil {
			log.TableCount = len(tableNames)
			log.TotalRows = atomic.LoadInt64(&fileTotalRows)
			// 文件迁移的日志列表需要明确指向本次产物；仅写运行日志不够，
			// 历史记录无法在文件被清理后仍说明它对应哪个备份。
			log.TargetFile = filename
			app.setTransferLog(logId, log)
		}
		if err != nil {
			app.EndTransfer(ctx, logId, taskId, "db transfer to file failed", err, nil)
			tFile.Status = entity.DbTransferFileStatusFail
		} else {
			app.EndTransfer(ctx, logId, taskId, "database transfer complete", nil, nil)
			tFile.Status = entity.DbTransferFileStatusSuccess
			tFile.FileKey = fileKey
		}
		// EndTransfer 释放守卫后，停止监视协程可能取消执行 ctx；文件终态仍必须落库，
		// 否则任务显示成功而文件记录永远停在“运行中”。只剥取消信号，保留 trace/登录态。
		if updErr := app.transferFileApp.UpdateById(context.WithoutCancel(ctx), tFile); updErr != nil {
			logx.ErrorfContext(ctx, "failed to update transfer file [%d] status: %s", tFile.Id, updErr.Error())
		}
	}()

	// 关闭并保存物理文件的 defer 必须最先注册（LIFO 下最后执行）：
	// 它同时负责失败路径上删除孤儿文件。若放在加密器创建之后，NewWriter 失败（如未配置 aes.key）
	// 会直接 return，已打开的文件句柄与空文件就无人回收。
	// closeFunc自身失败（关闭/上传/保存新文件失败并已删除物理文件）也必须并入err
	defer func() {
		if closeErr := closeFunc(&err); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close and save the transfer file: %w", closeErr)
		}
	}()

	// 落盘加密必须在本协程内创建并收尾。
	//
	// 加密器包在压缩器外层：磁盘上是「密文（含压缩后的数据）」，下载与恢复侧透明解密；
	// 未配置 aes.key 时直接失败——宁可不产出备份，也不落一份「看起来加密了」的明文。
	//
	// 作用域是关键：此前在外层函数创建并 defer Close，而写数据在 gox.Go 协程里。
	// 外层函数返回时先执行 Close（写出 0 长度终止块），协程随后写入的数据排在终止块之后，
	// 恢复端读到 size==0 即 EOF —— 备份文件恢复出来是空库，状态却标成功。
	// 现在按 LIFO 注册顺序保证执行顺序为：zip 收尾 → 加密终止块 → 关闭保存文件 → 落状态。
	encWriter, encErr := backupenc.NewWriter(writer)
	if encErr != nil {
		err = fmt.Errorf("initialize backup encryption: %w", encErr)
		return
	}
	writer = encWriter

	// 加密器收尾必须在此注册（晚于 closeFunc → LIFO 下先执行）：
	// 顺序是 zip 收尾 → 写加密终止块 → 关闭保存物理文件。若反过来，文件先被关闭保存，
	// 终止块写不进去，恢复端读不到结束标记（表现为备份不可恢复）。
	defer func() {
		if closeErr := encWriter.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to finalize backup encryption: %w", closeErr)
		}
	}()
	defer gox.Recover(func(e error) {
		if err == nil {
			err = e
		}
	})

	// 保留 ctx 的值（traceId、登录账号、执行标识）但脱离请求取消信号：
	// 用 context.Background() 会丢掉登录账号，dump 的表/列 ACL 判定将退化为
	// 「按未解析角色处理」，定时任务（以创建者身份运行）反而会被自己的保护规则挡住。
	ctx = context.WithoutCancel(ctx)
	// 停止/被接管时取消 dump：导出大库时 IO 阻塞在读库上，没有取消信号就只能等它读完
	stopCtx, stopCancel := app.withTransferStopCancel(ctx)
	defer stopCancel()
	ctx = stopCtx

	if fileType == "zip" {
		zipWriter := zip.NewWriter(writer)
		// zip收尾失败（磁盘满/IO错误）必须并入err，否则文件损坏但状态标成功
		defer func() {
			if closeErr := zipWriter.Close(); closeErr != nil && err == nil {
				err = fmt.Errorf("failed to finalize zip archive: %w", closeErr)
			}
		}()
		// 创建SQL文件在ZIP内的条目
		writer, err = zipWriter.Create(strings.TrimSuffix(filename, ".zip") + ".sql")
		if err != nil {
			return
		}
	}

	err = app.dbApp.DumpDb(ctx, &dto.DumpDb{
		LogId:        logId,
		DbId:         uint64(task.SrcDbId),
		DbName:       task.SrcDbName,
		TargetDbType: dbi.DbType(task.TargetFileDbType),
		Tables:       tableNames,
		DumpDDL:      true,
		DumpData:     true,
		// 备份文件是可直接恢复的明文产物，必须与即席导出同档脱敏。
		Mask:          true,
		SkipDropTable: task.DeleteTable == entity.DbTransferTaskDeleteTableNo,
		NameCase:      int(task.NameCase),
		Writer:        writer,
		Log: func(msg string) { // 记录日志
			app.Log(ctx, logId, msg)
		},
		Progress: func(currentTable string, stmtType dbi.DumpKind, stmtCount int, _ bool) {
			if stmtType != dbi.DumpKindInsert {
				return
			}
			atomic.StoreInt64(&fileTotalRows, rowCounter.observe(currentTable, stmtCount))
		},
	})
	if err != nil {
		// 任务/文件状态由上方收尾defer统一按err落定（含closeFunc失败），此处不重复结束
		return
	}
}

// GetDbTransferTaskApp 获取迁移任务应用门面
func GetDbTransferTaskApp() DbTransferTask {
	return ioc.Get[DbTransferTask]()
}
