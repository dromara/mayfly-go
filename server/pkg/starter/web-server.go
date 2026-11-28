package starter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/i18n"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/middleware"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/jsonx"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func runWebServer(ctx context.Context, serverConfig ServerConf, options *Options) error {
	// 设置gin日志输出器
	logOut := logx.GetConfig().GetLogOut()
	gin.DefaultErrorWriter = logOut
	gin.DefaultWriter = logOut

	gin.SetMode(serverConfig.Model)

	// i18n配置
	i18n.SetLang(serverConfig.Lang)

	var router = gin.New()
	// 最大请求体大小限制 100M
	router.MaxMultipartMemory = 100 << 20
	// 初始化接口路由
	initRouter(router, req.RouterConfig{ContextPath: serverConfig.ContextPath})
	// 设置静态资源
	setStatic(router, serverConfig, options.StaticRouter)
	if options != nil && options.OnRoutesReady != nil {
		options.OnRoutesReady(router)
	}

	// 是否允许跨域
	if serverConfig.Cors {
		router.Use(middleware.Cors())
	}

	srv := http.Server{
		Addr: serverConfig.GetPort(),
		// 注册路由
		Handler: router,
	}

	go func() {
		defer gox.Recover()
		<-ctx.Done()
		logx.Info("Shutdown HTTP Server ...")
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := srv.Shutdown(timeout)
		if err != nil {
			logx.Errorf("Failed to Shutdown HTTP Server: %v", err)
		}

		Terminate()
	}()

	logx.Infof("Listening and serving HTTP on %s", srv.Addr+serverConfig.ContextPath)
	var err error
	if serverConfig.TLS.Enable {
		err = srv.ListenAndServeTLS(serverConfig.TLS.CertFile, serverConfig.TLS.KeyFile)
	} else {
		err = srv.ListenAndServe()
	}

	if errors.Is(err, http.ErrServerClosed) {
		logx.Info("HTTP Server Shutdown")
		return nil
	}

	if err != nil {
		logx.Errorf("Failed to Start HTTP Server: %v", err)
	}

	return err
}

func setStatic(router *gin.Engine, serverConfig ServerConf, staticRouter *StaticRouter) {
	contextPath := serverConfig.ContextPath

	// 设置静态资源
	for _, scs := range serverConfig.Statics {
		router.StaticFS(scs.RelativePath, http.Dir(scs.Root))
	}
	// 设置静态文件
	for _, sfs := range serverConfig.StaticFiles {
		router.StaticFile(sfs.RelativePath, sfs.Filepath)
	}

	if staticRouter == nil {
		return
	}

	// 已注册的静态路径与 NoRoute（Vue History 回退）复用同一处理器，避免 index.html 走两套语义不同的逻辑；
	// 但注册路由严格服文件（spaFallback=false），只有 NoRoute 才做扩展名启发式回退
	registered := staticHandler(contextPath, staticRouter.Fs, false)
	for _, p := range staticRouter.Paths {
		router.GET(contextPath+p, registered)
	}

	// Vue History 模式支持：未匹配到接口与静态文件的路径回退到前端入口
	router.NoRoute(staticHandler(contextPath, staticRouter.Fs, true))
}

// staticHandler 前端静态资源处理器。spaFallback 区分两种调用点：已注册静态路由（false）严格交给
// FileServer，不做扩展名猜测——白名单外的真实文件（.map/.webp/.wasm 等）也必须原样返回，否则浏览器
// 拿到 200 的入口页，JS 报 Unexpected token '<'、图片静默损坏；NoRoute（true）才用扩展名启发式
// 把目录与前端路由深链回退到 index.html。contextPath 须为归一化后的值（见 ServerConf.ApplyDefaults）。
//
// index.html 必须在此拦截，不能交给 http.FileServer 当目录索引返回：它带有 <app-config /> 与 <base href="/" /> 两个占位，
// 须由 serveIndexHtml 按 context-path 注入配置并改写 base。一旦漏掉注入，页面内的相对资源路径（./assets/**、./config.js）
// 会按站点根路径解析，配置 context-path 后前端资源全部 404（只能在网关上额外兜底 location），
// 前端也会因取不到 CTX_PATH 而推导错接口地址与路由 base。
func staticHandler(contextPath string, staticFs fs.FS, spaFallback bool) gin.HandlerFunc {
	fileServer := WrapStaticHandler(http.StripPrefix(contextPath, http.FileServer(http.FS(staticFs))))

	return func(c *gin.Context) {
		path := c.Request.URL.Path

		// 两种情况不做前端回退，直接 404：配置了 context-path 但请求在前缀之外；前缀内的接口路径。
		// 否则网关前缀配错或未注册的接口也会拿到 200 入口页，而页面内的相对资源按根路径解析，
		// 直到浏览器执行时才以 "Unexpected token '<'" 暴露，难以归因。
		// 前缀内的无扩展名路径才交给入口页（Vue History 模式的深链）。
		outsideContextPath := contextPath != "" && path != contextPath && !strings.HasPrefix(path, contextPath+"/")
		if outsideContextPath || path == contextPath+"/api" || strings.HasPrefix(path, contextPath+"/api/") {
			c.JSON(http.StatusNotFound, gin.H{
				"code": 404,
				"msg":  fmt.Sprintf("not found '%s:%s'", c.Request.Method, path)},
			)
			return
		}

		// 去掉 context-path 前缀得到资源在 staticFs 内的相对路径
		relPath := strings.TrimPrefix(path, contextPath)

		// 根路径必须拦截进入口注入；NoRoute 下无扩展名/白名单外的路径是前端路由，回退到 index.html
		if relPath == "" || relPath == "/" || (spaFallback && !isStaticResource(relPath)) {
			serveIndexHtml(c, staticFs, contextPath)
			return
		}

		fileServer(c)
	}
}

// serveIndexHtml 返回注入运行期配置后的前端入口页面
func serveIndexHtml(c *gin.Context, staticFs fs.FS, contextPath string) {
	file, err := staticFs.Open("index.html")
	if err != nil {
		// 入口缺失是打包错误而非「资源不存在」，响亮失败便于归因
		logx.Errorf("打开前端入口 index.html 失败: %v", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		logx.Errorf("读取前端入口 index.html 失败: %v", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	html := string(data)

	// 占位缺失说明构建产物与注入逻辑不匹配（如换了构建器或开了 HTML minify），静默跳过会得到
	// 未注入的入口页——正是 context-path 资源全 404 事故的形态，必须在服务端响亮失败
	if !strings.Contains(html, "<app-config />") || (contextPath != "" && !strings.Contains(html, `<base href="/" />`)) {
		logx.Error("index.html 缺少注入占位（<app-config /> 或 <base href=\"/\" />），前端构建产物与注入逻辑不匹配")
		c.Status(http.StatusInternalServerError)
		return
	}

	// 注入配置项到 index.html 中，前端据此得到 context-path 以推导接口地址与路由 base
	configJSON := jsonx.ToStr(collx.M{
		"CTX_PATH": contextPath,
	})

	injectScript := fmt.Sprintf(
		`<script>window.__APP_CONFIG__ = %s;</script>`,
		string(configJSON),
	)

	// 替换<app-config />
	html = strings.Replace(html, "<app-config />", injectScript+"\n", 1)
	// 替换base path为 contextPath，使页面内的相对资源路径落在带前缀的目录下
	if contextPath != "" {
		html = strings.Replace(html, `<base href="/" />`, `<base href="`+contextPath+`/" />`, 1)
	}

	// 入口文件名不带 hash 且内容随 context-path 变化，不能像带 hash 的资源那样长缓存，否则改配置后仍命中旧页面
	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	if _, err := c.Writer.Write([]byte(html)); err != nil {
		logx.Errorf("写入前端入口 index.html 失败: %v", err)
	}
}

func WrapStaticHandler(h http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		// config.js 是运行期配置载体（可覆盖接口地址等），与 index.html 一样不能长缓存，
		// 否则改配置后老用户长期命中旧配置；其余静态资源文件名带 hash，可安全长缓存
		if strings.HasSuffix(c.Request.URL.Path, "/config.js") {
			c.Writer.Header().Set("Cache-Control", "no-cache")
		} else {
			c.Writer.Header().Set("Cache-Control", `public, max-age=31536000`)
		}
		h.ServeHTTP(c.Writer, c.Request)
	}
}

// isStaticResource 按扩展名猜测路径是否为静态资源文件。它只是 NoRoute 的 SPA 回退启发式
// （区分前端路由深链与资源请求），不是资源类型门禁：已注册静态路由不经过它，新增资源类型无需改这里。
func isStaticResource(path string) bool {
	staticExtensions := []string{
		".js", ".css", ".png", ".jpg", ".jpeg", ".gif",
		".svg", ".ico", ".woff", ".woff2", ".ttf", ".eot",
		".json", ".xml", ".txt",
	}

	for _, ext := range staticExtensions {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}
