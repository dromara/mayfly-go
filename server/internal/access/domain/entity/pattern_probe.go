package entity

import "fmt"

// PatternProbeResult 一次模式试算的返回（配置面专用）。
type PatternProbeResult struct {
	// Matcher 本次试算实际使用的匹配器（种类默认或请求显式声明）
	Matcher string
	// Names 参与试算的对象名（原样回显，供前端按列对齐）
	Names []string
	// Patterns 每条模式的命中情况，顺序与请求一致
	Patterns []PatternProbe
}

// PatternProbe 单条模式对 Names 的试算结果。
type PatternProbe struct {
	// Pattern 可读展示串（由结构化字段按种类编译而来，供前端对应回用户填的那一项）
	Pattern string
	// Fields 请求里的结构化字段原样回显（前端按稳定序列化值对齐，防顺序漂移）
	Fields PatternFields
	// Error 模式或匹配器本身不可用（字段缺失、正则无法编译、匹配器未注册）。
	// 逐条返回而不是整体报错：一批模式里一条写错时，其余模式的命中数仍然有效，
	// 界面要把红标落在写错的那一条上，而不是把整个预览面板清空。
	Error string
	// Hits 与 Names 等长的命中位
	Hits []bool
	// Count 命中数量
	Count int
}

// ProbePatterns 用判定链的同一套语义试算「这些结构化模式会命中哪些对象名」。
//
// 必须与 Policy.MatchReason 的名字级判定同构（同一个种类 codec 编译 + 同一个匹配器表）：
// 配置面一旦用自己的第二份实现算命中，就会出现「界面说会拦、实际不拦」。exact/prefix/glob
// 前端还算得对，regex 是 RE2，与 JS 正则的差异（字符类、后向引用、锚定语义）会给出
// 假承诺，因此匹配语义只能留在这里，由配置面调用而非复刻。
func ProbePatterns(kind *ObjectKind, matcher string, patterns []PatternFields, names []string) *PatternProbeResult {
	effective := kind.MatcherOrDefault()
	if matcher != "" {
		effective = matcher
	}
	res := &PatternProbeResult{Matcher: effective, Names: make([]string, 0, len(names)), Patterns: make([]PatternProbe, 0, len(patterns))}
	// 对象名原样回显供调用方按下标对齐（即便匹配器不可用，返回结构也与请求等长）。
	normalizedNames := make([]string, 0, len(names))
	for _, name := range names {
		res.Names = append(res.Names, name)
		normalizedNames = append(normalizedNames, kind.NormalizedName(name))
	}
	if !MatcherRegistered(effective) {
		// 每条请求模式逐条回错：返回列表必须与请求顺序一致，界面才能把错误定位到对应项。
		matcherErr := fmt.Sprintf("matcher %q is not registered", effective)
		for _, fields := range patterns {
			res.Patterns = append(res.Patterns, PatternProbe{
				Pattern: kind.displayPatternFallback(fields),
				Fields:  fields.Clone(),
				Error:   matcherErr,
				Hits:    make([]bool, len(names)),
			})
		}
		return res
	}
	for _, fields := range patterns {
		probe := PatternProbe{Pattern: kind.displayPatternFallback(fields), Fields: fields.Clone(), Hits: make([]bool, len(normalizedNames))}
		compiled, err := kind.CompilePattern(fields)
		if err != nil {
			probe.Error = err.Error()
			res.Patterns = append(res.Patterns, probe)
			continue
		}
		probe.Pattern = compiled.Display
		// 必须与判定链取同一份判定串（正则取原文、其余取归一化串）
		matchPattern := EffectivePattern(effective, compiled)
		// 正则当场编译校验：编不动逐条报错，界面把红标落在写错的那一项
		if effective == MatchRegex {
			if err := ValidateRegexPattern(matchPattern); err != nil {
				probe.Error = err.Error()
				res.Patterns = append(res.Patterns, probe)
				continue
			}
		}
		policy := Policy{Matcher: effective, Pattern: matchPattern}
		count := 0
		for i, name := range normalizedNames {
			// 名字级判定复用 Policy.PatternMatches：与单对象裁决同一套语义（含限定名尾段匹配）
			hit := policy.PatternMatches(kind, name)
			probe.Hits[i] = hit
			if hit {
				count++
			}
		}
		probe.Count = count
		res.Patterns = append(res.Patterns, probe)
	}
	return res
}
