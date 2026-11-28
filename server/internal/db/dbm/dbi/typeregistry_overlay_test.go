package dbi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTypeEngineOverlayIsIndependentAndStrictLookupFailsClosed(t *testing.T) {
	primaryType := DbType("test-overlay-primary")
	aliasType := DbType("test-overlay-alias")
	primaryInt8 := NewDbDataType("int8", DTInt64).WithCategory(TCInt8)
	aliasInt8 := NewDbDataType("int8", DTString).WithCategory(TCInt8)
	aliasText := NewDbDataType("text", DTString).WithCategory(TCText)

	RegisterTypeEngine(primaryType, func(builder *TypeEngineBuilder) {
		builder.RegisterTypes(primaryInt8)
	})
	RegisterTypeEngineOverlay(aliasType, primaryType, func(builder *TypeEngineBuilder) {
		builder.RegisterTypeOverrides(aliasInt8)
		builder.RegisterTypes(aliasText)
	})

	primary := GetTypeEngine(primaryType)
	alias := GetTypeEngine(aliasType)
	require.NotNil(t, primary)
	require.NotNil(t, alias)
	require.NotSame(t, primary, alias)

	resolvedPrimary, ok := primary.ResolveType("int8")
	require.True(t, ok)
	resolvedAlias, ok := alias.ResolveType("int8")
	require.True(t, ok)
	require.Same(t, primaryInt8, resolvedPrimary)
	require.Same(t, aliasInt8, resolvedAlias)

	_, ok = primary.ResolveType("text")
	require.False(t, ok, "overlay 新增类型不得污染主引擎")
	_, ok = alias.ResolveType("text")
	require.True(t, ok, "overlay 新增类型应在派生引擎可见")

	_, err := GetDbDataTypeStrict(aliasType, "unknown_type")
	require.Error(t, err, "迁移/同步路径遇到未知类型必须明确失败")
}
