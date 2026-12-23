package resource

import (
	"context"
	"fmt"

	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/utils/collx"
)

// 通用资源目录：遍历资源注册表，按类型能力（ResourceDescriber / OperationTargetProvider）
// 把一条管理资源展开为零/一/多条可操作目标。无目标的资源不产出。
//
// 说明：新增资源类型只需业务模块在注册 TypeDef 时挂上 OperationTargetProvider（及可选
// ResourceDescriber），AI 资源目录、工具参数补全与 ListResources 自动生效，核心零改动。

// 测试注入点（默认走真实注册表与资源应用服务）
var (
	listAccessibleResources = func(ctx context.Context, accountId uint64, typ int8) ([]*resentity.Resource, error) {
		return resourceapp.GetResourceApp().ListAccessibleByType(ctx, accountId, typ)
	}
	getResourceDescriber        = resourceapp.GetResourceDescriber
	getOperationTargetProvider  = resourceapp.GetOperationTargetProvider
	resourceTypeKeysForCatalog  = catalogTypeKeys
	resourceTypeByKeyForCatalog = resourceTypeByKey
)

// resourceTypeByKey 按稳定类型键（machine/db/...）反查资源类型数值
func resourceTypeByKey(key string) (int8, bool) {
	for _, typ := range consts.ResourceTypeWithKey() {
		if k, ok := consts.ResourceTypeKey(typ); ok && k == key {
			return typ, true
		}
	}
	return 0, false
}

// catalogTypeKeys 已注册且具备操作目标能力的资源类型键（稳定排序由 App.Types 保证）
func catalogTypeKeys() []string {
	keys := make([]string, 0, len(consts.ResourceTypeWithKey()))
	for _, typ := range consts.ResourceTypeWithKey() {
		if _, ok := resourceapp.GetOperationTargetProvider(typ); !ok {
			continue
		}
		key, ok := consts.ResourceTypeKey(typ)
		if !ok {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

// listCatalogResources 按类型键列出账号可见资源的操作目标
func listCatalogResources(ctx context.Context, accountId uint64, typeKey string) (resources []*Resource, err error) {
	// 服务访问器底层为 ioc.Get，未装配时 panic；转 error 避免中断整个资源查询流程
	defer gox.Recover(func(e error) {
		resources = nil
		err = fmt.Errorf("%s provider panic: %v", typeKey, e)
	})

	typ, ok := resourceTypeByKeyForCatalog(typeKey)
	if !ok {
		return nil, nil
	}
	targetProvider, ok := getOperationTargetProvider(typ)
	if !ok {
		return nil, nil
	}
	describer, _ := getResourceDescriber(typ)

	items, err := listAccessibleResources(ctx, accountId, typ)
	if err != nil {
		return nil, err
	}

	out := make([]*Resource, 0, len(items))
	for _, r := range items {
		if r == nil || r.Code == "" {
			continue
		}
		targets, err := targetProvider.ListTargets(ctx, r, accountId)
		if err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			continue
		}

		title := r.Name
		var describeDetail map[string]string
		if describer != nil {
			if t, detail := describer.Describe(r); t != "" || len(detail) > 0 {
				if t != "" {
					title = t
				}
				describeDetail = stringifyDetail(detail)
			}
		}

		for _, target := range targets {
			if target == nil {
				continue
			}
			code := target.Code
			if code == "" {
				code = r.Code
			}
			name := target.Name
			if name == "" {
				name = title
			}
			out = append(out, &Resource{
				Type:        typeKey,
				Code:        code,
				Name:        name,
				Description: target.Description,
				Detail:      mergeDetail(describeDetail, target.Detail),
				Extra:       targetExtra(target.Extra),
			})
		}
	}
	return out, nil
}

// stringifyDetail 把描述器返回的公开明细转为字符串映射（LLM 输出口径统一为字符串）
func stringifyDetail(detail map[string]any) map[string]string {
	if len(detail) == 0 {
		return nil
	}
	out := make(map[string]string, len(detail))
	for k, v := range detail {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			out[k] = s
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

// mergeDetail 合并资源级描述与操作目标明细（目标明细优先）
func mergeDetail(base, target map[string]string) map[string]string {
	if len(base) == 0 && len(target) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(target))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range target {
		out[k] = v
	}
	return out
}

// targetExtra 把操作目标 Extra 转为通用资源 Extra
func targetExtra(extra map[string]string) collx.M {
	if len(extra) == 0 {
		return nil
	}
	out := make(collx.M, len(extra))
	for k, v := range extra {
		out[k] = v
	}
	return out
}
