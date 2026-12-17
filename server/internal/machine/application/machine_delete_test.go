package application

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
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

// deleteAccessStub 只覆写 CheckByCode：删除必须经统一授权入口判定，
// 其它入口被调用即说明接线越界（嵌入 nil 接口后调用会 panic，正好暴露）
type deleteAccessStub struct {
	accessapp.Access
	err          error
	calls        int
	resourceType int8
	resourceCode string
}

func (s *deleteAccessStub) CheckByCode(_ context.Context, resourceType int8, resourceCode string) error {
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
	accessStub := &deleteAccessStub{err: accessErr}
	fileApp := &deleteAccessMachineFileStub{}
	app := &machineAppImpl{accessApp: accessStub, machineFileApp: fileApp}
	app.Repo = &deleteAccessMachineRepoStub{machine: &entity.Machine{Code: "machine-code"}}

	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 7, Username: "member"})
	// 绑定空事务对象，让旧实现绕过真实数据库也能进入级联删除分支，从而把缺陷暴露为断言失败而非环境 panic
	ctx = gormx.WithTx(ctx, new(gorm.DB))
	err := app.Delete(ctx, 42)
	if !errors.Is(err, accessErr) {
		t.Fatalf("删除应返回资源访问错误，实际=%v", err)
	}
	if accessStub.calls != 1 || accessStub.resourceType != int8(tagentity.TagTypeMachine) || accessStub.resourceCode != "machine-code" {
		t.Fatalf("资源访问校验调用不正确: calls=%d type=%d code=%q", accessStub.calls, accessStub.resourceType, accessStub.resourceCode)
	}
	if fileApp.calls != 0 {
		t.Fatalf("访问被拒绝后不应级联删除文件，实际调用=%d", fileApp.calls)
	}
}
