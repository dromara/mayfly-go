package api

import (
	"context"
	"errors"
	"mayfly-go/internal/resource/application"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/errorx"
	"testing"
)

// API 接缝的错误映射契约：前端按 code 分流（schema 冲突刷新、权限/登录态提示），
// 因此这里必须保留「已经是业务错误」的 code，不能一律重包成 400。
func TestToBizError(t *testing.T) {
	ctx := context.Background()

	t.Run("schema 过期走专用冲突码", func(t *testing.T) {
		got := toBizError(ctx, application.ErrSchemaOutdated)
		if got.Code() != CodeSchemaOutdated {
			t.Fatalf("code = %d, want %d", got.Code(), CodeSchemaOutdated)
		}
	})

	t.Run("已是业务错误时原样保留 code", func(t *testing.T) {
		// 统一授权门面等依赖返回的业务错误（如权限不足 501）不得被抹成 400
		src := errorx.NewBizCode(errorx.ErrPermission.Code(), "permission denied")
		got := toBizError(ctx, src)
		if got.Code() != errorx.ErrPermission.Code() {
			t.Fatalf("code = %d, want %d", got.Code(), errorx.ErrPermission.Code())
		}
		if got.Error() != src.Error() {
			t.Fatalf("message = %q, want %q", got.Error(), src.Error())
		}
	})

	t.Run("资源校验错误按请求语言渲染", func(t *testing.T) {
		got := toBizError(ctx, application.NewAttrErr(application.ErrInvalidAttr, imsg.ErrResNameEmpty, "name cannot be empty"))
		if got.Code() != errorx.ErrBiz.Code() {
			t.Fatalf("code = %d, want %d", got.Code(), errorx.ErrBiz.Code())
		}
		if got.Error() == "" || got.Error() == "name cannot be empty" {
			t.Fatalf("应渲染为用户文案而不是英文技术细节，实际 %q", got.Error())
		}
	})

	t.Run("普通错误包成业务错误", func(t *testing.T) {
		got := toBizError(ctx, errors.New("boom"))
		if got.Code() != errorx.ErrBiz.Code() || got.Error() != "boom" {
			t.Fatalf("got code=%d msg=%q", got.Code(), got.Error())
		}
	})
}
