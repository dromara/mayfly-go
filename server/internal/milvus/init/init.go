package init

import (
	"mayfly-go/internal/milvus/api"
	"mayfly-go/internal/milvus/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})
}
