package init

import (
	"mayfly-go/internal/es/api"
	"mayfly-go/internal/es/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})

	starter.AddInitFunc(application.Init)
}
