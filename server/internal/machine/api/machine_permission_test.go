package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"mayfly-go/internal/machine/application"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
)

type servicePermissionAppStub struct {
	application.MachineService
	listCalls   int
	actionCalls int
}

func (s *servicePermissionAppStub) List(context.Context, string) ([]*application.MachineServiceInfo, error) {
	s.listCalls++
	return []*application.MachineServiceInfo{}, nil
}

func (s *servicePermissionAppStub) Action(_ context.Context, _ string, serviceName, _ string) (*application.MachineServiceInfo, error) {
	s.actionCalls++
	return &application.MachineServiceInfo{Name: serviceName}, nil
}

func TestMachineServiceViewPermissionDoesNotAllowActions(t *testing.T) {
	const userId = uint64(91013903)
	registry := &deletePermissionRegistry{codes: make(map[uint64]map[string]bool)}
	registry.SaveCodes(userId, []string{"machine:service:view"})
	previousRegistry := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(previousRegistry) })

	token, _, err := req.CreateToken(userId, "member")
	if err != nil {
		t.Fatalf("创建测试 token 失败: %v", err)
	}
	installDeletePermissionHandlerOnce.Do(func() { req.UseBeforeHandlerInterceptor(req.PermissionHandler) })
	gin.SetMode(gin.TestMode)
	app := &servicePermissionAppStub{}
	router := gin.New()
	req.BatchSetGroup(router.Group("/api/machines"), (&MachineService{machineServiceApp: app}).ReqConfs().Confs)

	request := httptest.NewRequest(http.MethodGet, "/api/machines/machine_1/services", nil)
	request.Header.Set("Authorization", token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var result model.Result
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析查看响应失败: %v", err)
	}
	if !result.IsSuccess() || app.listCalls != 1 {
		t.Fatalf("查看权限应允许服务列表, code=%d msg=%q calls=%d", result.Code, result.Msg, app.listCalls)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/machines/machine_1/services/sshd.service/restart", bytes.NewBufferString("{}"))
	request.Header.Set("Authorization", token)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析操作响应失败: %v", err)
	}
	if result.Code != errorx.ErrPermission.Code() || app.actionCalls != 0 {
		t.Fatalf("查看权限不得执行服务变更, code=%d msg=%q calls=%d", result.Code, result.Msg, app.actionCalls)
	}

	registry.SaveCodes(userId, []string{"machine:service:manage"})
	request = httptest.NewRequest(http.MethodPost, "/api/machines/machine_1/services/sshd.service/restart", bytes.NewBufferString("{}"))
	request.Header.Set("Authorization", token)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析管理响应失败: %v", err)
	}
	if !result.IsSuccess() || app.actionCalls != 1 {
		t.Fatalf("管理权限应允许服务变更, code=%d msg=%q calls=%d", result.Code, result.Msg, app.actionCalls)
	}
}

func TestMachineOperationRoutesRequireExplicitPermissions(t *testing.T) {
	const userId = uint64(91013901)
	registry := &deletePermissionRegistry{codes: make(map[uint64]map[string]bool)}
	registry.SaveCodes(userId, []string{"machine:update"})
	previousRegistry := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(previousRegistry) })

	token, _, err := req.CreateToken(userId, "member")
	if err != nil {
		t.Fatalf("创建测试 token 失败: %v", err)
	}

	installDeletePermissionHandlerOnce.Do(func() {
		req.UseBeforeHandlerInterceptor(req.PermissionHandler)
	})
	gin.SetMode(gin.TestMode)
	router := gin.New()
	machines := router.Group("/api/machines")
	req.BatchSetGroup(machines, (&Machine{}).ReqConfs().Confs)
	req.BatchSetGroup(machines, (&MachineFile{}).ReqConfs().Confs)
	req.BatchSetGroup(machines, (&MachineScript{}).ReqConfs().Confs)
	req.BatchSetGroup(machines, (&MachineService{}).ReqConfs().Confs)
	req.BatchSetGroup(machines, (&MachineMetric{}).ReqConfs().Confs)
	req.BatchSetGroup(router.Group("/api/machine-cronjobs"), (&MachineCronJob{}).ReqConfs().Confs)
	req.BatchSetGroup(router.Group("/api/machine-probes"), (&MachineProbe{}).ReqConfs().Confs)
	req.BatchSetGroup(router.Group("/api/machine-exec-tasks"), (&MachineExecTask{}).ReqConfs().Confs)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/machines/machine_1/stats"},
		{http.MethodGet, "/api/machines/machine_1/process"},
		{http.MethodGet, "/api/machines/machine_1/users"},
		{http.MethodGet, "/api/machines/machine_1/groups"},
		{http.MethodGet, "/api/machines/machine_1/scripts"},
		{http.MethodGet, "/api/machines/machine_1/metrics"},
		{http.MethodGet, "/api/machines/terminal/root"},
		{http.MethodGet, "/api/machines/rdp/root"},
		{http.MethodPost, "/api/machines/machine_1/root/run-cmd"},
		{http.MethodGet, "/api/machines/machine_1/files/1/read"},
		{http.MethodGet, "/api/machines/machine_1/files/1/download"},
		{http.MethodGet, "/api/machines/machine_1/files/1/read-dir"},
		{http.MethodGet, "/api/machines/machine_1/files/1/dir-size"},
		{http.MethodGet, "/api/machines/machine_1/files/1/file-stat"},
		{http.MethodGet, "/api/machines/machine_1/services"},
		{http.MethodPost, "/api/machines/machine_1/services/sshd.service/restart"},
		{http.MethodGet, "/api/machine-cronjobs"},
		{http.MethodPost, "/api/machine-cronjobs"},
		{http.MethodDelete, "/api/machine-cronjobs/1"},
		{http.MethodPost, "/api/machine-cronjobs/run/key"},
		{http.MethodGet, "/api/machine-cronjobs/execs?cronJobId=1"},
		{http.MethodGet, "/api/machine-probes?machineCode=machine_1"},
		{http.MethodGet, "/api/machine-probes/types"},
		{http.MethodPost, "/api/machine-probes"},
		{http.MethodDelete, "/api/machine-probes/1"},
		{http.MethodPost, "/api/machine-probes/1/run"},
		{http.MethodGet, "/api/machine-probes/1/checks"},
		{http.MethodGet, "/api/machine-exec-tasks?machineCode=machine_1"},
		{http.MethodGet, "/api/machine-exec-tasks/1"},
		{http.MethodPost, "/api/machine-exec-tasks"},
		{http.MethodDelete, "/api/machine-exec-tasks/1"},
		{http.MethodPost, "/api/machine-exec-tasks/1/cancel"},
		{http.MethodPost, "/api/machine-exec-tasks/1/retry"},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString("{}"))
			request.Header.Set("Authorization", token)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			var result model.Result
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatalf("解析权限响应失败: %v, body=%s", err, recorder.Body.String())
			}
			if result.Code != errorx.ErrPermission.Code() {
				t.Fatalf("仅持编辑权限应被拒绝，实际 code=%d msg=%q", result.Code, result.Msg)
			}
		})
	}
}
