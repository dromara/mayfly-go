package application

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// 资源模块核心不得出现具体资源类型的硬编码，也不得反向依赖任何业务模块：
// 新增一类资源只应通过 RegisterType + 能力接口接入（方案 9.5 的「无类型硬编码」防回退）。
//
// 违反即门禁失败：核心一旦知道「机器/数据库」等具体类型，类型扩展就会退化成改核心。

// forbiddenConsts 核心禁止直接引用的具体资源类型常量
var forbiddenConsts = map[string]bool{
	"ResourceTypeMachine":    true,
	"ResourceTypeDbInstance": true,
	"ResourceTypeRedis":      true,
	"ResourceTypeMongo":      true,
	"ResourceTypeEsInstance": true,
	"ResourceTypeContainer":  true,
	"ResourceTypeMqKafka":    true,
	"ResourceTypeMilvus":     true,
	// 仅作标签关联节点的类型同样算具体类型：核心要排除它们只能靠 manifest 的 Subject 标记，
	// 不得写常量判定。
	"ResourceTypeAuthCert": true,
	"ResourceTypeDbName":   true,
}

// forbiddenImports 核心禁止依赖的业务模块（资源类型的实现方）
var forbiddenImports = []string{
	"mayfly-go/internal/machine",
	"mayfly-go/internal/db",
	"mayfly-go/internal/redis",
	"mayfly-go/internal/mongo",
	"mayfly-go/internal/es",
	"mayfly-go/internal/docker",
	"mayfly-go/internal/mq",
	"mayfly-go/internal/milvus",
}

func TestResourceCoreHasNoTypeHardcode(t *testing.T) {
	root := filepath.Clean("..") // internal/resource
	fset := token.NewFileSet()
	scanned := 0

	err := filepath.WalkDir(root, func(file string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		scanned++
		f, perr := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if perr != nil {
			return perr
		}
		// 本地标识符 → 导入路径：普通导入的本地名是包名（路径末段），
		// 带别名的导入以别名为准。只登记别名会让无别名导入整片漏检。
		aliases := map[string]string{}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, forbidden := range forbiddenImports {
				if p == forbidden || strings.HasPrefix(p, forbidden+"/") {
					t.Errorf("%s: 资源核心不得依赖业务模块 %s", file, p)
				}
			}
			name := path.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || name == "." {
				continue
			}
			aliases[name] = p
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if p, isAlias := aliases[ident.Name]; isAlias && strings.HasSuffix(p, "internal/pkg/consts") && forbiddenConsts[sel.Sel.Name] {
				t.Errorf("%s: 资源核心不得硬编码具体资源类型常量 consts.%s", file, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("scan resource core: %v", err)
	}
	if scanned == 0 {
		t.Fatal("未扫描到任何资源核心文件，守卫可能已失效")
	}
}
