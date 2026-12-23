package api

import (
	"mayfly-go/pkg/req"
)

// Milvus Milvus API
type Milvus struct{}

// ReqConfs 注册路由（资源增删改查已统一至 /api/resources，本模块只保留运行期数据面入口）
func (m *Milvus) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{}
	return req.NewConfs("milvus", reqs[:]...)
}
