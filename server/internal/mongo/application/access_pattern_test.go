package application

import (
	"testing"

	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/pkg/i18n"

	"github.com/stretchr/testify/require"
)

// TestMongoCollectionPatternCodec 集合结构化模式：库字段可空、集合字段必填；
// 大小写敏感（只 trim），编译串保持「库.集合」完整名且不拆限定符。
func TestMongoCollectionPatternCodec(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind(AccessKindMongoCollection)
	require.True(t, ok)

	compiled, err := kind.CompilePattern(accessentity.PatternFields{"database": " app ", "collection": " users "})
	require.NoError(t, err)
	require.Equal(t, "app.users", compiled.Display)
	require.Equal(t, "app.users", compiled.Normalized)
	require.Empty(t, compiled.Qualifier, "mongo.collection 不声明 QualifierSep：判定不拆限定符")
	require.Equal(t, "app.users", compiled.Tail)

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"collection": "users"})
	require.NoError(t, err)
	require.Equal(t, "users", compiled.Display, "只填集合：展示仍为集合名")
	require.Equal(t, "*.users", compiled.Normalized, "只填集合：判定串带库通配前缀，作用于该实例下所有库的同名集合")
	require.True(t, accessentity.Match(accessentity.MatchGlob, compiled.Normalized, collectionObjectName("app", "users")),
		"空库模式必须命中运行时对象名「库.集合」")
	require.False(t, accessentity.Match(accessentity.MatchGlob, compiled.Normalized, collectionObjectName("app", "users2")))

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"collection": "fs.files"})
	require.NoError(t, err)
	require.Equal(t, "fs.files", compiled.Display)
	require.Equal(t, "*.fs.files", compiled.Normalized, "集合名含点必须保留完整集合名")
	require.True(t, accessentity.Match(accessentity.MatchGlob, compiled.Normalized, collectionObjectName("app", "fs.files")))

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"collection": "t_*"})
	require.NoError(t, err)
	require.True(t, accessentity.Match(accessentity.MatchGlob, compiled.Normalized, collectionObjectName("app", "t_order")))
	require.False(t, accessentity.Match(accessentity.MatchGlob, compiled.Normalized, collectionObjectName("app", "orders")))

	compiled, err = kind.CompilePattern(accessentity.PatternFields{"database": "App", "collection": "Users"})
	require.NoError(t, err)
	require.Equal(t, "App.Users", compiled.Normalized, "集合名大小写敏感，不得归一成小写")

	value, err := kind.DecodePattern(accessentity.PatternFields{"database": "app", "collection": "users"})
	require.NoError(t, err)
	require.Equal(t, accessentity.PatternFields{"database": "app", "collection": "users"}, kind.EncodePattern(value))
	value, err = kind.DecodePattern(accessentity.PatternFields{"collection": "users"})
	require.NoError(t, err)
	require.Equal(t, accessentity.PatternFields{"collection": "users"}, kind.EncodePattern(value), "空库字段不回写")

	require.Equal(t, accessentity.PatternFields{"database": "app", "collection": "users"}, kind.LegacyPatternFields("app.users"))
	require.Equal(t, accessentity.PatternFields{"database": "app", "collection": "events.2024"}, kind.LegacyPatternFields("app.events.2024"), "集合名含点必须按首点拆库")
	require.Equal(t, accessentity.PatternFields{"collection": "users"}, kind.LegacyPatternFields("users"))
	require.Empty(t, kind.LegacyPatternFields("  "))

	_, err = kind.CompilePattern(accessentity.PatternFields{"database": "app"})
	policyErr := accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternFieldRequired), policyErr.MsgId)
	require.Contains(t, policyErr.Reason(i18n.NewCtxWithLang(t.Context(), i18n.En)), "collection")

	_, err = kind.CompilePattern(accessentity.PatternFields{"collection": "users", "table": "t"})
	policyErr = accessentity.AsPolicyError(err)
	require.NotNil(t, policyErr)
	require.Equal(t, i18n.MsgId(imsg.ErrPolicyPatternUnknownField), policyErr.MsgId)
}
