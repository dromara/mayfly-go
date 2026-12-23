package migrationx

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

// 迁移类型级隔离（方案 6.2 / 9.5）：
//
// 已发布的历史迁移不得引用「本次统一资源模型改过字段或已删除」的实体类型——
// 一旦引用，实体字段再演进时历史迁移的建表/回填行为会跟着漂移（冻结文件被改活）。
// 这些类型必须通过本包的冻结快照（Legacy* / LegacyV112*）引用。

// frozenEntities 包路径后缀 → 禁止在历史迁移里直接引用的实体标识符
var frozenEntities = map[string]map[string]bool{
	"internal/db/domain/entity": {
		"Db": true, "DbMaskColumn": true, "DbSchemaBaseline": true, "DbSQLExec": true,
		"DbSQL": true, "DbMetricSample": true, "DbAiTerm": true, "DbTransferTask": true,
		"DataSyncTask": true, "DbGetDatabaseMode": true, "DbGetDatabaseModeAuto": true,
		"DbGetDatabaseModeAssign": true, "MaskMatchType": true, "MaskMatchTypeRegex": true,
		"MaskMatchTypeExact": true, "MaskMatchTypePrefix": true,
	},
	"internal/machine/domain/entity": {
		"Machine": true, "MachineFile": true, "MachineTermOp": true, "MachineScript": true,
		"MachineMetric": true, "MachineProbe": true, "MachineProbeCheck": true,
		"MachineExecTask": true, "MachineMonitor": true,
	},
	"internal/alert/domain/entity":    {"AlertEvent": true},
	"internal/label/domain/entity":    {"LabelBinding": true},
	"internal/redis/domain/entity":    {"Redis": true},
	"internal/mongo/domain/entity":    {"Mongo": true},
	"internal/es/domain/entity":       {"EsInstance": true},
	"internal/docker/domain/entity":   {"Container": true},
	"internal/milvus/domain/entity":   {"Milvus": true},
	"internal/mq/kafka/domain/entity": {"Kafka": true},
}

func TestLegacyMigrationsOnlyUseFrozenEntities(t *testing.T) {
	root := filepath.Clean(filepath.Join("..")) // migration/migrations
	fset := token.NewFileSet()
	scanned := 0

	err := filepath.WalkDir(root, func(filePath string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			// v1_13 是本批新增迁移（可用当前结构），migrationx 是冻结快照自身
			if name == "v1_13" || name == "migrationx" {
				return filepath.SkipDir
			}
			return nil
		}
		// 测试文件断言的是「升级后的当前结构」，允许使用当前实体；守卫只管迁移实现
		if !strings.HasSuffix(filePath, ".go") || strings.HasSuffix(filePath, "_test.go") {
			return nil
		}
		scanned++
		f, perr := parser.ParseFile(fset, filePath, nil, parser.SkipObjectResolution)
		if perr != nil {
			return perr
		}
		// aliases 同时登记显式别名与默认导入（按 path.Base 包名）；只记录 imp.Name != nil
		// 会漏掉默认导入（如 entity.Machine），守卫可被直接绕过。点导入无法被
		// SelectorExpr 检查识别，对冻结实体包直接禁止
		aliases := map[string]string{}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if imp.Name == nil {
				aliases[path.Base(p)] = p
				continue
			}
			switch imp.Name.Name {
			case "_":
				// 仅副作用导入，不引入可引用标识符
			case ".":
				for suffix := range frozenEntities {
					if strings.HasSuffix(p, suffix) {
						t.Errorf("%s: 历史迁移不得点导入业务实体包 %s，必须改用 migrationx 冻结快照", filePath, p)
					}
				}
			default:
				aliases[imp.Name.Name] = p
			}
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
			p, isAlias := aliases[ident.Name]
			if !isAlias {
				return true
			}
			for suffix, forbidden := range frozenEntities {
				if strings.HasSuffix(p, suffix) && forbidden[sel.Sel.Name] {
					t.Errorf("%s: 历史迁移不得引用业务实体 %s.%s，必须改用 migrationx 冻结快照", filePath, ident.Name, sel.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("scan migrations: %v", err)
	}
	if scanned == 0 {
		t.Fatal("未扫描到任何历史迁移文件，守卫可能已失效")
	}
}

// 冻结快照必须真的存在：历史迁移能编译已经隐含这一点，这里再显式钉住命名约定，
// 防止有人把快照挪走后再让历史迁移直接引用业务实体。
func TestFrozenSnapshotsExist(t *testing.T) {
	fset := token.NewFileSet()
	declared := map[string]bool{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read migrationx: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, e.Name(), nil, parser.SkipObjectResolution)
		if perr != nil {
			t.Fatalf("parse %s: %v", e.Name(), perr)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, sp := range gd.Specs {
				if ts, ok := sp.(*ast.TypeSpec); ok {
					declared[ts.Name.Name] = true
				}
			}
		}
	}

	required := []string{
		"LegacyV112Db", "LegacyV112DbMaskColumn", "LegacyV112DbSchemaBaseline", "LegacyV112DbSQLExec",
		"LegacyV112DbSQL", "LegacyV112DbMetricSample", "LegacyV112DbAiTerm", "LegacyV112DbTransferTask",
		"LegacyV112DataSyncTask", "LegacyV112MachineFile", "LegacyV112MachineTermOp", "LegacyV112MachineScript",
		"LegacyV112MachineMetric", "LegacyV112MachineProbe", "LegacyV112MachineProbeCheck",
		"LegacyV112MachineExecTask", "LegacyV112AlertEvent", "LegacyV112LabelBinding",
		"LegacyMachine", "LegacyDbInstance", "LegacyDb", "LegacyRedis", "LegacyMongo", "LegacyEsInstance",
		"LegacyContainer", "LegacyMilvus", "LegacyKafka",
	}
	for _, name := range required {
		if !declared[name] {
			t.Errorf("缺少冻结快照类型 %s", name)
		}
	}
}
