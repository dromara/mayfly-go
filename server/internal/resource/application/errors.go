package application

import (
	"context"
	"errors"

	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/i18n"
)

// AttrError 带消息号的资源校验错误。
//
// Error() 返回英文技术细节（写日志/排障用，含属性键与 Go 原始报错），API 出界前由
// LocalizeAttrErr 按请求语言翻译成用户文案；Unwrap 暴露哨兵基错误，调用方仍可用
// errors.Is(err, ErrInvalidAttr) 等做类型判定。
type AttrError struct {
	base  error
	msgId i18n.MsgId
	msg   string
	args  []any
}

func newAttrErr(base error, msgId int, msg string, kv ...any) error {
	return &AttrError{
		base:  base,
		msgId: i18n.MsgId(msgId),
		msg:   msg,
		args:  kv,
	}
}

// NewAttrErr 供业务模块构造带消息号的资源校验错误（能力接口的错误统一走这里）。
//
// 归一化 / 校验 / 删除守卫等能力回调返回的错误会经 API 接缝按请求语言渲染；
// 直接返回英文 error 会把技术文案弹到界面上（违反后端 i18n 规范）。
// msgId 用各模块自己的 imsg 常量（i18n.MsgId），base 用资源核心哨兵（如 ErrInvalidAttr）。
func NewAttrErr(base error, msgId i18n.MsgId, msg string, kv ...any) error {
	return newAttrErr(base, int(msgId), msg, kv...)
}

func (e *AttrError) Error() string { return e.msg }

func (e *AttrError) Unwrap() error { return e.base }

// sentinelMsgIds 哨兵错误 → 消息号兜底映射：未携带消息号的哨兵错误在 API 接缝统一翻译，
// 避免英文技术文案直接弹到界面（映射顺序与 imsg 中的「哨兵错误」分组保持一致）。
var sentinelMsgIds = []struct {
	err   error
	msgId i18n.MsgId
}{
	{ErrTypeNotRegistered, imsg.ErrResTypeNotRegistered},
	{ErrResourceNotFound, imsg.ErrResNotFound},
	{ErrResourceExist, imsg.ErrResExist},
	{ErrSchemaOutdated, imsg.ErrSchemaOutdated},
	{ErrResourceDisabled, imsg.ErrResDisabled},
	{ErrMetricProviderNotRegistered, imsg.ErrMetricProviderNotRegistered},
	{ErrInvalidAttr, imsg.ErrInvalidAttrGeneric},
}

// LocalizeAttrErr 将资源校验错误按请求语言渲染为可读文案；非资源校验类错误原样透传。
func LocalizeAttrErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var ae *AttrError
	if errors.As(err, &ae) {
		return errors.New(i18n.TC(ctx, ae.msgId, ae.args...))
	}
	for _, m := range sentinelMsgIds {
		if errors.Is(err, m.err) {
			return errors.New(i18n.TC(ctx, m.msgId))
		}
	}
	return err
}
