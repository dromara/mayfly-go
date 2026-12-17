package application

// machine.command 的结构化模式结构体与 codec。
//
// 命令种类没有可枚举候选：模式是一个正则表达式，结构体只含 regex 字段。
// 正则原文保留首尾空白（正则可精确匹配空格），只拒绝纯空白。

import (
	"strings"

	accessentity "mayfly-go/internal/access/domain/entity"
)

type machineCommandPattern struct {
	Regex string
}

type machineCommandPatternCodec struct{}

func (machineCommandPatternCodec) Decode(fields accessentity.PatternFields) (accessentity.PatternValue, error) {
	cleaned, err := accessentity.DecodePatternFields(fields, "regex")
	if err != nil {
		return nil, err
	}
	regex := cleaned["regex"]
	if strings.TrimSpace(regex) == "" {
		return nil, accessentity.PatternFieldRequiredError("regex")
	}
	return machineCommandPattern{Regex: regex}, nil
}

func (machineCommandPatternCodec) Encode(value accessentity.PatternValue) accessentity.PatternFields {
	pattern, ok := value.(machineCommandPattern)
	if !ok || pattern.Regex == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"regex": pattern.Regex}
}

func (machineCommandPatternCodec) Compile(_ *accessentity.ObjectKind, value accessentity.PatternValue) accessentity.CompiledPattern {
	pattern, _ := value.(machineCommandPattern)
	return accessentity.CompiledPattern{Display: pattern.Regex, Normalized: pattern.Regex, Tail: pattern.Regex}
}

func (machineCommandPatternCodec) Legacy(raw string) accessentity.PatternFields {
	if raw == "" {
		return accessentity.PatternFields{}
	}
	return accessentity.PatternFields{"regex": raw}
}
