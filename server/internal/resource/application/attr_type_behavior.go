package application

import (
	"fmt"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
	"strconv"
	"strings"
)

// 数据类型行为注册表。
//
// 纯数据行为（能力位 / 控件类型 / 标量字符串 / 可检索长度 / 多值 / 索引数值与布尔）在
// entity.AttrDataTypeCaps 声明；这里只登记「必须写代码」的两类行为：值校验与默认值还原。
// 新增数据类型 = caps 表加一行 + 这里登记一条，不再需要改 schema/validate/index 里的多处 switch。

// attrValueValidator 单个属性值的类型校验。
//
// 统一签名：variant 供嵌套子字段做条件显隐，maxLen 为该属性的有效长度上限
// （由 effectiveMaxLen 统一计算，校验与 schema 下发同口径）。
type attrValueValidator func(attr AttrDef, value any, variant string, maxLen int) error

// attrDefaultParser 定义期以文本保存的默认值 → 表单期望的类型；解析失败原样返回（由保存校验兜底）
type attrDefaultParser func(raw string) any

// attrValidators 数据类型 → 值校验。
//
// 用 init 赋值而不是包级字面量：校验函数之间存在递归引用
// （validateObjectValue → validateValue → attrValidators），包级字面量会被 Go 判为初始化环。
var attrValidators map[entity.AttrDataType]attrValueValidator

var attrDefaultParsers = map[entity.AttrDataType]attrDefaultParser{
	entity.AttrTypeInt:     parseIntDefault,
	entity.AttrTypeDecimal: parseDecimalDefault,
	entity.AttrTypeBool:    parseBoolDefault,
}

func init() {
	attrValidators = map[entity.AttrDataType]attrValueValidator{
		entity.AttrTypeString:    validateStringValue,
		entity.AttrTypeText:      validateStringValue,
		entity.AttrTypeInt:       validateIntValue,
		entity.AttrTypeDecimal:   validateDecimalValue,
		entity.AttrTypeBool:      validateBoolValue,
		entity.AttrTypeEnum:      validateEnumValue,
		entity.AttrTypeMultiEnum: validateStringListValue,
		entity.AttrTypeTags:      validateStringListValue,
		entity.AttrTypeDate:      validateDateValue,
		entity.AttrTypeDatetime:  validateDatetimeValue,
		entity.AttrTypeIP:        validateIPValue,
		entity.AttrTypeURL:       validateURLValue,
		entity.AttrTypeObject:    validateObjectValue,
		entity.AttrTypeArray:     validateArrayValue,
		// secret 值存于 secret_attrs，不做值校验
		entity.AttrTypeSecret: func(AttrDef, any, string, int) error { return nil },
	}

	// 声明了能力却没登记值校验的类型，会让该类型的属性值完全不被校验（静默放行脏数据）；
	// 属编程错误，启动即失败，而不是等到写入才暴露
	for _, c := range entity.AttrDataTypeCapsList() {
		if _, ok := attrValidators[c.Value]; !ok {
			panic(fmt.Sprintf("resource attr data type %q is declared in caps table but has no validator registered", c.Value))
		}
	}
}

// parseDefaultValue 把定义期以文本保存的默认值还原为表单期望的类型：
// 数值/布尔给原生类型（前端 number/switch 控件需要），其余保持字符串。
// 文本非法时原样返回，由表单/保存校验兜底报错，不在这里吞掉。
func parseDefaultValue(dataType entity.AttrDataType, raw string) any {
	if parse, ok := attrDefaultParsers[dataType]; ok {
		return parse(raw)
	}
	return raw
}

func parseIntDefault(raw string) any {
	if i, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return i
	}
	return raw
}

func parseDecimalDefault(raw string) any {
	if f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
		return f
	}
	return raw
}

func parseBoolDefault(raw string) any {
	if b, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
		return b
	}
	return raw
}

// ---------- 索引值归一 ----------

// attrIndexNormalizers 自定义索引归一算法（IndexKind → 归一函数）。
//
// 内置 int/decimal/bool 委托与迁移共用的冻结算法（resmodel），保证运行时写入的索引值与
// 迁移回填的派生值一致；需要新算法时在此登记，不必改冻结包。
var attrIndexNormalizers = map[string]func(string) string{}

// RegisterIndexKindNormalizer 登记自定义索引归一算法（kind 与 AttrDataTypeCaps.IndexKind 对应）。
// 重复登记同一 kind 属编程错误：两处实现同一归一口径会让索引值与筛选值对不上。
//
// 约定：算法输出必须对「再去一次首尾空白」稳定——唯一值哈希（resmodel.UniqHash）会对
// 已归一的值再走一次冻结归一，未知类型在那里只做 trim。
func RegisterIndexKindNormalizer(kind string, fn func(string) string) {
	if kind == "" || fn == nil {
		return
	}
	if _, dup := attrIndexNormalizers[kind]; dup {
		panic(fmt.Sprintf("resource attr index kind %q normalizer registered twice", kind))
	}
	attrIndexNormalizers[kind] = fn
}

// isBuiltinIndexKind 是否为内置索引归一策略（由冻结算法包实现）
func isBuiltinIndexKind(kind string) bool {
	switch kind {
	case "", entity.IndexKindInt, entity.IndexKindDecimal, entity.IndexKindBool:
		return true
	}
	return false
}

// normalizeIndexValue 按 caps 声明的索引归一策略归一属性值（写索引与按属性筛选共用同一实现）。
func normalizeIndexValue(caps entity.AttrDataTypeCaps, value string) string {
	if isBuiltinIndexKind(caps.IndexKind) {
		return resmodel.NormalizeIndexValueByType(caps.IndexKind, value)
	}
	if fn, ok := attrIndexNormalizers[caps.IndexKind]; ok {
		return fn(value)
	}
	// 声明了未登记的 kind：启动自检（ValidateStartup）会拦下，这里按最保守的「仅去空白」兜底
	return resmodel.NormalizeIndexValueByType("", value)
}

// validateIndexKinds 启动自检：caps 声明的索引归一策略必须有对应算法（内置或已注册）
func validateIndexKinds() error {
	for _, c := range entity.AttrDataTypeCapsList() {
		if isBuiltinIndexKind(c.IndexKind) {
			continue
		}
		if _, ok := attrIndexNormalizers[c.IndexKind]; !ok {
			return fmt.Errorf("attr data type %q declares index kind %q but no normalizer is registered", c.Value, c.IndexKind)
		}
	}
	return nil
}
