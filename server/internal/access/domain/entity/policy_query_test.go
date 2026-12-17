package entity

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// bindPolicyQuery 走 Gin 的真实查询绑定路径（与 rc.BindQuery 同一条链）。
//
// 必须走真实路径而不是自己反射读 tag：本组用例钉的是「界面上的搜索条件到底能不能绑进查询
// 实体」。Gin 在字段缺 form tag 时会静默退回字段名（大小写敏感），自己按 tag 校验会把
// 「压根没写 tag」与「tag 大小写写错」都判成通过——那时搜索框还在、请求照发、接口照返 200，
// 但条件被丢弃、列表恒返回全量，用户只会以为「没有匹配的数据」。
func bindPolicyQuery(t *testing.T, values url.Values) *PolicyQuery {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/?"+values.Encode(), nil)
	data := new(PolicyQuery)
	require.NoError(t, c.ShouldBindQuery(data), "查询串 %q 绑定失败", values.Encode())
	return data
}

// TestPolicyQueryDimensionsBindable 登记的查询维度真源是 policyRepoImpl.PageList/PageRules 实际拼出的
// 谓词：scope_type / scope_ref / object_kind / effect / subject_type / status / (pattern|remark) like。
//
// 本包被 persistence 反向依赖，不能 import 它取真源，故在此镜像登记：仓储新增过滤条件时
// 必须同步补一行。断言值全部取非零：缺 tag 时字段停在零值，非零期望值才拦得住。
func TestPolicyQueryDimensionsBindable(t *testing.T) {
	got := bindPolicyQuery(t, url.Values{
		"scopeType":   {"22"},
		"scopeRef":    {"default/tag/2|inst/22|db/"},
		"objectKind":  {"db.table"},
		"effect":      {"deny"},
		"subjectType": {"team"},
		"status":      {"-1"},
		"keyword":     {"order"},
		"pageNum":     {"3"},
		"pageSize":    {"50"},
	})

	require.Equal(t, int8(22), got.ScopeType, "按资源类型筛策略失效，界面下拉选什么都返回全量")
	require.Equal(t, "default/tag/2|inst/22|db/", got.ScopeRef, "按作用域筛策略失效，某个库/标签下的策略无法单独捞出")
	require.Equal(t, "db.table", got.ObjectKind, "按对象种类筛策略失效")
	require.Equal(t, EffectDeny, got.Effect, "按效果筛策略失效，拒绝类策略无法单独复核")
	require.Equal(t, SubjectTeam, got.SubjectType, "按主体类型筛策略失效")
	require.Equal(t, PolicyStatusDisabled, got.Status, "按启用状态筛策略失效：筛「已禁用」却返回全量，或筛「启用」看不见停用规则")
	require.Equal(t, "order", got.Keyword, "关键词搜索框形同虚设：填了却返回全部策略")
	require.Equal(t, 3, got.PageNum, "页码绑不进来：翻页永远停在第一页")
	require.Equal(t, 50, got.PageSize, "页大小绑不进来：分页条与实际每页条数对不上")
}

// TestPolicyQueryFormTagsMatchJsonNames form 名必须与 json 名同名成对：
// 前端按 json 名发参数，后端按 form 名绑定，两边不一致时条件会被静默丢弃。
func TestPolicyQueryFormTagsMatchJsonNames(t *testing.T) {
	typ := reflect.TypeOf(PolicyQuery{})
	for i := range typ.NumField() {
		field := typ.Field(i)
		form := strings.Split(field.Tag.Get("form"), ",")[0]
		if form == "" || form == "-" {
			continue
		}
		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		require.Equal(t, jsonName, form, "字段 %s 的 form 名与 json 名不一致：前端按 json 发参数，条件会被静默丢弃", field.Name)
	}

	// 内嵌的分页参数同样要成对，否则页码/页大小静默退化成默认值
	pageParam, ok := typ.FieldByName("PageParam")
	require.True(t, ok, "PolicyQuery 必须内嵌 model.PageParam：分页参数靠它绑入")
	require.Equal(t, reflect.Struct, pageParam.Type.Kind())
	for i := range pageParam.Type.NumField() {
		field := pageParam.Type.Field(i)
		form := strings.Split(field.Tag.Get("form"), ",")[0]
		if form == "" || form == "-" {
			continue
		}
		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		require.Equal(t, jsonName, form, "分页字段 %s 的 form 名与 json 名不一致", field.Name)
	}
}
