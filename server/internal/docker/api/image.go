package api

import (
	"fmt"
	"io"
	"mayfly-go/internal/docker/api/form"
	"mayfly-go/internal/docker/api/vo"
	"mayfly-go/internal/docker/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/jsonx"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
)

type Image struct {
}

func (d *Image) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", d.GetImages),

		// 镜像增删写的是宿主机磁盘，与容器写操作同级：沿用界面已在用的 container 码
		req.NewPost("/remove", d.ImageRemove).Log(req.NewLogSaveI(imsg.LogDockerImageRemove)).RequiredPermissionCode("container"),

		req.NewGet("/save", d.ImageExport).NoRes(),

		req.NewPost("/load", d.ImageLoad).Log(req.NewLogSaveI(imsg.LogDockerImageLoad)).RequiredPermissionCode("container"),
	}

	return req.NewConfs("docker/:code/images", reqs[:]...)
}

func (d *Image) GetImages(rc *req.Ctx) {
	cli := GetCli(rc)
	is, err := cli.ImageList()
	biz.ErrIsNil(err)

	containers, err := cli.ContainerList()
	biz.ErrIsNil(err)
	imageId2Container := collx.ArrayToMap(containers, func(item container.Summary) string {
		return item.ImageID
	})
	rc.ResData = collx.ArrayMap[image.Summary, vo.Image](is, func(val image.Summary) vo.Image {
		c := vo.Image{
			Id:         val.ID,
			Size:       val.Size,
			CreateTime: time.Unix(val.Created, 0),
			Tags:       val.RepoTags,
			IsUse:      imageId2Container[val.ID].ID != "",
		}

		return c
	})
}

func (d *Image) ImageRemove(rc *req.Ctx) {
	imageOp := &form.ImageOp{}
	biz.ErrIsNil(rc.BindJSON(imageOp))

	rc.ReqParam = collx.Kvs("imageId", imageOp.ImageId)
	cli := GetCli(rc)
	biz.ErrIsNil(cli.ImageRemove(imageOp.ImageId))
}

func (d *Image) ImageLoad(rc *req.Ctx) {
	// 从 body 直接读取文件流
	body := rc.GetRequest().Body
	defer body.Close()

	cli := GetCli(rc)
	rc.ReqParam = cli.Server

	resp, err := cli.DockerClient.ImageLoad(rc.MetaCtx, body)
	biz.ErrIsNil(err)
	defer resp.Body.Close()

	content, err := io.ReadAll(resp.Body)
	biz.ErrIsNil(err)
	errMsg, _ := jsonx.GetStringByBytes(content, "errorDetail.message")
	biz.IsTrue(errMsg == "", "%s", errMsg)
}

func (d *Image) ImageExport(rc *req.Ctx) {
	tag := rc.Query("tag")
	biz.NotEmpty(tag, "tag cannot be empty")

	cli := GetCli(rc)
	reader, err := cli.DockerClient.ImageSave(rc.MetaCtx, []string{tag}, client.ImageSaveWithPlatforms())
	biz.ErrIsNil(err)
	defer reader.Close()

	filename := rc.QueryDefault("filename", tag)
	rc.Download(reader, fmt.Sprintf("%s.tar", filename))
}
