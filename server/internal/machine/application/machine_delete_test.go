package application

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
)

type deleteAccessMachineRepoStub struct {
	repository.Machine
	machine *entity.Machine
}

func (s *deleteAccessMachineRepoStub) GetById(uint64, ...string) (*entity.Machine, error) {
	return s.machine, nil
}

type deleteAccessTagStub struct {
	tagapp.TagTreeService
	err          error
	calls        int
	resourceType int8
	resourceCode string
}

func (s *deleteAccessTagStub) CanAccessByCode(_ context.Context, resourceType int8, resourceCode string) error {
	s.calls++
	s.resourceType = resourceType
	s.resourceCode = resourceCode
	return s.err
}

type deleteAccessMachineFileStub struct {
	MachineFile
	calls int
}

func (s *deleteAccessMachineFileStub) DeleteByCond(context.Context, any) error {
	s.calls++
	return errors.New("machine file delete must not run")
}

// TestDeleteChecksResourceAccessBeforeMutation 资源访问校验必须发生在关闭连接和级联删除之前
func TestDeleteChecksResourceAccessBeforeMutation(t *testing.T) {
	accessErr := errors.New("resource access denied")
	tagApp := &deleteAccessTagStub{err: accessErr}
	fileApp := &deleteAccessMachineFileStub{}
	app := &machineAppImpl{tagApp: tagApp, machineFileApp: fileApp}
	app.Repo = &deleteAccessMachineRepoStub{machine: &entity.Machine{Code: "machine-code"}}

	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 7, Username: "member"})
	// 绑定空事务对象，让旧实现绕过真实数据库也能进入级联删除分支，从而把缺陷暴露为断言失败而非环境 panic
	ctx = gormx.WithTx(ctx, new(gorm.DB))
	err := app.Delete(ctx, 42)
	if !errors.Is(err, accessErr) {
		t.Fatalf("删除应返回资源访问错误，实际=%v", err)
	}
	if tagApp.calls != 1 || tagApp.resourceType != int8(tagentity.TagTypeMachine) || tagApp.resourceCode != "machine-code" {
		t.Fatalf("资源访问校验调用不正确: calls=%d type=%d code=%q", tagApp.calls, tagApp.resourceType, tagApp.resourceCode)
	}
	if fileApp.calls != 0 {
		t.Fatalf("访问被拒绝后不应级联删除文件，实际调用=%d", fileApp.calls)
	}
}
