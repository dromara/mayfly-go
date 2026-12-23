package guard

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 后端大文件治理（防「上帝模块」回流），口径与前端 fileSizeGovernance 一致：
// 非空行 > 600 的文件必须登记在 frozen 里，且登记后只允许缩短。
//
// 排除项与理由（不是豁免，是这些文件不受本约束语义覆盖）：
//   - *_test.go：用例长度不是结构债，穷举矩阵本就较长；
//   - *.generated.go 与 generated 目录：工具产物，由 contractgen 重新生成；
//   - migration/：批次文件按「一大版本一目录、同版本一个批次文件」收口且迁移 ID 与顺序冻结，
//     不允许为控制行数拆文件；
//   - 各模块 imsg/zh_cn.go、imsg/en.go：错误文案字典天然长，且条数由 imsg 自己的齐备性测试守。
const maxNonBlankLines = 600

// frozen 存量超限文件（路径相对 server 目录）→ 登记时的非空行数。只许缩短：
// 新增逻辑请落到新文件，或把该文件的既有职责抽出去；确实需要放宽要走评审并写理由。
var frozen = map[string]int{
	"internal/db/application/sqlexec/db_trigger.go":      1082,
	"internal/db/dbm/sqlparser/base/expr_parser.go":      999,
	"internal/db/application/mask/db_mask.go":            996,
	"internal/db/dbm/sqlparser/base/select_skeleton.go":  969,
	"internal/db/application/sqlexec/db_sql_exec.go":     950,
	"internal/agentops/application/run_service.go":       902,
	"internal/mongo/application/mongo_data.go":           885,
	"internal/db/dbm/sqlparser/base/lexer.go":            879,
	"internal/db/application/transfer/db_transfer.go":    876,
	"internal/milvus/mvm/conn.go":                        871,
	"internal/db/application/sync/db_data_sync_exec.go":  868,
	"internal/access/application/access.go":              814,
	"internal/machine/mcm/ansiterm/screen.go":            798,
	"internal/db/api/db.go":                              774,
	"pkg/utils/structx/copier.go":                        766,
	"internal/db/application/sqlexec/db_sql_rollback.go": 748,
	"internal/db/application/sqldraft/draft.go":          735,
	"internal/tag/application/tag_tree.go":               718,
	"internal/es/api/es_instance.go":                     685,
	"internal/alert/application/alert_engine.go":         678,
	"internal/machine/mcm/terminal_handler.go":           658,
	"internal/access/domain/entity/registry.go":          650,
	"internal/db/application/sqlutil/refs.go":            647,
	"internal/db/dbm/dbi/metadata.go":                    645,
	"internal/ai/session/store_jsonl.go":                 644,
	"internal/access/application/policy_app.go":          617,
}

// scanRoots 参与统计的目录（server 目录下相对路径）
var scanRoots = []string{"internal", "pkg"}

func isExcluded(rel string) bool {
	parts := strings.Split(rel, "/")
	if strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, ".generated.") {
		return true
	}
	if parts[0] == "migration" {
		return true
	}
	for _, part := range parts {
		if part == "generated" {
			return true
		}
	}
	// internal/<module>/imsg/{zh_cn,en}.go
	return len(parts) >= 4 && parts[2] == "imsg" && (parts[3] == "zh_cn.go" || parts[3] == "en.go")
}

func nonBlankLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// collect 扫描全部参与统计的 Go 源文件（相对 server 目录的路径）
func collect(t *testing.T) []string {
	t.Helper()
	root := serverRoot(t)
	var out []string
	for _, base := range scanRoots {
		err := filepath.WalkDir(filepath.Join(root, base), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			if !isExcluded(rel) {
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}
	sort.Strings(out)
	return out
}

func serverRoot(t *testing.T) string {
	t.Helper()
	// 测试工作目录是本包目录 server/internal/guard，向上两级即 server
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve server root: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "go.mod")); statErr != nil {
		t.Fatalf("server 根目录定位失败（%s 下无 go.mod）：%v", root, statErr)
	}
	return root
}

func TestFileSizeGovernance(t *testing.T) {
	root := serverRoot(t)
	files := collect(t)

	// 防目录结构变动导致判据空跑
	if len(files) < 400 {
		t.Fatalf("扫描到 %d 个源文件，明显少于预期：扫描根或排除规则已失效", len(files))
	}

	var unregistered []string
	for _, rel := range files {
		n := nonBlankLines(t, filepath.Join(root, rel))
		if limit, ok := frozen[rel]; ok {
			if n > limit {
				t.Errorf("冻结文件仍在变长：%s 当前 %d 行 > 登记值 %d（新增逻辑请落到新文件，或先把它抽出去）", rel, n, limit)
			}
			continue
		}
		if n > maxNonBlankLines {
			unregistered = append(unregistered, fmt.Sprintf("%s (%d 行)", rel, n))
		}
	}
	if len(unregistered) > 0 {
		t.Errorf("以下文件超过 %d 非空行且未登记冻结：要么按职责拆文件，要么走评审登记并写理由\n%s",
			maxNonBlankLines, strings.Join(unregistered, "\n"))
	}

	// 清单腐化守卫：登记项必须仍在扫描范围内
	for rel := range frozen {
		found := false
		for _, f := range files {
			if f == rel {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("冻结清单条目 %s 已不在扫描范围（文件已删除/改名，或落进了排除目录）：请从 frozen 移除", rel)
		}
	}
}
