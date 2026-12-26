package application

import (
	"context"
	"fmt"
	fileapp "mayfly-go/internal/file/application"
	fileentity "mayfly-go/internal/file/domain/entity"
	"mayfly-go/internal/machine/config"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/i18n"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"mayfly-go/pkg/utils/jsonx"
	"mayfly-go/pkg/utils/stringx"
	"mayfly-go/pkg/utils/timex"
	"time"

	"github.com/gorilla/websocket"
)

type MachineTermOp interface {
	base.App[*entity.MachineTermOp]

	// 终端连接操作
	TermConn(ctx context.Context, cli *mcm.Cli, wsConn *websocket.Conn, rows, cols int, charset string) error

	GetPageList(ctx context.Context, condition *entity.MachineTermOp, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineTermOp], error)

	// 定时删除终端文件回放记录
	TimerDeleteTermOp()
}

type machineTermOpAppImpl struct {
	base.AppImpl[*entity.MachineTermOp, repository.MachineTermOp]

	fileApp fileapp.File `inject:"T"`
}

var _ MachineTermOp = (*machineTermOpAppImpl)(nil)

func (m *machineTermOpAppImpl) TermConn(ctx context.Context, cli *mcm.Cli, wsConn *websocket.Conn, rows, cols int, charset string) error {
	var recorder *mcm.Recorder
	var termOpRecord *entity.MachineTermOp

	// 开启终端操作记录
	if cli.Info.EnableRecorder {
		now := time.Now()
		la := contextx.GetLoginAccount(ctx)

		termOpRecord = new(entity.MachineTermOp)

		termOpRecord.CreateTime = &now
		termOpRecord.Creator = la.Username
		termOpRecord.CreatorId = la.Id

		termOpRecord.MachineCode = cli.Info.Code
		termOpRecord.Username = cli.Info.Username

		// 录像回放在前端由 AsciinemaPlayer 直接按文件地址取流（无法附带 Authorization 头），故保持 public
		// 文件记录先登记（而非等写入结束再登记）：录像写入可能持续很久，
		// 进程中途被杀时物理文件仍「有主」，清理任务能按记录回收它；
		// 否则它成了无主孤儿 —— 没人能下载，也永远不会被回收
		fileKey, wc, closeFunc, err := m.fileApp.NewWriterWithRecord(ctx, fmt.Sprintf("mto_%s_%s.cast", termOpRecord.MachineCode, timex.TimeNo()), fileentity.FileAccessModePublic)
		if err != nil {
			return errorx.NewBizf("failed to create a terminal playback log file: %v", err)
		}
		defer closeFunc(&err)

		termOpRecord.FileKey = fileKey
		recorder = mcm.NewRecorder(wc)

		// 先落库再开会话：进程异常退出时，操作记录行仍在（否则整个会话的审计痕迹全丢）
		// 落库失败时把错误留给 closeFunc：它会连带删掉已创建的物理文件与文件记录，
		// 不留下无主孤儿
		if err = m.Insert(ctx, termOpRecord); err != nil {
			return errorx.NewBizf("failed to create the terminal operation record: %v", err)
		}
	}

	createTsParam := &mcm.CreateTerminalSessionParam{
		SessionId: stringx.Rand(16),
		Cli:       cli,
		WsConn:    wsConn,
		Rows:      rows,
		Cols:      cols,
		Charset:   charset,
		Recorder:  recorder,
		LogCmd:    cli.Info.EnableRecorder,
		// 提示文案的语言在会话建立时从请求上下文取一次：
		// 会话比请求活得久，不能把请求上下文直接带进会话里
		Lang: i18n.GetLangFromCtx(ctx),
	}

	// 终端会话内逐条命令走与 API、AI Agent 同一个前置校验：
	// 此前这里命中正则就直接拒绝，既不看处置级别，也与另外两个入口的判定口径分叉
	createTsParam.CmdFilterFuncs = []mcm.CmdFilterFunc{func(cmd string) (string, error) {
		// 第二个返回值是不阻断的「仅提醒」命中提示，由终端会话写回页面
		return CheckMachineCmd(ctx, cli.Info.CodePath, cmd)
	}}

	// 命令记录增量落库：命令一执行就更新，进程被杀也不丢已执行的命令。
	// 更新的是全量快照，且由会话内的单一 goroutine 串行落库，顺序天然正确
	createTsParam.OnCmdRecorded = func(cmds []*mcm.ExecutedCmd) {
		if termOpRecord == nil {
			return
		}
		// 用副本更新：termOpRecord 还会被会话结束路径写入，原地改会与它产生数据竞争
		rec := *termOpRecord
		rec.ExecCmds = jsonx.ToStr(cmds)
		if updateErr := m.UpdateById(ctx, &rec); updateErr != nil {
			logx.Warnf("failed to update the terminal operation record: %s", updateErr.Error())
		}
	}

	mts, err := mcm.NewTerminalSession(createTsParam)
	if err != nil {
		return err
	}

	mts.Start()
	defer mts.Stop()

	if termOpRecord == nil {
		return nil
	}

	// 排空增量落库后再做最终落库：最终记录是全量快照，
	// 若与增量写并发，先前的旧快照会覆盖它，命令记录就少了最后几条
	return mts.CloseCmdRecordSink(func() error {
		now := time.Now()
		termOpRecord.EndTime = &now
		termOpRecord.ExecCmds = jsonx.ToStr(mts.GetExecCmds())
		return m.UpdateById(ctx, termOpRecord)
	})
}

func (m *machineTermOpAppImpl) GetPageList(ctx context.Context, condition *entity.MachineTermOp, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineTermOp], error) {
	// orderBy 必须下传仓储：漏传会让调用方指定的排序静默失效，分页因此拿到不确定的行序
	return m.GetRepo().GetPageList(ctx, condition, pageParam, orderBy...)
}

func (m *machineTermOpAppImpl) TimerDeleteTermOp() {
	logx.Debug("start deleting machine terminal playback records every hour...")
	_ = taskx.BindCronTaskWithLock("machine-termop-cleanup", "@every 60m", 30*time.Minute, true, func() {
		// 定时任务没有请求上下文：显式造一个带 traceId 的任务级 ctx，
		// 使这一轮的所有写入既能串联日志，也能如实记为系统操作而非无痕归属
		ctx := contextx.WithTraceId(context.Background())
		defer gox.Recover()
		startDate := time.Now().AddDate(0, 0, -config.GetMachine(ctx).TermOpSaveDays)
		cond := &entity.MachineTermOpQuery{
			StartCreateTime: &startDate,
		}
		termOps, err := m.GetRepo().SelectByQuery(ctx, cond)
		if err != nil {
			return
		}

		for _, termOp := range termOps {
			if err := m.DeleteTermOp(ctx, termOp); err != nil {
				logx.Warnf("failed to delete terminal playback record: %s", err.Error())
			}
		}
	})
}

// 删除终端记录即对应文件
func (m *machineTermOpAppImpl) DeleteTermOp(ctx context.Context, termOp *entity.MachineTermOp) error {
	if err := m.DeleteById(context.Background(), termOp.Id); err != nil {
		return err
	}

	return m.fileApp.Remove(ctx, termOp.FileKey)
}
