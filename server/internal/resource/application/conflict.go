package application

import (
	"regexp"
	"strings"
)

// 唯一约束冲突识别。
//
// 保存链路的冲突分流（code 冲突重试 / 身份重复 / 属性唯一值重复）必须认出「命中的是哪个约束」。
// 只看整条驱动错误文案是否含关键字会把换方言、换索引名或索引名恰好含关键字的场景误判——
// 误判成 code 冲突会进入无意义的重试，误判成身份冲突会把无关错误报成「资源已存在」。
//
// 这里按方言解析出约束名或列清单再判定，只认本模块自己的表与索引；
// 认不出时明确返回 conflictUnknown，由调用方按保守口径处理（不猜）。

type conflictKind int

const (
	// conflictNone 不是唯一约束冲突
	conflictNone conflictKind = iota
	// conflictUnknown 是唯一约束冲突，但认不出是哪个约束
	conflictUnknown
	// conflictCode t_resource.code 唯一索引（新增时随机 code 撞车，可重试）
	conflictCode
	// conflictIdentity (type, identity_key, alive_token) 唯一索引（同类型同身份重复）
	conflictIdentity
	// conflictAttrIndex t_resource_attr_index.uniq_hash（自定义唯一属性值重复）
	conflictAttrIndex
)

// 各方言的唯一冲突文案形态：
//   - MySQL/MariaDB：Duplicate entry 'x' for key 't_resource.uniq_resource_code'
//   - SQLite：UNIQUE constraint failed: t_resource.code, t_resource.type
//   - PostgreSQL：duplicate key value violates unique constraint "uniq_resource_identity"
var (
	mysqlKeyPattern       = regexp.MustCompile("(?i)for key [`'\"]([^`'\"]+)[`'\"]")
	postgresConstraintPat = regexp.MustCompile(`(?i)unique constraint "([^"]+)"`)
	sqliteColumnsPattern  = regexp.MustCompile(`(?i)unique constraint failed:\s*(.+)$`)
	// SQLite 驱动会在列清单后追加扩展错误码（如 `t_resource.code (2067)`），判定前需剥掉
	sqliteCodeSuffix = regexp.MustCompile(`\s*\(\d+\)\s*$`)
)

// uniqueConflictOf 判定错误是否为唯一约束冲突，并识别命中的约束
func uniqueConflictOf(err error) conflictKind {
	if err == nil || !looksLikeUniqueConflict(err) {
		return conflictNone
	}
	for _, token := range constraintTokensOf(err) {
		if kind, ok := classifyConstraintToken(token); ok {
			return kind
		}
	}
	return conflictUnknown
}

// looksLikeUniqueConflict 是否为唯一约束冲突（跨方言的宽松识别；具体约束由约束名/列清单精确判定）
func looksLikeUniqueConflict(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key")
}

// constraintTokensOf 从驱动错误里取出约束标识：索引名（MySQL/PostgreSQL）或列清单（SQLite）
func constraintTokensOf(err error) []string {
	msg := err.Error()
	var out []string
	if m := mysqlKeyPattern.FindStringSubmatch(msg); len(m) == 2 {
		out = append(out, m[1])
	}
	if m := postgresConstraintPat.FindStringSubmatch(msg); len(m) == 2 {
		out = append(out, m[1])
	}
	if m := sqliteColumnsPattern.FindStringSubmatch(msg); len(m) == 2 {
		for _, part := range strings.Split(m[1], ",") {
			part = strings.TrimSpace(sqliteCodeSuffix.ReplaceAllString(part, ""))
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// classifyConstraintToken 把单个约束标识（索引名或表.列）映射到冲突类型。
// 只认本模块自己的索引名与表列组合：其它表/索引的唯一冲突一律不认（返回 ok=false）。
func classifyConstraintToken(token string) (conflictKind, bool) {
	lt := strings.ToLower(strings.TrimSpace(token))
	table, name := "", lt
	if i := strings.LastIndex(lt, "."); i >= 0 {
		table, name = lt[:i], lt[i+1:]
	}
	switch {
	case name == "uniq_resource_code" || (table == "t_resource" && name == "code"):
		return conflictCode, true
	case name == "uniq_resource_identity" || (table == "t_resource" && name == "identity_key"):
		return conflictIdentity, true
	case name == "uniq_attr_index" || (table == "t_resource_attr_index" && name == "uniq_hash"):
		return conflictAttrIndex, true
	}
	return conflictNone, false
}
