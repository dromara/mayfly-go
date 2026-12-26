package validatorx

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sync"
	"unicode/utf8"
)

// 通用取值规则校验：字符串（长度/正则）、数值（区间）、动态枚举（候选项集合）。
//
// 与 pkg/enumx（编译期类型枚举）互补：这里面向运行期声明的规则与值域，供任意模块复用。
// 校验失败只返回哨兵错误（errors.Is 可判），不绑定业务 i18n 文案，业务层按违规种类映射
// 自身消息号与参数。规则声明（StringRule / NumberRule / Rules）均支持 JSON 反序列化，
// 可直接嵌入业务配置定义。

var (
	// ErrRuleInvalid 规则定义本身非法，细分原因见以下三个哨兵
	ErrRuleInvalid = errors.New("invalid validation rule")
	// ErrRuleLengthRange 字符串规则长度区间非法（负数或 minLength > maxLength）
	ErrRuleLengthRange = fmt.Errorf("%w: invalid length range", ErrRuleInvalid)
	// ErrRulePatternInvalid 字符串规则正则无法编译
	ErrRulePatternInvalid = fmt.Errorf("%w: invalid pattern", ErrRuleInvalid)
	// ErrRuleRange 数值规则区间非法（含 NaN 或 min > max）
	ErrRuleRange = fmt.Errorf("%w: invalid numeric range", ErrRuleInvalid)

	// ErrValueTooShort 字符串长度小于 MinLength
	ErrValueTooShort = errors.New("value too short")
	// ErrValueTooLong 字符串长度大于 MaxLength
	ErrValueTooLong = errors.New("value too long")
	// ErrPatternMismatch 字符串不匹配 Pattern
	ErrPatternMismatch = errors.New("value pattern mismatch")
	// ErrValueBelowMin 数值小于 Min
	ErrValueBelowMin = errors.New("value below min")
	// ErrValueAboveMax 数值大于 Max
	ErrValueAboveMax = errors.New("value above max")
	// ErrValueNotFinite 数值非有限值（NaN / ±Inf）
	ErrValueNotFinite = errors.New("value is not finite")
	// ErrValueNotInEnum 值不在枚举候选项内
	ErrValueNotInEnum = errors.New("value not in enum")
)

// compiledPatterns 正则编译缓存：规则 Pattern 来自配置且会用于每次取值校验，
// 缓存后同一模式只编译一次（非法模式不缓存，每次返回编译错误）。
var compiledPatterns sync.Map // map[string]*regexp.Regexp

func compilePattern(pattern string) (*regexp.Regexp, error) {
	if cached, ok := compiledPatterns.Load(pattern); ok {
		return cached.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	compiledPatterns.Store(pattern, re)
	return re, nil
}

// StringRule 字符串长度与正则规则（长度按 rune 计数，<=0 表示不限制），JSON 兼容。
type StringRule struct {
	MinLength int    `json:"minLength,omitempty"`
	MaxLength int    `json:"maxLength,omitempty"`
	Pattern   string `json:"pattern,omitempty"`
}

// ValidateDefinition 校验规则定义：正则必须可编译，长度非负且 minLength <= maxLength。
func (r StringRule) ValidateDefinition() error {
	if r.Pattern != "" {
		if _, err := compilePattern(r.Pattern); err != nil {
			return fmt.Errorf("%w: %v", ErrRulePatternInvalid, err)
		}
	}
	if r.MinLength < 0 || r.MaxLength < 0 {
		return fmt.Errorf("%w: negative length [%d, %d]", ErrRuleLengthRange, r.MinLength, r.MaxLength)
	}
	if r.MaxLength > 0 && r.MinLength > r.MaxLength {
		return fmt.Errorf("%w: minLength %d > maxLength %d", ErrRuleLengthRange, r.MinLength, r.MaxLength)
	}
	return nil
}

// Validate 校验字符串值：长度按 rune 计数；违规返回 ErrValueTooShort / ErrValueTooLong /
// ErrRulePatternInvalid / ErrPatternMismatch。
func (r StringRule) Validate(value string) error {
	if r.MinLength > 0 || r.MaxLength > 0 {
		n := utf8.RuneCountInString(value)
		if r.MinLength > 0 && n < r.MinLength {
			return ErrValueTooShort
		}
		if r.MaxLength > 0 && n > r.MaxLength {
			return ErrValueTooLong
		}
	}
	if r.Pattern != "" {
		re, err := compilePattern(r.Pattern)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrRulePatternInvalid, err)
		}
		if !re.MatchString(value) {
			return ErrPatternMismatch
		}
	}
	return nil
}

// NumberRule 数值区间规则（nil 表示该侧不限制），JSON 兼容。
type NumberRule struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

// ValidateDefinition 校验规则定义：边界不得为 NaN 且 Min <= Max。
func (r NumberRule) ValidateDefinition() error {
	if (r.Min != nil && math.IsNaN(*r.Min)) || (r.Max != nil && math.IsNaN(*r.Max)) {
		return fmt.Errorf("%w: NaN boundary", ErrRuleRange)
	}
	if r.Min != nil && r.Max != nil && *r.Min > *r.Max {
		return fmt.Errorf("%w: min %v > max %v", ErrRuleRange, *r.Min, *r.Max)
	}
	return nil
}

// Validate 校验数值：非有限值返回 ErrValueNotFinite，低于 Min 返回 ErrValueBelowMin，
// 高于 Max 返回 ErrValueAboveMax。
func (r NumberRule) Validate(value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return ErrValueNotFinite
	}
	if r.Min != nil && value < *r.Min {
		return ErrValueBelowMin
	}
	if r.Max != nil && value > *r.Max {
		return ErrValueAboveMax
	}
	return nil
}

// EnumRule 动态枚举规则：候选项在运行期给定（如属性 options、字典项），
// 与 enumx 的编译期类型枚举互补。候选项与取值统一按 fmt.Sprint 归一比较。
// Add 可与 enumx.Enum.Add 一样链式组合；构造完成后的实例按只读约定使用。
type EnumRule struct {
	values map[string]struct{}
}

// NewEnumRule 创建动态枚举规则
func NewEnumRule(values ...any) *EnumRule {
	return (&EnumRule{values: make(map[string]struct{}, len(values))}).Add(values...)
}

// Add 追加候选项
func (r *EnumRule) Add(values ...any) *EnumRule {
	for _, v := range values {
		r.values[fmt.Sprint(v)] = struct{}{}
	}
	return r
}

// Contains 判断值是否在候选项内
func (r *EnumRule) Contains(value any) bool {
	if r == nil {
		return false
	}
	_, ok := r.values[fmt.Sprint(value)]
	return ok
}

// Validate 值不在候选项内返回 ErrValueNotInEnum
func (r *EnumRule) Validate(value any) error {
	if !r.Contains(value) {
		return ErrValueNotInEnum
	}
	return nil
}

// Rules 通用取值规则声明（JSON 兼容的扁平结构，可直接嵌入业务配置定义并复用校验）。
type Rules struct {
	Pattern   string   `json:"pattern,omitempty"`
	MinLength int      `json:"minLength,omitempty"`
	MaxLength int      `json:"maxLength,omitempty"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
}

// String 取字符串规则视图
func (r Rules) String() StringRule {
	return StringRule{MinLength: r.MinLength, MaxLength: r.MaxLength, Pattern: r.Pattern}
}

// Number 取数值规则视图
func (r Rules) Number() NumberRule {
	return NumberRule{Min: r.Min, Max: r.Max}
}

// HasStringRules 是否声明了任一字符串规则（pattern 或长度约束）
func (r Rules) HasStringRules() bool {
	return r.Pattern != "" || r.MinLength != 0 || r.MaxLength != 0
}

// HasNumericRules 是否声明了任一数值区间规则
func (r Rules) HasNumericRules() bool {
	return r.Min != nil || r.Max != nil
}

// ValidateDefinition 校验规则定义：先字符串规则（正则可编译、长度区间），再数值区间。
func (r Rules) ValidateDefinition() error {
	if err := r.String().ValidateDefinition(); err != nil {
		return err
	}
	return r.Number().ValidateDefinition()
}
