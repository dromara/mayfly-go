package transfer

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mayfly-go/internal/db/application/runlog"
	"mayfly-go/internal/db/domain/entity"
	msgdto "mayfly-go/internal/msg/application/dto"
	"mayfly-go/internal/pkg/event"
	"mayfly-go/pkg/cache"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
)

// 迁移执行日志：任务运行日志的创建、追加、实时缓存、收尾落库。

// transferLogEndColumns 日志收尾必须写入的列。
// 需显式指定：GORM以结构体更新时会跳过零值字段，而失败状态、0行、0耗时等收尾值恰为零值，
// 不指定列会导致这些值丢失（如状态停留在「执行中」）。
var transferLogEndColumns = []string{"status", "err_text", "duration_ms", "total_rows", "table_count", "target_file", "run_log"}

func (app *DbTransferAppImpl) CreateLog(ctx context.Context, taskId uint64, purpose entity.DbTransferLogPurpose) (uint64, error) {
	task, err := app.GetById(ctx, taskId)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	_, runId := transferRunFromContext(ctx)
	log := &entity.DbTransferLog{
		TaskId:     taskId,
		RunId:      runId,
		CreateTime: &now,
		Mode:       task.Mode,
		Purpose:    purpose,
		Status:     entity.DbTransferLogStatusRunning,
	}
	if err := app.transferLogRepo.Insert(ctx, log); err != nil {
		return 0, err
	}
	return log.Id, nil
}

// transferPurposeOfMode 由迁移模式推导「迁移执行」的日志用途：文件模式为导出文件，否则为库到库迁移。
// 校验用途与此无关，由 Verify 直接指定 DbTransferLogPurposeVerify。
func transferPurposeOfMode(mode entity.TransferMode) entity.DbTransferLogPurpose {
	if mode == entity.DbTransferTaskModeFile {
		return entity.DbTransferLogPurposeExport
	}
	return entity.DbTransferLogPurposeTransfer
}

// GetLogPageList 获取任务执行日志列表（不含运行日志内容，列表页只需状态与指标）
func (app *DbTransferAppImpl) GetLogPageList(ctx context.Context, condition *entity.DbTransferLogQuery, orderBy ...string) (*model.PageResult[*entity.DbTransferLog], error) {
	res, err := app.transferLogRepo.GetPageList(ctx, condition, orderBy...)
	if err != nil {
		return nil, err
	}
	// 执行中的任务指标只写缓存未落库，故查询第一页（最新一条）时用缓存的实时值覆盖DB中可能过时的数据。
	// 只读缓存不回查 DB：已结束任务的指标已落库无需合并，而回查会把 run_log 大文本整行读出
	if res != nil && len(res.List) > 0 && condition.PageNum <= 1 {
		latestLog := res.List[0]
		cachedLog := app.getTransferLogCache(latestLog.Id)
		if cachedLog != nil {
			if cachedLog.TotalRows > 0 {
				latestLog.TotalRows = cachedLog.TotalRows
			}
			if cachedLog.TableCount > 0 {
				latestLog.TableCount = cachedLog.TableCount
			}
			if cachedLog.DurationMs > 0 {
				latestLog.DurationMs = cachedLog.DurationMs
			}
		}
	}
	return res, nil
}

// GetLogWithRunLog 按日志 id 获取单条执行日志的运行日志与状态。
// 运行日志内容不在列表中返回，由该入口按需获取：执行中的日志命中缓存则取缓存，保证实时视图看到最新内容。
func (app *DbTransferAppImpl) GetLogWithRunLog(ctx context.Context, logId uint64) (*entity.DbTransferLog, error) {
	log := app.getTransferLog(ctx, logId)
	if log == nil {
		return nil, errorx.NewBizf("transfer log [%d] not found", logId)
	}
	return log, nil
}

// appendRunLine 向日志对象追加一行带时间戳的运行记录（纯内存操作，是否回写缓存由调用方决定）
//
// 长度治理交给 runlog：迁移日志只在收尾一次性落库，超出 text 列上限会让收尾 UPDATE 整行
// 失败（日志永远停在「执行中」，行数/耗时指标全丢），比「日志变短」恶劣得多；数据校验还会
// 一次性写入整段报告 JSON（单行即可能超列宽），所以必须由兼顾单行的 Fold 兜住硬上限。
func appendRunLine(log *entity.DbTransferLog, msg string) {
	ts := time.Now().Format("15:04:05.000")
	log.RunLog = runlog.Append(log.RunLog, fmt.Sprintf("[%s] %s\n", ts, msg))
}

// Log 向运行日志追加一行带时间戳的记录，并同步更新缓存以供前端实时查看。
// 仅写入 RunLog（用户可见），不重复写入系统日志，与 sync 模块 appendRunLog 行为一致。
// transferLogLocks 按 logId 串行化运行日志的「读快照—追加—写回」。
//
// 缓存里的 RunLog 是整串读改写：多表并发迁移（task.Concurrency > 0）时多个协程同时
// appendRunLine，后写会整体覆盖前写 —— 丢行不可恢复，落库的 run_log 与实际过程不一致，
// 排查现场时会被误导。这类丢失不报错、也不体现在任务状态上，只能靠互斥保证。
var transferLogLocks sync.Map // map[uint64]*sync.Mutex

func transferLogMutex(logId uint64) *sync.Mutex {
	actual, _ := transferLogLocks.LoadOrStore(logId, new(sync.Mutex))
	return actual.(*sync.Mutex)
}

// mutateTransferLog 串行化「取缓存副本 → 修改 → 写回」。
//
// 所有对运行日志的读改写都必须走这里，不能只有 Log：进度更新(setTransferLog 写 TableCount/TotalRows)、
// 校验指标、收尾摘要各自都持有独立副本，与 Log 并发时会互相覆盖（丢行不可恢复，TotalRows 还会回退）。
func (app *DbTransferAppImpl) mutateTransferLog(ctx context.Context, logId uint64, fn func(*entity.DbTransferLog)) {
	mu := transferLogMutex(logId)
	mu.Lock()
	defer mu.Unlock()

	log := app.getTransferLog(ctx, logId)
	if log == nil {
		return
	}
	fn(log)
	app.setTransferLog(logId, log)
}

func (app *DbTransferAppImpl) Log(ctx context.Context, logId uint64, msg string) {
	app.mutateTransferLog(ctx, logId, func(log *entity.DbTransferLog) {
		appendRunLine(log, msg)
	})
}

// runEndTitles 运行日志收尾摘要标题，按本次执行的用途区分文案。
// 校验与迁移共用收尾逻辑，若统一用迁移措辞，会让人误以为一次只读校验执行了数据迁移
type runEndTitles struct {
	success    string // 成功收尾标题
	fail       string // 失败收尾标题
	tableCount string // 表数统计行的前缀（"迁移表数" vs "校验表数"）
	rowCount   string // 行数统计行的前缀（"迁移行数" vs "校验行数"）
}

var (
	// 数据迁移（库→库、库→文件）收尾标题
	transferEndTitles = runEndTitles{success: "迁移执行完成", fail: "迁移执行失败", tableCount: "迁移表数", rowCount: "迁移行数"}

	// 数据校验收尾标题：校验全程只读比对，不写入任何数据；统计行措辞随之改为"校验"
	verifyEndTitles = runEndTitles{success: "数据校验完成", fail: "数据校验未通过", tableCount: "校验表数", rowCount: "校验行数"}
)

// EndTransfer 迁移执行收尾
func (app *DbTransferAppImpl) EndTransfer(ctx context.Context, logId uint64, taskId uint64, msg string, err error, extra map[string]any) {
	app.endRun(ctx, logId, taskId, msg, err, transferEndTitles)
}

// EndVerify 数据校验执行收尾
func (app *DbTransferAppImpl) EndVerify(ctx context.Context, logId uint64, taskId uint64, msg string, err error) {
	app.endRun(ctx, logId, taskId, msg, err, verifyEndTitles)
}

func (app *DbTransferAppImpl) endRun(ctx context.Context, logId uint64, taskId uint64, msg string, err error, titles runEndTitles) {
	// runGuard.Release 延迟到任务状态更新之后，防止窗口期内另一个 Run 获取守卫并启动

	// 执行标识以 ctx 中携带的为准：收尾可能发生在派生 ctx（WithoutCancel / errgroup）上，
	// 但执行标识必须一路带下来，否则收尾会退化成「任务级」操作，
	// 在锁被新执行接管时把新一轮的状态覆盖掉。
	runTaskId, runId := transferRunFromContext(ctx)
	if runTaskId != 0 {
		taskId = runTaskId
	}
	// 归属判定：只有 Redis 当前值仍等于本 runId 才允许写任务终态。
	current, currentErr := app.transferRunCurrent(taskId, runId)
	// 停止标记按 runId 隔离，旧 run 不会读到新 run 的停止意图。
	stopped, stopErr := app.runGuard.IsStopRequested(taskId, runId)
	if currentErr != nil || stopErr != nil {
		current = false
		if err == nil {
			err = fmt.Errorf("cannot confirm transfer run state: ownership=%v stop=%v", currentErr, stopErr)
		}
		logx.ErrorfContext(ctx, "transfer task [%d] run-state confirmation failed: ownership=%v stop=%v", taskId, currentErr, stopErr)
	}

	transferState := entity.DbTransferTaskRunStateSuccess
	logStatus := entity.DbTransferLogStatusSuccess
	if err != nil {
		msg = fmt.Sprintf("%s: %s", msg, err.Error())
		logx.ErrorContext(ctx, msg)
		transferState = entity.DbTransferTaskRunStateFail
		logStatus = entity.DbTransferLogStatusFail
	} else {
		logx.InfoContext(ctx, msg)
	}
	// 被停止的执行不算失败：任务与日志均记为终止态，且不发送失败通知
	if stopped {
		transferState = entity.DbTransferTaskRunStateStop
		logStatus = entity.DbTransferLogStatusStop
	}

	// 追加最终消息到运行日志
	log := app.getTransferLog(ctx, logId)
	if log != nil {
		// 计算耗时（防止负数：CreateTime 可能因时区/缓存问题晚于当前时间）
		if log.CreateTime != nil {
			ms := time.Since(*log.CreateTime).Milliseconds()
			if ms > 0 {
				log.DurationMs = ms
			}
		}

		// 输出执行摘要：必须追加到本对象而非经app.Log（其取的是缓存副本，与本对象互不影响），
		// 否则收尾摘要不会随下面的更新落库，日志只剩执行过程而看不到最终结果
		appendRunLine(log, "========================================")
		if err != nil && !stopped {
			appendRunLine(log, titles.fail)
			appendRunLine(log, fmt.Sprintf("错误信息: %s", err.Error()))
		} else if stopped {
			appendRunLine(log, "迁移执行被手动终止")
		} else {
			appendRunLine(log, titles.success)
		}
		appendRunLine(log, "========================================")
		if log.TableCount > 0 {
			appendRunLine(log, fmt.Sprintf("%s: %d", titles.tableCount, log.TableCount))
		}
		if log.TotalRows > 0 {
			appendRunLine(log, fmt.Sprintf("%s: %d", titles.rowCount, log.TotalRows))
		}
		if log.DurationMs > 0 {
			appendRunLine(log, fmt.Sprintf("总耗时: %d ms", log.DurationMs))
			if log.TotalRows > 0 {
				throughput := log.TotalRows * 1000 / log.DurationMs
				appendRunLine(log, fmt.Sprintf("吞吐量: %d 行/秒", throughput))
			}
		}
		appendRunLine(log, "========================================")

		log.Status = logStatus
		log.ErrText = ""
		if err != nil && !stopped {
			log.ErrText = err.Error()
		}
		// 回写缓存，保证前端实时视图与落库内容一致
		app.setTransferLog(logId, log)
		// 落库
		if err := app.transferLogRepo.UpdateById(context.Background(), log, transferLogEndColumns...); err != nil {
			logx.ErrorfContext(context.Background(), "failed to save transfer log [%d]: %s", log.Id, err.Error())
		}

		// 终态已落库：释放该日志的互斥条目（日志缓存有 TTL，锁没有，不删会按执行次数单调增长）
		transferLogLocks.Delete(logId)
	}

	// 修改任务状态
	// 被接管时不得覆盖新一轮的执行状态（否则新一轮跑完会被旧执行改成失败）
	if current {
		task := new(entity.DbTransferTask)
		task.Id = taskId
		task.RunningState = transferState
		if err := app.UpdateById(context.Background(), task); err != nil {
			logx.ErrorfContext(context.Background(), "failed to update transfer task [%d] running state: %s", taskId, err.Error())
		}
	} else {
		logx.WarnfContext(context.Background(), "db transfer task [%d] was preempted, skipping task state update for run [%s]", taskId, runId)
	}

	// 失败通知：手动停止不算失败，不发通知（用户是自己叫停的，不需要告警）
	if err != nil && !stopped {
		// 通知用不可取消的 ctx：停止/接管时 ctx 可能已取消，事件总线不应因 ctx 取消而丢消息
		app.notifyTaskRunFail(context.WithoutCancel(ctx), taskId, err.Error())
	}

	// 状态更新完成后再释放守卫，防止窗口期内另一个 Run 获取守卫并启动。
	// 只释放自己持有的那一轮：旧执行的收尾不得删掉新持有者的锁。
	if runId != "" {
		app.runGuard.ReleaseWithRunId(taskId, runId)
	} else {
		app.runGuard.Release(taskId)
	}
	// owner 化清理：只删本 run 的标记，旧 run 收尾不会误删新 run 的停止意图。
	if err := app.runGuard.ClearStopRequest(taskId, runId); err != nil {
		logx.ErrorfContext(context.Background(), "failed to clear transfer task [%d] stop marker: %s", taskId, err.Error())
	}
}

// ResetStaleRunningLogs 启动收尾：把仍处于「执行中」的日志置为失败。
// 进程重启或异常退出会带走执行协程，这些日志无人收尾，不处理将永远停留在「执行中」。
// 其他实例仍在持有的 runId 必须跳过，不能在滚动启动时把活跃日志误标为失败。
func (app *DbTransferAppImpl) ResetStaleRunningLogs(ctx context.Context) error {
	logs, err := app.transferLogRepo.SelectByCond(
		ctx, &entity.DbTransferLog{Status: entity.DbTransferLogStatusRunning},
		"id", "task_id", "run_id",
	)
	if err != nil {
		return err
	}
	for _, log := range logs {
		var active bool
		if log.RunId != "" {
			active, err = app.runGuard.IsCurrentRun(log.TaskId, log.RunId)
		} else {
			// 升级前旧日志没有 runId；只要任务仍有持有者就保守保留，避免误标活跃执行。
			active, err = app.runGuard.IsRunning(log.TaskId)
		}
		if err != nil {
			return fmt.Errorf("cannot confirm transfer log [%d] ownership: %w", log.Id, err)
		}
		if active {
			continue
		}
		upd := &entity.DbTransferLog{Id: log.Id, Status: entity.DbTransferLogStatusFail, ErrText: "transfer interrupted: server restarted"}
		if err := app.transferLogRepo.UpdateById(ctx, upd, "status", "err_text"); err != nil {
			return err
		}
	}
	return nil
}

// setVerifyMetrics 回填校验记录的表数/行数指标到缓存（收尾时随 transferLogEndColumns 落库）。
// 表数=校验涉及的表数量，行数=各表源侧行数之和；校验只读比对，行数为「涉及行数」而非「迁移行数」。
func (app *DbTransferAppImpl) setVerifyMetrics(ctx context.Context, logId uint64, report *TransferVerifyReport) {
	if report == nil {
		return
	}
	var totalRows int64
	for _, res := range report.Results {
		totalRows += res.SrcCount
	}
	app.mutateTransferLog(ctx, logId, func(log *entity.DbTransferLog) {
		log.TableCount = len(report.Results)
		log.TotalRows = totalRows
	})
}

// getTransferLogCache 只读迁移日志的运行中缓存（不回落 DB）：缓存里是执行中的日志，其指标为实时值
func (app *DbTransferAppImpl) getTransferLogCache(logId uint64) *entity.DbTransferLog {
	if logId == 0 {
		return nil
	}
	log := new(entity.DbTransferLog)
	if cache.Get(getTransferLogKey(logId), log) {
		return log
	}
	return nil
}

// getTransferLog 获取迁移日志（优先从内存缓存）
func (app *DbTransferAppImpl) getTransferLog(ctx context.Context, logId uint64) *entity.DbTransferLog {
	if logId == 0 {
		return nil // logId=0 表示无日志上下文（如单测直接调用），跳过 DB 查询
	}
	log := new(entity.DbTransferLog)
	if cache.Get(getTransferLogKey(logId), log) {
		return log
	}
	if app.transferLogRepo == nil {
		return nil // 仓储未注入时（测试场景）安全返回
	}
	log, err := app.transferLogRepo.GetById(ctx, logId)
	if err != nil {
		return nil
	}
	if log != nil {
		app.setTransferLog(logId, log)
	}
	return log
}

// setTransferLog 设置迁移日志缓存
func (app *DbTransferAppImpl) setTransferLog(logId uint64, log *entity.DbTransferLog) {
	// 实时日志缓存为加速读取的副本，写入失败不影响日志落库，明确忽略
	_ = cache.Set(getTransferLogKey(logId), log, time.Duration(TransferLogCacheTTLSeconds)*time.Second)
}

func getTransferLogKey(logId uint64) string {
	return fmt.Sprintf("mayfly:db_transfer_log:%d", logId)
}

// notifyTaskRunFail 通知任务创建者：本次执行失败。
//
// 为什么必须通知而不是只写运行日志：这些任务多数由 cron 触发，没人盯着界面，
// 失败只落在日志里等于功能静默失效（定时迁移停摆数日才被发现）。
//
// 收件人取任务创建者而非 ctx 里的登录账号：cron 执行上下文没有登录用户，
// 用当前账号会漏发（自动跑失败无人收到）或错发（谁手动点一次就改发给谁）。
// 通知失败只记日志——发通知失败不该把已经完成的收尾判成失败。
func (app *DbTransferAppImpl) notifyTaskRunFail(ctx context.Context, taskId uint64, errText string) {
	task, err := app.GetById(ctx, taskId)
	if err != nil || task == nil || task.CreatorId == 0 {
		logx.WarnfContext(ctx, "skip failure notification for transfer task [%d]: task or its creator is unavailable, err=%v", taskId, err)
		return
	}
	global.EventBus.Publish(ctx, event.EventTopicMsgTmplSend, msgdto.DbTaskRunFailEvent(task.TaskName, errText, task.CreatorId))
}
