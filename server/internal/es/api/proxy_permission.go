package api

import "strings"

// ES 代理的写权限分级。
//
// /es/instance/proxy/:code/*path 把客户端的 HTTP 动词与路径原样透传给 ES 集群：只按「实例可达」
// 放行就等于把「能看索引数据」扩成「能改文档、删索引」。这里映射到界面（EsIndexData / EsEditRow）
// 已经在用的权限码，前后端同一口径，管理员在「菜单权限」页勾选即生效。
//
// 不能只看动词：ES 的查询体只能放 body，_search / _count / _analyze 这类**只读**端点也是 POST。
// 按动词一刀切会把「查看数据」要求成写权限，只读账号的索引页会直接坏掉。

// esProxyReadPaths 走 POST 但语义只读的 ES 端点（路径段精确匹配，避免 _delete_by_query 被误判为读）。
// _scripts（存储脚本）虽支持 GET 读取，但 PUT/POST/DELETE 是写/删，不能列入只读。
var esProxyReadPaths = []string{
	"_search", "_msearch", "_count", "_explain", "_field_caps", "_analyze", "_resolve", "_rank_eval", "_knn",
	"_mget", "_termvectors", "_mtermvectors", "_search_shards", "_validate",
}

// isEsProxyReadPath 判断代理路径是否命中「POST 但只读」的端点段。
func isEsProxyReadPath(path string) bool {
	for _, seg := range esProxyReadPaths {
		if strings.HasSuffix(path, "/"+seg) || strings.Contains(path, "/"+seg+"/") {
			return true
		}
	}
	return false
}

// esProxyPermission 返回该请求需要的权限码；空串表示只读，实例可达即可。
// DELETE 先于只读端点判断：/_search/scroll、/_scripts/... 等路径含只读段，但删除动作必须走 es:data:del。
func esProxyPermission(method, path string) string {
	if method == "GET" || method == "HEAD" {
		return ""
	}
	if method == "DELETE" {
		return "es:data:del"
	}
	if method == "POST" && isEsProxyReadPath(path) {
		return ""
	}
	return "es:data:save"
}
