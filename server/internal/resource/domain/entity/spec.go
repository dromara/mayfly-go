package entity

import "encoding/json"

// DecodeSpec 把资源快照 extra 的顶层内置键解码到类型化 spec。
//
// 只解顶层键：extra.custom 与未在 spec 中声明的键被忽略，不会因为 spec 结构演进丢失；
// 缺键时得到零值。业务模块读取类型化配置统一走本函数（快照 Extra 已剔除 custom）。
func DecodeSpec[T any](r *ResourceSnapshot) (T, error) {
	var spec T
	if r == nil || len(r.Extra) == 0 {
		return spec, nil
	}
	b, err := json.Marshal(r.Extra)
	if err != nil {
		return spec, err
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		return spec, err
	}
	return spec, nil
}
