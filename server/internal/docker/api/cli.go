package api

import (
	"mayfly-go/internal/docker/application"
	"mayfly-go/internal/docker/dkm"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
)

// GetCli 按路径参数中的资源 code 获取 Docker 客户端（含可达性校验）
func GetCli(rc *req.Ctx) *dkm.Client {
	code := rc.PathParam("code")
	biz.NotEmpty(code, "code error")
	cli, err := application.GetContainerApp().GetContainerCli(rc.MetaCtx, code)
	biz.ErrIsNil(err)
	return cli
}
