package application

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/mongo/application/dto"
	"mayfly-go/internal/mongo/mgm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestParseRowFilterDocValidation 策略过滤文档必须是 JSON 对象、非空且不含服务端脚本操作符（fail-closed）
func TestParseRowFilterDocValidation(t *testing.T) {
	for _, raw := range []string{
		`{"tenant":"t1"}`,
		`{"tenant":{"$in":["t1","t2"]},"deleted":false}`,
		`{"$or":[{"owner":"u1"},{"shared":true}]}`,
	} {
		doc, err := parseRowFilterDoc(raw)
		require.NoError(t, err, raw)
		assert.NotEmpty(t, doc, raw)
	}
	for _, raw := range []string{
		``, `   `, `null`, `[]`, `[{"tenant":"t1"}]`, `"t1"`, `123`, `not-json`,
		`{}`, `{ }`,
		`{"$where":"db.secret.findOne()"}`,
		`{"$expr":{"$function":{"body":"function(){return 1}","args":[],"lang":"js"}}}`,
		`{"nested":{"$where":"1"}}`,
	} {
		_, err := parseRowFilterDoc(raw)
		assert.True(t, errors.Is(err, errRowFilterInvalid), "应判非法: %q, got %v", raw, err)
	}
}

// TestMergeRowFilterDocs 过滤文档与业务条件的合并语义：
// 用户条件原样保留（含 $or 不被拆散），策略多条按 AND 合并，无策略时条件不变。
func TestMergeRowFilterDocs(t *testing.T) {
	user := bson.D{{Key: "status", Value: "new"}}
	got, err := mergeRowFilterDocs(user, nil)
	require.NoError(t, err)
	assert.Equal(t, user, got)

	// 无用户条件：单条策略直接采用；多条策略 $and 合并
	got, err = mergeRowFilterDocs(nil, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	assert.Equal(t, bson.D{{Key: "tenant", Value: "t1"}}, got)

	got, err = mergeRowFilterDocs(nil, []string{`{"tenant":"t1"}`, `{"dept":"d1"}`})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "$and", got[0].Key)
	parts, ok := got[0].Value.(bson.A)
	require.True(t, ok)
	require.Len(t, parts, 2)
	assert.Equal(t, bson.D{{Key: "tenant", Value: "t1"}}, parts[0])
	assert.Equal(t, bson.D{{Key: "dept", Value: "d1"}}, parts[1])

	// 用户条件含 $or：必须整体作为 $and 的一个分支保留，不得与外层策略条件直接平铺（否则 OR 逃逸）
	userOr := bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "owner", Value: "u1"}},
		bson.D{{Key: "shared", Value: true}},
	}}}
	got, err = mergeRowFilterDocs(userOr, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "$and", got[0].Key)
	parts, ok = got[0].Value.(bson.A)
	require.True(t, ok)
	require.Len(t, parts, 2)
	assert.Equal(t, userOr, parts[0])
	assert.Equal(t, bson.D{{Key: "tenant", Value: "t1"}}, parts[1])

	// 策略配置本身非法 → 直接报错（不能当成「无过滤」放行）
	_, err = mergeRowFilterDocs(user, []string{`{"$where":"1"}`})
	assert.True(t, errors.Is(err, errRowFilterInvalid))
	// 用户条件含脚本操作符 + 有行策略 → 拒绝（无法保证脚本不越出静态过滤模型）
	_, err = mergeRowFilterDocs(bson.D{{Key: "$where", Value: "1"}}, []string{`{"tenant":"t1"}`})
	assert.True(t, errors.Is(err, errRowFilterUnsupported))
}

// TestPipelineHasRowFilterUnsafeStage 聚合管道阻塞阶段识别（含嵌套）：
// 跨集合/写阶段/元数据阶段/脚本一律不可在行级过滤下安全执行。
func TestPipelineHasRowFilterUnsafeStage(t *testing.T) {
	safe := []bson.D{
		{{Key: "$match", Value: bson.D{{Key: "status", Value: "new"}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$tenant"}, {Key: "cnt", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "cnt", Value: -1}}}},
		{{Key: "$project", Value: bson.D{{Key: "tenant", Value: 1}}}},
	}
	assert.False(t, pipelineHasRowFilterUnsafeStage(safe))

	lookupStage := bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "orders"}}}}
	facetLookup := bson.D{{Key: "$facet", Value: bson.D{{Key: "a", Value: bson.A{lookupStage}}}}}
	functionStage := bson.D{{Key: "$addFields", Value: bson.D{{Key: "x", Value: bson.D{{Key: "$function", Value: bson.D{}}}}}}}
	unsafe := []struct {
		name string
		pipe []bson.D
	}{
		{"lookup", []bson.D{lookupStage}},
		{"graphLookup", []bson.D{{{Key: "$graphLookup", Value: bson.D{{Key: "from", Value: "tree"}}}}}},
		{"unionWith", []bson.D{{{Key: "$unionWith", Value: "archive"}}}},
		{"out", []bson.D{{{Key: "$match", Value: bson.D{}}}, {{Key: "$out", Value: "copy"}}}},
		{"merge", []bson.D{{{Key: "$merge", Value: bson.D{{Key: "into", Value: "copy"}}}}}},
		{"nested in facet", []bson.D{facetLookup}},
		{"collStats", []bson.D{{{Key: "$collStats", Value: bson.D{{Key: "count", Value: bson.D{}}}}}}},
		{"changeStream", []bson.D{{{Key: "$changeStream", Value: bson.D{}}}}},
		{"script function", []bson.D{functionStage}},
	}
	for _, tc := range unsafe {
		assert.True(t, pipelineHasRowFilterUnsafeStage(tc.pipe), tc.name)
	}
}

// TestPrependRowFilterMatch 聚合改写只在管道最前面插入 $match，原阶段顺序原样保留
func TestPrependRowFilterMatch(t *testing.T) {
	pipeline := []bson.D{
		{{Key: "$match", Value: bson.D{{Key: "status", Value: "new"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "id", Value: 1}}}},
	}
	got, err := prependRowFilterMatch(pipeline, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "$match", got[0][0].Key)
	assert.Equal(t, bson.D{{Key: "tenant", Value: "t1"}}, got[0][0].Value)
	assert.Equal(t, pipeline[0], got[1])
	assert.Equal(t, pipeline[1], got[2])

	// 无策略不改写
	same, err := prependRowFilterMatch(pipeline, nil)
	require.NoError(t, err)
	assert.Equal(t, pipeline, same)

	// 策略文档非法 → 拒绝而非忽略
	_, err = prependRowFilterMatch(pipeline, []string{`{}`})
	assert.True(t, errors.Is(err, errRowFilterInvalid))
}

// TestRewriteRowFilteredFindCommand 命令控制台 find 改写：
// 保留首键 find 与其余字段，把策略过滤文档 AND 进 filter；非 find 不接管（调用方拒绝）；脚本条件拒绝。
func TestRewriteRowFilteredFindCommand(t *testing.T) {
	// 无 filter：追加过滤
	cmd := bson.D{{Key: "find", Value: "users"}, {Key: "limit", Value: int64(10)}}
	got, ok, err := rewriteRowFilteredFindCommand(cmd, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, got, 3)
	assert.Equal(t, "find", got[0].Key)
	assert.Equal(t, "users", got[0].Value)
	assert.Equal(t, "limit", got[1].Key)
	assert.Equal(t, "filter", got[2].Key)
	assert.Equal(t, bson.D{{Key: "tenant", Value: "t1"}}, got[2].Value)

	// 已有 filter：与用户条件 AND（用户 $or 整体保留），filter 只保留一份在末尾
	cmd = bson.D{
		{Key: "find", Value: "users"},
		{Key: "filter", Value: bson.D{{Key: "$or", Value: bson.A{bson.D{{Key: "a", Value: "1"}}, bson.D{{Key: "b", Value: "2"}}}}}},
		{Key: "sort", Value: bson.D{{Key: "id", Value: -1}}},
	}
	got, ok, err = rewriteRowFilteredFindCommand(cmd, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, got, 3)
	assert.Equal(t, "find", got[0].Key)
	assert.Equal(t, "sort", got[1].Key)
	assert.Equal(t, "filter", got[2].Key)
	merged, ok := got[2].Value.(bson.D)
	require.True(t, ok)
	require.Len(t, merged, 1)
	assert.Equal(t, "$and", merged[0].Key)

	// 非 find 命令：不接管
	_, ok, err = rewriteRowFilteredFindCommand(bson.D{{Key: "aggregate", Value: "users"}}, []string{`{"tenant":"t1"}`})
	require.NoError(t, err)
	assert.False(t, ok)

	// 用户 filter 含脚本操作符 → 拒绝
	cmd = bson.D{{Key: "find", Value: "users"}, {Key: "filter", Value: bson.D{{Key: "$where", Value: "1"}}}}
	_, _, err = rewriteRowFilteredFindCommand(cmd, []string{`{"tenant":"t1"}`})
	assert.True(t, errors.Is(err, errRowFilterUnsupported))

	// 重复 filter 字段可疑 → 判非法拒绝
	cmd = bson.D{
		{Key: "find", Value: "users"},
		{Key: "filter", Value: bson.D{{Key: "a", Value: "1"}}},
		{Key: "filter", Value: bson.D{{Key: "b", Value: "2"}}},
	}
	_, _, err = rewriteRowFilteredFindCommand(cmd, []string{`{"tenant":"t1"}`})
	assert.True(t, errors.Is(err, errRowFilterInvalid))
}

// TestRowFilterWriteGateAndCommandReject 数据面闸门行为（伪造 ACL 返回命中策略）：
// 写入被拒；其它未命中集合不受影响；命令控制台在命中集合上的非 find 命令在触达连接前即被拒。
func TestRowFilterWriteGateAndCommandReject(t *testing.T) {
	ctx := context.Background()
	fake := &fakeCollectionAccess{hasRow: true, rowFilters: map[string][]string{
		"app.users": {`{"tenant":"t1"}`},
	}}
	app := &mongoDataAppImpl{collectionAcl: newCollectionAcl(fake)}
	conn := &mgm.MongoConn{Info: testMongoInfo()}

	// 命中集合：读过滤可取到；写被拒
	filters, err := app.collectionRowFilters(ctx, conn, "app", "users")
	require.NoError(t, err)
	assert.Equal(t, []string{`{"tenant":"t1"}`}, filters)
	err = app.assertNoRowFilteredWrite(ctx, conn, "app", "users")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "行级过滤")

	// 未命中集合：写闸门放行
	require.NoError(t, app.assertNoRowFilteredWrite(ctx, conn, "app", "orders"))

	// 命令控制台：aggregate 命中行级过滤集合 → 在真正执行前被拒（Clie 为 nil 也证明未触达驱动）
	_, err = app.RunCommand(ctx, conn, "app", bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "行级过滤")

	// 导出：命中行级过滤集合 → 直接拒绝（不能只导出过滤后的子集）
	_, err = app.ExportDocuments(ctx, conn, &dto.ExportRequest{Database: "app", Collection: "users", Format: "json"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "行级过滤")
}
