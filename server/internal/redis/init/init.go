package init

import (
	"mayfly-go/internal/redis/api"
	"mayfly-go/internal/redis/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})

	starter.AddInitFunc(application.Init)
}
