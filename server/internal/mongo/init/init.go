package init

import (
	"mayfly-go/internal/mongo/api"
	"mayfly-go/internal/mongo/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})
}
