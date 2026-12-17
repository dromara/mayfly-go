package application

// 库子资源种类注册的契约：
// 注册表是「策略配置面」与「数据面判定」之间的唯一接缝，注册错了的表现是
// 「策略存不进去」（启动期报错）或「存了不生效」（静默空转），后者最贵。

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/pkg/consts"

	"github.com/stretchr/testify/require"
)

func TestRegisterAccessKinds(t *testing.T) {
	RegisterAccessKinds()

	for _, key := range []string{sqlexec.AccessKindDbTable, sqlexec.AccessKindDbColumn, sqlexec.AccessKindDbRow} {
		kind, ok := accessentity.GetKind(key)
		require.True(t, ok, "种类 %s 必须注册：未注册时策略配置面直接拒绝写入", key)
		require.Equal(t, []int8{consts.ResourceTypeDbName}, kind.Parent)
		require.Equal(t, accessentity.DefaultDefer, kind.DefaultEffect, "默认必须 defer：没配策略时交回资源树，升级不断供")
		require.True(t, kind.Accepts(accessentity.ActionAccess))
		// 归一化：方言间表名/列名大小写漂移，判定必须忽略大小写
		require.Equal(t, "finance_ledger", kind.NormalizedName("FINANCE_LEDGER"))
		// 匹配器：模式与名字走同一种归一，glob 才能同时命中大小写变体
		require.True(t, accessentity.Match(kind.MatcherOrDefault(), kind.NormalizedName("finance_*"), kind.NormalizedName("FINANCE_LEDGER")))
	}

	// 表/行策略的模式是裸表名：schema 限定也必须落回同一个键，否则数据面会「配了不生效」
	tableKind, _ := accessentity.GetKind(sqlexec.AccessKindDbTable)
	require.Equal(t, "t_order", tableKind.NormalizedName("`PUBLIC`.`T_ORDER`"))
	// 列对象名是「表.列」：两侧分别归一化
	columnKind, _ := accessentity.GetKind(sqlexec.AccessKindDbColumn)
	require.Equal(t, "t_order.phone", columnKind.NormalizedName("PUBLIC.T_ORDER.PHONE"))

	// 行级谓词能力由种类声明：db.row 必须携带谓词，其它 db 种类不接受谓词
	rowKind, _ := accessentity.GetKind(sqlexec.AccessKindDbRow)
	require.Equal(t, accessentity.FilterRequired, rowKind.FilterMode)
	require.Equal(t, accessentity.FilterNone, tableKind.FilterMode)
	require.Equal(t, accessentity.FilterNone, columnKind.FilterMode)

	// 行级策略按表谓词语义：db.row 不参与 allow-list 默认拒绝，其他表不受行级 allow 影响；
	// 表/列规则仍需要白名单把未命中对象切成默认拒绝
	require.True(t, rowKind.AllowListExempt, "db.row 的 allow 只按表注入谓词，不得把未命中表切成默认拒绝")
	require.False(t, tableKind.AllowListExempt)
	require.False(t, columnKind.AllowListExempt)

	// 列名分层由种类声明：集合/名字级判定靠它拆「表.列」。
	// 漏声明时模式会被当成不可拆的整体名，表级限定规则静默失效（该遮的列不遮）。
	require.Equal(t, ".", columnKind.QualifierSep)
	require.Empty(t, tableKind.QualifierSep, "表名不分层：模式整体就是对象名")
	require.Empty(t, rowKind.QualifierSep)

	qualifier, name := columnKind.SplitQualifier("t_order.phone")
	require.Equal(t, "t_order", qualifier)
	require.Equal(t, "phone", name)
	require.Equal(t, "t_order.phone", columnKind.JoinQualifier(qualifier, name))

	// 配置页输入形态：表名/行级都是「结构化字段 table + 真实表清单候选」，列名是「表 → 列」两段式。
	// 不声明字段就会退化成与命令同一个裸输入框（用户手拼 `表.列` 最容易错分隔符与大小写）。
	require.Equal(t, []accessentity.PatternField{
		{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
	}, tableKind.Pattern.Fields)
	require.Equal(t, "db.table", tableKind.Pattern.CodecKey, "表模式有自己的结构体编解码")
	require.Contains(t, tableKind.Pattern.QuickAdd, "*", "全表通配要能一键填入")
	require.False(t, tableKind.Pattern.MatcherLocked, "glob/exact/prefix 对表名都成立，不能藏起匹配方式")

	require.Equal(t, []accessentity.PatternField{
		{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
		{Key: "column", Candidates: accessentity.CandidatesDbColumns, Wildcard: true},
	}, columnKind.Pattern.Fields)
	require.Equal(t, "db.column", columnKind.Pattern.CodecKey, "列模式有表+列结构体编解码")
	// 拼接分隔符从 QualifierSep 兜底得出：前端只读一个值，不在两个字段间自己推
	require.Equal(t, ".", columnKind.Pattern.SeparatorOrDefault(columnKind.QualifierSep))

	require.Equal(t, []accessentity.PatternField{
		{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
	}, rowKind.Pattern.Fields, "db.row 的对象名仍是表名")
	require.Equal(t, "db.row", rowKind.Pattern.CodecKey)
	require.Empty(t, rowKind.Pattern.QuickAdd, "行级规则逐表意图明确，不给「一键全选 *」")

	// 幂等：重复装配（测试、多次 InitIoc）不得 panic
	RegisterAccessKinds()
	require.Empty(t, accessentity.KindProblems())
}
