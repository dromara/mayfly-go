package jsonx

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Uint64 宽容解码的 uint64：接受 JSON 数字，也接受字符串数字。
//
// 前端统一用 json-bigint 的 storeAsString 解析响应：超过 2^53 的 uint64（雪花 id）
// 到前端后是字符串，请求体里会原样带引号回传。绑定若只收数字，任何「编辑带大 id
// 主体的记录」都会在绑定阶段直接 500，且报错文本是泛化的 server error，无法定位。
//
// 不允许经 float64/int64 中转：大 id 精度丢失后指向的是另一条记录，
// 把一次可见的失败变成一次不可见的越权。
type Uint64 uint64

func (u *Uint64) UnmarshalJSON(data []byte) error {
	v, err := ParseUint64(data)
	if err != nil {
		return err
	}
	*u = Uint64(v)
	return nil
}

// MarshalJSON 以数字输出：这是与普通 uint64 相同的线上形态，仅解码侧放宽。
func (u Uint64) MarshalJSON() ([]byte, error) {
	return []byte(strconv.FormatUint(uint64(u), 10)), nil
}

// Uint64List 宽容解码的 uint64 数组：元素可以是数字或字符串数字，null 视为空集。
//
// 空数组与 null 语义相同（如「主体为空 = 全员」这类约定由业务校验判，
// 解码层只负责把两种线上形态都还原成同一个切片）。
type Uint64List []uint64

func (l *Uint64List) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" {
		*l = nil
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("uint64 list must be an array: %w", err)
	}
	res := make(Uint64List, 0, len(items))
	for i, item := range items {
		v, err := ParseUint64(item)
		if err != nil {
			return fmt.Errorf("uint64 list item %d: %w", i, err)
		}
		res = append(res, v)
	}
	*l = res
	return nil
}

// ParseUint64 解析单个 JSON 值：数字或字符串数字，null/空串按 0 处理（缺省语义）。
func ParseUint64(data []byte) (uint64, error) {
	text := strings.TrimSpace(string(data))
	text = strings.Trim(text, `"`)
	if text == "" || text == "null" {
		return 0, nil
	}
	v, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid uint64 value %q: %w", text, err)
	}
	return v, nil
}
