package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/validatorx"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// maxResourceCodeLen 资源 code 最大长度（CodePrefix + 随机后缀须落在该长度内）
	maxResourceCodeLen = 32
	// maxSearchableLen 可检索属性值最大长度（索引列长度上限）
	maxSearchableLen = 255
)

var codeFormatPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// ValidResourceCode 校验资源 code 通用格式：^[A-Za-z0-9_]+$，长度 1..32
func ValidResourceCode(code string) bool {
	return code != "" && len(code) <= maxResourceCodeLen && codeFormatPattern.MatchString(code)
}

// customAttrDef 把自定义属性定义转为统一的 AttrDef（解析 options / rules）
func customAttrDef(d *entity.ResourceAttrDef) AttrDef {
	out := AttrDef{
		Key:         d.AttrKey,
		Label:       d.Label,
		DataType:    d.DataType,
		Group:       d.GroupKey,
		Required:    d.Required,
		Searchable:  d.Searchable,
		Unique:      d.UniqueAttr,
		ListVisible: d.ListVisible,
	}
	// 自定义数组属性固定为字符串列表（嵌套对象结构仅内置属性可声明）
	if d.DataType == entity.AttrTypeArray {
		out.Item = &AttrDef{DataType: entity.AttrTypeString}
	}
	if strings.TrimSpace(d.Options) != "" {
		_ = json.Unmarshal([]byte(d.Options), &out.Options)
	}
	if strings.TrimSpace(d.Rules) != "" {
		var rules AttrRules
		if err := json.Unmarshal([]byte(d.Rules), &rules); err == nil {
			out.Rules = &rules
		}
	}
	if d.DefaultValue != "" && d.DataType != entity.AttrTypeSecret {
		out.Default = parseDefaultValue(d.DataType, d.DefaultValue)
	}
	return out
}

// mergeExtra 按 JSON merge-patch 语义合并 extra（入参与返回值均为基座 collx.M，即 model.ExtraData.Extra）：
//   - 键缺省 = 保留旧值；显式 null = 删除；0 / false / "" 为合法值写入；
//   - 顶层只允许内置属性键与 custom；custom 内只允许已定义的非 secret 自定义属性；
//   - 嵌套对象/列表值整体替换（不做深层 merge），其结构由属性定义的 Fields/Item 校验；
//   - 未知键 fail-closed 报错。
func mergeExtra(old collx.M, incoming map[string]any, rt *typeRuntime, customDefs []*entity.ResourceAttrDef) (collx.M, error) {
	out := old.Clone()
	customExtraKeys := map[string]bool{}
	for _, d := range customDefs {
		if d.DataType == entity.AttrTypeSecret {
			continue
		}
		customExtraKeys[d.AttrKey] = true
	}
	customOld := map[string]any{}
	if c := entity.CustomExtra(out); c != nil {
		for k, v := range c {
			customOld[k] = v
		}
	}
	for k, v := range incoming {
		if k == entity.ExtraCustomKey {
			if v == nil {
				customOld = map[string]any{}
				continue
			}
			patch, ok := toAnyMap(v)
			if !ok {
				return nil, newAttrErr(ErrInvalidAttr, imsg.ErrExtraCustomNotObject, "extra.custom must be an object")
			}
			for ck, cv := range patch {
				if !customExtraKeys[ck] {
					return nil, newAttrErr(ErrInvalidAttr, imsg.ErrCustomAttrUnknown, fmt.Sprintf("unknown custom attr %q", ck), "key", ck)
				}
				if cv == nil {
					delete(customOld, ck)
				} else {
					customOld[ck] = cv
				}
			}
			continue
		}
		if !rt.builtinExtra[k] {
			return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrUnknown, fmt.Sprintf("unknown attr %q", k), "key", k)
		}
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	if len(customOld) > 0 {
		out[entity.ExtraCustomKey] = customOld
	} else {
		delete(out, entity.ExtraCustomKey)
	}
	return out, nil
}

// cleanConditionalAttrs 切换 variant 时清理仅属于其他 variant 的条件属性键
func cleanConditionalAttrs(extra collx.M, def *TypeDef, variant string) {
	for _, a := range def.Attrs {
		if len(a.Variants) == 0 || a.IsSecret() {
			continue
		}
		if variantIn(a.Variants, variant) {
			continue
		}
		delete(extra, a.Key)
	}
}

func variantIn(variants []string, variant string) bool {
	for _, v := range variants {
		if v == variant {
			return true
		}
	}
	return false
}

// validateResource 校验公共列 + 内置属性 + 自定义属性 + 敏感属性必填。
// 校验只读，不修改 new（name/host 的 trim 由调用方在归一化步骤完成）。
func validateResource(r *entity.Resource, rt *typeRuntime, customDefs []*entity.ResourceAttrDef, secrets map[string]string) error {
	def := &rt.def
	if strings.TrimSpace(r.Name) == "" {
		return newAttrErr(ErrInvalidAttr, imsg.ErrResNameEmpty, "name cannot be empty")
	}
	// variant
	if len(def.Variants) > 0 {
		if r.Variant == "" || !variantIn(variantValues(def.Variants), r.Variant) {
			return newAttrErr(ErrInvalidAttr, imsg.ErrResVariantInvalid, fmt.Sprintf("invalid variant %q", r.Variant), "variant", r.Variant)
		}
	} else if r.Variant != "" {
		return newAttrErr(ErrInvalidAttr, imsg.ErrResVariantNotAllowed, "variant not allowed for this type")
	}
	// host / port / tunnel
	if rt.hasHost {
		if strings.TrimSpace(r.Host) == "" {
			return newAttrErr(ErrInvalidAttr, imsg.ErrResHostEmpty, "host cannot be empty")
		}
	}
	if r.Port < 0 || r.Port > 65535 {
		return newAttrErr(ErrInvalidAttr, imsg.ErrResPortRange, "port out of range")
	}
	if !rt.hasPort && r.Port != 0 {
		return newAttrErr(ErrInvalidAttr, imsg.ErrResPortNotAllowed, "port not allowed for this type")
	}
	if r.SshTunnelMachineCode != "" {
		if !ValidResourceCode(r.SshTunnelMachineCode) {
			return newAttrErr(ErrInvalidAttr, imsg.ErrResTunnelInvalid, "invalid sshTunnelMachineCode")
		}
		if r.SshTunnelMachineCode == r.Code {
			return newAttrErr(ErrInvalidAttr, imsg.ErrResTunnelSelf, "ssh tunnel cannot point to itself")
		}
	}
	// 内置属性
	for _, attr := range def.Attrs {
		if len(attr.Variants) > 0 && !variantIn(attr.Variants, r.Variant) {
			continue
		}
		if attr.IsSecret() {
			if attr.Required && strings.TrimSpace(secrets[attr.Key]) == "" {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrSecretRequired, fmt.Sprintf("secret attr %q is required", attr.Key), "key", attr.Key)
			}
			continue
		}
		v, ok := r.Extra[attr.Key]
		if !ok || v == nil {
			if attr.Required {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRequired, fmt.Sprintf("attr %q is required", attr.Key), "key", attr.Key)
			}
			continue
		}
		if err := validateValue(attr, v, r.Variant); err != nil {
			return err
		}
	}
	// 自定义属性
	custom := entity.CustomExtra(r.Extra)
	for _, d := range customDefs {
		attr := customAttrDef(d)
		if attr.IsSecret() {
			if attr.Required && strings.TrimSpace(secrets[attr.Key]) == "" {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrSecretRequired, fmt.Sprintf("custom secret attr %q is required", attr.Key), "key", attr.Key)
			}
			continue
		}
		v, ok := custom[attr.Key]
		if !ok || v == nil {
			if attr.Required {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRequired, fmt.Sprintf("custom attr %q is required", attr.Key), "key", attr.Key)
			}
			continue
		}
		if err := validateValue(attr, v, r.Variant); err != nil {
			return err
		}
	}
	return nil
}

func variantValues(variants []VariantDef) []string {
	out := make([]string, len(variants))
	for i, v := range variants {
		out[i] = v.Value
	}
	return out
}

// validateValue 按数据类型与规则校验单个属性值；variant 用于跳过嵌套子字段中不适用当前子类型的条件字段。
//
// 类型 → 校验函数的映射在 attr_type_behavior.go 的注册表里，新增数据类型不再改本函数的分支。
func validateValue(attr AttrDef, value any, variant string) error {
	validate, ok := attrValidators[attr.DataType]
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrDataTypeUnsupported, fmt.Sprintf("attr %q unknown data type %s", attr.Key, attr.DataType), "key", attr.Key)
	}
	return validate(attr, value, variant, effectiveMaxLen(attr))
}

// effectiveMaxLen 属性值的有效最大长度：声明 MaxLen 优先，可检索属性按索引列长度上限截断
// （哪些类型受索引列长度约束由 entity caps 表的 SearchableLen 声明）
func effectiveMaxLen(attr AttrDef) int {
	maxLen := attr.MaxLen
	if caps, ok := entity.CapsOf(attr.DataType); ok && attr.Searchable && caps.SearchableLen {
		if maxLen == 0 || maxLen > maxSearchableLen {
			maxLen = maxSearchableLen
		}
	}
	return maxLen
}

func validateStringValue(attr AttrDef, value any, _ string, maxLen int) error {
	s, ok := value.(string)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedString, fmt.Sprintf("attr %q must be string", attr.Key), "key", attr.Key)
	}
	return checkStringRules(attr, s, maxLen)
}

func validateIntValue(attr AttrDef, value any, _ string, _ int) error {
	f, ok := intValueToFloat(value)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedInt, fmt.Sprintf("attr %q must be integer", attr.Key), "key", attr.Key)
	}
	return checkNumberRules(attr, f)
}

// intValueToFloat 精确校验整数形态后转为 float64（供 min/max 规则比较）。
// 字符串 / JSON 数字按十进制精确解析：若经 ParseFloat 中转，>2^53 的整数会被舍入，
// 边界值（如 int64 最大值）可能被舍入到 2^63 而被误拒，或非整数被舍入成整数而误放行
func intValueToFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case string:
		return parseExactInt64(n)
	case json.Number:
		return parseExactInt64(n.String())
	case float64:
		// float64 能表示的最大 int64 邻域：[-2^63, 2^63)，且必须是整数值
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n < -9223372036854775808 || n >= 9223372036854775808 {
			return 0, false
		}
		return n, true
	case float32:
		return intValueToFloat(float64(n))
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// parseExactInt64 按十进制精确解析整数字符串（支持人类可读的 1e3 / 42.0 等整值形态）
func parseExactInt64(raw string) (float64, bool) {
	if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return float64(i), true
	}
	r, ok := new(big.Rat).SetString(raw)
	if !ok || !r.IsInt() {
		return 0, false
	}
	n := r.Num()
	if !n.IsInt64() {
		return 0, false
	}
	return float64(n.Int64()), true
}

func validateDecimalValue(attr AttrDef, value any, _ string, _ int) error {
	f, ok := toFloat(value)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedNumber, fmt.Sprintf("attr %q must be number", attr.Key), "key", attr.Key)
	}
	return checkNumberRules(attr, f)
}

func validateBoolValue(attr AttrDef, value any, _ string, _ int) error {
	if _, ok := value.(bool); !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedBool, fmt.Sprintf("attr %q must be bool", attr.Key), "key", attr.Key)
	}
	return nil
}

func validateEnumValue(attr AttrDef, value any, _ string, maxLen int) error {
	s, ok := value.(string)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedString, fmt.Sprintf("attr %q must be string", attr.Key), "key", attr.Key)
	}
	if err := attrEnumRule(attr.Options).Validate(s); err != nil {
		return newAttrErr(ErrInvalidAttr, imsg.ErrValueNotInOptions, fmt.Sprintf("attr %q value %q not in options", attr.Key, s), "key", attr.Key, "value", s)
	}
	return checkStringRules(attr, s, maxLen)
}

// attrEnumRule 属性选项 → 通用动态枚举规则（选项值统一经 fmt.Sprint 归一比较）
func attrEnumRule(options []AttrOption) *validatorx.EnumRule {
	values := make([]any, len(options))
	for i, o := range options {
		values[i] = o.Value
	}
	return validatorx.NewEnumRule(values...)
}

func validateStringListValue(attr AttrDef, value any, _ string, maxLen int) error {
	items, ok := toStringSlice(value)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedStringArray, fmt.Sprintf("attr %q must be string array", attr.Key), "key", attr.Key)
	}
	// 多值且值域由选项决定的类型（multiEnum）逐元素校验值域；tags 无选项约束
	if caps, ok := entity.CapsOf(attr.DataType); ok && caps.MultiValue && caps.RequiresOptions {
		enumRule := attrEnumRule(attr.Options)
		for _, item := range items {
			if err := enumRule.Validate(item); err != nil {
				return newAttrErr(ErrInvalidAttr, imsg.ErrValueNotInOptions, fmt.Sprintf("attr %q value %q not in options", attr.Key, item), "key", attr.Key, "value", item)
			}
		}
	}
	// 多值类型的字符串规则（minLength/maxLength/pattern）逐元素生效，与 schema 下发口径一致
	for _, item := range items {
		if err := checkStringRules(attr, item, maxLen); err != nil {
			return err
		}
	}
	return nil
}

// validateTimeString date/datetime 共用：值必须是字符串且符合给定时间布局
func validateTimeString(attr AttrDef, value any, layout, name string, needMsgId, invalidMsgId int) error {
	s, ok := value.(string)
	if !ok {
		return newAttrErr(ErrInvalidAttr, needMsgId, fmt.Sprintf("attr %q must be %s string", attr.Key, name), "key", attr.Key)
	}
	if _, err := time.Parse(layout, s); err != nil {
		return newAttrErr(ErrInvalidAttr, invalidMsgId, fmt.Sprintf("attr %q invalid %s", attr.Key, name), "key", attr.Key)
	}
	return nil
}

func validateDateValue(attr AttrDef, value any, _ string, _ int) error {
	return validateTimeString(attr, value, "2006-01-02", "date", imsg.ErrNeedDateString, imsg.ErrDateInvalid)
}

func validateDatetimeValue(attr AttrDef, value any, _ string, _ int) error {
	return validateTimeString(attr, value, "2006-01-02 15:04:05", "datetime", imsg.ErrNeedDatetimeString, imsg.ErrDatetimeInvalid)
}

func validateIPValue(attr AttrDef, value any, _ string, _ int) error {
	s, ok := value.(string)
	if !ok || net.ParseIP(s) == nil {
		return newAttrErr(ErrInvalidAttr, imsg.ErrIpInvalid, fmt.Sprintf("attr %q invalid ip", attr.Key), "key", attr.Key)
	}
	return nil
}

func validateURLValue(attr AttrDef, value any, _ string, _ int) error {
	s, ok := value.(string)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedUrlString, fmt.Sprintf("attr %q must be url string", attr.Key), "key", attr.Key)
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return newAttrErr(ErrInvalidAttr, imsg.ErrUrlInvalid, fmt.Sprintf("attr %q invalid url", attr.Key), "key", attr.Key)
	}
	return nil
}

// validateObjectValue 校验嵌套对象：子字段按声明递归校验，未知键拒绝
func validateObjectValue(attr AttrDef, value any, variant string, _ int) error {
	obj, ok := toAnyMap(value)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedObject, fmt.Sprintf("attr %q must be object", attr.Key), "key", attr.Key)
	}
	childKeys := make(map[string]bool, len(attr.Fields))
	for _, child := range attr.Fields {
		childKeys[child.Key] = true
		if len(child.Variants) > 0 && !variantIn(child.Variants, variant) {
			continue
		}
		cv, exists := obj[child.Key]
		if !exists || cv == nil {
			if child.Required {
				return newAttrErr(ErrInvalidAttr, imsg.ErrObjectFieldRequired, fmt.Sprintf("attr %q.%s is required", attr.Key, child.Key), "key", attr.Key, "field", child.Key)
			}
			continue
		}
		if err := validateValue(child, cv, variant); err != nil {
			return err
		}
	}
	for k := range obj {
		if !childKeys[k] {
			return newAttrErr(ErrInvalidAttr, imsg.ErrObjectFieldUnknown, fmt.Sprintf("attr %q has unknown field %q", attr.Key, k), "key", attr.Key, "field", k)
		}
	}
	return nil
}

// validateArrayValue 校验列表：元素个数约束 + 元素按 Item 声明递归校验（缺省为字符串标量）
func validateArrayValue(attr AttrDef, value any, variant string, _ int) error {
	items, ok := toAnySlice(value)
	if !ok {
		return newAttrErr(ErrInvalidAttr, imsg.ErrNeedArray, fmt.Sprintf("attr %q must be array", attr.Key), "key", attr.Key)
	}
	if attr.MinItems > 0 && len(items) < attr.MinItems {
		return newAttrErr(ErrInvalidAttr, imsg.ErrItemsTooFew, fmt.Sprintf("attr %q requires at least %d items", attr.Key, attr.MinItems), "key", attr.Key, "min", attr.MinItems)
	}
	if attr.MaxItems > 0 && len(items) > attr.MaxItems {
		return newAttrErr(ErrInvalidAttr, imsg.ErrItemsTooMany, fmt.Sprintf("attr %q allows at most %d items", attr.Key, attr.MaxItems), "key", attr.Key, "max", attr.MaxItems)
	}
	itemDef := AttrDef{Key: attr.Key, DataType: entity.AttrTypeString}
	if attr.Item != nil {
		itemDef = *attr.Item
		itemDef.Key = attr.Key
	}
	for _, item := range items {
		if err := validateValue(itemDef, item, variant); err != nil {
			return err
		}
	}
	return nil
}

func checkStringRules(attr AttrDef, s string, maxLen int) error {
	// 声明长度/可检索上限优先校验，超限文案携带具体字符上限；
	// 长度计数、长度区间与正则校验统一由 pkg/validatorx.StringRule 提供
	if maxLen > 0 {
		if err := (validatorx.StringRule{MaxLength: maxLen}).Validate(s); err != nil {
			return newAttrErr(ErrInvalidAttr, imsg.ErrValueTooLongMax, fmt.Sprintf("attr %q too long (max %d)", attr.Key, maxLen), "key", attr.Key, "max", maxLen)
		}
	}
	if attr.Rules == nil {
		return nil
	}
	switch err := attr.Rules.String().Validate(s); {
	case err == nil:
		return nil
	case errors.Is(err, validatorx.ErrValueTooShort):
		return newAttrErr(ErrInvalidAttr, imsg.ErrValueTooShort, fmt.Sprintf("attr %q too short", attr.Key), "key", attr.Key)
	case errors.Is(err, validatorx.ErrValueTooLong):
		return newAttrErr(ErrInvalidAttr, imsg.ErrValueTooLong, fmt.Sprintf("attr %q too long", attr.Key), "key", attr.Key)
	case errors.Is(err, validatorx.ErrRulePatternInvalid):
		return newAttrErr(ErrInvalidAttr, imsg.ErrPatternRuleInvalid, fmt.Sprintf("attr %q invalid pattern rule", attr.Key), "key", attr.Key)
	case errors.Is(err, validatorx.ErrPatternMismatch):
		return newAttrErr(ErrInvalidAttr, imsg.ErrPatternMismatch, fmt.Sprintf("attr %q pattern mismatch", attr.Key), "key", attr.Key)
	default:
		return err
	}
}

func checkNumberRules(attr AttrDef, f float64) error {
	if attr.Rules == nil {
		return nil
	}
	switch err := attr.Rules.Number().Validate(f); {
	case err == nil:
		return nil
	case errors.Is(err, validatorx.ErrValueBelowMin):
		return newAttrErr(ErrInvalidAttr, imsg.ErrBelowMin, fmt.Sprintf("attr %q below min", attr.Key), "key", attr.Key, "min", *attr.Rules.Min)
	case errors.Is(err, validatorx.ErrValueAboveMax):
		return newAttrErr(ErrInvalidAttr, imsg.ErrAboveMax, fmt.Sprintf("attr %q above max", attr.Key), "key", attr.Key, "max", *attr.Rules.Max)
	default:
		return err
	}
}

// toFloat 把数值或数值文本转为有限 float64：拒绝 NaN / ±Inf（字符串 "NaN"、"Infinity"
// 也能被 ParseFloat 解析成功，若在这里放行会绕过 min/max 规则并落进索引数值列）
func toFloat(v any) (float64, bool) {
	finite := func(f float64) (float64, bool) {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	switch n := v.(type) {
	case float64:
		return finite(n)
	case float32:
		return finite(float64(n))
	case int:
		return finite(float64(n))
	case int64:
		return finite(float64(n))
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return finite(f)
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false
		}
		return finite(f)
	}
	return 0, false
}

func toStringSlice(v any) ([]string, bool) {
	switch s := v.(type) {
	case []string:
		return s, true
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, str)
		}
		return out, true
	}
	return nil, false
}

// toAnyMap 将对象值归一为 map[string]any（兼容 collx.M 与 JSON 反序列化的 map[string]any）
func toAnyMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case collx.M:
		return map[string]any(m), true
	}
	return nil, false
}

// toAnySlice 将列表值归一为 []any（兼容 []string / []any）
func toAnySlice(v any) ([]any, bool) {
	switch s := v.(type) {
	case []any:
		return s, true
	case []string:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out, true
	}
	return nil, false
}
