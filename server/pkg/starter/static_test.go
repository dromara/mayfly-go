package starter

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

// 前端构建产物里 index.html 带 <app-config /> 与 <base href="/" /> 两个占位，资源以相对路径引用
// （./assets/**、./config.js），与 server/static/static.go 的 Paths 保持一致。
func staticProbeFs() fstest.MapFS {
	return fstest.MapFS{
		"index.html":            {Data: []byte("<app-config />\n<base href=\"/\" />\n<script src=\"./assets/js/a1-index.js\"></script>\n<script src=\"./config.js\"></script>\n")},
		"config.js":             {Data: []byte("window.globalConfig={}")},
		"favicon.ico":           {Data: []byte("ico")},
		"assets/js/a1-index.js": {Data: []byte("console.log(1)")},
		// 白名单外的真实资源：sourcemap 与现代图片格式，注册路由必须原样返回而非回退入口页
		"assets/js/a1-index.js.map": {Data: []byte(`{"version":3}`)},
		"assets/img/p.webp":         {Data: []byte("webp-bytes")},
	}
}

func staticProbeRouter(t *testing.T, contextPath string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	setStatic(router, ServerConf{ContextPath: contextPath}, &StaticRouter{
		Fs:    staticProbeFs(),
		Paths: []string{"/", "/favicon.ico", "/config.js", "/assets/*file"},
	})
	return router
}

// TestStaticIndexHtmlInjectsCtxPath 配置 context-path 后，前端入口必须被注入 CTX_PATH 并改写 base，
// 否则浏览器会把 ./assets/**、./config.js 解析到站点根路径，只能靠网关额外兜底 location 才能访问。
func TestStaticIndexHtmlInjectsCtxPath(t *testing.T) {
	router := staticProbeRouter(t, "/devops")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devops/", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("GET /devops/ = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `window.__APP_CONFIG__ = {"CTX_PATH":"/devops"}`) {
		t.Errorf("index.html 未注入 __APP_CONFIG__，body=%q", body)
	}
	if !strings.Contains(body, `<base href="/devops/" />`) {
		t.Errorf("index.html 未改写 base 为 context-path，body=%q", body)
	}
	if cc := w.Header().Get("Cache-Control"); strings.Contains(cc, "max-age=31536000") {
		t.Errorf("前端入口不应长缓存，Cache-Control=%q", cc)
	}
}

// TestStaticFilesUnderCtxPath 静态资源在 context-path 下可访问，且不因入口逻辑被吞掉。
func TestStaticFilesUnderCtxPath(t *testing.T) {
	router := staticProbeRouter(t, "/devops")

	cases := []struct {
		path     string
		wantCode int
		wantBody string
	}{
		{"/devops/assets/js/a1-index.js", http.StatusOK, "console.log(1)"},
		{"/devops/config.js", http.StatusOK, "window.globalConfig={}"},
		{"/devops/favicon.ico", http.StatusOK, "ico"},
		// Vue History 模式的深链回退到入口页
		{"/devops/db/instance", http.StatusOK, "<base href=\"/devops/\" />"},
		// 接口未注册路径保持 404，不能被入口页吞掉（含 /api 精确路径本身）
		{"/devops/api/not-exist", http.StatusNotFound, ""},
		{"/devops/api", http.StatusNotFound, ""},
		// 缺失的静态文件返回 404，不能返回 HTML 让浏览器当成 JS 解析
		{"/devops/assets/js/missing.js", http.StatusNotFound, ""},
		// 以下都在 context-path 前缀之外：不属于本应用，不能渲染入口页（否则网关配错也静默 200）
		{"/", http.StatusNotFound, ""},
		{"/config.js", http.StatusNotFound, ""},
		{"/assets/js/a1-index.js", http.StatusNotFound, ""},
		{"/whatever", http.StatusNotFound, ""},
		{"/api/not-exist", http.StatusNotFound, ""},
	}

	for _, c := range cases {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Code != c.wantCode {
			t.Errorf("GET %s = %d, want %d", c.path, w.Code, c.wantCode)
			continue
		}
		if c.wantBody != "" && !strings.Contains(w.Body.String(), c.wantBody) {
			t.Errorf("GET %s body=%q, want contains %q", c.path, w.Body.String(), c.wantBody)
		}
	}
}

// TestStaticRegisteredRoutesServeAnyExtension 已注册静态路由不做扩展名启发式判断：
// 白名单只是 NoRoute 的 SPA 回退启发式，注册路由上真实存在的文件（.map/.webp/.wasm 等）必须原样返回，
// 否则浏览器拿到 200 的 index.html，JS 报 Unexpected token '<'、图片静默损坏。
func TestStaticRegisteredRoutesServeAnyExtension(t *testing.T) {
	router := staticProbeRouter(t, "/devops")

	cases := []struct {
		path     string
		wantBody string
	}{
		{"/devops/assets/js/a1-index.js.map", `{"version":3}`},
		{"/devops/assets/img/p.webp", "webp-bytes"},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Code != http.StatusOK || w.Body.String() != c.wantBody {
			t.Errorf("GET %s = %d %q，注册路由上的真实文件被入口页吞掉", c.path, w.Code, firstLine(w.Body.String()))
		}
	}

	// 对照：未注册路径仍走启发式，白名单外扩展名按前端路由回退入口页
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devops/manifest.webmanifest", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "window.__APP_CONFIG__") {
		t.Errorf("GET /devops/manifest.webmanifest = %d，未注册路径应回退入口页：%q", w.Code, firstLine(w.Body.String()))
	}
}

// TestStaticMultiLevelCtxPath 多级前缀（/a/b）全链路：注入、资源、深链、前缀边界。
func TestStaticMultiLevelCtxPath(t *testing.T) {
	router := staticProbeRouter(t, "/a/b")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/a/b/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<base href="/a/b/" />`) ||
		!strings.Contains(w.Body.String(), `"CTX_PATH":"/a/b"`) {
		t.Fatalf("GET /a/b/ = %d，多级前缀注入有误：%q", w.Code, firstLine(w.Body.String()))
	}

	cases := []struct {
		path     string
		wantCode int
	}{
		{"/a/b/assets/js/a1-index.js", http.StatusOK},
		{"/a/b/db/instance", http.StatusOK},
		// 前缀边界：/a 与 /a/bc 都不属于 /a/b
		{"/a/", http.StatusNotFound},
		{"/a/bc/", http.StatusNotFound},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Code != c.wantCode {
			t.Errorf("GET %s = %d, want %d", c.path, w.Code, c.wantCode)
		}
	}
}

// TestStaticConfigJsNotLongCached config.js 是运行期配置载体（可覆盖接口地址等），
// 与 index.html 一样不能长缓存，否则改配置后老用户长期命中旧配置；带 hash 的资源仍应长缓存。
func TestStaticConfigJsNotLongCached(t *testing.T) {
	router := staticProbeRouter(t, "/devops")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devops/config.js", nil))
	if cc := w.Header().Get("Cache-Control"); strings.Contains(cc, "max-age=31536000") {
		t.Errorf("config.js 不应长缓存，Cache-Control=%q", cc)
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devops/assets/js/a1-index.js", nil))
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age=31536000") {
		t.Errorf("带 hash 的资源应长缓存，Cache-Control=%q", cc)
	}
}

// TestStaticIndexHtmlMissingPlaceholderFailsLoudly 构建产物缺少注入占位（换构建器/开 HTML minify）时
// 必须响亮失败：静默跳过会得到未注入的入口页，正是 context-path 资源全 404 事故的形态，且服务端零线索。
func TestStaticIndexHtmlMissingPlaceholderFailsLoudly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	setStatic(router, ServerConf{ContextPath: "/devops"}, &StaticRouter{
		Fs:    fstest.MapFS{"index.html": {Data: []byte("<html>no placeholders</html>")}},
		Paths: []string{"/", "/favicon.ico", "/config.js", "/assets/*file"},
	})

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devops/", nil))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("GET /devops/ = %d，占位缺失应 500 而非静默返回未注入页面", w.Code)
	}
}

// TestStaticWithoutCtxPath 未配置 context-path 时入口同样要被注入（此时 CTX_PATH 为空，前端据此走根路径），
// 且根路径下不存在前缀隔离，深链照旧回退入口页。
func TestStaticWithoutCtxPath(t *testing.T) {
	router := staticProbeRouter(t, "")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "window.__APP_CONFIG__") {
		t.Errorf("GET / 未注入 __APP_CONFIG__，body=%q", w.Body.String())
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/js/a1-index.js", nil))
	if w.Code != http.StatusOK || w.Body.String() != "console.log(1)" {
		t.Errorf("GET /assets/js/a1-index.js = %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/db/instance", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "window.__APP_CONFIG__") {
		t.Errorf("GET /db/instance = %d，深链未回退到注入配置的入口页：%q", w.Code, w.Body.String())
	}
}
