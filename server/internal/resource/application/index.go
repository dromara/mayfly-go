package application

import (
	"context"
	"fmt"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
)

// buildAttrIndexRows 为单个属性值生成索引行（派生数据）。
// 单资源索引重建（rebuildIndex）与定义变更重建（attr_maintain.rebuildOneAttrIndex）共用同一份
// 取值归一与行构造逻辑，避免「可检索/唯一属性 → 索引行」的口径出现两份实现。
// 多选/标签类每个取值一行；unique 仅在单值属性上生成 uniq_hash。
// str_val 按属性数据类型归一化（数字定点化 / bool 归一 1,0），与筛选查询值保持同一口径。
func buildAttrIndexRows(r *entity.Resource, key string, dataType entity.AttrDataType, value any, unique bool) []*entity.ResourceAttrIndex {
	if value == nil {
		return nil
	}
	values := flattenIndexValues(value)
	caps, _ := entity.CapsOf(dataType)
	rows := make([]*entity.ResourceAttrIndex, 0, len(values))
	for _, v := range values {
		row := &entity.ResourceAttrIndex{
			ResourceCode: r.Code,
			ResourceType: r.Type,
			AttrKey:      key,
		}
		sv := normalizeIndexValue(caps, v)
		// 数值列只服务数值/布尔型属性的范围筛选：字符串属性哪怕取值形如 "5" 也不写 NumVal，
		// 否则数值查询会把文本属性一起命中
		if caps.IndexKind == entity.IndexKindBool {
			if sv == "1" {
				row.NumVal = 1
			}
		} else if caps.IndexKind == entity.IndexKindInt || caps.IndexKind == entity.IndexKindDecimal {
			if f, ok := toFloat(v); ok {
				row.NumVal = f
			}
		}
		row.StrVal = sv
		if unique && len(values) == 1 {
			h := resmodel.UniqHash(r.Type, key, string(dataType), sv)
			row.UniqHash = &h
		}
		rows = append(rows, row)
	}
	return rows
}

// buildIndexRows 根据资源当前属性值生成可检索/唯一属性索引行（派生数据）。
// 内置属性目前均不可检索，主要为自定义属性服务；多选/标签类每个取值一行。
func buildIndexRows(r *entity.Resource, rt *typeRuntime, customDefs []*entity.ResourceAttrDef) []*entity.ResourceAttrIndex {
	rows := make([]*entity.ResourceAttrIndex, 0)
	// 内置可检索属性
	for _, a := range rt.def.Attrs {
		if a.IsSecret() || !a.Searchable {
			continue
		}
		if len(a.Variants) > 0 && !variantIn(a.Variants, r.Variant) {
			continue
		}
		if v, ok := r.Extra[a.Key]; ok {
			rows = append(rows, buildAttrIndexRows(r, a.Key, a.DataType, v, a.Unique)...)
		}
	}
	// 自定义属性
	custom := entity.CustomExtra(r.Extra)
	for _, d := range customDefs {
		if d.DataType == entity.AttrTypeSecret || !d.Searchable {
			continue
		}
		if v, ok := custom[d.AttrKey]; ok {
			rows = append(rows, buildAttrIndexRows(r, d.AttrKey, d.DataType, v, d.UniqueAttr)...)
		}
	}
	return rows
}

func flattenIndexValues(v any) []string {
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return []string{fmt.Sprint(v)}
	}
}

// attrIndexConflict 属性唯一值冲突：携带冲突的属性键与取值，供调用方渲染本地化文案。
type attrIndexConflict struct {
	key string
	val string
}

func (e *attrIndexConflict) Error() string {
	return fmt.Sprintf("attr %q value %q duplicate", e.key, e.val)
}

// rebuildIndex 重建单个资源的检索索引（先删后插）。唯一冲突以 attrIndexConflict 返回，
// 由调用方带上属性键/取值映射为带消息号的业务错误。
func rebuildIndex(ctx context.Context, indexRepo repository.AttrIndex, r *entity.Resource, rt *typeRuntime, customDefs []*entity.ResourceAttrDef) error {
	if err := attrIndexDeleteByResource(ctx, indexRepo, r.Type, r.Code); err != nil {
		return err
	}
	for _, row := range buildIndexRows(r, rt, customDefs) {
		if err := indexRepo.Insert(ctx, row); err != nil {
			// 本步只写索引表：认不出约束的唯一冲突同样只可能是属性唯一值重复
			if kind := uniqueConflictOf(err); kind == conflictAttrIndex || kind == conflictUnknown {
				return &attrIndexConflict{key: row.AttrKey, val: row.StrVal}
			}
			return err
		}
	}
	return nil
}
