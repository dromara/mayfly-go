package entity

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// marshalJSONColumn JSON 列 Value 公共实现：isZero 为真时返回 empty 文本。
func marshalJSONColumn(v any, isZero bool, empty, typeName string) (driver.Value, error) {
	if isZero {
		return empty, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", typeName, err)
	}
	return string(b), nil
}

// scanJSONColumn JSON 列 Scan 公共实现：nil/空值清零，string 与 []byte 反序列化，其余类型返回错误。
func scanJSONColumn(val any, dst any, typeName string, clear func()) error {
	if val == nil {
		clear()
		return nil
	}
	var b []byte
	switch v := val.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return fmt.Errorf("unsupported %s scan type: %T", typeName, val)
	}
	if len(b) == 0 {
		clear()
		return nil
	}
	return json.Unmarshal(b, dst)
}
