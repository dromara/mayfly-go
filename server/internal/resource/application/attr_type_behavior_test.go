package application

import (
	"math"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
	"strings"
	"testing"
)

// 数据类型行为的单一真源：纯数据（控件类型 / 标量字符串 / 可检索长度 / 多值 / 索引策略）
// 在 entity.AttrDataTypeCaps 声明，值校验与默认值解析在 attr_type_behavior.go 的注册表登记。
// 本用例锁住「声明表 → 行为」的映射，防止有人再把分支写回 schema/validate/index。

func TestAttrControlTypeDerivesFromCaps(t *testing.T) {
	want := map[entity.AttrDataType]string{
		entity.AttrTypeString:    "input",
		entity.AttrTypeText:      "textarea",
		entity.AttrTypeInt:       "number",
		entity.AttrTypeDecimal:   "number",
		entity.AttrTypeBool:      "switch",
		entity.AttrTypeEnum:      "select",
		entity.AttrTypeMultiEnum: "select",
		entity.AttrTypeDate:      "date",
		entity.AttrTypeDatetime:  "datetime",
		entity.AttrTypeIP:        "input",
		entity.AttrTypeURL:       "input",
		entity.AttrTypeTags:      "tags",
		entity.AttrTypeSecret:    "password",
		entity.AttrTypeObject:    "object",
		entity.AttrTypeArray:     "array",
	}
	for dt, control := range want {
		if got := attrControlType(AttrDef{Key: "k", DataType: dt}); got != control {
			t.Errorf("attrControlType(%s) = %q, want %q", dt, got, control)
		}
	}
	// 属性显式声明的控件优先于数据类型默认控件
	if got := attrControlType(AttrDef{Key: "k", DataType: entity.AttrTypeString, Control: "kubeconfig"}); got != "kubeconfig" {
		t.Errorf("显式 Control 应优先，实际 %q", got)
	}
	// 未声明的数据类型回落 input
	if got := attrControlType(AttrDef{Key: "k", DataType: entity.AttrDataType("unknown")}); got != "input" {
		t.Errorf("未知类型应回落 input，实际 %q", got)
	}
}

func TestAttrTypeFlagsDeriveFromCaps(t *testing.T) {
	scalar := map[entity.AttrDataType]bool{
		entity.AttrTypeString: true, entity.AttrTypeText: true, entity.AttrTypeEnum: true,
		entity.AttrTypeIP: true, entity.AttrTypeURL: true,
	}
	for _, c := range entity.AttrDataTypeCapsList() {
		if got := isScalarStringType(c.Value); got != scalar[c.Value] {
			t.Errorf("isScalarStringType(%s) = %v, want %v", c.Value, got, scalar[c.Value])
		}
	}

	// 可检索长度上限：仅对声明 SearchableLen 的类型生效
	for _, c := range entity.AttrDataTypeCapsList() {
		attr := AttrDef{Key: "k", DataType: c.Value, Searchable: true, MaxLen: 0}
		got := effectiveMaxLen(attr)
		want := 0
		if c.SearchableLen {
			want = maxSearchableLen
		}
		if got != want {
			t.Errorf("effectiveMaxLen(%s, searchable) = %d, want %d", c.Value, got, want)
		}
	}
	// 声明的 MaxLen 更小时以声明为准
	if got := effectiveMaxLen(AttrDef{Key: "k", DataType: entity.AttrTypeString, Searchable: true, MaxLen: 10}); got != 10 {
		t.Errorf("更小的声明 MaxLen 应生效，实际 %d", got)
	}
}

func TestAttrValidatorsCoverAllDeclaredTypes(t *testing.T) {
	for _, c := range entity.AttrDataTypeCapsList() {
		if _, ok := attrValidators[c.Value]; !ok {
			t.Errorf("数据类型 %s 声明了能力但没有登记值校验", c.Value)
		}
	}
	// 未登记的数据类型必须显式报错，而不是静默放行
	err := validateValue(AttrDef{Key: "k", DataType: entity.AttrDataType("unknown")}, "v", "")
	if err == nil {
		t.Fatal("未登记的数据类型必须返回校验错误")
	}
}

func TestParseDefaultValueByType(t *testing.T) {
	if got := parseDefaultValue(entity.AttrTypeInt, " 42 "); got != int64(42) {
		t.Errorf("int 默认值 = %#v, want int64(42)", got)
	}
	if got := parseDefaultValue(entity.AttrTypeDecimal, "1.5"); got != 1.5 {
		t.Errorf("decimal 默认值 = %#v, want 1.5", got)
	}
	if got := parseDefaultValue(entity.AttrTypeBool, "true"); got != true {
		t.Errorf("bool 默认值 = %#v, want true", got)
	}
	// 解析失败原样返回（由保存校验兜底），不吞掉
	if got := parseDefaultValue(entity.AttrTypeInt, "abc"); got != "abc" {
		t.Errorf("非法 int 默认值应原样返回，实际 %#v", got)
	}
	if got := parseDefaultValue(entity.AttrTypeString, " x "); got != " x " {
		t.Errorf("字符串默认值应原样返回，实际 %#v", got)
	}
}

// 索引归一契约：
//  1. 运行时归一必须与迁移共用的冻结算法（resmodel）逐字一致——否则迁移回填的索引值与
//     运行时重算值对不上，唯一索引冲突或按属性筛选漏判会在升级后才暴露；
//  2. 归一结果必须幂等——UniqHash 会对已归一的值再归一一次。
func TestNormalizeIndexValueMatchesFrozenAlgorithmAndIsIdempotent(t *testing.T) {
	samples := []string{"", " 42 ", "42", "1.5", "-3", "abc", "true", "FALSE", "0", "1"}
	for _, c := range entity.AttrDataTypeCapsList() {
		for _, v := range samples {
			got := normalizeIndexValue(c, v)
			if want := resmodel.NormalizeIndexValueByType(string(c.Value), v); got != want {
				t.Errorf("%s: normalizeIndexValue(%q) = %q, 冻结算法 = %q", c.Value, v, got, want)
			}
			if again := normalizeIndexValue(c, got); again != got {
				t.Errorf("%s: 归一结果不幂等：%q → %q", c.Value, got, again)
			}
		}
	}
}

// 自定义索引归一策略：新增可检索的数值/布尔类型只需在 caps 声明 kind 并登记算法，
// 不必修改与迁移共用的冻结包。
func TestCustomIndexKindNormalizer(t *testing.T) {
	const kind = "test_money"
	RegisterIndexKindNormalizer(kind, func(v string) string { return strings.TrimSpace(v) + "!" })
	defer delete(attrIndexNormalizers, kind)

	caps := entity.AttrDataTypeCaps{Value: "money", IndexKind: kind}
	if got := normalizeIndexValue(caps, " 1 "); got != "1!" {
		t.Fatalf("自定义 kind 应走注册算法，实际 %q", got)
	}
	// 自定义算法的输出必须经得起唯一值哈希的二次归一（resmodel 对未知类型仅去空白）
	if again := resmodel.NormalizeIndexValueByType("money", normalizeIndexValue(caps, " 1 ")); again != "1!" {
		t.Fatalf("自定义归一结果必须对二次归一稳定，实际 %q", again)
	}
	// 未登记的 kind 回落「仅去空白」（启动自检会拦下漏登记的声明）
	unknown := entity.AttrDataTypeCaps{Value: "x", IndexKind: "never_registered"}
	if got := normalizeIndexValue(unknown, " 1 "); got != "1" {
		t.Fatalf("未登记 kind 应回落去空白，实际 %q", got)
	}
	// 内置声明必须全部通过启动自检
	if err := validateIndexKinds(); err != nil {
		t.Fatalf("内置 caps 声明必须通过索引策略自检: %v", err)
	}
}

// 数值校验边界：NaN / ±Inf（含字符串形态）与超 int64 范围必须拒绝；int 边界与大整数字符串必须精确判定
func TestNumericValidationRejectsNonFiniteAndOverflow(t *testing.T) {
	intAttr := AttrDef{Key: "n", DataType: entity.AttrTypeInt}
	for _, bad := range []any{
		math.NaN(), math.Inf(1), math.Inf(-1), "NaN", "Infinity", "-Infinity",
		1.5, "1.5", "1.5e0", float64(1 << 63), "9223372036854775808", "-9223372036854775809",
	} {
		if err := validateValue(intAttr, bad, ""); err == nil {
			t.Errorf("int value %#v must be rejected", bad)
		}
	}
	for _, ok := range []any{
		42, int64(42), float64(42), float32(42), "42", "1e3", "42.0",
		float64(math.MinInt64), "-9223372036854775808", "9223372036854775807", "9007199254740993",
	} {
		if err := validateValue(intAttr, ok, ""); err != nil {
			t.Errorf("int value %#v should pass: %v", ok, err)
		}
	}
	decAttr := AttrDef{Key: "d", DataType: entity.AttrTypeDecimal}
	for _, bad := range []any{math.NaN(), math.Inf(-1), "NaN", "Infinity", "-inf"} {
		if err := validateValue(decAttr, bad, ""); err == nil {
			t.Errorf("decimal value %#v must be rejected", bad)
		}
	}
	if err := validateValue(decAttr, "1.5", ""); err != nil {
		t.Errorf("decimal 1.5 should pass: %v", err)
	}
}
