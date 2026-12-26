package application

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/mcm"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"testing"

	"github.com/stretchr/testify/require"
)

type machineAccessTestApp struct {
	Machine
	byCode    *entity.Machine
	byAc      *mcm.MachineInfo
	byInfo    *mcm.MachineInfo
	byCodeErr error
	byAcErr   error
	infoErr   error
	lookupAc  string
	lookupCd  string
}

func (m *machineAccessTestApp) GetByCode(_ context.Context, code string) (*entity.Machine, error) {
	m.lookupCd = code
	return m.byCode, m.byCodeErr
}

func (m *machineAccessTestApp) GetLiveByCode(_ context.Context, code string) (*entity.Machine, error) {
	m.lookupCd = code
	return m.byCode, m.byCodeErr
}

func (m *machineAccessTestApp) ToMachineInfoByAc(_ context.Context, ac string) (*mcm.MachineInfo, error) {
	m.lookupAc = ac
	return m.byAc, m.byAcErr
}

func (m *machineAccessTestApp) ToMachineInfoByCode(_ context.Context, code string) (*mcm.MachineInfo, error) {
	m.lookupCd = code
	return m.byInfo, m.infoErr
}

// machineAccessTestTags 只覆写 CheckByCode：机器访问门面只应经单一授权入口判定，
// 其余方法被调用即说明接线越界（嵌入 nil 接口后调用会 panic，正好暴露）
type machineAccessTestTags struct {
	accessapp.Access
	resourceType int8
	resourceCode string
	err          error
}

func (m *machineAccessTestTags) CheckByCode(_ context.Context, resourceType int8, resourceCode string) error {
	m.resourceType = resourceType
	m.resourceCode = resourceCode
	return m.err
}

func TestMachineAccessChecksResourceAfterLookup(t *testing.T) {
	ctx := context.Background()
	denied := errorx.NewBiz("denied")
	machine := &entity.Machine{}
	machine.Code = "machine-a"
	machineApp := &machineAccessTestApp{
		byCode: machine,
		byAc:   &mcm.MachineInfo{Code: "machine-a", AuthCertCode: "machine-a/root"},
		byInfo: &mcm.MachineInfo{Code: "machine-a", AuthCertCode: "machine-a/root"},
	}
	tags := &machineAccessTestTags{err: denied}
	access := &machineAccessAppImpl{machineApp: machineApp, accessApp: tags}

	require.ErrorIs(t, access.CheckByCode(ctx, "machine-a"), denied)
	require.Equal(t, "machine-a", machineApp.lookupCd)
	require.Equal(t, "machine-a", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeMachine), tags.resourceType)

	require.ErrorIs(t, access.CheckByAc(ctx, "machine-a/root"), denied)
	require.Equal(t, "machine-a/root", machineApp.lookupAc)
	require.Equal(t, "machine-a/root", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeAuthCert), tags.resourceType)

	require.ErrorIs(t, access.CheckDefaultByCode(ctx, "machine-a"), denied)
	require.Equal(t, "machine-a/root", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeAuthCert), tags.resourceType)
}

func TestMachineAccessPropagatesLookupFailure(t *testing.T) {
	lookupErr := errorx.NewBiz("not found")
	tags := &machineAccessTestTags{}
	access := &machineAccessAppImpl{
		machineApp: &machineAccessTestApp{byCodeErr: lookupErr},
		accessApp:  tags,
	}
	require.Error(t, access.CheckByCode(context.Background(), "machine-missing"))
	require.Empty(t, tags.resourceCode, "资源鉴权必须在解析成功后执行")
}
