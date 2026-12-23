package init

import (
	"context"
	"mayfly-go/internal/msg/api"
	"mayfly-go/internal/msg/application"
	"mayfly-go/internal/msg/application/dto"
	"mayfly-go/internal/msg/infra/persistence"
	"mayfly-go/internal/msg/msgx"
	"mayfly-go/internal/pkg/event"
	"mayfly-go/pkg/eventbus"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/ioc"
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
	// 注册站内消息发送器
	msgx.RegisterMsgSender(msgx.ChannelTypeSiteMsg, application.GetMsgApp())

	msgTmplBizApp := ioc.Get[application.MsgTmplBiz]()
	if err := global.EventBus.SubscribeAsync(event.EventTopicBizMsgTmplSend, "BizMsgTmplSend", func(ctx context.Context, event *eventbus.Event[any]) error {
		return msgTmplBizApp.Send(ctx, event.Val.(*dto.BizMsgTmplSend))
	}, false); err != nil {
		logx.Errorf("subscribe biz msg tmpl send event failed: %v", err)
	}

	msgTmplApp := ioc.Get[application.MsgTmpl]()
	if err := global.EventBus.SubscribeAsync(event.EventTopicMsgTmplSend, "MsgTmplSend", func(ctx context.Context, event *eventbus.Event[any]) error {
		eventVal, ok := event.Val.(*dto.MsgTmplSendEvent)
		if !ok {
			logx.Error("the event value is not of type *dto.MsgTmplSendEvent")
			return nil
		}
		return msgTmplApp.SendMsg(ctx, &dto.MsgTmplSend{
			Tmpl:        eventVal.TmplChannel.Tmpl,
			Channels:    eventVal.TmplChannel.Channels,
			Params:      eventVal.Params,
			ReceiverIds: eventVal.ReceiverIds,
		})
	}, false); err != nil {
		logx.Errorf("subscribe msg tmpl send event failed: %v", err)
	}
}
