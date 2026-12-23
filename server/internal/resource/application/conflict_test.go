package application

import (
	"errors"
	"fmt"
	"testing"
)

// 唯一冲突分流契约：必须按「命中的约束」精确判定，
// 不能对整条驱动文案做子串匹配（uniq_zipcode 这类索引名会把它误判成 code 冲突而进入重试）。
func TestUniqueConflictOf(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want conflictKind
	}{
		{"nil", nil, conflictNone},
		{"非冲突错误", errors.New("invalid code value"), conflictNone},
		{"非冲突错误含 duplicate 字样但非唯一约束", errors.New("duplicate request"), conflictNone},

		{"mysql code（带表前缀）", errors.New("Error 1062 (23000): Duplicate entry 'redis_x' for key 't_resource.uniq_resource_code'"), conflictCode},
		{"mysql code（仅索引名）", errors.New("Duplicate entry 'redis_x' for key 'uniq_resource_code'"), conflictCode},
		{"mysql code（反引号）", errors.New("Duplicate entry 'redis_x' for key `t_resource.uniq_resource_code`"), conflictCode},
		{"mysql identity", errors.New("Duplicate entry '1-abc-0' for key 't_resource.uniq_resource_identity'"), conflictIdentity},
		{"mysql 属性唯一索引", errors.New("Duplicate entry 'x' for key 't_resource_attr_index.uniq_attr_index'"), conflictAttrIndex},

		{"sqlite code", errors.New("constraint failed: UNIQUE constraint failed: t_resource.code (2067)"), conflictCode},
		{"sqlite identity（多列）", errors.New("UNIQUE constraint failed: t_resource.type, t_resource.identity_key, t_resource.alive_token"), conflictIdentity},
		{"sqlite 属性唯一索引", errors.New("UNIQUE constraint failed: t_resource_attr_index.uniq_hash"), conflictAttrIndex},

		{"postgres identity", errors.New(`duplicate key value violates unique constraint "uniq_resource_identity"`), conflictIdentity},
		{"postgres code", errors.New(`duplicate key value violates unique constraint "uniq_resource_code"`), conflictCode},

		// 关键回归：索引名里恰好含关键字也不得误判
		{"无关索引名含 code", errors.New("Duplicate entry 'x' for key 't_other.uniq_zipcode'"), conflictUnknown},
		{"其它表的 code 列", errors.New("UNIQUE constraint failed: t_sys_resource.code"), conflictUnknown},
		{"认不出约束的唯一冲突", errors.New("duplicate key value found"), conflictUnknown},

		// 包装后的错误同样可识别（仓储/驱动层常再包一层）
		{"包装后仍可识别", fmt.Errorf("insert resource: %w", errors.New("Duplicate entry 'x' for key 't_resource.uniq_resource_code'")), conflictCode},
	}

	for _, c := range cases {
		if got := uniqueConflictOf(c.err); got != c.want {
			t.Errorf("%s: uniqueConflictOf = %d, want %d", c.name, got, c.want)
		}
	}
}
