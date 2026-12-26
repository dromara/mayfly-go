package application

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

type MachineScript interface {
	base.App[*entity.MachineScript]

	// 分页获取机器脚本信息列表
	GetPageList(ctx context.Context, condition *entity.MachineScript, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineScript], error)

	// GetScriptCategorys 获取脚本分类
	GetScriptCategorys(ctx context.Context) ([]string, error)

	Save(ctx context.Context, entity *entity.MachineScript) error

	Delete(ctx context.Context, id uint64) error
}

type machineScriptAppImpl struct {
	base.AppImpl[*entity.MachineScript, repository.MachineScript]

	machineApp Machine `inject:"T"`
}

var _ MachineScript = (*machineScriptAppImpl)(nil)

const (
	// CommonScriptMachineCode 公共脚本（不绑定具体机器）的 machine code 空串标记
	CommonScriptMachineCode = ""
	// CommonScriptPathToken 公共脚本列表查询的路径占位 token（真实机器 code 带 machine_ 前缀）
	CommonScriptPathToken = "common"
)

// 分页获取机器脚本信息列表
func (m *machineScriptAppImpl) GetPageList(ctx context.Context, condition *entity.MachineScript, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineScript], error) {
	return m.GetRepo().GetPageList(ctx, condition, pageParam, orderBy...)
}

func (m *machineScriptAppImpl) GetScriptCategorys(ctx context.Context) ([]string, error) {
	scripts, err := m.ListByCond(ctx, new(entity.MachineScript), "category")
	if err != nil {
		return nil, err
	}

	return collx.ArrayRemoveBlank(collx.ArrayDeduplicate(collx.ArrayMap(scripts, func(script *entity.MachineScript) string { return script.Category }))), nil
}

// 保存机器脚本
func (m *machineScriptAppImpl) Save(ctx context.Context, ms *entity.MachineScript) error {
	// 非公共脚本（机器 code 非空）需校验机器是否存在
	if machineCode := ms.MachineCode; machineCode != CommonScriptMachineCode {
		if _, err := m.machineApp.GetLiveByCode(ctx, machineCode); err != nil {
			return err
		}
	}

	if ms.Id != 0 {
		return m.UpdateById(ctx, ms)
	}
	return m.Insert(ctx, ms)
}

// 根据id删除
func (m *machineScriptAppImpl) Delete(ctx context.Context, id uint64) error {
	return m.DeleteById(ctx, id)
}
