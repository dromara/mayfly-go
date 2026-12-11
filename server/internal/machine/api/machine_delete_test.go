package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"mayfly-go/internal/machine/application"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
)

type deleteMachineAppStub struct {
	application.Machine
	calls []uint64
	err   error
}

func (s *deleteMachineAppStub) Delete(_ context.Context, id uint64) error {
	s.calls = append(s.calls, id)
	return s.err
}

type deletePermissionRegistry struct {
	codes map[uint64]map[string]bool
}

func (r *deletePermissionRegistry) SaveCodes(userId uint64, codes []string) {
	if r.codes[userId] == nil {
		r.codes[userId] = make(map[string]bool)
	}
	for _, code := range codes {
		r.codes[userId][code] = true
	}
}

func (r *deletePermissionRegistry) HasCode(userId uint64, code string) bool {
	return r.codes[userId][code]
}

func (r *deletePermissionRegistry) Remove(userId uint64) {
	delete(r.codes, userId)
}

var installDeletePermissionHandlerOnce sync.Once

func newDeleteMachineRouter(t *testing.T, app application.Machine) *gin.Engine {
	t.Helper()
	installDeletePermissionHandlerOnce.Do(func() {
		req.UseBeforeHandlerInterceptor(req.PermissionHandler)
	})
	gin.SetMode(gin.TestMode)
	machine := &Machine{machineApp: app}
	router := gin.New()
	req.BatchSetGroup(router.Group("/api/machines"), machine.ReqConfs().Confs)
	return router
}

func deleteMachineRequest(t *testing.T, router http.Handler, token, ids string) model.Result {
	t.Helper()
	request := httptest.NewRequest(http.MethodDelete, "/api/machines/"+ids, nil)
	request.Header.Set("Authorization", token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	var result model.Result
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析删除响应失败: %v, body=%s", err, recorder.Body.String())
	}
	return result
}

// TestDeleteMachineRouteRequiresDeletePermission 删除是独立权限，不能仅凭编辑权限或标签访问权操作
func TestDeleteMachineRouteRequiresDeletePermission(t *testing.T) {
	const userId = uint64(910139)
	registry := &deletePermissionRegistry{codes: make(map[uint64]map[string]bool)}
	registry.SaveCodes(userId, []string{"machine:update"})
	previousRegistry := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(previousRegistry) })

	token, _, err := req.CreateToken(userId, "member")
	if err != nil {
		t.Fatalf("创建测试 token 失败: %v", err)
	}
	app := &deleteMachineAppStub{}
	router := newDeleteMachineRouter(t, app)

	result := deleteMachineRequest(t, router, token, "42")
	if result.Code != errorx.ErrPermission.Code() {
		t.Fatalf("仅持编辑权限应被拒绝，实际 code=%d msg=%q", result.Code, result.Msg)
	}
	if len(app.calls) != 0 {
		t.Fatalf("无删除权限时不应调用删除服务，实际调用=%v", app.calls)
	}

	registry.SaveCodes(userId, []string{"machine:del"})
	result = deleteMachineRequest(t, router, token, "42")
	if !result.IsSuccess() {
		t.Fatalf("持删除权限应允许删除，实际 code=%d msg=%q", result.Code, result.Msg)
	}
	if want := []uint64{42}; !reflect.DeepEqual(app.calls, want) {
		t.Fatalf("删除调用=%v, want %v", app.calls, want)
	}
}

// TestDeleteMachinePropagatesFailure 批量删除任一失败都必须中止并返回错误，不能静默回报成功
func TestDeleteMachinePropagatesFailure(t *testing.T) {
	const userId = uint64(910140)
	registry := &deletePermissionRegistry{codes: make(map[uint64]map[string]bool)}
	registry.SaveCodes(userId, []string{"machine:del"})
	previousRegistry := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(previousRegistry) })

	token, _, err := req.CreateToken(userId, "operator")
	if err != nil {
		t.Fatalf("创建测试 token 失败: %v", err)
	}
	app := &deleteMachineAppStub{err: errors.New("delete failed")}
	router := newDeleteMachineRouter(t, app)

	result := deleteMachineRequest(t, router, token, "42,43")
	if result.Code != errorx.ErrBiz.Code() || result.Msg != "delete failed" {
		t.Fatalf("删除失败应原样返回业务错误，实际 code=%d msg=%q", result.Code, result.Msg)
	}
	if want := []uint64{42}; !reflect.DeepEqual(app.calls, want) {
		t.Fatalf("首项失败后应中止，实际调用=%v, want %v", app.calls, want)
	}
}
