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
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
)

type fileConfigAppStub struct {
	application.MachineFile
	old       *entity.MachineFile
	saveCalls int
}

func (s *fileConfigAppStub) GetMachineFile(target *entity.MachineFile, _ ...string) error {
	*target = *s.old
	return nil
}

func (s *fileConfigAppStub) Save(context.Context, *entity.MachineFile) error {
	s.saveCalls++
	return nil
}

type fileConfigAccessStub struct {
	application.MachineAccess
	checked []uint64
}

func (s *fileConfigAccessStub) CheckById(_ context.Context, machineId uint64) error {
	s.checked = append(s.checked, machineId)
	if machineId == 2 {
		return errorx.NewBiz("denied")
	}
	return nil
}

func TestSaveMachineFilesCannotMoveAnotherMachinesConfig(t *testing.T) {
	const userId = uint64(91013902)
	registry := &deletePermissionRegistry{codes: make(map[uint64]map[string]bool)}
	registry.SaveCodes(userId, []string{"machine:file:add"})
	previousRegistry := req.GetPermissionCodeRegistery()
	req.SetPermissionCodeRegistery(registry)
	t.Cleanup(func() { req.SetPermissionCodeRegistery(previousRegistry) })

	token, _, err := req.CreateToken(userId, "member")
	if err != nil {
		t.Fatalf("创建测试 token 失败: %v", err)
	}
	installDeletePermissionHandlerOnce.Do(func() { req.UseBeforeHandlerInterceptor(req.PermissionHandler) })
	gin.SetMode(gin.TestMode)
	app := &fileConfigAppStub{old: &entity.MachineFile{Id: 7, MachineId: 2}}
	access := &fileConfigAccessStub{}
	handler := &MachineFile{machineFileApp: app, machineAccess: access}
	router := gin.New()
	req.BatchSetGroup(router.Group("/api/machines"), handler.ReqConfs().Confs)

	body := bytes.NewBufferString(`{"id":7,"machineId":1,"name":"stolen","path":"/tmp","type":1}`)
	request := httptest.NewRequest(http.MethodPost, "/api/machines/1/files", body)
	request.Header.Set("Authorization", token)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	var result model.Result
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if result.IsSuccess() || app.saveCalls != 0 {
		t.Fatalf("越权改写文件配置未被拒绝: code=%d msg=%s saveCalls=%d", result.Code, result.Msg, app.saveCalls)
	}
	if len(access.checked) == 0 || access.checked[0] != 2 {
		t.Fatalf("必须先校验旧记录所属机器，实际检查=%v", access.checked)
	}
}
