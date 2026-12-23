package application

import (
	"testing"
	"time"

	"mayfly-go/pkg/model"
)

// TestToTeamValidity 未填有效期（nil）或空串解析出的零值都必须落库为 NULL：
// 访问 nil 指针在保存接口上会直接 panic，而零值时间写成 0001-01-01 会让团队永远不生效
func TestToTeamValidity(t *testing.T) {
	if got := toTeamValidity(nil); got != nil {
		t.Fatalf("nil validity must stay nil, got %v", got)
	}
	zero := &model.JsonTime{}
	if got := toTeamValidity(zero); got != nil {
		t.Fatalf("zero JsonTime must stay nil, got %v", got)
	}

	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)
	jt := &model.JsonTime{Time: now}
	got := toTeamValidity(jt)
	if got == nil || !got.Equal(now) {
		t.Fatalf("valid time must be preserved, got %v", got)
	}
	// 返回值必须独立于入参：调用方之后修改入参不应影响已构造的团队
	jt.Time = now.Add(time.Hour)
	if !got.Equal(now) {
		t.Fatalf("returned time must not alias input, got %v", got)
	}
}
