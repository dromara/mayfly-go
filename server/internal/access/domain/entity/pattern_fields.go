package entity

import (
	"maps"
	"sort"
	"strconv"
	"strings"

	"mayfly-go/internal/access/imsg"
)

// PatternValueKey 默认（未声明 Codec 的单字段）种类的字段键。
//
// 绝大多数测试/未来种类只关心「一个模式串」：未声明 PatternSpec.Codec 时统一用 value 键，
// 不需要每加一个简单种类都实现一份 codec。
const PatternValueKey = "value"

// PatternFields 对象名模式的结构化持久化形态（t_resource_policy.pattern 的 JSON 内容）。
//
// 键与值集合由对象种类通过 PatternSpec.Fields 与 PatternCodec 声明：
//   - db.table / db.row: {"table":"t_order"}（允许通配值如 * / t_*）
//   - db.column:         {"table":"t_order","column":"phone"}
//   - mongo.collection:  {"database":"app","collection":"users"}
//   - machine.command:   {"regex":"^rm\\s+-rf"}
//
// 引擎与存储只搬运这份通用字段表（JSON）；每种种类再由自己的 PatternCodec 解码成
// 专属结构体（如 dbColumnPattern{Table, Column}）并编译成判定用的规范匹配串。
type PatternFields map[string]string

// Clone 深拷贝字段表（规则视图/记录行之间传递必须拷贝，避免同组多行共享底层 map）。
func (f PatternFields) Clone() PatternFields {
	if f == nil {
		return PatternFields{}
	}
	out := make(PatternFields, len(f))
	for key, value := range f {
		out[key] = value
	}
	return out
}

// Get 取某字段值（缺省/空表返回空串）。
func (f PatternFields) Get(key string) string {
	if f == nil {
		return ""
	}
	return f[key]
}

// Equal 字段表逐键相等比较（map 不能直接用 ==）。
func (f PatternFields) Equal(other PatternFields) bool {
	return maps.Equal(f, other)
}

// Key 与字段键顺序无关的稳定比较键：用于规则内多模式去重与保存时按「作用域 × 模式」求 diff。
//
// 按长度前缀拼接键值，值里即使出现任意分隔符也不会产生碰撞（不能直接用分隔符拼串）。
func (f PatternFields) Key() string {
	keys := make([]string, 0, len(f))
	for key := range f {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		value := f[key]
		builder.WriteString(strconv.Itoa(len(key)))
		builder.WriteByte(':')
		builder.WriteString(key)
		builder.WriteString(strconv.Itoa(len(value)))
		builder.WriteByte(':')
		builder.WriteString(value)
	}
	return builder.String()
}

// PatternValue 种类专属的结构化模式值（PatternCodec.Decode 的返回）。
//
// 用 any 承载是因为每种种类的结构体由各自模块定义（dbColumnPattern / mongoCollectionPattern …），
// 引擎不依赖任何具体结构体；codec 内部的类型断言保证同族编解码闭合。
type PatternValue any

// CompiledPattern 结构化模式编译出的引擎消费形态。
type CompiledPattern struct {
	// Display 可读文本（列表 / 诊断 / 错误提示展示）
	Display string
	// Normalized 判定用规范匹配串（已按种类口径归一化，匹配器直接对它比较）
	Normalized string
	// Qualifier 限定符（如 db.column 的表名）；无层级时为空
	Qualifier string
	// Tail 尾段名（如 db.column 的列名）
	Tail string
}

// PatternCodec 对象种类专属的对象名模式编解码与编译。
//
// 每种资源在自己的模块内定义结构体（dbTablePattern / dbColumnPattern /
// mongoCollectionPattern / machineCommandPattern）并实现本接口，注册到 ObjectKind.Pattern.Codec：
// 存储层与 API 只搬运 PatternFields（JSON），判定/试算在读取时解码成各自结构体再编译。
// 新增一种对象种类 = 新增一份结构体 + 实现本接口 + 注册，引擎与配置面零改动。
type PatternCodec interface {
	// Decode 持久化字段 → 种类专属结构体（字段名与必填校验在此完成，错误返回 *PolicyError）
	Decode(fields PatternFields) (PatternValue, error)
	// Encode 种类专属结构体 → 持久化字段
	Encode(value PatternValue) PatternFields
	// Compile 种类专属结构体 → 匹配规范串 / 展示文本 / 拆分（归一化在此完成）
	Compile(kind *ObjectKind, value PatternValue) CompiledPattern
	// Legacy 旧版裸字符串 → 持久化字段（数据迁移与兼容读取）
	Legacy(raw string) PatternFields
}

// DecodePatternFields 公共字段解码：拒绝未知字段（值不做白名单裁剪，交给各 codec 按语义处理，
// 如正则表达式保留首尾空白语义）。
//
// 未知字段必须拒存：字段名拼错（table 写成 tabel）时若静默忽略，规则会持有一条
// 永远不命中的模式——写的 deny 形同虚设等于放大授权面。
func DecodePatternFields(fields PatternFields, allowed ...string) (map[string]string, error) {
	if len(fields) == 0 {
		return nil, invalidPolicy("pattern", imsg.ErrPolicyPatternRequired)
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = struct{}{}
	}
	cleaned := make(map[string]string, len(fields))
	for key, value := range fields {
		if _, ok := allowedSet[key]; !ok {
			return nil, invalidPolicy("pattern", imsg.ErrPolicyPatternUnknownField, "field", key)
		}
		cleaned[key] = value
	}
	return cleaned, nil
}

// PatternFieldRequiredError 构造「结构化模式缺少必填字段」的校验错误。
func PatternFieldRequiredError(field string) error {
	return invalidPolicy("pattern", imsg.ErrPolicyPatternFieldRequired, "field", field)
}

// singlePatternValue 默认单字段种类的解码结果。
type singlePatternValue struct {
	Raw string
}

// valuePatternCodec 默认 codec：未声明 Fields/Codec 的种类按单字段 value 处理。
//
// 这样单测/未来只关心一个模式串的种类无需重复实现 codec，同时存量「单行文本」
// 种类声明仍保持原有语义（零值 PatternSpec 合法）。
type valuePatternCodec struct{}

func (valuePatternCodec) Decode(fields PatternFields) (PatternValue, error) {
	cleaned, err := DecodePatternFields(fields, PatternValueKey)
	if err != nil {
		return nil, err
	}
	raw := cleaned[PatternValueKey]
	if strings.TrimSpace(raw) == "" {
		return nil, PatternFieldRequiredError(PatternValueKey)
	}
	return singlePatternValue{Raw: raw}, nil
}

func (valuePatternCodec) Encode(value PatternValue) PatternFields {
	v, ok := value.(singlePatternValue)
	if !ok || v.Raw == "" {
		return PatternFields{}
	}
	return PatternFields{PatternValueKey: v.Raw}
}

func (valuePatternCodec) Compile(kind *ObjectKind, value PatternValue) CompiledPattern {
	v, _ := value.(singlePatternValue)
	normalized := kind.NormalizedName(v.Raw)
	qualifier, tail := kind.SplitQualifier(normalized)
	return CompiledPattern{Display: v.Raw, Normalized: normalized, Qualifier: qualifier, Tail: tail}
}

func (valuePatternCodec) Legacy(raw string) PatternFields {
	if raw == "" {
		return PatternFields{}
	}
	return PatternFields{PatternValueKey: raw}
}

// patternCodec 取种类声明的 codec，未声明时用默认单字段 codec。
func (k *ObjectKind) patternCodec() PatternCodec {
	if k != nil && k.Pattern.Codec != nil {
		return k.Pattern.Codec
	}
	return valuePatternCodec{}
}

// DecodePattern 把结构化字段解码为该种类的专属结构体。
func (k *ObjectKind) DecodePattern(fields PatternFields) (PatternValue, error) {
	return k.patternCodec().Decode(fields)
}

// CompilePattern 把结构化字段解码并编译为引擎消费形态（归一化在 codec 内完成）。
func (k *ObjectKind) CompilePattern(fields PatternFields) (CompiledPattern, error) {
	value, err := k.patternCodec().Decode(fields)
	if err != nil {
		return CompiledPattern{}, err
	}
	return k.patternCodec().Compile(k, value), nil
}

// EncodePattern 把种类专属结构体编码回持久化字段。
func (k *ObjectKind) EncodePattern(value PatternValue) PatternFields {
	return k.patternCodec().Encode(value)
}

// LegacyPatternFields 旧版裸字符串按该种类的 codec 转成结构化字段。
func (k *ObjectKind) LegacyPatternFields(raw string) PatternFields {
	return k.patternCodec().Legacy(raw)
}

// DisplayPattern 结构化模式的展示文本（解码失败时按种类声明字段回退拼接）。
func (k *ObjectKind) DisplayPattern(fields PatternFields) string {
	if k == nil {
		return PatternFieldsText(fields)
	}
	compiled, err := k.CompilePattern(fields)
	if err != nil {
		return k.displayPatternFallback(fields)
	}
	return compiled.Display
}

// displayPatternFallback 解码/编译失败时的展示兜底：优先按种类声明的字段顺序与分隔符拼接，
// 未声明字段时退回与种类无关的字典序拼接。
func (k *ObjectKind) displayPatternFallback(fields PatternFields) string {
	if len(fields) == 0 {
		return ""
	}
	if k == nil || len(k.Pattern.Fields) == 0 {
		return PatternFieldsText(fields)
	}
	seen := make(map[string]struct{}, len(k.Pattern.Fields))
	values := make([]string, 0, len(k.Pattern.Fields))
	for _, field := range k.Pattern.Fields {
		seen[field.Key] = struct{}{}
		if value := strings.TrimSpace(fields[field.Key]); value != "" {
			values = append(values, value)
		}
	}
	extraKeys := make([]string, 0, len(fields))
	for key := range fields {
		if _, ok := seen[key]; !ok {
			extraKeys = append(extraKeys, key)
		}
	}
	sort.Strings(extraKeys)
	for _, key := range extraKeys {
		if value := strings.TrimSpace(fields[key]); value != "" {
			values = append(values, value)
		}
	}
	return strings.Join(values, k.Pattern.SeparatorOrDefault(k.QualifierSep))
}

// EffectivePattern 按生效匹配器选取判定串。
//
// 非正则匹配器使用 codec 编译出的归一化串（与对象名同口径）；正则表达式必须保留用户原文：
// 标识符归一化会改写转义（例如 \D 变成 \d）、大小写与点号分段，改变正则语义。
// 保存校验、试算与判定都必须经这里选串，避免「界面验的是一份、运行时匹配的是另一份」。
func EffectivePattern(matcher string, compiled CompiledPattern) string {
	if matcher == MatchRegex {
		return compiled.Display
	}
	return compiled.Normalized
}

// DisplayPattern 按种类注册键生成结构化模式的展示文本（未注册种类走通用拼接兜底）。
func DisplayPattern(kindKey string, fields PatternFields) string {
	if kind, ok := GetKind(kindKey); ok {
		return kind.DisplayPattern(fields)
	}
	return PatternFieldsText(fields)
}

// LegacyPatternFields 按种类注册键把旧版裸字符串转成结构化字段（未注册种类按默认 value 字段）。
func LegacyPatternFields(kindKey, raw string) PatternFields {
	if kind, ok := GetKind(kindKey); ok {
		return kind.LegacyPatternFields(raw)
	}
	return valuePatternCodec{}.Legacy(raw)
}

// PatternFieldsText 与种类无关的字段值拼接（未注册种类/拿不到字段声明时的展示兜底）。
//
// 已注册种类一律走各自 codec 的 Display 或按 PatternSpec 字段声明的兜底拼接；
// 这里不内嵌任何具体资源字段名，只按字段键字典序拼接非空值，保证内核不感知具体资源格式。
func PatternFieldsText(fields PatternFields) string {
	if len(fields) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := strings.TrimSpace(fields[key]); value != "" {
			values = append(values, value)
		}
	}
	return strings.Join(values, ".")
}
