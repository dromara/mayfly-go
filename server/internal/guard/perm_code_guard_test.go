package guard

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 前后端权限码一致性门禁：前端拿来挡按钮/入口的码，后端必须真的有强制点。
//
// 为什么需要：界面用 v-auth 挡了、后端接口却不校验，或界面挡的是已废弃旧码的失配，
// 静态类型检查与构建全绿，只有拿非 admin 账号点一次才暴露，而且两种方向都坏：
// （mongo:save、milvus:save/del、db:transfer:files、account:changeStatus 等都曾命中）
//   - 后端不校验 → 按钮挡住了，直连接口照样能写（假安全）；
//   - 前后端不同码 → 授了新码的人看不到入口（功能坏），只授旧码的人点了吃 501（越权感）。
//
// 入口档（xxx:base / resource:base / db:exec / ai:chat）按设计只用于导航与入口显隐，数据接口靠
// 「登录 + 标签可达」收敛，不要求后端强制点；这类码必须逐条登记理由，且理由条目必须真实命中前端引用
// （防重构后留下死条目）。扫描器自身用合成源码自测，防正则漂移导致空跑。
//
// 运行：cd server && go test -count=1 -run 'TestFrontendPermissionCodes|TestPermCodeScannerSelfTest' ./internal/guard/

// entryOnlyCodes 只作导航/入口显隐的权限码 → 为什么后端不需要强制点。
var entryOnlyCodes = map[string]string{
	"ai:chat":        "AI 助手入口显隐；对话本身走 WS 路由，其鉴权在 chat_ws 内按连接级判定",
	"db:exec":        "「数据操作」行内入口显隐；实际读写另有 db:sqlscript:run / db:save 等细档强制点",
	"flow:task:base": "首页待办面板与工单入口显隐；工单数据接口按登录账号过滤属主，非角色码可绕过",
	"milvus:base":    "Milvus 实例入口显隐；数据面写操作已按 milvus:data:save/del 强制",
	"mongo:base":     "MongoDB 实例入口显隐；数据面已按 mongodoc 的 data/ddl/cmd 分档强制",
	"mq:kafka:base":  "Kafka 实例入口显隐；主题与消费操作已按 kafka:topic:* 强制",
	"redis:data":     "Redis 数据操作入口显隐；写删已按 redis:data:save/del 强制",
	"redis:base":     "Redis 实例入口显隐；数据面写删已按 redis:data:save/del 强制",
	"resource:base":  "资源列表/概览入口显隐；资源数据本身由标签可达与 resource:<key>:save/del 收敛",
	"flow:base":      "流程列表/发起流程入口显隐；流程定义写操作由 flow:procdef:save/del 强制，流程实例接口按登录账号归属校验",
}

const (
	// permCodeSegment 权限码单段：允许大写（camelCase），如 role:saveResources / alert:notifyPolicy:save
	permCodeSegment = `[A-Za-z0-9_]+`
	// permCodeMulti 多段权限码（至少一个冒号）
	permCodeMulti = `[a-z][A-Za-z0-9_]*(?::` + permCodeSegment + `)+`
	// permCodeSingle 单段权限码（resource / container / role / account / syslog）；
	// 仅用于 v-auth / hasPerm / perm 等明确 RBAC 上下文，避免把配置字段 permission: 'all' 误当权限码
	permCodeSingle = `[a-z][a-z0-9_]+`
	permCodeAny    = `(?:` + permCodeMulti + `|` + permCodeSingle + `)`
)

var (
	// fePermAttrRe 模板里的 v-auth 指令（两种引号写法；含 -all / -disabled 变体）
	fePermAttrRe = regexp.MustCompile(`v-auth(?:-all|-disabled)?="'(` + permCodeAny + `)'"`)
	fePermAttr2  = regexp.MustCompile(`v-auth(?:-all|-disabled)?='(` + permCodeAny + `)'`)
	// fePermPropRe 声明式动作/入口配置里的权限码字段（perm/permission）：限多段码，避开 config permission: 'all'
	fePermPropRe      = regexp.MustCompile(`(?:perm|permission):\s*'(` + permCodeMulti + `)'`)
	fePermObjSingleRe = regexp.MustCompile(`\bperm:\s*'(` + permCodeAny + `)'`)
	// feHasPermRe 命令式判定
	feHasPermRe = regexp.MustCompile(`hasPerms?\(\s*'(` + permCodeAny + `)'`)
	// feWithPermRe 右键菜单等命令式注册
	feWithPermRe = regexp.MustCompile(`withPermission\(\s*'(` + permCodeAny + `)'`)
	// feCreateIntentRe 首页/流程页「新建」意图入口
	feCreateIntentRe = regexp.MustCompile(`useCreateIntent\(\s*'(` + permCodeAny + `)'`)
	// fePermConstRe 独立权限常量（TMPL_READ_PERM / PERM_DATA_SAVE 等）
	fePermConstRe = regexp.MustCompile(`(?:export\s+)?(?:const|let|var)\s+\w*[Pp][Ee][Rr][Mm]\w*\s*=\s*'(` + permCodeMulti + `)'`)
	// fePermsBlockRe perms / XXX_PERM 常量对象块（模块统一登记权限码的地方）；多行与单行两种写法都要认，
	// 否则单行写法会让整组码漏检，门禁形同虚设；支持 `} as const;` 写法
	fePermsBlockRe   = regexp.MustCompile(`(?s)\b(?:perms|\w*[Pp][Ee][Rr][Mm]\w*)\s*=\s*\{(.+?)\}\s*(?:as const)?\s*;`)
	fePermsOneLineRe = regexp.MustCompile(`\b(?:perms|\w*[Pp][Ee][Rr][Mm]\w*)\s*=\s*\{([^}\n]*)\}`)
	fePermsValRe     = regexp.MustCompile(`:\s*'(` + permCodeAny + `)'`)
	// fePermArrRe permissions: ['code', ...] 形式的入口权限数组（如首页快捷动作）
	fePermArrRe = regexp.MustCompile(`permissions:\s*\[([^\]]*)\]`)
	feStrLitRe  = regexp.MustCompile(`'([^']+)'`)
	// permCodeLikeRe 校验提取出的字面量确实像权限码
	permCodeLikeRe = regexp.MustCompile(`^` + permCodeAny + `$`)

	// 后端强制点的五种形态：路由声明式、路由声明式（变量权限对象）、handler 内命令式、
	// manifest/常量表登记与变量赋值（运行时传给强制点）
	beEnforceRes = []*regexp.Regexp{
		regexp.MustCompile(`RequiredPermissionCode\(\s*"(` + permCodeAny + `)"`),
		regexp.MustCompile(`req\.NewPermission\(\s*"(` + permCodeAny + `)"`),
		regexp.MustCompile(`requirePerm(?:ission)?\(rc,\s*"(` + permCodeAny + `)"`),
		regexp.MustCompile(`(?m)^\s*(?:PermSave|PermDelete|PermView)\s*:\s*"(` + permCodeAny + `)"`),
		regexp.MustCompile(`(?m)^\s*(?:const\s+|var\s+)?\w*[Pp][Ee][Rr][Mm]\w*\s*(?::=|=)\s*"(` + permCodeAny + `)"`),
		// 按请求动态返回的码（如 ES 代理按「动词+路径」分级），只认权限相关文件里的 return
		regexp.MustCompile(`(?m)^\s*return\s+"(` + permCodeAny + `)"`),
	}
)

// collectFrontendPermCodes 收集前端用于门禁的权限码（v-auth / perm / hasPerm / perms 常量块）。
func collectFrontendPermCodes(t *testing.T) map[string][]string {
	t.Helper()
	root := filepath.Join(serverRoot(t), "..", "frontend", "src")
	out := map[string][]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".vue" && ext != ".ts" {
			return nil
		}
		base := filepath.Base(path)
		if strings.HasSuffix(base, "_test.ts") || strings.Contains(path, string(filepath.Separator)+"__tests__"+string(filepath.Separator)) {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(src)
		add := func(code string) {
			rel, relErr := filepath.Rel(filepath.Join(serverRoot(t), ".."), path)
			if relErr != nil {
				rel = path
			}
			out[code] = append(out[code], filepath.ToSlash(rel))
		}
		for _, m := range fePermAttrRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range fePermAttr2.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range fePermPropRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range fePermObjSingleRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range feHasPermRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range feWithPermRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range feCreateIntentRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, m := range fePermConstRe.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
		for _, arr := range fePermArrRe.FindAllStringSubmatch(text, -1) {
			for _, lit := range feStrLitRe.FindAllStringSubmatch(arr[1], -1) {
				if permCodeLikeRe.MatchString(lit[1]) {
					add(lit[1])
				}
			}
		}
		blocks := fePermsBlockRe.FindAllStringSubmatch(text, -1)
		for _, one := range fePermsOneLineRe.FindAllStringSubmatch(text, -1) {
			blocks = append(blocks, []string{one[0], one[1]})
		}
		for _, blk := range blocks {
			for _, m := range fePermsValRe.FindAllStringSubmatch(blk[1], -1) {
				add(m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫描前端权限码失败: %v", err)
	}
	return out
}

// stripLineComments 去掉整行注释与行尾注释。
//
// 路由表里常会留下「曾经有这个码、后来摘掉了」的注释行，不去掉就会把注释当成强制点，
// 让门禁对已失效的码误判为仍然生效。
func stripLineComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if idx := strings.Index(l, "//"); idx >= 0 {
			lines[i] = l[:idx]
		}
	}
	return strings.Join(lines, "\n")
}

// collectBackendPermCodes 收集后端所有强制点引用的权限码。
func collectBackendPermCodes(t *testing.T) map[string]bool {
	t.Helper()
	root := filepath.Join(serverRoot(t), "internal")
	out := map[string]bool{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := stripLineComments(string(src))
		for _, re := range beEnforceRes {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				out[m[1]] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫描后端权限码失败: %v", err)
	}
	return out
}

func TestFrontendPermissionCodesEnforced(t *testing.T) {
	fe := collectFrontendPermCodes(t)
	be := collectBackendPermCodes(t)

	// 防空跑：两侧都必须扫到相当数量，骤降说明正则与源码形态脱节
	if len(fe) < 60 {
		t.Fatalf("前端权限码仅扫到 %d 个，扫描器可能已漂移", len(fe))
	}
	if len(be) < 100 {
		t.Fatalf("后端强制点权限码仅扫到 %d 个，扫描器可能已漂移", len(be))
	}

	var used []string
	for code, files := range fe {
		if be[code] {
			continue
		}
		if _, ok := entryOnlyCodes[code]; ok {
			used = append(used, code)
			continue
		}
		t.Errorf("前端权限码 %s（%s）在后端没有任何强制点：要么补 RequiredPermissionCode，要么若确为入口档请登记 entryOnlyCodes 并写理由",
			code, strings.Join(files[:min(len(files), 2)], ", "))
	}

	// 防死条目：登记的入口档码必须真的被前端使用
	for code := range entryOnlyCodes {
		if _, ok := fe[code]; !ok {
			t.Errorf("entryOnlyCodes 登记的 %s 已无前端引用，请清理该条目", code)
		}
	}
	t.Logf("前端门禁码 %d 个，其中入口档豁免 %d 个", len(fe), len(used))
}

// TestPermCodeScannerSelfTest 给扫描器喂合成源码，确认强制点与前端引用形态都能被抓到，
// 且注释里的码不会被当成引用点（否则门禁会因误判而形同虚设）。
func TestPermCodeScannerSelfTest(t *testing.T) {
	goSrc := `package api
const PermFoo = "x:foo"
const basePermCode = "x:camelCode"
var perms = []any{
	req.NewPost("", h.Save).RequiredPermissionCode("x:bar"),
	req.NewPut(":id", h.Upd).RequiredPermission(req.NewPermission("x:baz")),
}
func requireIt(rc *req.Ctx) { requirePermission(rc, "x:qux") }
func classify(m string) string {
	switch m {
	case "DELETE":
		return "x:del"
	}
	return ""
}
// req.NewGet("", h.List).RequiredPermissionCode("x:commented")
`
	found := map[string]bool{}
	for _, re := range beEnforceRes {
		for _, m := range re.FindAllStringSubmatch(stripLineComments(goSrc), -1) {
			found[m[1]] = true
		}
	}
	for _, want := range []string{"x:foo", "x:camelCode", "x:bar", "x:baz", "x:qux", "x:del"} {
		if !found[want] {
			t.Errorf("后端强制点形态 %s 未被识别，门禁会漏判", want)
		}
	}
	if found["x:commented"] {
		t.Error("注释里的路由形态被当成强制点，会产生误报")
	}

	feSrc := `<template>
	<el-button v-auth="'y:btn'" />
	<el-button v-auth="'role:saveResources'" />
</template>
<script lang="ts">
const perms = { save: 'y:save', del: 'y:del' };
const TMPL_READ_PERM = 'y:tmpl:base';
const FILE_PERM = {
    write: 'y:file:write',
    rm: 'y:file:rm',
} as const;
const cols = [{ key: 'a', perm: 'y:perm' }, { key: 'b', perm: 'alert:notifyPolicy:save' }];
const single = [{
    perm: 'container',
}];
const ok = hasPerm('y:has');
const ok2 = hasPerm('resource');
ctx.withPermission('y:with');
useCreateIntent('y:intent', () => {});
const actions = [{ permissions: ['y:arr'] }];
</script>`
	got := map[string]bool{}
	type matcher struct {
		re *regexp.Regexp
		i  int
	}
	matchers := []matcher{
		{fePermAttrRe, 1}, {fePermAttr2, 1}, {fePermPropRe, 1}, {fePermObjSingleRe, 1},
		{feHasPermRe, 1}, {feWithPermRe, 1}, {feCreateIntentRe, 1}, {fePermConstRe, 1},
	}
	for _, m := range matchers {
		for _, hit := range m.re.FindAllStringSubmatch(feSrc, -1) {
			got[hit[m.i]] = true
		}
	}
	for _, arr := range fePermArrRe.FindAllStringSubmatch(feSrc, -1) {
		for _, lit := range feStrLitRe.FindAllStringSubmatch(arr[1], -1) {
			got[lit[1]] = true
		}
	}
	for _, blk := range append(fePermsBlockRe.FindAllStringSubmatch(feSrc, -1), fePermsOneLineRe.FindAllStringSubmatch(feSrc, -1)...) {
		for _, m := range fePermsValRe.FindAllStringSubmatch(blk[1], -1) {
			got[m[1]] = true
		}
	}
	for _, want := range []string{"y:btn", "role:saveResources", "y:save", "y:del", "y:tmpl:base", "y:file:write", "y:file:rm", "y:perm", "alert:notifyPolicy:save", "container", "y:has", "resource", "y:with", "y:intent", "y:arr"} {
		if !got[want] {
			t.Errorf("前端门禁形态 %s 未被识别", want)
		}
	}
}
