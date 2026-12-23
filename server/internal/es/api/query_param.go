package api

import (
	"net/http"
	"net/url"
)

// RemoveQueryParam 从请求的查询串里剔除指定参数名，并回写 URL/RequestURI。
//
// ES 代理把原始请求直接转发给集群，路由自身消费的 id/path 若跟着透传会让 ES 报未知参数，
// 因此转发前必须剥掉它们
func RemoveQueryParam(req *http.Request, paramNames ...string) error {
	parsedURL, err := url.ParseRequestURI(req.RequestURI)
	if err != nil {
		return err
	}

	queryParams, err := url.ParseQuery(parsedURL.RawQuery)
	if err != nil {
		return err
	}

	for _, name := range paramNames {
		delete(queryParams, name)
	}

	parsedURL.RawQuery = queryParams.Encode()
	req.URL = parsedURL
	req.RequestURI = parsedURL.String()
	return nil
}
