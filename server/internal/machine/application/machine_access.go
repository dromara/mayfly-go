package application

import (
	"context"

	accessapp "mayfly-go/internal/access/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// MachineAccess 机器资源级鉴权的唯一应用层入口。
//
// 权限码回答“能不能执行这类操作”，MachineAccess 回答“能不能操作这台机器”。
// 两者必须同时满足，不能把标签授权散落在各个 API handler 中。
type MachineAccess interface {
	CheckByCode(ctx context.Context, machineCode string) error
	CheckDefaultByCode(ctx context.Context, machineCode string) error
	CheckByAc(ctx context.Context, authCertName string) error
}

type machineAccessAppImpl struct {
	machineApp Machine          `inject:"T"`
	accessApp  accessapp.Access `inject:"T"`
}

var _ MachineAccess = (*machineAccessAppImpl)(nil)

func (m *machineAccessAppImpl) CheckByCode(ctx context.Context, machineCode string) error {
	// 管理面鉴权不判停用：停用机器仍需能进入编辑/启停/删除等管理流程
	if _, err := m.machineApp.GetLiveByCode(ctx, machineCode); err != nil {
		return err
	}
	return m.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeMachine), machineCode)
}

func (m *machineAccessAppImpl) CheckByAc(ctx context.Context, authCertName string) error {
	machine, err := m.machineApp.ToMachineInfoByAc(ctx, authCertName)
	if err != nil {
		return err
	}
	return m.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), machine.AuthCertName)
}

func (m *machineAccessAppImpl) CheckDefaultByCode(ctx context.Context, machineCode string) error {
	machine, err := m.machineApp.ToMachineInfoByCode(ctx, machineCode)
	if err != nil {
		return err
	}
	return m.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), machine.AuthCertName)
}
