package api

import (
	"mayfly-go/internal/sys/application"
	"mayfly-go/internal/sys/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"

	"github.com/spf13/cast"
)

type Syslog struct {
	syslogApp application.Syslog `inject:"T"`
}

func (s *Syslog) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 操作日志记录「谁在什么时候改了什么」（含请求体），属审计面，仅系统管理页消费
		req.NewGet("", s.Syslogs).RequiredPermissionCode("syslog"),
		req.NewGet("/:id", s.SyslogDetail).RequiredPermissionCode("syslog"),
	}

	return req.NewConfs("syslogs", reqs[:]...)
}

func (r *Syslog) Syslogs(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.SysLogQuery]()
	res, err := r.syslogApp.GetPageList(rc.MetaCtx, queryCond, "create_time DESC")
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (r *Syslog) SyslogDetail(rc *req.Ctx) {
	rc.ResData = r.syslogApp.GetLogDetail(rc.MetaCtx, cast.ToUint64(rc.PathParam("id")))
}
