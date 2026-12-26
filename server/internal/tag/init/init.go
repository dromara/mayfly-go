package init

import (
	"context"
	"mayfly-go/internal/pkg/event"
	"mayfly-go/internal/tag/api"
	"mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/pkg/eventbus"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/starter"
)

func init() {
	starter.AddInitIocFunc(func() {
		persistence.InitIoc()
		application.InitIoc()
		api.InitIoc()
	})

	starter.AddInitFunc(Init)
}

func Init() {
	if err := global.EventBus.SubscribeAsync(event.EventTopicResourceOp, "ResourceOpLogApp", func(ctx context.Context, event *eventbus.Event[any]) error {
		codePath, ok := event.Val.(string)
		if !ok || codePath == "" {
			// 非本契约事件（同主题异类型）直接忽略，不 panic 影响其它订阅者
			logx.Warnf("ResourceOpLogApp - invalid resource op event payload: %T", event.Val)
			return nil
		}
		return application.GetResourceOpLogApp().AddResourceOpLog(ctx, codePath)
	}, false); err != nil {
		logx.Errorf("subscribe resource op event failed: %v", err)
	}
}
