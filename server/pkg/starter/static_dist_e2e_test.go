package starter

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 真·前端构建产物（frontend/dist）驱动的 context-path 静态资源端到端校验。
//
// 与 static_test.go 的 MapFS 夹具不同，这里用的是 vite 真实输出的 index.html 与其引用的全部资源文件名，
// 目的是复现并锁住线上现象：配置 context-path 后浏览器把 ./assets/**、./config.js 解析到站点根路径导致 404。
func TestRealDistStaticAssetsUnderCtxPath(t *testing.T) {
	distDir, err := filepath.Abs("../../../frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(distDir, "index.html")); err != nil {
		// CI 应先构建前端再置 MAYFLY_E2E_DIST=1，此时缺产物即失败，避免回归锁被静默跳过
		if os.Getenv("MAYFLY_E2E_DIST") == "1" {
			t.Fatalf("MAYFLY_E2E_DIST=1 要求真实构建产物存在，但 %s 无 index.html", distDir)
		}
		t.Skipf("前端未构建（%s 无 index.html），该用例需真实构建产物", distDir)
	}

	const contextPath = "/devops"
	gin.SetMode(gin.TestMode)
	router := gin.New()
	setStatic(router, ServerConf{ContextPath: contextPath}, &StaticRouter{
		Fs:    os.DirFS(distDir),
		Paths: []string{"/", "/favicon.ico", "/config.js", "/assets/*file"},
	})

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, contextPath+"/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s/ = %d, want 200", contextPath, w.Code)
	}
	html := w.Body.String()
	if !strings.Contains(html, `<base href="/devops/" />`) {
		t.Fatalf("入口页未改写 base（浏览器会把资源请求打到站点根路径），片段=%q", firstLine(html))
	}
	if !strings.Contains(html, `"CTX_PATH":"/devops"`) {
		t.Fatalf("入口页未注入 CTX_PATH，前端无法推导接口地址：片段=%q", firstLine(html))
	}

	// 入口页引用的每一个资源，都必须能在 context-path 下取到且不被当成 HTML 返回
	refs := extractResourceRefs(html)
	if len(refs) < 5 {
		t.Fatalf("入口页资源引用解析异常，仅得到 %d 条，夹具或解析有误", len(refs))
	}
	for _, ref := range refs {
		// <base href="/devops/"> 下相对路径的浏览器解析结果
		url := resolveAgainstBase(contextPath+"/", ref)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))

		ct := w.Header().Get("Content-Type")
		if w.Code != http.StatusOK {
			t.Errorf("资源不可访问：GET %s（入口页引用 %s）= %d", url, ref, w.Code)
			continue
		}
		if strings.HasPrefix(ct, "text/html") {
			t.Errorf("资源被当成 HTML 返回（前端会报 Unexpected token '<'）：GET %s", url)
		}
	}
	t.Logf("入口页引用资源 %d 个全部在 %s 下可访问", len(refs), contextPath)

	// 反向证据：站点根路径（即未改写 base 时浏览器实际会请求的路径）不属于 /devops 前缀，
	// 必须响亮地 404，不能把入口页当成兜底返回
	for _, p := range []string{"/config.js", "/", "/whatever"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404（前缀之外不应渲染入口页），body=%q", p, w.Code, firstLine(w.Body.String()))
		}
	}
	for _, ref := range refs[:3] {
		rootURL := "/" + strings.TrimPrefix(ref, "./")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, rootURL, nil))
		if w.Code == http.StatusOK {
			t.Errorf("GET %s = 200，前缀之外的资源不应可访问", rootURL)
		}
	}
}

// refPattern 只识别双引号 src/href（当前 vite 产物的格式）；若构建器改用单引号或 srcset，
// 用例会因 len(refs) < 5 守卫而响亮失败，不会静默失去保护
var refPattern = regexp.MustCompile(`(?:src|href)="([^"]+)"`)

// <base> 标签自身也带 href，不当成资源引用
var baseTagPattern = regexp.MustCompile(`<base[^>]*>`)

// extractResourceRefs 取入口页里的资源引用，忽略 base、favicon 与锚点/外链
func extractResourceRefs(html string) []string {
	var refs []string
	for _, m := range refPattern.FindAllStringSubmatch(baseTagPattern.ReplaceAllString(html, ""), -1) {
		ref := m[1]
		if ref == "" || strings.HasPrefix(ref, "http") || strings.HasPrefix(ref, "#") ||
			strings.HasSuffix(ref, "favicon.ico") {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

// resolveAgainstBase 按 <base> 解析相对 URL（仅实现用例需要的相对/绝对路径两种形式）
func resolveAgainstBase(base, ref string) string {
	if strings.HasPrefix(ref, "/") {
		return ref
	}
	dir := base[:strings.LastIndex(base, "/")+1]
	return dir + strings.TrimPrefix(ref, "./")
}

// firstLine 返回非空首行，便于失败时输出可读片段
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			if len(l) > 160 {
				return l[:160]
			}
			return l
		}
	}
	return s
}
