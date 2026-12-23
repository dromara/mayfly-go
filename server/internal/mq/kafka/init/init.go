package init

import (
	"mayfly-go/internal/mq/kafka/api"
	"mayfly-go/internal/mq/kafka/application"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		application.InitIoc()
		api.InitIoc()
	})
}
