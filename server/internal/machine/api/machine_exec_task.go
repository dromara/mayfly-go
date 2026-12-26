package api

import (
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

type MachineExecTask struct {
	taskApp       application.MachineExecTask `inject:"T"`
	machineAccess application.MachineAccess   `inject:"T"`
}

func (mt *MachineExecTask) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", mt.Tasks).RequiredPermissionCode("machine:task"),
		req.NewGet(":id", mt.Detail).RequiredPermissionCode("machine:task"),
		req.NewPost("", mt.Create).Log(req.NewLogSaveI(imsg.LogMachineExecTaskCreate)).RequiredPermissionCode("machine:task:run"),
		req.NewDelete(":id", mt.Delete).Log(req.NewLogSaveI(imsg.LogMachineExecTaskDelete)).RequiredPermissionCode("machine:task:del"),
		req.NewPost(":id/cancel", mt.Cancel).Log(req.NewLogSaveI(imsg.LogMachineExecTaskCancel)).RequiredPermissionCode("machine:task:run"),
		req.NewPost(":id/retry", mt.Retry).Log(req.NewLogSaveI(imsg.LogMachineExecTaskRetry)).RequiredPermissionCode("machine:task:run"),
	}
	return req.NewConfs("machine-exec-tasks", reqs[:]...)
}

func (mt *MachineExecTask) Tasks(rc *req.Ctx) {
	condition, pageParam := rc.BindQueryAndPage[entity.MachineExecTask]()
	biz.ErrIsNil(mt.machineAccess.CheckByCode(rc.MetaCtx, condition.MachineCode))
	result, err := mt.taskApp.GetPageList(rc.MetaCtx, condition, pageParam, "id desc")
	biz.ErrIsNil(err)
	rc.ResData = result
}

func (mt *MachineExecTask) Detail(rc *req.Ctx) {
	task, err := mt.visibleTask(rc, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	rc.ResData = task
}

func (mt *MachineExecTask) Create(rc *req.Ctx) {
	taskForm, task := rc.BindJsonAndCopyTo[form.MachineExecTaskForm, entity.MachineExecTask]()
	rc.ReqParam = taskForm
	biz.ErrIsNil(mt.machineAccess.CheckByCode(rc.MetaCtx, task.MachineCode))
	biz.ErrIsNil(mt.machineAccess.CheckByAc(rc.MetaCtx, task.AuthCertCode))
	biz.ErrIsNil(mt.taskApp.CreateTask(rc.MetaCtx, task))
	mt.taskApp.Dispatch(rc.MetaCtx)
	rc.ResData = task
}

func (mt *MachineExecTask) Delete(rc *req.Ctx) {
	task, err := mt.visibleTask(rc, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	biz.IsTrue(task.Status != entity.MachineExecTaskPending && task.Status != entity.MachineExecTaskRunning, "running tasks cannot be deleted")
	biz.ErrIsNil(mt.taskApp.DeleteById(rc.MetaCtx, task.Id))
}

func (mt *MachineExecTask) Cancel(rc *req.Ctx) {
	task, err := mt.visibleTask(rc, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	rc.ReqParam = task.Id
	biz.ErrIsNil(mt.taskApp.Cancel(rc.MetaCtx, task.Id))
}

func (mt *MachineExecTask) Retry(rc *req.Ctx) {
	task, err := mt.visibleTask(rc, cast.ToUint64(rc.PathParam("id")))
	biz.ErrIsNil(err)
	biz.ErrIsNil(mt.machineAccess.CheckByAc(rc.MetaCtx, task.AuthCertCode))
	rc.ReqParam = task.Id
	newTask, err := mt.taskApp.Retry(rc.MetaCtx, task.Id)
	biz.ErrIsNil(err)
	rc.ResData = newTask
}

func (mt *MachineExecTask) visibleTask(rc *req.Ctx, taskId uint64) (*entity.MachineExecTask, error) {
	task, err := mt.taskApp.GetById(rc.MetaCtx, taskId)
	if err != nil {
		return nil, errorx.NewBiz("task not found")
	}
	if err := mt.machineAccess.CheckByCode(rc.MetaCtx, task.MachineCode); err != nil {
		return nil, err
	}
	return task, nil
}
