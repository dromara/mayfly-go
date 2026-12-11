package application

// 分层断言门禁：application/domain/infra 层禁止使用 biz 断言族（panic 语义），
// 必须返回 error 由 api 层统一裁决（AGENTS 分层规范）。biz.IsTrue/ErrIsNil 混进
// 应用层时编译与运行都不报错，只有分层审计能发现，故用源码扫描钉住。
//
// 运行：cd server && go test -count=1 -run TestNoBizAssertInLowerLayers ./internal/db/application/

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoBizAssertInLowerLayers(t *testing.T) {
	for _, dir := range []string{".", "../domain", "../infra"} {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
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
			if strings.Contains(string(src), `"mayfly-go/pkg/biz"`) {
				t.Errorf("%s: application/domain/infra 层禁止 import pkg/biz（断言族 panic 语义），必须返回 error", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}
