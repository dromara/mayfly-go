package init

import (
	"context"
	"testing"

	accessapp "mayfly-go/internal/access/application"
	accesspersistence "mayfly-go/internal/access/infra/persistence"
	sysapp "mayfly-go/internal/sys/application"
	tagapp "mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/pkg/ioc"

	"github.com/stretchr/testify/require"
)

// sys 的角色应用必须始终满足 access 门面的主体解析端口；方法签名漂移时在编译期拦住。
var _ accessapp.RoleResolver = sysapp.Role(nil)

// stubRoleResolver 装配测试替身：角色主体解析由 sys 模块实现，
// 本测试只验证门面能装配，不关心角色的真实取数。
type stubRoleResolver struct{}

func (stubRoleResolver) GetAccountRoleIds(context.Context, uint64) ([]uint64, error) {
	return nil, nil
}

// stubTagProjector 装配测试替身：资源标签投影器由 resource 模块实现，
// 本测试只装配 access + tag，登记空实现满足 tag 侧凭证服务的跨模块端口注入。
type stubTagProjector struct{}

func (stubTagProjector) ReconcileResource(context.Context, int8, string) error { return nil }

// TestIocWiringAssemblesAccessFacade 装配期契约：
// access 门面必须能从容器解析，且它依赖的 ScopeChecker 必须真的由标签树实现注入。
//
// 注入缺失不会导致 panic，只会让全站判定 fail-closed（所有人都被判无权），
// 属于"启动成功但功能全废"的类型，必须在装配测试里拦住。
func TestIocWiringAssemblesAccessFacade(t *testing.T) {
	persistence.InitIoc()
	accesspersistence.InitIoc()
	tagapp.InitIoc()
	accessapp.InitIoc()
	ioc.Register(stubRoleResolver{})
	ioc.Register(stubTagProjector{})
	require.NoError(t, ioc.InjectComponents())

	access := accessapp.GetAccess()
	require.NotNil(t, access)
	// 规则粒度与记录粒度两个配置面必须都能从容器解析（接口按 ISP 拆分，实现同一个组件）
	require.NotNil(t, ioc.Get[accessapp.PolicyRuleApp]())
	require.NotNil(t, ioc.Get[accessapp.PolicyRecordApp]())

	// 无登录账号时判定必须走到标签树（其既有语义为放行）。
	// 若 ScopeChecker 未注入，这里会返回 indeterminate 错误而不是 nil。
	require.NoError(t, access.CheckByCode(context.Background(), 22, "wiring-probe"))
}
