package application

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"sort"
	"strings"
)

// ListTagPathsByResources 批量读取多个资源（按类型分组）的标签路径：
// resources 为资源类型 -> 资源 code 列表，返回资源类型 -> code -> 路径列表。
// 与 ListTagPathByTypeAndCode 同口径（同等值匹配与默认排序），缺失 key 视为无路径；
// 查询失败按 fail-closed 返回空分组，避免无路径被误判为可访问。
// 直接查库而不复用单资源短缓存：列表页已完成整页一次查询，逐行读缓存会退化为 N 次调用。
func (p *tagTreeAppImpl) ListTagPathsByResources(ctx context.Context, resources map[int8][]string) map[int8]map[string][]string {
	out := make(map[int8]map[string][]string)
	wanted, types, codes := collectResourceTypeCodes(resources)
	if len(types) == 0 || len(codes) == 0 {
		return out
	}
	tagTypes := make([]entity.TagType, 0, len(types))
	for _, typ := range types {
		tagTypes = append(tagTypes, entity.TagType(typ))
	}
	trs, err := p.GetRepo().SelectByCond(ctx, model.NewCond().In("type", tagTypes).In("code", codes))
	if err != nil {
		logx.Errorf("ListTagPathsByResources error: %v", err)
		return out
	}
	for _, tr := range trs {
		if tr == nil {
			continue
		}
		set, ok := wanted[int8(tr.Type)]
		if !ok {
			continue
		}
		if _, ok := set[tr.Code]; !ok {
			continue
		}
		typ := int8(tr.Type)
		group := out[typ]
		if group == nil {
			group = make(map[string][]string)
			out[typ] = group
		}
		group[tr.Code] = append(group[tr.Code], tr.CodePath)
	}
	return out
}

// collectResourceTypeCodes 汇总并归一化批量资源定位：过滤空列表/空 code，code 小写化后与类型一并去重升序，
// 同时返回有效的 (type, code) 归属集合，供调用方过滤类型集合与 code 集合笛卡尔积带出的无关行。
// 固定条件参数顺序，保证同一批资源生成的 SQL 文本稳定可比。
func collectResourceTypeCodes(resources map[int8][]string) (map[int8]map[string]struct{}, []int8, []string) {
	wanted := make(map[int8]map[string]struct{}, len(resources))
	codes := make([]string, 0)
	codeSeen := make(map[string]struct{})
	for typ, list := range resources {
		if len(list) == 0 {
			continue
		}
		set := make(map[string]struct{}, len(list))
		for _, code := range list {
			code = strings.ToLower(strings.TrimSpace(code))
			if code == "" {
				continue
			}
			set[code] = struct{}{}
			if _, ok := codeSeen[code]; ok {
				continue
			}
			codeSeen[code] = struct{}{}
			codes = append(codes, code)
		}
		if len(set) > 0 {
			wanted[typ] = set
		}
	}
	types := make([]int8, 0, len(wanted))
	for typ := range wanted {
		types = append(types, typ)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	sort.Strings(codes)
	return wanted, types, codes
}
