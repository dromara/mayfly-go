package application

import (
	"context"

	"mayfly-go/internal/machine/imsg"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

// MachineAccess 机器资源级鉴权的唯一应用层入口。
//
// 权限码回答“能不能执行这类操作”，MachineAccess 回答“能不能操作这台机器”。
// 两者必须同时满足，不能把标签授权散落在各个 API handler 中。
type MachineAccess interface {
	CheckById(ctx context.Context, machineId uint64) error
	CheckDefaultById(ctx context.Context, machineId uint64) error
	CheckByAc(ctx context.Context, authCertName string) error
}

type machineAccessAppImpl struct {
	machineApp Machine               `inject:"T"`
	tagApp     tagapp.TagTreeChecker `inject:"T"`
}

var _ MachineAccess = (*machineAccessAppImpl)(nil)

func (m *machineAccessAppImpl) CheckById(ctx context.Context, machineId uint64) error {
	machine, err := m.machineApp.GetById(machineId)
	if err != nil {
		return errorx.NewBizI(ctx, imsg.ErrMachineNotFoundById, "machineId", machineId)
	}
	return m.tagApp.CanAccessByCode(ctx, int8(tagentity.TagTypeMachine), machine.Code)
}

func (m *machineAccessAppImpl) CheckByAc(ctx context.Context, authCertName string) error {
	machine, err := m.machineApp.ToMachineInfoByAc(authCertName)
	if err != nil {
		return err
	}
	return m.tagApp.CanAccessByCode(ctx, int8(tagentity.TagTypeAuthCert), machine.AuthCertName)
}

func (m *machineAccessAppImpl) CheckDefaultById(ctx context.Context, machineId uint64) error {
	machine, err := m.machineApp.ToMachineInfoById(machineId)
	if err != nil {
		return err
	}
	return m.tagApp.CanAccessByCode(ctx, int8(tagentity.TagTypeAuthCert), machine.AuthCertName)
}
