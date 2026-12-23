// 可观测工具的授权面：指标与告警历史同样是账号级资源，必须按运行身份收敛可见面。
//
// 为什么必须在这里显式判定：HTTP 侧的告警事件列表靠「调用者持有 alert:event 权限码」把关，
// 那背后是一个坐在界面前的人类操作者；Agent 工具这条链没有权限码，只有运行 owner
// （headless 经 contextx 注入的登录账号）。少这一步，任意一次派生运行都能读全库告警
// 与任意资源的实时指标——属于 fail-open 的越权读取面。
package monitor

import (
	"context"
	"errors"
	"fmt"

	"mayfly-go/internal/ai/tools"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/gox"
)

// resourceVisibility 账号可见资源查询的最小能力（统一资源应用服务满足，测试注入只需实现此接口）
type resourceVisibility interface {
	ListAccessibleByType(ctx context.Context, accountId uint64, typ int8) ([]*resentity.Resource, error)
}

// resourceVisibilityLoader 统一资源可见面加载器（默认走统一资源应用服务）
var resourceVisibilityLoader = func() resourceVisibility {
	return resourceapp.GetResourceApp()
}

// SetResourceVisibilityLoader 替换资源可见面加载器（测试注入扩展点，对齐 resourcetool.SetAppLoader 模式）
func SetResourceVisibilityLoader(loader func() resourceVisibility) {
	resourceVisibilityLoader = loader
}

// runAccountId 取本次运行的归属账号：工具权限收敛的唯一依据，缺失即拒绝（不猜测为管理员）
func runAccountId(ctx context.Context) (uint64, error) {
	la := contextx.GetLoginAccount(ctx)
	if la == nil {
		return 0, tools.NewToolError(errors.New("no login account in run context"), tools.RecoverNone)
	}
	return la.Id, nil
}

// visibleResourceCodes 该账号在指定资源类型下可见的统一资源 code 集合。
//
// 必须直接走统一资源应用服务的「按类型可达资源」入口，而不是 AI 资源目录的 List：
// 目录把资源展开为可操作目标（如 db 展开到 t_db 库资产、machine 按凭证展开），其 code
// 是目标 code；而告警事件与评估器的资源身份是 t_resource 统一资源 code（db 为实例 code）。
// 两者混用会把合法实例判成无权访问，也会误放行不属于该类型的下游资产 code。
func visibleResourceCodes(ctx context.Context, accountId uint64, resourceType int8) (codes map[string]bool, err error) {
	// 资源应用服务未装配时 ioc 取用会 panic：转成工具错误保持 fail-closed
	defer gox.Recover(func(e error) {
		codes = nil
		err = tools.NewToolError(fmt.Errorf("resource app unavailable: %v", e), tools.RecoverRetry)
	})
	app := resourceVisibilityLoader()
	if app == nil {
		return nil, tools.NewToolError(errors.New("resource app not initialized"), tools.RecoverRetry)
	}
	resources, err := app.ListAccessibleByType(ctx, accountId, resourceType)
	if err != nil {
		return nil, tools.NewToolError(fmt.Errorf("list visible resources failed: %w", err), tools.RecoverRetry)
	}
	codes = make(map[string]bool, len(resources))
	for _, r := range resources {
		if r == nil || r.Code == "" {
			continue
		}
		codes[r.Code] = true
	}
	return codes, nil
}

// resolveVisibleType 解析资源类型键名并取回该账号在该类型下的可见资源集合。
// 类型未登记键名（凭证/库名等非资源主体）直接拒绝，不退回数字串去查可见面
func resolveVisibleType(ctx context.Context, resourceType int8) (typeKey string, codes map[string]bool, err error) {
	accountId, err := runAccountId(ctx)
	if err != nil {
		return "", nil, err
	}
	typeKey, ok := consts.ResourceTypeKey(resourceType)
	if !ok {
		return "", nil, tools.NewToolError(fmt.Errorf("unknown resource type %d", resourceType), tools.RecoverNone)
	}
	codes, err = visibleResourceCodes(ctx, accountId, resourceType)
	if err != nil {
		return "", nil, err
	}
	return typeKey, codes, nil
}

// requireResourceAccess 校验目标资源对运行身份可见：无身份、类型不可辨识、资源不可见一律拒绝。
//
// 供「必须指定单个资源」的工具（QueryMetrics）使用——这类工具没有「退化为全量」的余地
func requireResourceAccess(ctx context.Context, resourceType int8, resourceCode string) error {
	if resourceCode == "" {
		return tools.NewToolError(errors.New("resourceCode is required"), tools.RecoverNone)
	}
	typeKey, codes, err := resolveVisibleType(ctx, resourceType)
	if err != nil {
		return err
	}
	if !codes[resourceCode] {
		return tools.NewToolError(
			fmt.Errorf("resource %s:%s is not accessible by the run owner", typeKey, resourceCode), tools.RecoverNone)
	}
	return nil
}
