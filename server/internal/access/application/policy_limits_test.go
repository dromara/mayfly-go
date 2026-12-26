package application

import (
	"context"
	"fmt"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"

	"github.com/stretchr/testify/require"
)

// TestSaveRuleRejectsTooManyExpandedRecords 作用域 × 模式展开后的记录数超限时在编译正则前拒绝：
// 判定路径逐行匹配、保存路径逐行落库，超限规则会放大写入与判定成本；报错带消息号便于本地化。
func TestSaveRuleRejectsTooManyExpandedRecords(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	refs := make([]string, 0, 501)
	for i := 0; i <= 500; i++ {
		refs = append(refs, fmt.Sprintf("default/1|m%d/", i))
	}
	rule := newRuleWithPatterns(refs, entity.PatternFields{entity.PatternValueKey: `rm`})
	_, _, err := rule.ValidateAndNormalize()
	policyErr := entity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.EqualValues(t, imsg.ErrPolicyRuleTooLarge, policyErr.MsgId)
	require.Equal(t, "patterns", policyErr.Field)

	require.Error(t, app.SaveRule(ctx, rule))
	require.Empty(t, dumpGroup(t, app), "超限规则不得写入任何记录")
}
