package api

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/api/vo"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/application/transfer"
	"mayfly-go/internal/db/application/transfer/backupenc"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	fileapp "mayfly-go/internal/file/application"
	tagapp "mayfly-go/internal/tag/application"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

type DbTransferTask struct {
	dbTransferTaskApp transfer.DbTransferTask `inject:"T"`
	dbTransferFileApp transfer.DbTransferFile `inject:"T"`
	dbApp             application.Db          `inject:"T"`
	tagApp            tagapp.TagTreeReader    `inject:"T"`
	accessApp         accessapp.Access        `inject:"T"`
	dbSQLExecApp      sqlexec.DbSQLExec       `inject:"T"`
	fileApp           fileapp.File            `inject:"T"`
}

func (d *DbTransferTask) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取任务列表
		req.NewGet("", d.Tasks).RequiredPermissionCode("db:transfer:log"),

		// 保存任务
		req.NewPost("save", d.SaveTask).Log(req.NewLogSaveI(imsg.LogDtsSave)).RequiredPermissionCode("db:transfer:save"),

		// 删除任务
		req.NewDelete(":taskId/del", d.DeleteTask).Log(req.NewLogSaveI(imsg.LogDtsDelete)).RequiredPermissionCode("db:transfer:del"),

		// 启停用任务
		req.NewPost(":taskId/status", d.ChangeStatus).Log(req.NewLogSaveI(imsg.LogDtsChangeStatus)).RequiredPermissionCode("db:transfer:status"),

		// 立即执行任务
		req.NewPost(":taskId/run", d.Run).Log(req.NewLogI(imsg.LogDtsRun)).RequiredPermissionCode("db:transfer:run"),

		// 停止正在执行中的任务
		req.NewPost(":taskId/stop", d.Stop).Log(req.NewLogSaveI(imsg.LogDtsStop)).RequiredPermissionCode("db:transfer:stop"),

		// 数据校验：校验任务源库与目标库数据一致性，异步执行并返回日志id
		req.NewPost(":taskId/verify", d.Verify).Log(req.NewLogI(imsg.LogDtsVerify)).RequiredPermissionCode("db:transfer:verify"),

		// 导出文件管理-列表
		req.NewGet("/files/:taskId", d.Files).RequiredPermissionCode("db:transfer:files:down"),

		// 导出文件内容下载：导出文件写入时声明为私有，通用文件路由会拒读，这里是唯一取流入口
		req.NewGet("/files/content/:fileId", d.FileContent).Log(req.NewLogSaveI(imsg.LogDtsDownloadFile)).RequiredPermissionCode("db:transfer:files:down").NoRes(),

		// 导出文件管理-删除
		req.NewPost("/files/del/:fileId", d.FileDel).Log(req.NewLogSaveI(imsg.LogDtsDeleteFile)).RequiredPermissionCode("db:transfer:files:del"),

		req.NewPost("/files/run", d.FileRun).Log(req.NewLogSaveI(imsg.LogDtsRunSQLFile)).RequiredPermissionCode("db:transfer:files:run"),

		// 迁移任务历史日志列表（按 taskId 过滤 DbTransferLog，每次执行一条记录）
		req.NewGet(":taskId/logs", d.Logs).RequiredPermissionCode("db:transfer:log"),

		// 单条执行日志的运行日志内容（列表接口不返回大文本，按需获取）
		req.NewGet("logs/:logId/run", d.LogRun).RequiredPermissionCode("db:transfer:log"),
	}

	return req.NewConfs("/dbTransfer", reqs[:]...)
}

func (d *DbTransferTask) Tasks(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbTransferTaskQuery]()
	queryCond.AccessibleDbCodes = accessibleDbCodes(rc, d.tagApp)
	if len(queryCond.AccessibleDbCodes) == 0 {
		rc.ResData = model.NewEmptyPageResult[any]()
		return
	}

	res, err := d.dbTransferTaskApp.GetPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.DbTransferTask, *vo.DbTransferTaskListVO](res)

	// 源库类型按 dbCode 批量回查；稳定 code 已由任务表保存，路径不再落任务表。
	dbCodes := make([]string, 0, len(resVo.List))
	seenCode := make(map[string]bool, len(resVo.List))
	for _, item := range resVo.List {
		if item.SrcDbCode != "" && !seenCode[item.SrcDbCode] {
			seenCode[item.SrcDbCode] = true
			dbCodes = append(dbCodes, item.SrcDbCode)
		}
	}
	dbTypes, err := d.dbApp.GetDbTypesByDbCodes(rc.MetaCtx, dbCodes)
	biz.ErrIsNilAppendErr(err, "failed to obtain the database types: %s")
	for _, item := range resVo.List {
		item.SrcDbType = dbTypes[item.SrcDbCode]
	}

	for _, item := range resVo.List {
		// 运行状态以库里的最近一次执行结果为准（从未跑过的任务保持零值，即「未执行」），守卫只用于修正「当前是否在跑」：
		// 无条件写死成功会把失败、终止的任务也显示成成功
		running, err := d.dbTransferTaskApp.IsRunning(item.Id)
		biz.ErrIsNil(err)
		switch {
		case running:
			item.RunningState = entity.DbTransferTaskRunStateRunning
		case item.RunningState == entity.DbTransferTaskRunStateRunning:
			// 库里仍是执行中但守卫（本实例 + Redis 跨实例）已无人持有：执行协程随进程退出或锁已过期
			item.RunningState = entity.DbTransferTaskRunStateStop
		}
	}

	rc.ResData = resVo
}

func (d *DbTransferTask) SaveTask(rc *req.Ctx) {
	reqForm, task := rc.BindJsonAndCopyTo[form.DbTransferTaskForm, entity.DbTransferTask]()

	if task.Id > 0 {
		existing, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, task.Id)
		biz.ErrIsNil(err)
		d.assertTaskAccess(rc, existing)
	}
	d.assertTaskAccess(rc, task)
	rc.ReqParam = reqForm
	biz.ErrIsNil(d.dbTransferTaskApp.Save(rc.MetaCtx, task))
}

func (d *DbTransferTask) DeleteTask(rc *req.Ctx) {
	taskId := rc.PathParam("taskId")
	rc.ReqParam = taskId

	for _, id := range strings.Split(taskId, ",") {
		task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, cast.ToUint64(id))
		biz.ErrIsNil(err)
		d.assertTaskAccess(rc, task)
		biz.ErrIsNil(d.dbTransferTaskApp.Delete(rc.MetaCtx, task.Id))
	}
}

func (d *DbTransferTask) ChangeStatus(rc *req.Ctx) {
	form := rc.BindJson[form.DbTransferTaskStatusForm]()
	rc.ReqParam = form

	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, form.Id)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	task.Status = form.Status
	biz.ErrIsNil(d.dbTransferTaskApp.ChangeStatus(rc.MetaCtx, task))
}

func (d *DbTransferTask) Run(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ReqParam = taskId

	logId, err := d.dbTransferTaskApp.Run(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	rc.ResData = logId
}

func (d *DbTransferTask) Stop(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	biz.ErrIsNil(d.dbTransferTaskApp.Stop(rc.MetaCtx, taskId))
}

// Verify 数据校验：异步执行，返回日志id（日志Resp中可查询校验报告）
func (d *DbTransferTask) Verify(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ReqParam = taskId

	logId, err := d.dbTransferTaskApp.Verify(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	rc.ResData = logId
}

func (d *DbTransferTask) Files(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	queryCond := rc.BindQuery[entity.DbTransferFileQuery]()
	queryCond.TaskId = taskId

	res, err := d.dbTransferFileApp.GetPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// FileContent 下载迁移导出文件内容。
//
// 导出文件（含整库明文数据）写入时声明为私有，通用文件路由 GET /sys/files/:key 会拒读它，
// 因此本入口是唯一取流通道：权限码由框架在进 handler 前校验，下载行为本身必须留痕（数据外泄取证）
func (d *DbTransferTask) FileContent(rc *req.Ctx) {
	tFile, err := d.dbTransferFileApp.GetById(rc.MetaCtx, cast.ToUint64(rc.PathParam("fileId")))
	biz.IsTrue(tFile != nil && err == nil, "file not found")
	d.assertFileTaskAccess(rc, tFile)
	biz.NotEmpty(tFile.FileKey, "the export file is not available yet")

	rc.ReqParam = collx.Kvs("fileId", tFile.Id, "taskId", tFile.TaskId, "fileDbType", tFile.FileDbType)

	filename, fileReader, err := d.fileApp.GetReader(rc.MetaCtx, tFile.FileKey)
	biz.ErrIsNilAppendErr(err, "failed to read the export file: %s")
	defer fileReader.Close()

	// 落盘是密文，下载时透明解密：运维拿到的仍是可直接恢复的 .sql/.zip。
	// 加密保护的是存储介质（共享盘、对象存储、下载目录），不是「谁能点下载」——
	// 后者由本路由的权限码与操作日志负责
	reader, encErr := backupenc.WrapReader(fileReader)
	biz.ErrIsNilAppendErr(encErr, "failed to decrypt the export file: %s")
	rc.Download(reader, filename)
}

func (d *DbTransferTask) FileDel(rc *req.Ctx) {
	fileId := rc.PathParam("fileId")
	ids := parseFileIds(fileId)
	for _, id := range ids {
		file, err := d.dbTransferFileApp.GetById(rc.MetaCtx, id)
		biz.ErrIsNil(err)
		biz.IsTrue(file != nil, "file not found")
		d.assertFileTaskAccess(rc, file)
	}
	rc.ReqParam = fileId // 记录操作日志

	biz.ErrIsNil(d.dbTransferFileApp.Delete(rc.MetaCtx, ids...))
}

// parseFileIds 解析逗号分隔的文件id串，过滤空串与非法值。
// 不能make(len(ids))预填零值，否则前面多出len(ids)个0会导致误删id为0的记录
func (d *DbTransferTask) assertTaskAccess(rc *req.Ctx, task *entity.DbTransferTask) {
	biz.IsTrue(task != nil && task.SrcDbCode != "", "transfer task source db is required")
	assertDbResourceAccess(rc, d.dbApp, task.SrcDbCode)
	if task.Mode == entity.DbTransferTaskModeDb && task.TargetDbCode != "" {
		assertDbResourceAccess(rc, d.dbApp, task.TargetDbCode)
	}
}

func (d *DbTransferTask) assertFileTaskAccess(rc *req.Ctx, file *entity.DbTransferFile) {
	biz.IsTrue(file != nil && file.TaskId > 0, "file not found")
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, file.TaskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
}

func parseFileIds(fileId string) []uint64 {
	ids := strings.Split(fileId, ",")
	uIds := make([]uint64, 0, len(ids))
	for _, v := range ids {
		// cast对string不做TrimSpace，" 5"会解析失败转0，需显式清理
		if id := cast.ToUint64(strings.TrimSpace(v)); id > 0 {
			uIds = append(uIds, id)
		}
	}
	return uIds
}

func (d *DbTransferTask) FileRun(rc *req.Ctx) {
	fm := rc.BindJson[form.DbTransferFileRunForm]()

	rc.ReqParam = fm

	tFile, err := d.dbTransferFileApp.GetById(rc.MetaCtx, fm.Id)
	biz.IsTrue(tFile != nil && err == nil, "file not found")
	d.assertFileTaskAccess(rc, tFile)

	targetDbConn, err := d.dbApp.GetDbConn(rc.MetaCtx, fm.TargetDbCode, fm.TargetDbName)
	biz.ErrIsNilAppendErr(err, "failed to connect to the target database: %s")

	biz.ErrIsNilAppendErr(d.accessApp.CheckByPaths(rc.MetaCtx, rc.GetLoginAccount().Id, targetDbConn.Info.CodePath...), "%s")

	filename, rawReader, err := d.fileApp.GetReader(rc.MetaCtx, tFile.FileKey)
	biz.ErrIsNil(err)

	// 备份落盘是密文：先解密再交给解包器。历史明文备份没有 magic，WrapReader 原样返回
	fileReader, encErr := backupenc.WrapReader(rawReader)
	if encErr != nil {
		_ = rawReader.Close()
		biz.ErrIsNilAppendErr(encErr, "failed to decrypt the backup file: %s")
	}

	// 备份文件可能是 zip/gz 压缩包，与「SQL文件执行」入口保持同样的解包能力；
	// 解压/非法包在此同步报错，避免异步任务静默失败后只留下一条失败记录
	reader, readerErr := newSQLFileReader(filename, fileReader)
	if readerErr != nil {
		_ = rawReader.Close()
	}
	biz.ErrIsNilAppendErr(readerErr, "failed to read sql file: %s")

	// 异步导入必须脱离请求上下文的取消信号：net/http 在 handler 返回时即取消 request ctx，
	// 直接透传 rc.MetaCtx 会使导入任务在第一条语句处就被判定「已取消」并回滚，功能整体失效。
	// WithoutCancel 只切断取消传播，仍保留 ctx 值（traceId、登录账号、语言），日志与提示文案不受影响
	gox.GoCtx(context.WithoutCancel(rc.MetaCtx), func(ctx context.Context) {
		// 源文件流必须等异步任务读完才能关闭（在 handler 返回时关闭会使导入读到已关闭的流）；
		// zip 已整体缓冲、gz 包装器依赖该源流，故只需关闭源流
		defer func() {
			_ = rawReader.Close()
		}()
		biz.ErrIsNil(d.dbSQLExecApp.ExecReader(ctx, &dto.SQLReaderExec{
			Reader:   reader,
			Filename: filename,
			DbConn:   targetDbConn,
			ClientId: fm.ClientId,
		}))
	})
}

// Logs 迁移任务历史日志列表（按 taskId 过滤 DbTransferLog，每次执行一条记录）
// 列表不返回运行日志内容，避免日志较多时单次响应体过大，运行日志由 LogRun 按日志 id 单条获取
func (d *DbTransferTask) Logs(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	// 任务 id 以路径参数为准，覆盖 query 中可能传入的同名参数
	queryCond := rc.BindQuery[entity.DbTransferLogQuery]()
	queryCond.TaskId = cast.ToUint64(rc.PathParam("taskId"))

	res, err := d.dbTransferTaskApp.GetLogPageList(rc.MetaCtx, queryCond, "create_time DESC")
	biz.ErrIsNil(err)
	rc.ResData = model.PageResultConv[*entity.DbTransferLog, *vo.DbTransferLogListVO](res)
}

// LogRun 获取单条执行日志的运行日志内容（执行中的日志取缓存，保证实时视图看到最新内容）
func (d *DbTransferTask) LogRun(rc *req.Ctx) {
	log, err := d.dbTransferTaskApp.GetLogWithRunLog(rc.MetaCtx, cast.ToUint64(rc.PathParam("logId")))
	biz.ErrIsNil(err)
	task, err := d.dbTransferTaskApp.GetById(rc.MetaCtx, log.TaskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ResData = &vo.DbTransferLogRunVO{Id: log.Id, Status: log.Status, RunLog: log.RunLog}
}
