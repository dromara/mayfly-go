package api

import (
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/api/vo"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/sync"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/internal/pkg/utils"
	tagapp "mayfly-go/internal/tag/application"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/stringx"
	"strings"

	"github.com/spf13/cast"
)

type DataSyncTask struct {
	dataSyncTaskApp sync.DataSyncTask `inject:"T"`

	// 列表需要按库 code 回查数据库类型（同步任务表不像迁移任务表那样冗余存类型），故依赖库应用
	dbApp  application.Db       `inject:"T"`
	tagApp tagapp.TagTreeReader `inject:"T"`
}

func (d *DataSyncTask) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取任务列表 /datasync
		req.NewGet("", d.Tasks).RequiredPermissionCode("db:sync:log"),

		req.NewGet(":taskId/logs", d.Logs).RequiredPermissionCode("db:sync:log"),

		// 单条执行日志的运行日志内容（列表接口不返回大文本，按需获取）
		req.NewGet("logs/:logId/run", d.LogRun).RequiredPermissionCode("db:sync:log"),

		// 保存任务 /datasync/save
		req.NewPost("save", d.SaveTask).Log(req.NewLogSaveI(imsg.LogDataSyncSave)).RequiredPermissionCode("db:sync:save"),

		// 获取单个详情 /datasync/:taskId
		req.NewGet(":taskId", d.GetTask).RequiredPermissionCode("db:sync:log"),

		// 删除任务 /datasync/:taskId/del
		req.NewDelete(":taskId/del", d.DeleteTask).Log(req.NewLogSaveI(imsg.LogDataSyncDelete)).RequiredPermissionCode("db:sync:del"),

		// 启停用任务 /datasync/status
		req.NewPost(":taskId/status", d.ChangeStatus).Log(req.NewLogSaveI(imsg.LogDataSyncChangeStatus)).RequiredPermissionCode("db:sync:status"),

		// 立即执行任务 /datasync/run
		req.NewPost(":taskId/run", d.Run).RequiredPermissionCode("db:sync:run"),

		// 停止正在执行中的任务
		req.NewPost(":taskId/stop", d.Stop).RequiredPermissionCode("db:sync:stop"),
	}

	return req.NewConfs("/datasync/tasks", reqs[:]...)
}

func (d *DataSyncTask) Tasks(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DataSyncTaskQuery]()
	queryCond.AccessibleDbCodes = accessibleDbCodes(rc, d.tagApp)
	if len(queryCond.AccessibleDbCodes) == 0 {
		rc.ResData = model.NewEmptyPageResult[any]()
		return
	}
	res, err := d.dataSyncTaskApp.GetPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.DataSyncTask, *vo.DataSyncTaskListVO](res)

	// 方言图标需要库类型：本页内按 code 去重后批量查询取回，不逐行查也不开库连接
	dbCodes := make([]string, 0, len(resVo.List)*2)
	seenCode := make(map[string]bool, len(resVo.List)*2)
	for _, item := range resVo.List {
		for _, code := range []string{item.SrcDbCode, item.TargetDbCode} {
			if code != "" && !seenCode[code] {
				seenCode[code] = true
				dbCodes = append(dbCodes, code)
			}
		}
	}
	dbTypes, err := d.dbApp.GetDbTypesByDbCodes(rc.MetaCtx, dbCodes)
	biz.ErrIsNilAppendErr(err, "failed to obtain the database types: %s")
	for _, item := range resVo.List {
		item.SrcDbType = dbTypes[item.SrcDbCode]
		item.TargetDbType = dbTypes[item.TargetDbCode]
	}

	rc.ResData = resVo
}

// Logs 同步任务执行日志列表：不返回运行日志内容，避免日志较多时单次响应体过大，运行日志由 LogRun 按日志 id 单条获取
func (d *DataSyncTask) Logs(rc *req.Ctx) {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	// 任务 id 以路径参数为准，覆盖 query 中可能传入的同名参数
	queryCond := rc.BindQuery[entity.DataSyncLogQuery]()
	queryCond.TaskId = cast.ToUint64(rc.PathParam("taskId"))

	res, err := d.dataSyncTaskApp.GetLogPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	rc.ResData = model.PageResultConv[*entity.DataSyncLog, *vo.DataSyncLogListVO](res)
}

// LogRun 获取单条执行日志的运行日志内容（执行中的日志取实时缓存，保证实时视图看到最新内容）
func (d *DataSyncTask) LogRun(rc *req.Ctx) {
	log, err := d.dataSyncTaskApp.GetLogWithRunLog(rc.MetaCtx, cast.ToUint64(rc.PathParam("logId")))
	biz.ErrIsNil(err)
	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, log.TaskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ResData = &vo.DataSyncLogRunVO{Id: log.Id, Status: log.Status, RunLog: log.RunLog}
}

func (d *DataSyncTask) SaveTask(rc *req.Ctx) {
	form, task := rc.BindJsonAndCopyTo[form.DataSyncTaskForm, entity.DataSyncTask]()

	// 解码base64 sql
	sqlStr, err := utils.AesDecryptByLa(task.DataSQL, rc.GetLoginAccount())
	biz.ErrIsNilAppendErr(err, "sql decoding failure: %s")
	sql := stringx.TrimSpaceAndBr(sqlStr)
	task.DataSQL = sql
	form.DataSQL = sql

	// form 上的 cursor 边界与批间 sleep 存于 entity Extra（非查询维度，不占列），
	// BindJsonAndCopyTo 无同名目标字段可反射，需显式桥接；setter 会在 0/Auto 时清旧 key。
	task.SetCursorInclusivity(form.CursorInclusivity)
	task.SetSleepBetweenBatchesMs(form.SleepBetweenBatchesMs)
	// P1 逃生阀：写入同名 Extra key，Save 里的 validateIncrementalFieldIndex 读到则跳过探测
	task.SetSkipIndexValidation(form.SkipIndexValidation)
	// 源侧主键分片扫描的单片行数：0 不能写成 Extra（缺失即“自动”，与“显式 0”语义相同但不应占位）
	task.SetShardTargetRows(form.ShardTargetRows)
	// 写入前冲突键探测：nil = 未传（保持默认开启），显式 false 才落 Extra
	task.SetCountWriteSplit(form.CountWriteSplit == nil || *form.CountWriteSplit)

	if task.Id > 0 {
		existing, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, task.Id)
		biz.ErrIsNil(err)
		d.assertTaskAccess(rc, existing)
	}
	d.assertTaskAccess(rc, task)
	rc.ReqParam = form
	biz.ErrIsNil(d.dataSyncTaskApp.Save(rc.MetaCtx, task))
}

func (d *DataSyncTask) DeleteTask(rc *req.Ctx) {
	taskId := rc.PathParam("taskId")
	rc.ReqParam = taskId

	for _, v := range strings.Split(taskId, ",") {
		id := cast.ToUint64(v)
		task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, id)
		biz.ErrIsNil(err)
		d.assertTaskAccess(rc, task)
		biz.ErrIsNil(d.dataSyncTaskApp.Delete(rc.MetaCtx, id))
	}
}

func (d *DataSyncTask) ChangeStatus(rc *req.Ctx) {
	form := rc.BindJson[form.DataSyncTaskStatusForm]()
	rc.ReqParam = form

	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, form.Id)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	task.Status = entity.DataSyncTaskStatus(form.Status)
	biz.ErrIsNil(d.dataSyncTaskApp.Save(rc.MetaCtx, task))
}

func (d *DataSyncTask) Run(rc *req.Ctx) {
	taskId := d.getTaskId(rc)
	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ReqParam = taskId
	biz.ErrIsNil(d.dataSyncTaskApp.Run(rc.MetaCtx, taskId))
}

func (d *DataSyncTask) Stop(rc *req.Ctx) {
	taskId := d.getTaskId(rc)
	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ReqParam = taskId
	biz.ErrIsNil(d.dataSyncTaskApp.StopTask(rc.MetaCtx, taskId))
}

func (d *DataSyncTask) GetTask(rc *req.Ctx) {
	taskId := d.getTaskId(rc)
	task, err := d.dataSyncTaskApp.GetById(rc.MetaCtx, taskId)
	biz.ErrIsNil(err)
	d.assertTaskAccess(rc, task)
	rc.ResData = task
}

func (d *DataSyncTask) assertTaskAccess(rc *req.Ctx, task *entity.DataSyncTask) {
	biz.IsTrue(task != nil && task.SrcDbCode != "" && task.TargetDbCode != "", "sync task source/target db is required")
	assertDbResourceAccess(rc, d.dbApp, task.SrcDbCode)
	assertDbResourceAccess(rc, d.dbApp, task.TargetDbCode)
}

func (d *DataSyncTask) getTaskId(rc *req.Ctx) uint64 {
	taskId := cast.ToUint64(rc.PathParam("taskId"))
	biz.IsTrue(taskId > 0, "taskId error")
	return taskId
}
