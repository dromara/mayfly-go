package entity

import (
	"context"
	"errors"

	"mayfly-go/pkg/i18n"
)

// PolicyError 策略校验失败：字段定位 + 消息 id + 插值参数。
//
// 文案不在校验处拼死：策略配置是超管面，英文界面下弹一句中文拒绝，既看不懂也定位不到字段。
// 与 flow 的 trigger.Error 同构：Error() 按默认语言渲染（供日志与测试），
// Reason(ctx) 按请求语言渲染（供应用层出业务错误）。
type PolicyError struct {
	// Field 出错的字段，如 scopeRef / actions
	Field string
	// MsgId 原因的消息 id
	MsgId i18n.MsgId
	// Attrs 原因的插值参数（k, v 交替）
	Attrs []any
}

// Reason 按上下文语言渲染原因文本
func (e *PolicyError) Reason(ctx context.Context) string {
	return i18n.TC(ctx, e.MsgId, e.Attrs...)
}

func (e *PolicyError) Error() string {
	return i18n.T(e.MsgId, e.Attrs...)
}

// invalidPolicy 生成一条带字段定位与国际化原因的校验错误。
func invalidPolicy(field string, msgId i18n.MsgId, attrs ...any) *PolicyError {
	return &PolicyError{Field: field, MsgId: msgId, Attrs: attrs}
}

// AsPolicyError 取出结构化的校验错误，非该类型时返回 nil。
//
// 应用层按请求语言渲染、测试按 MsgId 断言：比对文案串的断言会在改文案时假失败。
func AsPolicyError(err error) *PolicyError {
	var policyErr *PolicyError
	if errors.As(err, &policyErr) {
		return policyErr
	}
	return nil
}
