package application

import (
	"context"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/utils/collx"
)

// 标签树可达 code 解析：按资源类型集合一次取回账号可达标签，再归类出各类型可达资源 code。

func distinctInt8(values []int8) []int8 {
	seen := make(map[int8]struct{}, len(values))
	out := make([]int8, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// reachableCodesMulti 跨类型汇总标签树可达 code（Type=0 统一列表口径）。
// 返回 nil 只有一种情况：没有标签门面（系统内部调用），此时不收窄可见集合。
func (s *resourceAppImpl) reachableCodesMulti(ctx context.Context, accountId uint64, types []int8, tagPath string) []string {
	if s.tagApp == nil {
		return nil
	}
	byType := s.reachableCodesByTypes(ctx, accountId, types, tagPath)
	out := make([]string, 0)
	for _, typ := range distinctInt8(types) {
		out = append(out, byType[typ]...)
	}
	return out
}

// reachableCodesByTypes 一次取回多个类型的可见资源（一次根标签查询 + 一次标签查询），
// 再按返回行的 (type, code) 归类。查询已通过 TypePaths 限定类型集合，逐行取自身 code
// 与逐类型分别查询的结果严格一致，不会从其他类型行的嵌套路径里误提取父类型 code。
// 返回 nil 表示无标签门面（未限定）；否则每个传入类型都有对应的非 nil 切片。
func (s *resourceAppImpl) reachableCodesByTypes(ctx context.Context, accountId uint64, types []int8, tagPath string) map[int8][]string {
	if s.tagApp == nil {
		return nil
	}
	uniqueTypes := distinctInt8(types)
	out := make(map[int8][]string, len(uniqueTypes))
	if len(uniqueTypes) == 0 {
		return out
	}
	seen := make(map[int8]map[string]struct{}, len(uniqueTypes))
	typePaths := make([]tagentity.TypePath, 0, len(uniqueTypes))
	for _, typ := range uniqueTypes {
		out[typ] = []string{}
		seen[typ] = make(map[string]struct{})
		typePaths = append(typePaths, tagentity.NewTypePaths(tagentity.TagType(typ)))
	}
	tags := s.tagApp.GetAccountTags(ctx, accountId, &tagentity.TagTreeQuery{
		TypePaths:        typePaths,
		CodePathPrefixes: collx.AsArray(tagPath),
	})
	for _, tag := range tags {
		if tag == nil || tag.Code == "" {
			continue
		}
		typ := int8(tag.Type)
		typeSeen, ok := seen[typ]
		if !ok {
			continue
		}
		if _, ok := typeSeen[tag.Code]; ok {
			continue
		}
		typeSeen[tag.Code] = struct{}{}
		out[typ] = append(out[typ], tag.Code)
	}
	return out
}

// reachableCodes 按标签树可达收敛资源 code；nil 表示调用方未限定（如内部调用），
// 非 nil 空切片表示无可达资源。禁止用 tags.GetCodes()（会混入凭证 code）。
func (s *resourceAppImpl) reachableCodes(ctx context.Context, accountId uint64, typ int8, tagPath string) []string {
	if s.tagApp == nil {
		return nil
	}
	byType := s.reachableCodesByTypes(ctx, accountId, []int8{typ}, tagPath)
	if codes, ok := byType[typ]; ok {
		return codes
	}
	return []string{}
}
