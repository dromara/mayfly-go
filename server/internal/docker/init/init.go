package init

import (
	"mayfly-go/internal/docker/api"
	"mayfly-go/internal/docker/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})
}
