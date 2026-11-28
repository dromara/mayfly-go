package sync

import (
	"encoding/json"
	"fmt"
	"math/big"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/logx"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TransformType 字段转换类型
type TransformType string

const (
	// TransformTypeColumn 直接映射源字段值
	TransformTypeColumn TransformType = "column"
	// TransformTypeConstant 常量值
	TransformTypeConstant TransformType = "constant"
	// TransformTypeExpr 表达式（内置函数）
	TransformTypeExpr TransformType = "expr"
)

// TransformRule 单个字段的转换规则
type TransformRule struct {
	// TargetColumn 目标列名
	TargetColumn string `json:"targetColumn"`
	// Type 转换类型：column / constant / expr
	Type TransformType `json:"type"`
	// Config 转换配置
	Config TransformConfig `json:"config"`
}

// TransformConfig 转换配置
type TransformConfig struct {
	// SourceColumn 源列名（type=column 时使用）
	SourceColumn string `json:"sourceColumn,omitempty"`
	// Value 常量值（type=constant 时使用）
	Value string `json:"value,omitempty"`
	// Expression 表达式（type=expr 时使用）
	// 支持的函数：UPPER(col), LOWER(col), TRIM(col), CONCAT(a,b), COALESCE(a,b),
	//              SUBSTRING(col,start,len), REPLACE(col,old,new), NOW(), CAST(col,type)
	Expression string `json:"expression,omitempty"`
}

// TransformEngine 数据转换引擎：将源行数据按转换规则映射为目标行数据。
// 遵循开闭原则：新增转换函数只需在 builtinFuncs 注册，无需修改引擎核心逻辑。
type TransformEngine struct {
	// rules 按目标列名索引的转换规则
	rules map[string]*TransformRule
	// funcs 内置函数注册表（函数名 -> 实现）
	funcs map[string]TransformFunc
	// err 本轮首个转换错误（fail-closed：调用方据此中止任务，而不是把 NULL 写进目标列）
	err error
}

// TransformFunc 内置转换函数签名：参数为已求值的字符串参数列表
type TransformFunc func(args []string) (string, error)

// NewTransformEngine 创建转换引擎。
// transformRulesJSON 为 JSON 数组格式的转换规则；为空时返回 nil 引擎（表示无需转换）。
func NewTransformEngine(transformRulesJSON string) (*TransformEngine, error) {
	if transformRulesJSON == "" {
		return nil, nil
	}
	var rules []TransformRule
	if err := json.Unmarshal([]byte(transformRulesJSON), &rules); err != nil {
		return nil, fmt.Errorf("failed to parse transform rules: %s", err.Error())
	}
	if len(rules) == 0 {
		return nil, nil
	}

	engine := &TransformEngine{
		rules: make(map[string]*TransformRule, len(rules)),
		funcs: defaultBuiltinFuncs(),
	}
	for i := range rules {
		switch rules[i].Type {
		case TransformTypeColumn, TransformTypeConstant, TransformTypeExpr:
		default:
			return nil, fmt.Errorf("unsupported transform type %q for column %q", rules[i].Type, rules[i].TargetColumn)
		}
		if strings.TrimSpace(rules[i].TargetColumn) == "" {
			return nil, fmt.Errorf("transform target column cannot be empty")
		}
		engine.rules[rules[i].TargetColumn] = &rules[i]
	}
	return engine, nil
}

// Transform 对单行源数据应用转换规则，返回目标行数据。
// fieldMap 提供默认的 src->target 映射（无转换规则时使用）。
// 返回 (targetRow, skip)：skip=true 表示该行应被跳过（如 NullStrategySkipRow 命中）。
func (e *TransformEngine) Transform(srcRow map[string]any, fieldMap []map[string]string, task *entity.DataSyncTask) (map[string]any, bool) {
	target := make(map[string]any, len(fieldMap))

	for _, fm := range fieldMap {
		targetCol := fm["target"]
		srcCol := fm["src"]

		// 检查是否有转换规则覆盖默认映射
		if e != nil {
			if rule, ok := e.rules[targetCol]; ok {
				val, skip := e.applyRule(rule, srcRow)
				if skip {
					return nil, true
				}
				if val == nil && task != nil {
					switch task.NullStrategy {
					case entity.NullStrategyDefault:
						val = task.NullDefault
					case entity.NullStrategySkipRow:
						return nil, true
					}
				}
				target[targetCol] = val
				continue
			}
		}

		// 默认映射：直接取源字段值
		val := srcRow[srcCol]

		// 空值处理策略
		if val == nil && task != nil {
			switch task.NullStrategy {
			case entity.NullStrategyDefault:
				val = task.NullDefault
			case entity.NullStrategySkipRow:
				return nil, true
			}
		}

		target[targetCol] = val
	}

	return target, false
}

// recordErr 记录首个转换错误。
//
// 转换失败（列不存在、表达式写错）若按"写 NULL"处理，会把目标列从有值改成 NULL 且任务仍报成功，
// 与同模块"冲突检测失败即中止"的 fail-closed 语义相反，因此这里留痕并由调用方在行处理后检查。
func (e *TransformEngine) recordErr(err error) {
	if err != nil && e.err == nil {
		e.err = err
	}
}

// Err 返回本轮转换中出现的第一个错误（nil 表示全部成功）
func (e *TransformEngine) Err() error { return e.err }

// applyRule 应用单条转换规则，返回 (转换后的值, 是否跳过该行)
func (e *TransformEngine) applyRule(rule *TransformRule, srcRow map[string]any) (any, bool) {
	switch rule.Type {
	case TransformTypeColumn:
		col := rule.Config.SourceColumn
		if col == "" {
			col = rule.TargetColumn
		}
		val, ok := lookupRowValue(srcRow, col)
		if !ok {
			e.recordErr(fmt.Errorf("transform column [%s]: source column [%s] not found", rule.TargetColumn, col))
			return nil, true
		}
		return val, false

	case TransformTypeConstant:
		return rule.Config.Value, false

	case TransformTypeExpr:
		result, err := e.evalExpression(rule.Config.Expression, srcRow)
		if err != nil {
			e.recordErr(fmt.Errorf("transform expression for column [%s]: %w", rule.TargetColumn, err))
			return nil, true
		}
		return result, false

	default:
		e.recordErr(fmt.Errorf("unsupported transform type %q for column %q", rule.Type, rule.TargetColumn))
		return nil, true
	}
}

// evalExpression 求值表达式。
// 支持格式：FUNC_NAME(arg1, arg2, ...) 其中参数可以是列名（直接引用源行）或字符串字面量。
// 支持嵌套：UPPER(TRIM(col))
func (e *TransformEngine) evalExpression(expr string, srcRow map[string]any) (any, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("empty expression")
	}

	// 解析函数调用：FUNC(args...)
	funcName, args, err := parseFuncCall(expr)
	if err != nil {
		// 数字字面量（整数或浮点）：直接返回，避免被误认为列名
		if _, parseErr := strconv.ParseFloat(expr, 64); parseErr == nil {
			return expr, nil
		}
		// 尝试作为列名引用
		if val, ok := lookupRowValue(srcRow, expr); ok {
			return val, nil
		}
		// 字符串字面量（带引号）
		if strings.HasPrefix(expr, "'") && strings.HasSuffix(expr, "'") {
			return expr[1 : len(expr)-1], nil
		}
		return nil, fmt.Errorf("cannot evaluate expression: %s", expr)
	}

	// 查找内置函数
	fn, ok := e.funcs[strings.ToUpper(funcName)]
	if !ok {
		return nil, fmt.Errorf("unknown function: %s", funcName)
	}

	// 递归求值参数
	resolvedArgs := make([]string, 0, len(args))
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		// 递归求值：可能是嵌套函数调用、列引用或字面量
		val, err := e.evalExpression(arg, srcRow)
		if err != nil {
			return nil, fmt.Errorf("failed to evaluate argument [%s]: %s", arg, err.Error())
		}
		if val == nil {
			resolvedArgs = append(resolvedArgs, nullExprSentinel)
		} else {
			resolvedArgs = append(resolvedArgs, fmt.Sprintf("%v", val))
		}
	}

	result, err := fn(resolvedArgs)
	if err != nil {
		return nil, err
	}
	if result == nullExprSentinel {
		return nil, nil
	}
	return result, nil
}

// parseFuncCall 解析函数调用表达式：FUNC_NAME(arg1, arg2, ...)
// 支持嵌套括号。返回 (函数名, 参数列表, error)
func parseFuncCall(expr string) (string, []string, error) {
	parenIdx := strings.Index(expr, "(")
	if parenIdx < 0 || !strings.HasSuffix(strings.TrimSpace(expr), ")") {
		return "", nil, fmt.Errorf("not a function call")
	}
	funcName := strings.TrimSpace(expr[:parenIdx])
	if funcName == "" {
		return "", nil, fmt.Errorf("empty function name")
	}

	// 提取括号内的参数（支持嵌套括号）
	inner := strings.TrimSpace(expr[parenIdx+1 : len(expr)-1])
	args := splitArgs(inner)
	return funcName, args, nil
}

const nullExprSentinel = "\x00mayfly-null"

func transformStringArg(value string) (string, bool) {
	return value, value != nullExprSentinel
}

// splitArgs 按顶层逗号分割参数，括号与字符串字面量都参与状态判断。
func splitArgs(s string) []string {
	if s == "" {
		return nil
	}
	var args []string
	depth := 0
	start := 0
	inQuote := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote {
			if ch == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inQuote = false
			}
			continue
		}
		switch ch {
		case '\'':
			inQuote = true
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, s[start:i])
				start = i + 1
			}
		}
	}
	args = append(args, s[start:])
	return args
}

// defaultBuiltinFuncs 注册内置转换函数。
// 开闭原则扩展点：新增函数只需在此注册，无需修改引擎核心。
func defaultBuiltinFuncs() map[string]TransformFunc {
	return map[string]TransformFunc{
		"UPPER": func(args []string) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("UPPER requires 1 argument")
			}
			value, ok := transformStringArg(args[0])
			if !ok {
				return nullExprSentinel, nil
			}
			return strings.ToUpper(value), nil
		},
		"LOWER": func(args []string) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("LOWER requires 1 argument")
			}
			value, ok := transformStringArg(args[0])
			if !ok {
				return nullExprSentinel, nil
			}
			return strings.ToLower(value), nil
		},
		"TRIM": func(args []string) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("TRIM requires 1 argument")
			}
			value, ok := transformStringArg(args[0])
			if !ok {
				return nullExprSentinel, nil
			}
			return strings.TrimSpace(value), nil
		},
		"CONCAT": func(args []string) (string, error) {
			for _, arg := range args {
				if arg == nullExprSentinel {
					return nullExprSentinel, nil
				}
			}
			return strings.Join(args, ""), nil
		},
		"COALESCE": func(args []string) (string, error) {
			for _, a := range args {
				if a != nullExprSentinel {
					return a, nil
				}
			}
			return nullExprSentinel, nil
		},
		"SUBSTRING": func(args []string) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("SUBSTRING requires at least 2 arguments (str, start[, len])")
			}
			for _, arg := range args {
				if arg == nullExprSentinel {
					return nullExprSentinel, nil
				}
			}
			s := args[0]
			start, err := strconv.Atoi(args[1])
			if err != nil {
				return "", fmt.Errorf("SUBSTRING start must be an integer: %w", err)
			}
			if start > 0 {
				start-- // SQL SUBSTRING is 1-based
			}
			if start < 0 {
				start = 0
			}
			runes := []rune(s)
			if start >= len(runes) {
				return "", nil
			}
			if len(args) >= 3 {
				length, err := strconv.Atoi(args[2])
				if err != nil || length < 0 {
					return "", fmt.Errorf("SUBSTRING length must be a non-negative integer")
				}
				end := start + length
				if end > len(runes) {
					end = len(runes)
				}
				return string(runes[start:end]), nil
			}
			return string(runes[start:]), nil
		},
		"REPLACE": func(args []string) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("REPLACE requires 3 arguments (str, old, new)")
			}
			for _, arg := range args {
				if arg == nullExprSentinel {
					return nullExprSentinel, nil
				}
			}
			return strings.ReplaceAll(args[0], args[1], args[2]), nil
		},
		"NOW": func(args []string) (string, error) {
			return time.Now().Format("2006-01-02T15:04:05"), nil
		},
		"LEFT": func(args []string) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("LEFT requires 2 arguments (str, count)")
			}
			if args[0] == nullExprSentinel || args[1] == nullExprSentinel {
				return nullExprSentinel, nil
			}
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 0 {
				return "", fmt.Errorf("LEFT count must be a non-negative integer")
			}
			runes := []rune(args[0])
			if n >= len(runes) {
				return args[0], nil
			}
			return string(runes[:n]), nil
		},
		"RIGHT": func(args []string) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("RIGHT requires 2 arguments (str, count)")
			}
			if args[0] == nullExprSentinel || args[1] == nullExprSentinel {
				return nullExprSentinel, nil
			}
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 0 {
				return "", fmt.Errorf("RIGHT count must be a non-negative integer")
			}
			runes := []rune(args[0])
			if n >= len(runes) {
				return args[0], nil
			}
			return string(runes[len(runes)-n:]), nil
		},
	}
}

// FilterEngine 数据过滤引擎。
// 支持条件表达式：field == value, field != value, field > value, field < value,
// field >= value, field <= value, field LIKE pattern。
// 多条件用 AND / OR 连接，支持括号分组。优先级：括号 > AND > OR。
// 示例："status == 'active' AND age > 18 OR role == 'admin'"
type FilterEngine struct {
	root        *filterExpr
	parseErr    error
	likeRegexps map[string]*regexp.Regexp // LIKE 模式预编译正则缓存
}

// NewFilterEngine 创建过滤引擎。condition 为空时返回 nil（表示不过滤）。
func NewFilterEngine(condition string) *FilterEngine {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return nil
	}
	root, err := parseFilterExpr(condition, 0)
	return &FilterEngine{root: root, parseErr: err, likeRegexps: make(map[string]*regexp.Regexp)}
}

// Validate 必须在任何目标写入前调用，非法条件使任务失败。
func (f *FilterEngine) Validate() error {
	if f == nil {
		return nil
	}
	return f.parseErr
}

// Match 判断源行是否满足过滤条件。返回 true 表示保留该行。
func (f *FilterEngine) Match(srcRow map[string]any) bool {
	if f == nil {
		return true
	}

	return f.parseErr == nil && f.root != nil && f.root.match(f, srcRow)
}

// evalCondition 求值单个条件，LIKE 模式使用预编译正则缓存。
func (f *FilterEngine) evalCondition(actual, op, expected string) bool {
	if strings.ToUpper(op) == "LIKE" {
		return f.matchLike(actual, expected)
	}
	return evalConditionSimple(actual, op, expected)
}

// matchLike LIKE 模式匹配，缓存编译后的正则避免每行重复编译。
func (f *FilterEngine) matchLike(actual, pattern string) bool {
	re, ok := f.likeRegexps[pattern]
	if !ok {
		// 转义正则元字符防止 ReDoS，再将 SQL 通配符转为正则
		escaped := regexp.QuoteMeta(pattern)
		regexStr := strings.ReplaceAll(strings.ReplaceAll(escaped, "%", ".*"), "_", ".")
		var err error
		re, err = regexp.Compile("(?i)^" + regexStr + "$")
		if err != nil {
			logx.Warnf("LIKE pattern [%s] compile failed: %s", pattern, err.Error())
			return false
		}
		f.likeRegexps[pattern] = re
	}
	return re.MatchString(actual)
}

// evalConditionSimple 非 LIKE 的简单条件求值。
// 大小比较（> < >= <=）优先按数值语义：两侧均可解析为数值时按数值比较，
// 否则回退到字符串比较（兼容日期串、版本号等非数值场景）。
// 等值比较（== = !=）保持字符串语义，避免状态码等值被数值化后丢失前导零/格式差异。
func evalConditionSimple(actual, op, expected string) bool {
	switch strings.ToUpper(op) {
	case "==", "=":
		return actual == expected
	case "!=":
		return actual != expected
	case ">", "<", ">=", "<=":
		return compareOrdered(actual, op, expected)
	default:
		return false
	}
}

// compareOrdered 大小比较：两侧均为数值时按数值比较，否则按字符串比较。
func compareOrdered(actual, op, expected string) bool {
	cmp := strings.Compare(actual, expected)
	if a, ok := parseFilterNumber(actual); ok {
		if e, ok := parseFilterNumber(expected); ok {
			cmp = a.Cmp(e)
		}
	}
	switch op {
	case ">":
		return cmp > 0
	case "<":
		return cmp < 0
	case ">=":
		return cmp >= 0
	case "<=":
		return cmp <= 0
	}
	return false
}

// 限定十进制语法及指数规模，避免 BIGINT/DECIMAL 经浮点转换丢精度或恶意指数消耗资源。
var filterNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]{1,3})?$`)

func parseFilterNumber(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if len(s) > 1024 || !filterNumber.MatchString(s) {
		return nil, false
	}
	return new(big.Rat).SetString(s)
}
