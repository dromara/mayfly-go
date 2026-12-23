package entity

import resentity "mayfly-go/internal/resource/domain/entity"

// EsSpec es 类型的内置扩展属性（extra 顶层键）
type EsSpec struct {
	Network string `json:"network"`
	Version string `json:"version"`
}

// EsInstance es 资源领域投影：稳定语义快照 + 类型化配置。
// Protocol 在快照中以 Variant 表达（http / https），隧道机器以 code 表达。
type EsInstance struct {
	resentity.ResourceSnapshot
	Spec EsSpec
}

// NewEsInstance 由稳定快照构造领域投影
func NewEsInstance(snap *resentity.ResourceSnapshot) (*EsInstance, error) {
	if snap == nil {
		return nil, nil
	}
	spec, err := resentity.DecodeSpec[EsSpec](snap)
	if err != nil {
		return nil, err
	}
	return &EsInstance{ResourceSnapshot: *snap, Spec: spec}, nil
}

// Protocol 返回协议（默认 http）
func (e *EsInstance) Protocol() string {
	if e.Variant == "" {
		return "http"
	}
	return e.Variant
}
