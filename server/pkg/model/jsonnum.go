package model

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// 大整数 JSON 契约：
//
// 前端统一用 json-bigint（storeAsString）解析响应，int64/uint64 一旦超过 2^53 就会被存成字符串；
// 如果后端 DTO 只接受 JSON 数字，前端把同一字段原样回传时就会反序列化失败（500）。
// 因此凡是与前端往返的 64 位整数，DTO 一律用 Int64 / Uint64：
//   - 反序列化同时接受数字与字符串（含 null / 空串 → 0）；
//   - 序列化固定输出字符串，避免任何一端丢精度。
//
// 实体（gorm 映射）不使用这两个类型，避免影响数据库读写与既有查询。

// Int64 兼容 JSON 数字与字符串的 int64。
type Int64 int64

// UnmarshalJSON 接受数字、字符串、null。
func (i *Int64) UnmarshalJSON(b []byte) error {
	raw, err := jsonIntRaw(b)
	if err != nil {
		return err
	}
	if raw == "" {
		*i = 0
		return nil
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
		*i = Int64(v)
		return nil
	}
	// 容忍前端把整数写成 1.0 / 1e3 这类形态。用有理数精确解析而不是 ParseFloat：
	// 后者会把超过 2^53 的值静默舍入（如 9007199254740993.0 变成 ...992），也会放过 NaN/Inf
	if v, ok := parseInt64Loose(raw); ok {
		*i = Int64(v)
		return nil
	}
	return fmt.Errorf("invalid int64 value %q", raw)
}

// MarshalJSON 固定输出为字符串。
func (i Int64) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strconv.FormatInt(int64(i), 10) + `"`), nil
}

// Int64 转为内置 int64。
func (i Int64) Int64() int64 { return int64(i) }

// Uint64 兼容 JSON 数字与字符串的 uint64。
type Uint64 uint64

// UnmarshalJSON 接受数字、字符串、null；负数直接报错。
func (u *Uint64) UnmarshalJSON(b []byte) error {
	raw, err := jsonIntRaw(b)
	if err != nil {
		return err
	}
	if raw == "" {
		*u = 0
		return nil
	}
	if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
		*u = Uint64(v)
		return nil
	}
	if v, ok := parseUint64Loose(raw); ok {
		*u = Uint64(v)
		return nil
	}
	return fmt.Errorf("invalid uint64 value %q", raw)
}

// MarshalJSON 固定输出为字符串。
func (u Uint64) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strconv.FormatUint(uint64(u), 10) + `"`), nil
}

// Uint64 转为内置 uint64。
func (u Uint64) Uint64() uint64 { return uint64(u) }

// parseBigIntLoose 精确解析整数文本（允许 1.0 / 1e3 形态）为任意精度整数，不做浮点舍入。
func parseBigIntLoose(raw string) (*big.Int, bool) {
	r, ok := new(big.Rat).SetString(raw)
	if !ok || !r.IsInt() {
		return nil, false
	}
	return r.Num(), true
}

// parseInt64Loose 精确解析整数文本（允许 1.0 / 1e3 形态）：只接受数学意义上的整数，
// 拒绝小数、NaN/Inf 与超出 int64 范围的值，不做浮点舍入。
func parseInt64Loose(raw string) (int64, bool) {
	n, ok := parseBigIntLoose(raw)
	if !ok || !n.IsInt64() {
		return 0, false
	}
	return n.Int64(), true
}

// parseUint64Loose 精确解析非负整数文本（允许 1.0 / 1e3 形态），拒绝负数/小数/越界。
func parseUint64Loose(raw string) (uint64, bool) {
	n, ok := parseBigIntLoose(raw)
	if !ok || n.Sign() < 0 || !n.IsUint64() {
		return 0, false
	}
	return n.Uint64(), true
}

// jsonIntRaw 把 JSON 数字/字符串/null 归一化为可解析的十进制文本；null 与空串返回空串。
func jsonIntRaw(b []byte) (string, error) {
	raw := strings.TrimSpace(string(b))
	if raw == "" || raw == "null" || raw == `""` {
		return "", nil
	}
	if strings.HasPrefix(raw, `"`) {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return "", fmt.Errorf("invalid integer value %q: %w", raw, err)
		}
		return strings.TrimSpace(s), nil
	}
	return raw, nil
}
