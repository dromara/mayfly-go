package guard

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 写路由权限码防回潮门禁（alert / label / kafka / es / docker / sys / access 这批配置面模块）。
//
// 为什么是这几个：这些模块的接口必须显式声明权限码，与「菜单权限」页里登记的
// 对应权限码（alert:rule:save、label:save、container:del …）及前端按钮挡码保持一致，
// 防止管理员勾选有效、而任意登录账号直连接口就能写。db / mongo 模块已有各自的同范式门禁
// （internal/db/api/route_permission_test.go、internal/mongo/api/route_test.go），本文件把
// 同一口径覆盖到剩余模块，防止「新增写接口忘挂码」再次只在生产暴露。
//
// 豁免必须写理由，且每一项都必须真实命中（防重构后留下死条目）；扫描器自身用合成源码自测，
// 防正则漂移导致空跑（空跑=门禁静默失效，比没有门禁更危险）。
//
// 运行：cd server && go test -count=1 -run 'TestMutatingRoutesDeclarePermission|TestRoutePermScanner' ./internal/guard/

// guardWriteDirs 参与扫描的 api 目录（相对 server 目录）
var guardWriteDirs = []string{
	"internal/alert/api",
	"internal/label/api",
	"internal/mq/kafka/api",
	"internal/es/api",
	"internal/docker/api",
	"internal/sys/api",
	"internal/access/api",
	"internal/milvus/api",
}

// routeExemptions 不声明权限码的写路由（键 = 相对路径|方法|路径字面量）→ 豁免理由。
var routeExemptions = map[string]string{
	`internal/es/api/es_instance.go|POST|"/export/:code"`: "导出只读集群数据（结果由 DoConn 的实例可达校验限定），不写 ES，也不落服务端磁盘",

	// milvus 数据面查询：请求体承载过滤表达式/向量，所以用 POST；只读不改数据，
	// 按 perm.go 口径读不设功能码（实例可达校验已限定范围）
	`internal/milvus/api/collection.go|POST|":code/collections/:collection/query"`:  "只读数据查询（过滤条件走请求体），不写 milvus，由实例可达校验限定",
	`internal/milvus/api/collection.go|POST|":code/collections/:collection/search"`: "只读向量检索（条件走请求体），不写 milvus，由实例可达校验限定",

	// 自助接口：只能操作当前登录账号自身，无功能码可言
	`internal/sys/api/account.go|PUT|"/self"`: "改本人资料，handler 内以登录账号 id 为更新条件，无法触及他人",
}

// writeRouteStart 写路由声明起始：捕获方法与路径字面量
var writeRouteStart = regexp.MustCompile(`req\.New(Post|Put|Delete|Patch)\(\s*("[^"]*")`)

type writeRouteEntry struct {
	File    string
	Method  string
	Path    string
	Text    string
	HasPerm bool
}

// scanWriteRoutes 从源码里提取每条写路由的完整声明文本（含跨行链式调用）。
//
// 条目边界按括号配平 + 链式续行判定：权限码常写在续行的 .RequiredPermissionCode(...) 上，
// 只扫单行会把已挂码的路由误报为漏码
func scanWriteRoutes(file, source string) []writeRouteEntry {
	var entries []writeRouteEntry
	lines := strings.Split(source, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		// 注释里引用的路由形态不是注册行为
		if strings.HasPrefix(line, "//") {
			continue
		}
		m := writeRouteStart.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := line
		depth := strings.Count(text, "(") - strings.Count(text, ")")
		for i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if depth <= 0 && !strings.HasSuffix(text, ".") && !strings.HasPrefix(next, ".") {
				break
			}
			i++
			text += " " + next
			depth += strings.Count(next, "(") - strings.Count(next, ")")
		}
		entries = append(entries, writeRouteEntry{
			File: file,
			// NewPost → POST
			Method:  strings.ToUpper(strings.TrimPrefix(m[1], "New")),
			Path:    m[2],
			Text:    text,
			HasPerm: strings.Contains(text, "RequiredPermission") || strings.Contains(text, "DontNeedToken"),
		})
	}
	return entries
}

// handlerNameRe 路由声明里的 handler 引用（接收者.方法名）
var handlerNameRe = regexp.MustCompile(`,\s*\w+\.([A-Z]\w*)\b`)

// handlerHasDynamicPerm 判断该 handler 体内是否自己做权限判定。
//
// 本仓权限有两套互不感知的登记面：路由声明式 RequiredPermissionCode，与 handler 命令式
// requirePerm/requirePermission/WithRequiredPermission（用于同一路由按参数分流不同码，如
// sys 的角色/菜单保存按是否带 id 分 add/update）。只扫前者会把后者误报为漏码。
func handlerHasDynamicPerm(source, handler string) bool {
	m := regexp.MustCompile(`\nfunc [^\n]*\) ` + regexp.QuoteMeta(handler) + `\(`).FindStringIndex(source)
	if m == nil {
		return false
	}
	start := strings.Index(source[m[1]:], "{")
	if start < 0 {
		return false
	}
	begin := m[1] + start
	depth := 0
	for i := begin; i < len(source); i++ {
		switch source[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				body := source[begin : i+1]
				return strings.Contains(body, "requirePerm(") ||
					strings.Contains(body, "requirePermission(") ||
					strings.Contains(body, "WithRequiredPermission(")
			}
		}
	}
	return false
}

func TestMutatingRoutesDeclarePermission(t *testing.T) {
	// 测试工作目录是本包目录，路由文件要从 server 根往下找（与 file_size_guard 同一定位方式）
	root := serverRoot(t)
	scanned := 0
	var exempted []string
	for _, dir := range guardWriteDirs {
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil {
			t.Fatalf("glob %s: %v", dir, err)
		}
		if len(files) == 0 {
			t.Errorf("扫描目录 %s 下没有 go 文件，门禁可能已失效", dir)
			continue
		}
		for _, abs := range files {
			if strings.HasSuffix(abs, "_test.go") {
				continue
			}
			src, err := os.ReadFile(abs)
			if err != nil {
				t.Fatalf("read %s: %v", abs, err)
			}
			// 键用相对路径，避免白名单写死机器上的绝对路径
			rel, err := filepath.Rel(root, abs)
			if err != nil {
				t.Fatalf("rel %s: %v", abs, err)
			}
			for _, entry := range scanWriteRoutes(filepath.ToSlash(rel), string(src)) {
				scanned++
				if !entry.HasPerm {
					// handler 内命令式鉴权同样算已声明
					if hm := handlerNameRe.FindStringSubmatch(entry.Text); hm != nil && handlerHasDynamicPerm(string(src), hm[1]) {
						continue
					}
				}
				if entry.HasPerm {
					continue
				}
				key := entry.File + "|" + entry.Method + "|" + entry.Path
				if reason, ok := routeExemptions[key]; ok {
					exempted = append(exempted, key)
					t.Logf("exempted %s: %s", key, reason)
					continue
				}
				t.Errorf("写路由 %s %s（%s）必须声明权限码；确有需要请登记 routeExemptions 并写理由", entry.Method, entry.Path, entry.File)
			}
		}
	}
	// 防空跑：这批模块的写路由本就有几十条，骤降说明扫描器与源码形态脱节
	if scanned < 40 {
		t.Errorf("扫描到 %d 条写路由，明显少于预期，扫描器可能已漂移", scanned)
	}
	// 防死条目：每个豁免都必须真实命中
	for key := range routeExemptions {
		found := false
		for _, got := range exempted {
			if got == key {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("豁免项 %s 未命中任何路由：路由表已变，请清理该条目", key)
		}
	}
}

// TestRoutePermScannerSelfTest 给扫描器喂合成源码：漏码写路由必须被抓到，
// 已挂码（含跨行续写、变量式 RequiredPermission）与注释形态不得误报。
func TestRoutePermScannerSelfTest(t *testing.T) {
	synthetic := `package api

func (x *X) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("", x.List),
		req.NewPost("", x.Save).RequiredPermissionCode("a:b:save"),
		// req.NewPost("/commented", x.Save),
		req.NewPut(":id", x.Update).
			Log(req.NewLogSaveI(imsg.LogUpd)).
			RequiredPermissionCode("a:b:save"),
		req.NewDelete(":id", x.Del).Log(req.NewLogSaveI(imsg.LogDel)),
		req.NewPost("/var", x.Var).RequiredPermission(permVar),
	}
	return req.NewConfs("x", reqs[:]...)
}
`
	entries := scanWriteRoutes("synthetic.go", synthetic)
	if len(entries) != 4 {
		t.Fatalf("期望抓到 4 条写路由，实际 %d 条", len(entries))
	}
	byPath := map[string]writeRouteEntry{}
	for _, e := range entries {
		byPath[e.Method+" "+e.Path] = e
	}
	if !byPath[`POST ""`].HasPerm {
		t.Error("同行已挂码却被判漏码，扫描器边界判定有误")
	}
	if !byPath[`PUT ":id"`].HasPerm {
		t.Error("跨行续写的权限码没被吸收进条目文本")
	}
	if !byPath[`POST "/var"`].HasPerm {
		t.Error("变量式 RequiredPermission 应视为已声明")
	}
	if byPath[`DELETE ":id"`].HasPerm {
		t.Error("漏码路由未被识别，门禁会静默失效")
	}
	if byPath[`DELETE ":id"`].Text != "" && strings.Contains(byPath[`DELETE ":id"`].Text, "commented") {
		t.Error("注释里的路由形态被当成注册行为")
	}
}
