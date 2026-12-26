package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayfly-go/internal/ai/application"
	"mayfly-go/internal/ai/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"

	"github.com/gin-gonic/gin"
)

func newAiTestCtx(id string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/ai/chat/conversations/"+id, nil)
	c.Request.Header.Set("Accept-Language", "zh-cn")
	c.Params = gin.Params{{Key: "id", Value: id}}
	return req.NewCtxWithGin(c)
}

func aiPanicErr(fn func()) (thrown error) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok {
				thrown = err
			} else {
				thrown = errorx.NewBiz("non-error panic")
			}
		}
	}()
	fn()
	return nil
}

type getSkillStub struct {
	application.SkillPlugin
}

func (s *getSkillStub) GetById(context.Context, uint64, ...string) (*entity.Skill, error) {
	return nil, nil
}

func TestAiPathIdRejectsInvalidValues(t *testing.T) {
	t.Run("conversation", func(t *testing.T) {
		rc := newAiTestCtx("abc")
		thrown := aiPanicErr(func() { (&Ai{}).DeleteConversation(rc) })
		bizErr, ok := thrown.(*errorx.BizError)
		if !ok {
			t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
		}
		if bizErr.Code() != errorx.ErrBiz.Code() {
			t.Fatalf("code = %d, want %d", bizErr.Code(), errorx.ErrBiz.Code())
		}
		if !strings.Contains(bizErr.Error(), "会话") {
			t.Fatalf("unexpected message: %s", bizErr.Error())
		}
	})
	t.Run("plugin instance or skill", func(t *testing.T) {
		rc := newAiTestCtx("abc")
		handler := &AiPlugin{skillPlugin: &getSkillStub{}}
		thrown := aiPanicErr(func() { handler.GetSkill(rc) })
		bizErr, ok := thrown.(*errorx.BizError)
		if !ok {
			t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
		}
		if bizErr.Error() != "ID 参数不合法" {
			t.Fatalf("unexpected message: %s", bizErr.Error())
		}
	})
}
