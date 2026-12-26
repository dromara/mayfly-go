package entity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 作用域身份码大小写规范：入参无论大小写，预筛集合（CoveringRefs）与覆盖复核（ScopeCovers）结论一致，
// 避免大小写差异导致候选预筛在库中命中但 Go 复核失配，进而漏判显式拒绝策略。
func TestScopeNormalizationCoversPrefilterAndMatch(t *testing.T) {
	p := Policy{Scope: Scope{Type: 2, Ref: "dbcode"}}
	require.True(t, p.ScopeCovers(Scope{Type: 2, Ref: "DBCode"}))
	require.True(t, p.ScopeCovers(Scope{Type: 2, Ref: "dbcode"}))

	refs := Scope{Type: 2, Ref: "DBCode", Paths: []string{"TagA/SubB"}}.CoveringRefs()
	require.Contains(t, refs, "dbcode")
	require.Contains(t, refs, "taga/subb")
	require.NotContains(t, refs, "DBCode")

	// 路径型作用域同样按小写规范比较（含段边界约束）
	pPath := Policy{Scope: Scope{Type: 2, Ref: "taga/2|insta/"}}
	require.True(t, pPath.ScopeCovers(Scope{Type: 2, Ref: "TagA/2|InstA/5|Cert1"}))
	require.False(t, pPath.ScopeCovers(Scope{Type: 2, Ref: "TagA/2|InstA2"}))
}

func TestPolicyScopeRefWriteNormalization(t *testing.T) {
	r := PolicyRule{ScopeRefs: []string{" DB_A ", "db_a", "", "DB_B"}}
	require.Equal(t, []string{"db_a", "db_b"}, r.ScopeRefSet())
}

func TestPolicyRecordValidateAndNormalizeLowercasesScopeRef(t *testing.T) {
	registerTestKind()
	rec := validPolicyRecord()
	rec.ScopeRef = "  DEFAULT/Tag/2|INST/22|DB/  "
	require.NoError(t, rec.ValidateAndNormalize())
	require.Equal(t, "default/tag/2|inst/22|db/", rec.ScopeRef)
}
