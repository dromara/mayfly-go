package archguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 架构守卫：把「只有人肉审查才会发现」的分层约束变成可执行门禁。
//
// 规则不设例外、不设允许清单：存量违规已全部改掉，因此这里是无条件断言。留一份
// 「已知违规文件列表」等于把债务制度化——它只会在某天被顺手加一行，而加进去的那一行永远不会被还。
// 新增违规直接红；确有需要放宽时必须改本文件并由评审承担后果。

// mustHaveTests 这些包必须存在测试文件：基座一旦没有回归用例，修过的缺陷会静默回流
var mustHaveTests = []string{
	"pkg/base",
	"pkg/gormx",
	"pkg/model",
	"pkg/contextx",
}

func serverRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("unable to locate the module root (go.mod) from the test working directory")
		}
		dir = parent
	}
}

func goFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "node_modules" || name == ".git" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk go files failed: %v", err)
	}
	return files
}

func isTestFile(path string) bool {
	return strings.HasSuffix(path, "_test.go")
}

func codeLines(content string) []string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			lines[i] = ""
		}
	}
	return lines
}

// TestNoGlobalDbOutsideGormx 全局连接只能由 gormx 的会话层读取，starter 是唯一赋值点。
//
// 一旦别处拿 global.Db 读写，就同时绕过了三件事：ctx 上的事务传播（事务内写入落到另一条连接）、
// 审计填充、软删过滤。规则区分两种用法而不是整体放行 starter：赋值一次是必要的，读取永远是逃逸
func TestNoGlobalDbOutsideGormx(t *testing.T) {
	root := serverRoot(t)
	var violations []string

	for _, dir := range []string{"pkg", "internal", "migration"} {
		for _, path := range goFiles(t, filepath.Join(root, dir)) {
			rel := mustRel(root, path)
			if isTestFile(path) {
				continue
			}
			// 会话层读取全局连接是它唯一的职责所在
			if strings.HasPrefix(rel, "pkg/gormx/") {
				continue
			}
			for i, line := range codeLines(readFile(t, path)) {
				if !strings.Contains(line, "global.Db") {
					continue
				}
				// 赋值语句只允许出现在启动装配处
				if strings.Contains(line, "global.Db =") && rel == "pkg/starter/starter.go" {
					continue
				}
				violations = append(violations, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.TrimSpace(line)))
			}
		}
	}

	assertNoViolations(t, "全局连接不得在 gormx 之外被使用：写库请用 gormx.DB(ctx)，事务经 ctx 传播；global.Db 仅允许 pkg/starter/starter.go 赋值一次", violations)
}

// TestBusinessLayersDontTouchOrm 应用层与接口层不得依赖 ORM，也不得拼裸 SQL。
//
// 出现这种依赖说明基座缺能力：本轮就是这样长出 7 处裸 SQL 与手写表名的。要么补基座入口
// （Patch/Exists/声明式 Join），要么明确记为债务并加进允许清单，不能放任扩散
func TestBusinessLayersDontTouchOrm(t *testing.T) {
	root := serverRoot(t)
	lazyMarkers := []string{".Raw(", "ExecBySQL(", "SelectBySQL(", "global.Db"}
	var violations []string

	for _, dir := range []string{"application", "api"} {
		err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel := mustRel(root, path)
			if !strings.Contains(rel, "/"+dir+"/") || !strings.HasSuffix(rel, ".go") || isTestFile(path) {
				return nil
			}
			if imported(path, "gorm.io/gorm") {
				violations = append(violations, rel+": imports gorm.io/gorm")
			}
			for i, line := range codeLines(readFile(t, path)) {
				for _, marker := range lazyMarkers {
					if strings.Contains(line, marker) {
						violations = append(violations, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.TrimSpace(line)))
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s failed: %v", dir, err)
		}
	}

	assertNoViolations(t, "application/api 层不得出现 ORM 依赖或裸 SQL，请改用基座入口", violations)
}

// TestNoContextTODOInBusiness 业务层不得用 context.TODO() 写库。
//
// 无上下文的写入既拿不到登录账号（创建人/修改人退化成系统账号），也拿不到 traceId，
// 事后无法归因。请求内请用请求 ctx，请求结束后继续跑的后台动作请用 contextx.Detach
func TestNoContextTODOInBusiness(t *testing.T) {
	root := serverRoot(t)
	var violations []string

	for _, path := range goFiles(t, filepath.Join(root, "internal")) {
		rel := mustRel(root, path)
		if isTestFile(path) {
			continue
		}
		for i, line := range codeLines(readFile(t, path)) {
			if strings.Contains(line, "context.TODO()") {
				violations = append(violations, fmt.Sprintf("%s:%d", rel, i+1))
			}
		}
	}

	assertNoViolations(t, "业务层写库必须带上下文：请求内用请求 ctx，后台动作用 contextx.Detach", violations)
}

// TestCorePackagesHaveTests 基座包必须有测试文件。
//
// 这三层此前一个测试都没有，是本轮十几个静默正确性缺陷能长期存在的直接原因
func TestCorePackagesHaveTests(t *testing.T) {
	root := serverRoot(t)
	var violations []string

	for _, pkg := range mustHaveTests {
		dir := filepath.Join(root, pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			violations = append(violations, pkg+": directory missing")
			continue
		}
		found := false
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), "_test.go") {
				found = true
				break
			}
		}
		if !found {
			violations = append(violations, pkg+": no *_test.go")
		}
	}

	assertNoViolations(t, "基座包必须有回归用例", violations)
}

// txReadEntries 事务闭包内的读必须使用事务 ctx 的基座/仓储入口方法名。
//
// 读走哪条连接只由首参 ctx 决定。事务闭包内传 context.Background()/context.TODO() 或外层请求 ctx
// 会落到连接池的另一条连接：看不到本事务尚未提交的写入（查重、差异比较、引用校验按旧数据放行），
// 事务占着连接不放时还会排队等连接，单连接配置下直接挂死。两种后果都不报错，只能由守卫固定。
var txReadEntries = map[string]bool{
	"GetById": true, "GetByIds": true, "GetByCond": true,
	"SelectById": true, "SelectByIds": true, "SelectByCond": true,
	"SelectOneByCond": true, "SelectModelByCond": true, "SelectByQuery": true,
	"ListByCond": true, "ListByCondToAny": true, "PageByCond": true,
	"CountByCond": true, "Exists": true, "CursorByCond": true,
	"SelectByCondWithOffset": true, "SelectByCondToAny": true, "PageQuery": true,
}

// TestTxClosureReadsUseTxCtx 事务闭包内的基座读必须传入事务闭包提供的那条 ctx。
//
// 基座读入口已统一为 ctx 首参（pkg/base、pkg/gormx 不再提供 *Ctx 重复入口），读走哪条连接完全
// 取决于首参。事务闭包内若传 context.Background()/context.TODO() 或外层请求 ctx，读会绕过事务
// 连接：既读不到本事务尚未提交的写入，也会在事务占满连接池时等不到空闲连接。
//
// 事务闭包内登记的「提交后动作」（AfterCommit / RunAfterCommit）闭包不算违规：它在事务提交
// 之后执行，动作 ctx 也已脱事务绑定，此时去连接池读是正确姿势
func TestTxClosureReadsUseTxCtx(t *testing.T) {
	root := serverRoot(t)
	var violations []string

	for _, path := range goFiles(t, filepath.Join(root, "internal")) {
		if isTestFile(path) {
			continue
		}
		rel := mustRel(root, path)
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s failed: %v", rel, err)
		}
		walkTxClosures(file, nil, func(call *ast.CallExpr, name string) {
			violations = append(violations, fmt.Sprintf("%s:%d: %s 在事务闭包内未传事务 ctx（读走连接池，看不到本事务未提交写入）",
				rel, fset.Position(call.Pos()).Line, name))
		})
	}

	assertNoViolations(t, "事务闭包内的读必须使用事务 ctx：把读移到事务之前，或把闭包提供的事务 ctx 传给读入口", violations)
}

// TestBaseReadEntriesCtxFirst 基座读入口必须以 ctx 为首参，且不得恢复 *Ctx 重复变体。
//
// 同义入口并存时调用方可以无感知地选到不带 ctx 的那条，事务内读到旧数据/占满连接池的问题
// 会重新出现。因此统一为 ctx 首参，且 pkg/base、pkg/gormx 不得再出现 GetByIdCtx 这类变体
func TestBaseReadEntriesCtxFirst(t *testing.T) {
	root := serverRoot(t)
	entryNames := []string{
		"GetById", "GetByIds", "GetByCond", "ListByCondToAny", "ListByCond",
		"PageByCond", "CountByCond", "Exists", "CursorByCond",
		"SelectByCondToAny", "SelectByCond", "SelectByCondWithOffset",
		"SelectBySQL", "PageQuery", "GenGdb",
	}
	entries := make(map[string]bool, len(entryNames))
	for _, name := range entryNames {
		entries[name] = true
	}
	var violations []string

	for _, pkg := range []string{"pkg/base", "pkg/gormx"} {
		for _, path := range goFiles(t, filepath.Join(root, pkg)) {
			if isTestFile(path) {
				continue
			}
			rel := mustRel(root, path)
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s failed: %v", rel, err)
			}
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				name := fd.Name.Name
				if base, has := strings.CutSuffix(name, "Ctx"); has && entries[base] {
					violations = append(violations, fmt.Sprintf("%s:%d: 不得提供 *Ctx 重复读入口 %s", rel, fset.Position(fd.Pos()).Line, name))
				}
				if entries[name] && fd.Name.IsExported() && !firstParamIsContext(fd.Type) {
					violations = append(violations, fmt.Sprintf("%s:%d: 读入口 %s 必须以 context.Context 为首参", rel, fset.Position(fd.Pos()).Line, name))
				}
			}
		}
	}

	assertNoViolations(t, "基座读入口统一以 ctx 为首参，不得恢复 *Ctx 重复变体：事务连接只经首参 ctx 传播", violations)
}

func firstParamIsContext(ft *ast.FuncType) bool {
	if ft.Params == nil || len(ft.Params.List) == 0 {
		return false
	}
	sel, ok := ft.Params.List[0].Type.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "context" && sel.Sel.Name == "Context"
}

// walkTxClosures 遍历节点，在 Tx/TxWith 闭包内以 txParams 记录事务 ctx 参数名并检查基座读
func walkTxClosures(node ast.Node, txParams []string, report func(*ast.CallExpr, string)) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if isTxCall(x) {
				for _, arg := range x.Args {
					if lit, ok := arg.(*ast.FuncLit); ok {
						next := txParams
						if p := funcLitCtxParam(lit); p != "" && p != "_" {
							next = append(append([]string(nil), txParams...), p)
						}
						walkTxClosures(lit.Body, next, report)
					} else {
						walkTxClosures(arg, txParams, report)
					}
				}
				return false
			}
			if isAfterCommitCall(x) {
				for _, arg := range x.Args {
					if _, isLit := arg.(*ast.FuncLit); !isLit {
						walkTxClosures(arg, txParams, report)
					}
				}
				return false
			}
			if len(txParams) > 0 {
				if name := readEntryName(x); name != "" && (len(x.Args) == 0 || !exprRefsAny(x.Args[0], txParams)) {
					report(x, name)
				}
			}
		case *ast.FuncLit:
			walkTxClosures(x.Body, txParams, report)
			return false
		}
		return true
	})
}

// TestTxClosureReadGuardCatchesNonTxCtx 守卫自检：事务闭包内传非事务 ctx 的读必须被报告，
// 传入闭包 txCtx 的读与 AfterCommit 闭包内的读不得误报
func TestTxClosureReadGuardCatchesNonTxCtx(t *testing.T) {
	src := `package p
func f(ctx context.Context, repo any) {
	_ = base.Tx(ctx, func(txCtx context.Context) error {
		_, _ = repo.GetById(context.Background(), 1)
		_, _ = repo.GetById(txCtx, 2)
		_ = base.AfterCommit(txCtx, func() error {
			_, _ = repo.GetById(context.Background(), 3)
			return nil
		})
		return nil
	})
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "probe.go", src, 0)
	if err != nil {
		t.Fatalf("parse probe source: %v", err)
	}
	var got []string
	walkTxClosures(file, nil, func(call *ast.CallExpr, name string) {
		got = append(got, fmt.Sprintf("%s:%d", name, fset.Position(call.Pos()).Line))
	})
	if len(got) != 1 || !strings.HasPrefix(got[0], "GetById:") {
		t.Fatalf("want exactly the context.Background() read reported, got %v", got)
	}
}

func isTxCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && (sel.Sel.Name == "Tx" || sel.Sel.Name == "TxWith")
}

func isAfterCommitCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fun.Sel.Name == "AfterCommit" || fun.Sel.Name == "RunAfterCommit"
	case *ast.Ident:
		return fun.Name == "AfterCommit" || fun.Name == "RunAfterCommit"
	}
	return false
}

func funcLitCtxParam(lit *ast.FuncLit) string {
	if lit.Type.Params == nil || len(lit.Type.Params.List) == 0 {
		return ""
	}
	first := lit.Type.Params.List[0]
	if len(first.Names) == 0 {
		return ""
	}
	return first.Names[0].Name
}

func readEntryName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if txReadEntries[fun.Sel.Name] {
			return fun.Sel.Name
		}
	case *ast.Ident:
		if txReadEntries[fun.Name] {
			return fun.Name
		}
	}
	return ""
}

func exprRefsAny(expr ast.Expr, names []string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			for _, name := range names {
				if id.Name == name {
					found = true
					return false
				}
			}
		}
		return !found
	})
	return found
}

// matchingBrace 从 open 处的左花括号起配对，跳过字符串、字符、原始字符串与行注释里的花括号
func matchingBrace(src string, open int) int {
	depth := 0
	var inString, inChar, inRaw, inLineComment bool
	for i := open; i < len(src); i++ {
		c := src[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if inRaw {
			if c == '`' {
				inRaw = false
			}
			continue
		}
		if inString {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		if inChar {
			if c == '\\' {
				i++
				continue
			}
			if c == '\'' {
				inChar = false
			}
			continue
		}
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			inLineComment = true
		case c == '`':
			inRaw = true
		case c == '"':
			inString = true
		case c == '\'':
			inChar = true
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func imported(path, pkg string) bool {
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, path, nil, parser.ImportsOnly)
	if err != nil {
		return false
	}
	for _, spec := range parsed.Imports {
		if strings.Trim(spec.Path.Value, `"`) == pkg {
			return true
		}
	}
	return false
}

// TestResourceTagTreeSingleWriter 资源标签子树的写入口唯一：
//
// 资源/凭证/库配置只表达业务事实，t_tag_tree 资源节点（含任意层级后代）的增删改一律由
// 资源标签投影器整树对账完成。任何模块再直调 SaveResourceTag 或恢复旧写方法（RelateTagsByCodeAndType、
// UpdateTagName、ChangeParentTag、DeleteTagByParam）都会造成第二个写者，必须拦在门禁。
// 标签管理接口（TagTree/TagTreeManager）只能操作普通标签，不得暴露资源标签写能力。
func TestResourceTagTreeSingleWriter(t *testing.T) {
	root := serverRoot(t)
	projectorFile := "internal/resource/application/tag_projector.go"
	legacyWriters := []string{"RelateTagsByCodeAndType", "UpdateTagName", "ChangeParentTag", "DeleteTagByParam"}
	var violations []string

	for _, path := range goFiles(t, filepath.Join(root, "internal")) {
		if isTestFile(path) {
			continue
		}
		rel := mustRel(root, path)
		for i, line := range codeLines(readFile(t, path)) {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			// 唯一的资源标签写者是资源侧投影器；tag 自身只保留方法实现，不得再内部直调
			if strings.Contains(line, ".SaveResourceTag(") && rel != projectorFile {
				violations = append(violations, fmt.Sprintf("%s:%d: SaveResourceTag 只能由资源标签投影器调用: %s", rel, i+1, trimmed))
			}
			for _, legacy := range legacyWriters {
				if strings.Contains(line, legacy) {
					violations = append(violations, fmt.Sprintf("%s:%d: 旧资源标签写入口 %s 已移除，不得恢复: %s", rel, i+1, legacy, trimmed))
				}
			}
		}
	}

	// 标签管理对外接口不得暴露资源标签写能力（否则调用方会绕过投影器）
	tagTreeFile := filepath.Join(root, "internal/tag/application/tag_tree.go")
	src := readFile(t, tagTreeFile)
	for _, iface := range []string{"TagTree", "TagTreeManager"} {
		body, ok := interfaceBody(src, iface)
		if !ok {
			violations = append(violations, fmt.Sprintf("internal/tag/application/tag_tree.go: 接口 %s 不存在", iface))
			continue
		}
		for _, forbidden := range []string{"SaveResourceTag", "ResourceTagWriter"} {
			if strings.Contains(body, forbidden) {
				violations = append(violations, fmt.Sprintf("internal/tag/application/tag_tree.go: 接口 %s 不得暴露资源标签写入口（%s）", iface, forbidden))
			}
		}
	}

	assertNoViolations(t, "资源标签子树只允许投影器一个写者：从属对象变更先表达业务事实，再由投影器 ReconcileResource 整树对账；标签管理只操作普通标签", violations)
}

// interfaceBody 提取 type <name> interface { ... } 的声明体
func interfaceBody(src, name string) (string, bool) {
	marker := "type " + name + " interface {"
	start := strings.Index(src, marker)
	if start < 0 {
		return "", false
	}
	braceRel := strings.IndexByte(src[start:], '{')
	if braceRel < 0 {
		return "", false
	}
	brace := start + braceRel
	end := matchingBrace(src, brace)
	if end < 0 {
		return "", false
	}
	return src[brace+1 : end], true
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s failed: %v", path, err)
	}
	return string(content)
}

func mustRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func assertNoViolations(t *testing.T, guidance string, violations []string) {
	t.Helper()
	if len(violations) == 0 {
		return
	}
	t.Errorf("架构守卫失败：%s\n%s", guidance, strings.Join(violations, "\n"))
}
