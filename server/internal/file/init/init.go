package init

import (
	"mayfly-go/internal/file/api"
	"mayfly-go/internal/file/application"
	"mayfly-go/internal/file/infra/persistence"
	"mayfly-go/internal/file/infra/storage"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		persistence.InitIoc()
		storage.InitIoc()
		application.InitIoc()
		api.InitIoc()
	})
}
