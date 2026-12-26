package application

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/mongo/application/dto"
	"mayfly-go/internal/mongo/application/mongodoc"
	"mayfly-go/internal/mongo/mgm"
	tagentity "mayfly-go/internal/tag/domain/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// fakeCollectionAccess 只覆写集合判定用到的方法，其余嵌入 nil 接口
type fakeCollectionAccess struct {
	accessapp.Access
	deny       map[string]bool
	scope      accessentity.Scope
	hasRules   bool
	hasRow     bool
	rowFilters map[string][]string
}

func (f *fakeCollectionAccess) Decide(ctx context.Context, obj accessentity.Object) accessentity.Verdict {
	f.scope = obj.Scope
	if f.deny[obj.Name] {
		return accessentity.Verdict{Allowed: false, Reason: accessentity.ReasonPolicyDeny}
	}
	return accessentity.Verdict{Allowed: true, Reason: accessentity.ReasonPolicyAllow}
}

func (f *fakeCollectionAccess) DecideAll(ctx context.Context, objs []accessentity.Object) []accessentity.Verdict {
	verdicts := make([]accessentity.Verdict, 0, len(objs))
	for _, obj := range objs {
		verdicts = append(verdicts, f.Decide(ctx, obj))
	}
	return verdicts
}

func (f *fakeCollectionAccess) HasObjectPolicies(ctx context.Context, scope accessentity.Scope, kinds ...string) (bool, error) {
	f.scope = scope
	for _, kind := range kinds {
		if kind == AccessKindMongoRow {
			if f.hasRow {
				return true, nil
			}
			continue
		}
		if f.hasRules {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeCollectionAccess) RowFilters(ctx context.Context, scope accessentity.Scope, kind string, action accessentity.Action, parents []string) (map[string][]string, error) {
	f.scope = scope
	out := map[string][]string{}
	for _, parent := range parents {
		if filters, ok := f.rowFilters[parent]; ok {
			out[parent] = filters
		}
	}
	return out, nil
}

type fakeTagPaths struct{ paths []string }

func (f fakeTagPaths) ListTagPathByTypeAndCode(context.Context, int8, string) ([]string, error) {
	return f.paths, nil
}

func newCollectionAcl(access accessapp.Access, paths ...string) *collectionAclAppImpl {
	return &collectionAclAppImpl{accessApp: access, tagApp: fakeTagPaths{paths: paths}}
}

func testMongoInfo() *mgm.MongoInfo {
	return &mgm.MongoInfo{Code: "mongo1", Name: "local"}
}

func TestCollectionAclAssertUsesInstanceScope(t *testing.T) {
	fake := &fakeCollectionAccess{deny: map[string]bool{"app.secret": true}}
	acl := newCollectionAcl(fake, "/prod")

	require.NoError(t, acl.AssertAllowed(context.Background(), testMongoInfo(), "app", "users"))
	assert.Equal(t, int8(tagentity.TagTypeMongo), fake.scope.Type)
	assert.Equal(t, "mongo1", fake.scope.Ref)
	assert.Equal(t, []string{"/prod"}, fake.scope.Paths)

	err := acl.AssertAllowed(context.Background(), testMongoInfo(), "app", "secret")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "app.secret")
}

func TestCollectionAclFiltersInvisibleCollections(t *testing.T) {
	fake := &fakeCollectionAccess{deny: map[string]bool{"app.secret": true}}
	acl := newCollectionAcl(fake)

	kept, err := acl.FilterCollections(context.Background(), testMongoInfo(), "app", []string{"secret", "users"})
	require.NoError(t, err)
	assert.Equal(t, []string{"users"}, kept)
}

func TestCollectionAclHasRules(t *testing.T) {
	acl := newCollectionAcl(&fakeCollectionAccess{deny: map[string]bool{}, hasRules: true})
	has, err := acl.HasRules(context.Background(), testMongoInfo())
	require.NoError(t, err)
	assert.True(t, has)
}

// TestScriptOperatorsDeniedWhenPoliciesConfigured 服务端 JS 可跨集合取数，
// 静态目标解析无法覆盖：只要实例配了集合策略就必须拒绝；未配策略时保持原能力。
func TestScriptOperatorsDeniedWhenPoliciesConfigured(t *testing.T) {
	conn := &mgm.MongoConn{Info: testMongoInfo()}
	pipeline := []bson.D{{{Key: "$addFields", Value: bson.D{{Key: "x", Value: bson.D{{Key: "$function", Value: bson.D{}}}}}}}}

	app := &mongoDataAppImpl{collectionAcl: newCollectionAcl(&fakeCollectionAccess{hasRules: true})}
	require.Error(t, app.assertNoScriptWithPolicies(context.Background(), conn, pipeline))
	require.Error(t, app.assertNoScriptWithPolicies(context.Background(), conn, bson.D{{Key: "$where", Value: "db.secret.findOne()"}}))
	require.Error(t, app.assertNoScriptWithPolicies(context.Background(), conn, bson.A{bson.E{Key: "$function", Value: bson.D{}}}))

	app.collectionAcl = newCollectionAcl(&fakeCollectionAccess{hasRules: false})
	require.NoError(t, app.assertNoScriptWithPolicies(context.Background(), conn, pipeline))
}

// UpdateByFilter 的更新体可以是聚合管道，$function 等脚本可跨集合取数：
// 只对 filter 做脚本检查会留下绕过通道，更新体必须同口径拒绝。
func TestUpdateByFilterRejectsScriptUpdateWhenPoliciesConfigured(t *testing.T) {
	spec, err := mongodoc.DecodeUpdateSpec(json.RawMessage(`[{"$set":{"x":{"$function":{"body":"function(){return db.secret.findOne()}","args":[],"lang":"js"}}}}]`))
	require.NoError(t, err)
	conn := &mgm.MongoConn{Info: testMongoInfo()}
	app := &mongoDataAppImpl{collectionAcl: newCollectionAcl(&fakeCollectionAccess{deny: map[string]bool{}, hasRules: true})}

	_, err = app.UpdateByFilter(context.Background(), conn, &dto.BatchUpdate{
		Database: "app", Collection: "users", Filter: bson.D{{Key: "status", Value: "new"}}, Update: spec, ExpectCount: 1,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "$function")
}

func TestUpdateSpecScriptCheckWithoutPolicies(t *testing.T) {
	spec, err := mongodoc.DecodeUpdateSpec(json.RawMessage(`[{"$set":{"x":{"$function":{"body":"function(){return 1}","args":[],"lang":"js"}}}}]`))
	require.NoError(t, err)
	conn := &mgm.MongoConn{Info: testMongoInfo()}
	app := &mongoDataAppImpl{collectionAcl: newCollectionAcl(&fakeCollectionAccess{deny: map[string]bool{}, hasRules: false})}

	// 未配置策略时保持原能力
	require.NoError(t, app.assertNoScriptWithPolicies(context.Background(), conn, spec.Value()))
}

func TestCollectionAclWithoutInstanceCodeIsNoop(t *testing.T) {
	acl := newCollectionAcl(&fakeCollectionAccess{deny: map[string]bool{"app.secret": true}})
	assert.NoError(t, acl.AssertAllowed(context.Background(), &mgm.MongoInfo{}, "app", "secret"))
}

// TestCollectionAclRowFiltersAndHasRowRules 行级过滤（mongo.row）判定接线：
// 按「库.集合」取过滤文档；HasRowRules 只看行级种类；HasRules 把行级也视作集合策略（删库/脚本 fail-closed）。
func TestCollectionAclRowFiltersAndHasRowRules(t *testing.T) {
	fake := &fakeCollectionAccess{rowFilters: map[string][]string{"app.users": {`{"tenant":"t1"}`}}, hasRow: true}
	acl := newCollectionAcl(fake, "/prod")

	filters, err := acl.RowFilters(context.Background(), testMongoInfo(), "app", "users")
	require.NoError(t, err)
	assert.Equal(t, []string{`{"tenant":"t1"}`}, filters)
	assert.Equal(t, "mongo1", fake.scope.Ref)
	assert.Equal(t, []string{"/prod"}, fake.scope.Paths)

	filters, err = acl.RowFilters(context.Background(), testMongoInfo(), "app", "orders")
	require.NoError(t, err)
	assert.Empty(t, filters)

	hasRow, err := acl.HasRowRules(context.Background(), testMongoInfo())
	require.NoError(t, err)
	assert.True(t, hasRow)
	// 只有行级策略时 HasRules 也必须为真（删库/脚本等无法静态应用行过滤的动作要 fail-closed）
	hasRules, err := acl.HasRules(context.Background(), testMongoInfo())
	require.NoError(t, err)
	assert.True(t, hasRules)
	assert.NoError(t, acl.AssertAllowed(context.Background(), testMongoInfo(), "app", "users"))
}

func TestRegisterAccessKinds(t *testing.T) {
	RegisterAccessKinds()
	kind, ok := accessentity.GetKind(AccessKindMongoCollection)
	require.True(t, ok)
	assert.Equal(t, accessentity.DefaultDefer, kind.DefaultEffect)
	assert.Equal(t, accessentity.MatchGlob, kind.Matcher)
	assert.Equal(t, []int8{int8(tagentity.TagTypeMongo)}, kind.Parent)
	assert.Equal(t, "app.users", kind.Normalize(" app.users "))
	// 两段式候选（库 → 集合）：同名集合在不同库下很常见，手拼极易把「只拦 a.users」写成裸 users。
	// JoinSep 必须显式声明：本种类刻意不声明 QualifierSep（判定不得拆「库.集合」），
	// 没有它配置页拼不出分层名（KindProblems 也会拦住这种组合）。
	assert.Equal(t, []accessentity.PatternField{
		{Key: "database", Candidates: accessentity.CandidatesMongoDatabases, Wildcard: true},
		{Key: "collection", Candidates: accessentity.CandidatesMongoCollections, Wildcard: true},
	}, kind.Pattern.Fields)
	assert.Equal(t, AccessKindMongoCollection, kind.Pattern.CodecKey)
	assert.Equal(t, ".", kind.Pattern.SeparatorOrDefault(kind.QualifierSep))
	assert.Empty(t, kind.QualifierSep, "集合判定不得拆限定符（输入形态与判定形态两回事）")

	rowKind, ok := accessentity.GetKind(AccessKindMongoRow)
	require.True(t, ok, "mongo.row 必须随 RegisterAccessKinds 一并注册")
	assert.Equal(t, accessentity.FilterRequired, rowKind.FilterMode)
	assert.True(t, rowKind.AllowListExempt)
	assert.Equal(t, accessentity.DefaultDefer, rowKind.DefaultEffect)
	assert.Equal(t, []int8{int8(tagentity.TagTypeMongo)}, rowKind.Parent)
	assert.Equal(t, "app.users", rowKind.Normalize(" app.users "))
	assert.Equal(t, AccessKindMongoRow, rowKind.Pattern.CodecKey)
}

func TestRunCommandTargets(t *testing.T) {
	cases := []struct {
		name string
		cmd  bson.D
		want []commandTarget
	}{
		{"find", bson.D{{Key: "find", Value: "users"}}, []commandTarget{{collection: "users"}}},
		{"compact", bson.D{{Key: "compact", Value: "logs"}}, []commandTarget{{collection: "logs"}}},
		{"explainFind", bson.D{{Key: "explain", Value: bson.D{{Key: "find", Value: "secret"}}}}, []commandTarget{{collection: "secret"}}},
		{"explainSystem", bson.D{{Key: "explain", Value: bson.D{{Key: "serverStatus", Value: 1}}}}, nil},
		{"rename", bson.D{{Key: "renameCollection", Value: "app.old"}, {Key: "to", Value: "app.new"}},
			[]commandTarget{{database: "app", collection: "old"}, {database: "app", collection: "new"}}},
		{"renameSame", bson.D{{Key: "renameCollection", Value: "app.old"}, {Key: "to", Value: "app.old"}},
			[]commandTarget{{database: "app", collection: "old"}}},
		{"dropDatabase", bson.D{{Key: "dropDatabase", Value: 1}}, []commandTarget{{denyIfRules: true}}},
		{"listCollections", bson.D{{Key: "listCollections", Value: 1}}, []commandTarget{{denyIfRules: true}}},
		{"mapReduceOut", bson.D{{Key: "mapReduce", Value: "users"}, {Key: "out", Value: bson.D{{Key: "replace", Value: "mr_out"}}}},
			[]commandTarget{{collection: "users"}, {collection: "mr_out"}, {denyIfRules: true}}},
		{"mapReduceDotOut", bson.D{{Key: "mapReduce", Value: "users"}, {Key: "out", Value: bson.D{{Key: "replace", Value: "fs.mr_out"}}}},
			[]commandTarget{{collection: "users"}, {collection: "fs.mr_out"}, {denyIfRules: true}}},
		{"mapReduceStringOut", bson.D{{Key: "mapReduce", Value: "users"}, {Key: "out", Value: "fs.mr_out"}},
			[]commandTarget{{collection: "users"}, {collection: "fs.mr_out"}, {denyIfRules: true}}},
		{"mapReduceSame", bson.D{{Key: "mapReduce", Value: "users"}, {Key: "out", Value: bson.D{{Key: "replace", Value: "users"}}}},
			[]commandTarget{{collection: "users"}, {denyIfRules: true}}},
		{"cloneCapped", bson.D{{Key: "cloneCollectionAsCapped", Value: "app.orders"}, {Key: "toCollection", Value: "orders_capped"}},
			[]commandTarget{{database: "app", collection: "orders"}, {collection: "orders_capped"}}},
		{"cloneCappedDotTarget", bson.D{{Key: "cloneCollectionAsCapped", Value: "app.orders"}, {Key: "toCollection", Value: "out.files"}},
			[]commandTarget{{database: "app", collection: "orders"}, {collection: "out.files"}}},
		{"cloneCappedBadTarget", bson.D{{Key: "cloneCollectionAsCapped", Value: "app.orders"}, {Key: "toCollection", Value: " "}},
			[]commandTarget{{database: "app", collection: "orders"}, {denyIfRules: true}}},
		{"bulkWrite", bson.D{{Key: "bulkWrite", Value: 1}}, []commandTarget{{denyIfRules: true}}},
		{"copyDb", bson.D{{Key: "copydb", Value: 1}}, []commandTarget{{denyIfRules: true}}},
		{"findWhere", bson.D{{Key: "find", Value: "users"}, {Key: "filter", Value: bson.D{{Key: "$where", Value: "db.secret.findOne()"}}}},
			[]commandTarget{{collection: "users"}, {denyIfRules: true}}},
		{"aggregateFunction", bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{
			bson.D{{Key: "$addFields", Value: bson.D{{Key: "x", Value: bson.D{{Key: "$function", Value: bson.D{}}}}}}},
		}}}, []commandTarget{{collection: "users"}, {denyIfRules: true}}},
		{"aggregateLookup", bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{
			bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "secret"}}}},
		}}}, []commandTarget{{collection: "users"}, {collection: "secret"}}},
		{"dbAggregateLookup", bson.D{{Key: "aggregate", Value: 1}, {Key: "pipeline", Value: bson.A{
			bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "secret"}}}},
		}}}, []commandTarget{{collection: "secret"}}},
		{"dataSizeNamespace", bson.D{{Key: "dataSize", Value: "app.users"}}, []commandTarget{{database: "app", collection: "users"}}},
		{"dataSizeCollection", bson.D{{Key: "dataSize", Value: "users"}}, []commandTarget{{collection: "users"}}},
		{"createView", bson.D{{Key: "create", Value: "v"}, {Key: "viewOn", Value: "secret"}, {Key: "pipeline", Value: bson.A{
			bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "audit"}}}},
		}}}, []commandTarget{{collection: "v"}, {collection: "secret"}, {collection: "audit"}}},
		{"createViewDotCollection", bson.D{{Key: "create", Value: "fs.v"}, {Key: "viewOn", Value: "fs.files"}},
			[]commandTarget{{collection: "fs.v"}, {collection: "fs.files"}}},
		{"createViewEmptyOn", bson.D{{Key: "create", Value: "v"}, {Key: "viewOn", Value: " "}},
			[]commandTarget{{collection: "v"}, {denyIfRules: true}}},
		{"collModViewDotCollection", bson.D{{Key: "collMod", Value: "v"}, {Key: "viewOn", Value: "fs.files"}},
			[]commandTarget{{collection: "v"}, {collection: "fs.files"}}},
		{"collModViewEmptyOn", bson.D{{Key: "collMod", Value: "v"}, {Key: "viewOn", Value: " "}},
			[]commandTarget{{collection: "v"}, {denyIfRules: true}}},
		{"invalidCollection", bson.D{{Key: "find", Value: 1}}, []commandTarget{{denyIfRules: true}}},
		{"aggregateBadPipeline", bson.D{{Key: "aggregate", Value: 1}, {Key: "pipeline", Value: "bad"}}, []commandTarget{{denyIfRules: true}}},
		{"explainAggregate", bson.D{{Key: "explain", Value: bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{
			bson.D{{Key: "$merge", Value: bson.D{{Key: "into", Value: "audit"}}}},
		}}}}}, []commandTarget{{collection: "users"}, {collection: "audit"}}},
		{"system", bson.D{{Key: "serverStatus", Value: 1}}, nil},
		{"systemPing", bson.D{{Key: "ping", Value: 1}}, nil},
		{"dbAggregate", bson.D{{Key: "aggregate", Value: 1}}, nil},
		{"aggregateEmptyPipeline", bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{}}},
			[]commandTarget{{collection: "users"}}},
		{"aggregateBadStage", bson.D{{Key: "aggregate", Value: "users"}, {Key: "pipeline", Value: bson.A{"not-a-stage"}}},
			[]commandTarget{{collection: "users"}, {denyIfRules: true}}},
		{"unknownCommand", bson.D{{Key: "eval", Value: "db.secret.find()"}}, []commandTarget{{denyIfRules: true}}},
		{"renameMissingTo", bson.D{{Key: "renameCollection", Value: "app.old"}},
			[]commandTarget{{database: "app", collection: "old"}, {denyIfRules: true}}},
		{"renameBadSource", bson.D{{Key: "renameCollection", Value: 1}, {Key: "to", Value: "app.new"}},
			[]commandTarget{{database: "app", collection: "new"}, {denyIfRules: true}}},
		{"explainBadNested", bson.D{{Key: "explain", Value: "find"}}, []commandTarget{{denyIfRules: true}}},
		{"getMoreCollection", bson.D{{Key: "getMore", Value: int64(1)}, {Key: "collection", Value: "users"}},
			[]commandTarget{{collection: "users"}}},
		{"getMoreMissingCollection", bson.D{{Key: "getMore", Value: int64(1)}}, []commandTarget{{denyIfRules: true}}},
		{"killCursors", bson.D{{Key: "killCursors", Value: "users"}, {Key: "cursors", Value: bson.A{int64(1)}}},
			[]commandTarget{{collection: "users"}}},
		{"createBadPipeline", bson.D{{Key: "create", Value: "v"}, {Key: "viewOn", Value: "secret"}, {Key: "pipeline", Value: "bad"}},
			[]commandTarget{{collection: "v"}, {collection: "secret"}, {denyIfRules: true}}},
		{"empty", bson.D{}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, runCommandTargets(c.cmd))
		})
	}
}

// TestCollectionScopedCommandsCoverCritical 名单是安全边界：删掉任一关键命令都会造成静默绕过
func TestCollectionScopedCommandsCoverCritical(t *testing.T) {
	for _, key := range []string{"find", "aggregate", "insert", "update", "delete", "drop", "compact", "collstats", "createindexes"} {
		_, ok := collectionScopedCommands[key]
		assert.True(t, ok, "command %q must stay guarded", key)
	}
}

// TestAggregateTargets 聚合管道的跨集合读写必须全部解析出来
func TestAggregateTargets(t *testing.T) {
	pipeline := []bson.D{
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: "orders"},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$merge", Value: bson.D{{Key: "into", Value: "audit"}}}}}},
		}}},
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: bson.D{{Key: "db", Value: "objdb"}, {Key: "coll", Value: "obj_remote"}}},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$merge", Value: bson.D{{Key: "into", Value: "obj_audit"}}}}}},
		}}},
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: "other.remote"},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$merge", Value: bson.D{{Key: "into", Value: "remote_audit"}}}}}},
		}}},
		{{Key: "$unionWith", Value: bson.D{{Key: "coll", Value: "archive"}}}},
		{{Key: "$unionWith", Value: "archive2"}},
		{{Key: "$graphLookup", Value: bson.D{{Key: "from", Value: "tree"}}}},
		{{Key: "$graphLookup", Value: bson.D{{Key: "from", Value: bson.D{{Key: "db", Value: "other"}, {Key: "coll", Value: "graph"}}}}}},
		{{Key: "$lookup", Value: bson.D{{Key: "from", Value: bson.D{{Key: "coll", Value: "local_ref"}}}}}},
		{{Key: "$facet", Value: bson.D{{Key: "branch", Value: bson.A{bson.D{{Key: "$out", Value: "facet_out"}}}}}}},
		{{Key: "$out", Value: bson.D{{Key: "db", Value: "other"}, {Key: "coll", Value: "dest"}}}},
		{{Key: "$merge", Value: bson.D{{Key: "into", Value: "merged"}}}},
	}
	assert.Equal(t, []commandTarget{
		{database: "app", collection: "orders"},
		{database: "app", collection: "audit"},
		{database: "objdb", collection: "obj_remote"},
		{database: "objdb", collection: "obj_audit"},
		// from 字符串 "other.remote" 是当前库的集合名（可含点），不得拆成 other 库；嵌套管道仍在 app 库
		{database: "app", collection: "other.remote"},
		{database: "app", collection: "remote_audit"},
		{database: "app", collection: "archive"},
		{database: "app", collection: "archive2"},
		{database: "app", collection: "tree"},
		{database: "other", collection: "graph"},
		{database: "app", collection: "local_ref"},
		{database: "app", collection: "facet_out"},
		{database: "other", collection: "dest"},
		{database: "app", collection: "merged"},
	}, aggregateTargets("app", pipeline))
}

// TestAggregateTargetsDotCollectionNames 集合名允许包含 "."（如 GridFS 的 fs.files）：
// $lookup/$unionWith/$graphLookup/$out/$merge 的字符串形态都是集合名而不是 db.coll 命名空间，
// 带点集合名必须整体判作用域，跨库只能由显式 db 字段表达。
func TestAggregateTargetsDotCollectionNames(t *testing.T) {
	pipeline := []bson.D{
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: "fs.files"},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "fs.meta"}}}}}},
		}}},
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: bson.D{{Key: "db", Value: "logs"}, {Key: "coll", Value: "fs.files"}}},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$merge", Value: bson.D{{Key: "into", Value: "archived.files"}}}}}},
		}}},
		{{Key: "$unionWith", Value: bson.D{
			{Key: "coll", Value: "fs.old"},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "refs.items"}}}}}},
		}}},
		{{Key: "$unionWith", Value: bson.D{
			{Key: "db", Value: "reports"},
			{Key: "coll", Value: "archive"},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "refs"}}}}}},
		}}},
		{{Key: "$unionWith", Value: bson.D{
			{Key: "db", Value: "reports"},
			{Key: "coll", Value: bson.D{{Key: "db", Value: "archive"}, {Key: "coll", Value: "fs.history"}}},
			{Key: "pipeline", Value: bson.A{bson.D{{Key: "$lookup", Value: bson.D{{Key: "from", Value: "refs"}}}}}},
		}}},
		{{Key: "$graphLookup", Value: bson.D{{Key: "from", Value: "oc.fs"}}}},
		{{Key: "$out", Value: "fs.out"}},
		{{Key: "$merge", Value: bson.D{{Key: "into", Value: "fs.merged"}}}},
	}
	assert.Equal(t, []commandTarget{
		{database: "app", collection: "fs.files"},
		{database: "app", collection: "fs.meta"},
		{database: "logs", collection: "fs.files"},
		{database: "logs", collection: "archived.files"},
		{database: "app", collection: "fs.old"},
		{database: "app", collection: "refs.items"},
		// $unionWith 顶层 db 决定目标库，字符串 coll 仍是该库内集合名（可含点），嵌套管道同库执行
		{database: "reports", collection: "archive"},
		{database: "reports", collection: "refs"},
		{database: "archive", collection: "fs.history"},
		{database: "archive", collection: "refs"},
		{database: "app", collection: "oc.fs"},
		{database: "app", collection: "fs.out"},
		{database: "app", collection: "fs.merged"},
	}, aggregateTargets("app", pipeline))
}

// TestMongoCollectionGatesWired 源码守卫：集合相关入口必须调用判定/过滤，防止「注册了种类但没人查询」
func TestMongoCollectionGatesWired(t *testing.T) {
	content, err := os.ReadFile("mongo_data.go")
	require.NoError(t, err)
	source := string(content)

	gates := map[string][]string{
		"CreateCollection": {"m.assertCollection(ctx, conn, database, collection)"},
		"DropCollection":   {"m.assertCollection(ctx, conn, database, collection)"},
		"CollectionMeta":   {"m.assertCollection(ctx, conn, database, collection)"},
		"CreateIndexes":    {"m.assertCollection(ctx, conn, database, collection)"},
		"QueryDocuments":   {"m.assertCollection(ctx, conn, query.Database, query.Collection)"},
		"Aggregate": {
			"m.assertCollection(ctx, conn, query.Database, query.Collection)",
			"aggregateTargets(query.Database, query.Pipeline)",
		},
		"InsertDocuments": {"m.assertCollection(ctx, conn, insert.Database, insert.Collection)"},
		"UpdateDocument":  {"m.assertCollection(ctx, conn, update.Database, update.Collection)"},
		"DeleteDocuments": {"m.assertCollection(ctx, conn, del.Database, del.Collection)"},
		"UpdateByFilter":  {"m.assertCollection(ctx, conn, batch.Database, batch.Collection)"},
		"DeleteByFilter":  {"m.assertCollection(ctx, conn, batch.Database, batch.Collection)"},
		"ExportDocuments": {"m.assertCollection(ctx, conn, export.Database, export.Collection)"},
		"ListCollections": {"m.filterCollections(ctx, conn, database, names)"},
		"RunCommand": {
			"runCommandTargets(command)",
			"m.assertNoCollectionPolicies(ctx, conn, database)",
		},
		"DropDatabase": {"m.assertNoCollectionPolicies(ctx, conn, database)"},
	}
	for method, wanted := range gates {
		start := strings.Index(source, "(m *mongoDataAppImpl) "+method+"(")
		require.GreaterOrEqual(t, start, 0, "missing method %s", method)
		end := strings.Index(source[start+1:], "\nfunc ")
		if end < 0 {
			end = len(source)
		} else {
			end += start + 1
		}
		for _, gate := range wanted {
			assert.Contains(t, source[start:end], gate, "method %s must enforce collection policy", method)
		}
	}
}
