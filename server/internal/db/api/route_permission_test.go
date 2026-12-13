package api

// db 模块写路由的权限码防回潮门禁（与 mongo/api/route_test.go 同一范式）。
//
// 新增写接口忘挂 RequiredPermissionCode 在生产上表现为「任何登录账号都能写」，
// 运行时不报错，只能在测试期按路由表源码逐条核对。豁免必须登记理由，且豁免项
// 必须真实命中路由表（防死条目）；扫描器自身用合成源码自测（防正则漂移空跑）。
//
// 运行：cd server && go test -count=1 -run 'TestDbMutatingRoutes|TestRouteScanner' ./internal/db/api/

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dbRouteExemptions 不声明静态权限码的写路由及其理由（键 = 文件|方法|路径）。
// 豁免口径：要么语义上不是写（只读解析/个人草稿），要么鉴权无法静态表达、
// 由 handler/应用层做资源可达或属主校验（对应断言在各 handler 的专项测试里）。
var dbRouteExemptions = map[string]string{
	`db.go|POST|":dbId/classify"`: "只读解析单条 SQL 的类型，不执行语句；资源可达由 GetDbConn 判定",

	`db_schema_diff.go|POST|"/schema-diff"`:           "两侧库各取一次连接，资源可达由 GetDbConn 内部校验（见文件头设计注释）",
	`db_schema_diff.go|POST|"/schema-baseline"`:       "Snapshot→GetDbConn 资源可达校验，与元数据入口同源不另设功能码",
	`db_schema_diff.go|POST|"/schema-baseline/check"`: "同 SaveBaseline，经 Snapshot→GetDbConn 校验",
	`db_schema_diff.go|DELETE|"/schema-baseline"`:     "handler 内 assertDbResourceAccess 显式校验",

	`db_session.go|POST|"/cancel-exec"`: "应用层按登记的 accountId 做属主校验，跨账号 execId 不可操作",

	`db_sql.go|POST|":dbId/sql"`:   "个人 SQL 工作区数据，按 CreatorId 属主隔离，非资源配置",
	`db_sql.go|DELETE|":dbId/sql"`: "同上，删除条件绑定当前登录账号",
}

type dbRouteEntry struct {
	File    string
	Method  string
	Path    string
	Text    string
	HasPerm bool
}

var dbMutatingRouteStart = regexp.MustCompile(`req\.New(Post|Put|Delete)\(\s*("[^"]*")`)

// dbReadRouteStart 读路由（GET）起始正则，同样捕获两个分组（方法名、路径）以复用同一扫描器
var dbReadRouteStart = regexp.MustCompile(`req\.(NewGet)\(\s*("[^"]*")`)

var dbRoutePermissionCodeRe = regexp.MustCompile(`RequiredPermissionCode\(\s*"([^"]+)"`)

// scanDbRoutes 按给定起始正则逐条提取路由声明的完整文本（含跨行链式调用），
// 以括号配平界定条目边界——sql-draft 等路由的权限码写在续行上，按单行扫描会误报。
func scanDbRoutes(start *regexp.Regexp, file, source string) []dbRouteEntry {
	var entries []dbRouteEntry
	lines := strings.Split(source, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		// 注释里引用的路由形态不是注册行为
		if strings.HasPrefix(line, "//") {
			continue
		}
		m := start.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := line
		depth := strings.Count(text, "(") - strings.Count(text, ")")
		// 条目边界 = 括号配平 且 链式调用已结束：续行可能以 . 开头（首行括号已配平），
		// 也可能首行以 . 结尾等待续行，两种形态都要继续吸收
		for i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if depth <= 0 && !strings.HasSuffix(text, ".") && !strings.HasPrefix(next, ".") {
				break
			}
			i++
			text += " " + next
			depth += strings.Count(next, "(") - strings.Count(next, ")")
		}
		entries = append(entries, dbRouteEntry{
			File:    file,
			Method:  dbRouteMethod(m[1]),
			Path:    m[2],
			Text:    text,
			HasPerm: strings.Contains(text, "RequiredPermissionCode("),
		})
	}
	return entries
}

// dbRouteMethod 归一正则捕获的方法名：写路由捕获 Post/Put/Delete，读路由捕获 NewGet
func dbRouteMethod(captured string) string {
	if captured == "NewGet" {
		return "GET"
	}
	return strings.ToUpper(captured)
}

func scanDbMutatingRoutes(file, source string) []dbRouteEntry {
	return scanDbRoutes(dbMutatingRouteStart, file, source)
}

func scanDbReadRoutes(file, source string) []dbRouteEntry {
	return scanDbRoutes(dbReadRouteStart, file, source)
}

// dbRoutesOf 收集本包全部路由声明（跳过测试文件与无 ReqConfs 的文件）
func dbRoutesOf(t *testing.T, scan func(file, source string) []dbRouteEntry) []dbRouteEntry {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	entries := make([]dbRouteEntry, 0, 64)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		require.NoError(t, err)
		if !strings.Contains(string(src), "ReqConfs()") {
			continue
		}
		entries = append(entries, scan(file, string(src))...)
	}
	return entries
}

// dbRoutePermissionCode 从路由声明文本里取出权限码字面值
func dbRoutePermissionCode(text string) (string, bool) {
	m := dbRoutePermissionCodeRe.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func TestDbMutatingRoutesDeclarePermission(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)

	var exempted []string
	scanned := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		require.NoError(t, err)
		if !strings.Contains(string(src), "ReqConfs()") {
			continue
		}
		for _, entry := range scanDbMutatingRoutes(file, string(src)) {
			scanned++
			if entry.HasPerm {
				continue
			}
			key := entry.File + "|" + entry.Method + "|" + entry.Path
			if reason, ok := dbRouteExemptions[key]; ok {
				exempted = append(exempted, key)
				t.Logf("exempted %s: %s", key, reason)
				continue
			}
			t.Errorf("mutating route %s %s (%s) must declare a permission code", entry.Method, entry.Path, entry.File)
		}
	}
	require.Greater(t, scanned, 30, "扫描到的写路由数量异常偏少，扫描器可能已漂移")

	// 防空跑：白名单每一项都必须真实命中，避免豁免项随重构演变成死条目
	for key := range dbRouteExemptions {
		assert.Contains(t, exempted, key, "exemption %s matched nothing, route table changed without updating this test", key)
	}
}

// TestDbSaveAndCopyTablePermissionLiterals 两个曾漏码的入口把权限码字面值钉死：
// 前端 InstanceList.vue 按 db:save 门控保存、复制表与编辑器/导入同档 db:sqlscript:run。
func TestDbSaveAndCopyTablePermissionLiterals(t *testing.T) {
	src, err := os.ReadFile("db.go")
	require.NoError(t, err)
	entries := scanDbMutatingRoutes("db.go", string(src))

	for _, entry := range entries {
		switch entry.Path {
		case `""`:
			if entry.Method == "POST" {
				assert.Contains(t, entry.Text, `RequiredPermissionCode("db:save")`,
					"保存数据库必须与删除/前端门控同一权限码")
			}
		case `":dbId/copy-table"`:
			assert.Contains(t, entry.Text, `RequiredPermissionCode("db:sqlscript:run")`,
				"复制表是 DDL/写库，必须与 SQL 编辑器/数据导入同一权限码")
			assert.Contains(t, entry.Text, "Log(", "写操作必须审计留痕")
		}
	}
}

// TestRouteScannerSelfTest 给扫描器喂合成源码：无码写路由必须被抓到、
// 有码（含跨行续写）与注释中的路由形态必须不误报。扫描式失配时本用例先红。
func TestRouteScannerSelfTest(t *testing.T) {
	synthetic := `package api
func (d *X) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewPost("", d.Save),
		req.NewPost("/coded", d.Save).RequiredPermissionCode("x:save"),
		req.NewPost("/multiline", d.Save).
			Log(req.NewLogSaveI(1)).
			RequiredPermissionCode("x:save"),
		// req.NewPost("/commented", d.Save),
		req.NewGet("/read", d.Get),
		req.NewDelete("/del", d.Del).RequiredPermissionCode("x:del"),
	}
	return req.NewConfs("/x", reqs[:]...)
}`
	entries := scanDbMutatingRoutes("synthetic.go", synthetic)
	require.Len(t, entries, 4, "GET 与注释行不得计入写路由")

	var missing []string
	for _, e := range entries {
		if !e.HasPerm {
			missing = append(missing, e.Path)
		}
	}
	assert.Equal(t, []string{`""`}, missing, "只有无码写路由应被标记")
}

// dbManagementPermissionCodes 管理档权限码：代表「配置/管理类能力」，不该出现在浏览型读路由上。
//
// 读接口挂管理码的真实失效形态：资源树「展开库列表」「悬浮实例行看详情」这类入口在前端没有
// v-auth 门控（UI 认为人人可浏览），后端返回 501 又被请求层统一 router.push('/401')，
// 于是只读账号看到的现象是「资源都分配给我了，页面却整个进不去」。
// 两层职责各自单一：功能码管「能不能用这类能力」，能碰哪个资源由标签路径把关。
var dbManagementPermissionCodes = map[string]bool{"db:save": true}

// dbAdminCodedReadRoutes 确实该挂管理档的读路由及理由（键 = 文件|方法|路径）。
// 登记口径：要么返回凭据原文，要么唯一调用入口在前端就按同一码门控（前后端同档）。
var dbAdminCodedReadRoutes = map[string]string{
	`db_instance.go|GET|":instanceId"`:    "GetInstance 回显实例凭证口令原文",
	`db_ai_term.go|GET|"/ai-terms"`:       "AI 术语配置面板，入口按钮 v-auth='db:save'（DbTablesOp.vue）",
	`db_column_acl.go|GET|"/column-acls"`: "列级权限配置面板，入口按钮 v-auth='db:save'",
	`db_table_acl.go|GET|"/table-acls"`:   "表级访问控制配置面板，入口按钮 v-auth='db:save'",
	`db_mask.go|GET|"/mask-rules"`:        "脱敏规则配置面板，handler 内另有 requireAdmin 双重把关",
	`db_mask.go|GET|"/mask-columns"`:      "脱敏列标签配置面板，handler 内另有 requireAdmin 双重把关",
}

// dbBrowseReadRouteCodes 浏览链路读路由必须挂的查看档权限码（键同上）。
// 钉住字面值而不是只判「不等于 db:save」：让「顺手把读接口提到管理档」直接变红。
var dbBrowseReadRouteCodes = map[string]string{
	`db_instance.go|GET|"/databases/:ac"`:          "db:base",
	`db_instance.go|GET|":instanceId/server-info"`: "db:base",
}

// TestDbReadRoutesDoNotRequireManagementCode 读路由不得挂管理档权限码，例外必须逐条登记理由。
func TestDbReadRoutesDoNotRequireManagementCode(t *testing.T) {
	coded := 0
	matched := make(map[string]bool, len(dbAdminCodedReadRoutes))
	for _, entry := range dbRoutesOf(t, scanDbReadRoutes) {
		code, ok := dbRoutePermissionCode(entry.Text)
		if !ok {
			continue
		}
		coded++
		if !dbManagementPermissionCodes[code] {
			continue
		}
		key := entry.File + "|" + entry.Method + "|" + entry.Path
		reason, exempt := dbAdminCodedReadRoutes[key]
		if !exempt {
			t.Errorf("read route GET %s (%s) 挂了管理档权限码 %q：浏览型读接口应挂查看档，"+
				"确属管理能力的请在 dbAdminCodedReadRoutes 登记理由", entry.Path, entry.File, code)
			continue
		}
		matched[key] = true
		t.Logf("exempted %s: %s", key, reason)
	}

	// 防空跑：正则漂移到一条带码 GET 都提不出时，本用例必须自己先红
	require.Greater(t, coded, 5, "带权限码的 GET 路由数量异常偏少，扫描器可能已漂移")

	// 防空转豁免：白名单每一项必须真实命中路由表
	for key := range dbAdminCodedReadRoutes {
		assert.Contains(t, matched, key, "exemption %s matched nothing, route table changed without updating this test", key)
	}
}

// TestDbBrowseReadRoutesUseViewCode 把浏览链路两条读接口的权限码字面值钉死：
// 它们分别由「展开数据库列表节点」与「悬浮实例行详情气泡」触发，前端无 v-auth 门控。
func TestDbBrowseReadRoutesUseViewCode(t *testing.T) {
	entries := dbRoutesOf(t, scanDbReadRoutes)
	for key, want := range dbBrowseReadRouteCodes {
		var found *dbRouteEntry
		for i, entry := range entries {
			if entry.File+"|"+entry.Method+"|"+entry.Path == key {
				found = &entries[i]
				break
			}
		}
		require.NotNil(t, found, "浏览链路读路由 %s 已不存在：路由改名/删除时必须同步本用例，不留死条目", key)

		code, ok := dbRoutePermissionCode(found.Text)
		require.True(t, ok, "浏览链路读路由 %s 必须声明权限码", key)
		assert.Equal(t, want, code, "浏览链路读路由 %s 的权限码档位被改动", key)
	}
}
