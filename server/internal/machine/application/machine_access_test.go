package application

import (
	"context"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/mcm"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"testing"

	"github.com/stretchr/testify/require"
)

type machineAccessTestApp struct {
	Machine
	byId     *entity.Machine
	byAc     *mcm.MachineInfo
	byIdErr  error
	byAcErr  error
	lookupAc string
	lookupId uint64
}

func (m *machineAccessTestApp) GetById(id uint64, _ ...string) (*entity.Machine, error) {
	m.lookupId = id
	return m.byId, m.byIdErr
}

func (m *machineAccessTestApp) ToMachineInfoByAc(ac string) (*mcm.MachineInfo, error) {
	m.lookupAc = ac
	return m.byAc, m.byAcErr
}

func (m *machineAccessTestApp) ToMachineInfoById(id uint64) (*mcm.MachineInfo, error) {
	return m.byAc, m.byAcErr
}

type machineAccessTestTags struct {
	tagapp.TagTreeChecker
	resourceType int8
	resourceCode string
	err          error
}

func (m *machineAccessTestTags) CanAccessByCode(_ context.Context, resourceType int8, resourceCode string) error {
	m.resourceType = resourceType
	m.resourceCode = resourceCode
	return m.err
}

func TestMachineAccessChecksResourceAfterLookup(t *testing.T) {
	ctx := context.Background()
	denied := errorx.NewBiz("denied")
	machineApp := &machineAccessTestApp{
		byId: &entity.Machine{Code: "machine-a"},
		byAc: &mcm.MachineInfo{Code: "machine-a", AuthCertName: "machine-a/root"},
	}
	tags := &machineAccessTestTags{err: denied}
	access := &machineAccessAppImpl{machineApp: machineApp, tagApp: tags}

	require.ErrorIs(t, access.CheckById(ctx, 7), denied)
	require.Equal(t, uint64(7), machineApp.lookupId)
	require.Equal(t, "machine-a", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeMachine), tags.resourceType)

	require.ErrorIs(t, access.CheckByAc(ctx, "machine-a/root"), denied)
	require.Equal(t, "machine-a/root", machineApp.lookupAc)
	require.Equal(t, "machine-a/root", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeAuthCert), tags.resourceType)

	require.ErrorIs(t, access.CheckDefaultById(ctx, 7), denied)
	require.Equal(t, "machine-a/root", tags.resourceCode)
	require.Equal(t, int8(tagentity.TagTypeAuthCert), tags.resourceType)
}

func TestMachineAccessPropagatesLookupFailure(t *testing.T) {
	lookupErr := errorx.NewBiz("not found")
	tags := &machineAccessTestTags{}
	access := &machineAccessAppImpl{
		machineApp: &machineAccessTestApp{byIdErr: lookupErr},
		tagApp:     tags,
	}
	require.Error(t, access.CheckById(context.Background(), 999))
	require.Empty(t, tags.resourceCode, "资源鉴权必须在解析成功后执行")
}
