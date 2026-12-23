package api

import "testing"

// TestEsProxyPermission 钉住代理分级：读放行、写与删各用不同码，且「POST 但只读」的 ES 端点
// 不能被算成写权限。
//
// 两条最容易写反的判据：
//   - _search/_count/_analyze 是 POST，若按动词一刀切就会把「查看索引数据」要求成 es:data:save，
//     只读账号的 ES 页会整体坏掉；
//   - _delete_by_query 字面含 query，若读端点用「包含」而非「路径段」匹配就会被误放行，
//     等于把批量删除文档挂在只读上；
//   - DELETE 必须先于只读端点判断：/_scripts/... 的 PUT/POST/DELETE 是写/删操作，
//     DELETE /_search/scroll 也不能因为路径含 _search 被当成只读。
func TestEsProxyPermission(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   string
	}{
		{"GET", "/my-index/_search", ""},
		{"HEAD", "/my-index", ""},
		{"GET", "/_scripts/my-script", ""},
		{"POST", "/my-index/_search", ""},
		{"POST", "/my-index/_msearch", ""},
		{"POST", "/my-index/_count", ""},
		{"POST", "/my-index/_analyze", ""},
		{"POST", "/my-index/_mget", ""},
		{"POST", "/my-index/_termvectors", ""},
		{"POST", "/_resolve/indices/my-*", ""},
		{"POST", "/my-index/_doc", "es:data:save"},
		{"PUT", "/my-index/_settings", "es:data:save"},
		{"POST", "/_reindex", "es:data:save"},
		{"POST", "/my-index/_delete_by_query", "es:data:save"},
		{"POST", "/my-index/_update_by_query", "es:data:save"},
		{"PUT", "/_scripts/my-script", "es:data:save"},
		{"POST", "/_scripts/my-script", "es:data:save"},
		{"DELETE", "/my-index/_doc/1", "es:data:del"},
		{"DELETE", "/my-index", "es:data:del"},
		{"DELETE", "/_scripts/my-script", "es:data:del"},
		{"DELETE", "/_search/scroll", "es:data:del"},
	}
	for _, c := range cases {
		if got := esProxyPermission(c.method, c.path); got != c.want {
			t.Errorf("%s %s 期望权限码 %q，实际 %q", c.method, c.path, c.want, got)
		}
	}
}
