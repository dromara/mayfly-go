package application

import (
	"context"
	"testing"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
)

// TestListRulesKeywordMatchesStructuredPattern 关键词搜索直接对结构化 JSON 文本做 LIKE：
// 「表.列」整体搜索时两段值被 JSON 键隔开，必须拆段 AND 才能命中；
// 备注仍支持整词匹配，任意一段不匹配都不得命中。
func TestListRulesKeywordMatchesStructuredPattern(t *testing.T) {
	app := setupRuleApp(t)
	ctx := context.Background()

	columnRule := &entity.PolicyRecord{
		ScopeType: consts.ResourceTypeDbName, ScopeRef: "db1", ScopeGroup: "kw-col", ScopeHead: 1,
		ObjectKind: "keyword.column", Pattern: entity.PatternFields{"table": "t_order", "column": "phone"},
		Matcher: entity.MatchGlob, SubjectType: string(entity.SubjectAll), Effect: entity.EffectDeny, Remark: "敏感列",
	}
	remarkRule := &entity.PolicyRecord{
		ScopeType: consts.ResourceTypeDbName, ScopeRef: "db1", ScopeGroup: "kw-remark", ScopeHead: 1,
		ObjectKind: "keyword.table", Pattern: entity.PatternFields{"table": "t_user"},
		Matcher: entity.MatchGlob, SubjectType: string(entity.SubjectAll), Effect: entity.EffectDeny, Remark: "订单库备份",
	}
	require.NoError(t, app.policyRepo.Insert(ctx, columnRule))
	require.NoError(t, app.policyRepo.Insert(ctx, remarkRule))

	search := func(keyword string) int64 {
		page, err := app.ListRules(ctx, &entity.PolicyQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 20},
			Keyword:   keyword,
		})
		require.NoError(t, err)
		return page.Total
	}

	require.EqualValues(t, 1, search("t_order.phone"), "「表.列」关键词必须跨 JSON 键拆段匹配")
	require.EqualValues(t, 1, search("t_order"), "单段关键词按字段值模糊匹配")
	require.EqualValues(t, 1, search("phone"))
	require.EqualValues(t, 1, search("订单库"), "备注仍支持整词模糊匹配")
	require.EqualValues(t, 0, search("t_order.zzz"), "只要有一段不匹配就不得命中")
}
