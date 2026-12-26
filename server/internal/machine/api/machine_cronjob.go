package api

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/api/vo"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/application/dto"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/pkg/consts"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"strings"

	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/scheduler"
	"mayfly-go/pkg/utils/collx"

	"github.com/spf13/cast"
)

type MachineCronJob struct {
	machineCronJobApp application.MachineCronJob `inject:"T"`
	tagTreeRelateApp  tagapp.TagTreeRelate       `inject:"T"`
	tagTreeApp        tagapp.TagTreeReader       `inject:"T"`
	accessApp         accessapp.Access           `inject:"T"`
}

func (mcj *MachineCronJob) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取机器任务列表
		req.NewGet("", mcj.MachineCronJobs).RequiredPermissionCode("machine:cronjob:save"),

		req.NewPost("", mcj.Save).Log(req.NewLogSaveI(imsg.LogMachineCronJobSave)).RequiredPermissionCode("machine:cronjob:save"),

		req.NewDelete(":ids", mcj.Delete).Log(req.NewLogSaveI(imsg.LogMachineCronJobDelete)).RequiredPermissionCode("machine:cronjob:del"),

		req.NewPost("/run/:key", mcj.RunCronJob).Log(req.NewLogSaveI(imsg.LogMachineCronJobRun)).RequiredPermissionCode("machine:cronjob:save"),

		req.NewGet("/execs", mcj.CronJobExecs).RequiredPermissionCode("machine:cronjob:save"),
	}

	return req.NewConfs("machine-cronjobs", reqs[:]...)
}

func (m *MachineCronJob) MachineCronJobs(rc *req.Ctx) {
	cond, pageParam := rc.BindQueryAndPage[entity.MachineCronJob]()

	jobIds, err := m.accessibleJobIds(rc.MetaCtx)
	biz.ErrIsNil(err)
	cond.Ids = jobIds

	pageRes, err := m.machineCronJobApp.GetPageList(rc.MetaCtx, cond, pageParam)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.MachineCronJob, *vo.MachineCronJobVO](pageRes)
	vos := resVo.List

	for _, mcj := range vos {
		mcj.Running = scheduler.ExistKey(mcj.Key)
	}

	biz.ErrIsNil(m.tagTreeRelateApp.FillTagInfo(rc.MetaCtx, tagentity.TagRelateTypeMachineCronJob, collx.ArrayMap(vos, func(mvo *vo.MachineCronJobVO) tagentity.IRelateTag {
		return mvo
	})...))

	rc.ResData = resVo
}

func (m *MachineCronJob) Save(rc *req.Ctx) {
	jobForm, mcj := rc.BindJsonAndCopyTo[form.MachineCronJobForm, entity.MachineCronJob]()
	rc.ReqParam = jobForm
	if mcj.Id != 0 {
		biz.ErrIsNil(m.checkJobAccess(rc.MetaCtx, mcj.Id))
	}

	err := m.machineCronJobApp.SaveMachineCronJob(rc.MetaCtx, &dto.SaveMachineCronJob{
		CronJob:   mcj,
		CodePaths: jobForm.CodePaths,
	})
	biz.ErrIsNil(err)
}

func (m *MachineCronJob) Delete(rc *req.Ctx) {
	idsStr := rc.PathParam("ids")
	rc.ReqParam = idsStr
	ids := strings.Split(idsStr, ",")

	for _, v := range ids {
		biz.ErrIsNil(m.checkJobAccess(rc.MetaCtx, cast.ToUint64(v)))
		biz.ErrIsNil(m.machineCronJobApp.Delete(rc.MetaCtx, cast.ToUint64(v)))
	}
}

func (m *MachineCronJob) RunCronJob(rc *req.Ctx) {
	cronJobKey := rc.PathParam("key")
	biz.NotEmpty(cronJobKey, "cronJob key cannot be empty")
	job := new(entity.MachineCronJob)
	job.Key = cronJobKey
	biz.ErrIsNil(m.machineCronJobApp.GetByCond(rc.MetaCtx, job))
	biz.ErrIsNil(m.checkJobAccess(rc.MetaCtx, job.Id))
	m.machineCronJobApp.RunCronJob(cronJobKey)
}

func (m *MachineCronJob) CronJobExecs(rc *req.Ctx) {
	cond, pageParam := rc.BindQueryAndPage[entity.MachineCronJobExec]()
	biz.ErrIsNil(m.checkJobAccess(rc.MetaCtx, cond.CronJobId))
	res, err := m.machineCronJobApp.GetExecPageList(rc.MetaCtx, cond, pageParam)
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (m *MachineCronJob) accessibleJobIds(ctx context.Context) ([]uint64, error) {
	account := contextx.GetLoginAccount(ctx)
	if account == nil {
		return nil, errorx.NewBiz("login account not found")
	}
	if account.Id == consts.AdminId {
		return nil, nil
	}

	tagPaths, err := m.tagTreeRelateApp.GetTagPathsByAccountId(ctx, account.Id)
	if err != nil {
		return nil, err
	}
	if len(tagPaths) == 0 {
		return []uint64{}, nil
	}

	var tags []*tagentity.TagTree
	if err := m.tagTreeApp.ListByQuery(ctx, &tagentity.TagTreeQuery{CodePathPrefixes: tagPaths}, &tags); err != nil {
		return nil, err
	}
	tagIds := collx.ArrayMap[*tagentity.TagTree, uint64](tags, func(tag *tagentity.TagTree) uint64 { return tag.Id })
	if len(tagIds) == 0 {
		return []uint64{}, nil
	}

	relates, err := m.tagTreeRelateApp.ListByCond(ctx, model.NewCond().Eq("relate_type", tagentity.TagRelateTypeMachineCronJob).In("tag_id", tagIds))
	if err != nil {
		return nil, err
	}
	return collx.ArrayDeduplicate(collx.ArrayMap[*tagentity.TagTreeRelate, uint64](relates, func(relate *tagentity.TagTreeRelate) uint64 {
		return relate.RelateId
	})), nil
}

func (m *MachineCronJob) checkJobAccess(ctx context.Context, jobId uint64) error {
	job, err := m.machineCronJobApp.GetById(ctx, jobId)
	if err != nil {
		return errorx.NewBiz("cronjob not found")
	}
	tagPaths, err := m.tagTreeRelateApp.GetTagPathsByRelate(ctx, tagentity.TagRelateTypeMachineCronJob, job.Id)
	if err != nil {
		return err
	}
	account := contextx.GetLoginAccount(ctx)
	if account == nil {
		return errorx.NewBiz("login account not found")
	}
	return m.accessApp.CheckByPaths(ctx, account.Id, tagPaths...)
}
