package starter

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestGormTagsUsePortableTypes 守卫实体与迁移结构体的 gorm tag 只使用三方言通用的列类型。
//
// GORM 对显式 `type:` 是原样透传给数据库的：写 mediumtext/tinyint 这类 MySQL 专属类型名，
// PostgreSQL 建表会直接报 "type does not exist"。大文本容量用 GORM 原生 size 语义表达：
//   - size:16777216 → MySQL mediumtext / PG.text / SQLite.text
//   - size:16777217 → MySQL longtext / PG.text / SQLite.text
//
// 小整数直接用 Go 类型（int8 → MySQL tinyint / PG smallint / SQLite integer）。
// 新增实体若需要新的列类型约定，先确认三种方言的 GORM 原生推导都成立，再扩展本白名单。
func TestGormTagsUsePortableTypes(t *testing.T) {
	allowed := regexp.MustCompile(`^(text|json|varchar\(\d+\)|decimal\(\d+,\d+\))$`)
	gormTagRe := regexp.MustCompile(`gorm:"([^"]+)"`)
	typeSettingRe := regexp.MustCompile(`(?:^|;)type:([^;]+)`)

	roots := []string{"../../internal", "../../migration", "../../pkg"}
	scanned := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			scanned++
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			for i, line := range strings.Split(string(data), "\n") {
				for _, tagMatch := range gormTagRe.FindAllStringSubmatch(line, -1) {
					// GORM 对整型主键原生推导自增（MySQL AUTO_INCREMENT / PG serial / SQLite AUTOINCREMENT），
					// 不需要也不应写 MySQL 风格的 AUTO_INCREMENT 标签
					if strings.Contains(strings.ToUpper(tagMatch[1]), "AUTO_INCREMENT") {
						t.Errorf("%s:%d gorm tag 含 MySQL 专属 AUTO_INCREMENT；整型主键由 GORM 原生推导自增", path, i+1)
					}
					typeMatch := typeSettingRe.FindStringSubmatch(tagMatch[1])
					if len(typeMatch) == 0 {
						continue
					}
					columnType := strings.TrimSpace(typeMatch[1])
					if !allowed.MatchString(columnType) {
						t.Errorf("%s:%d 使用了方言专属 gorm type %q；请改用 GORM 原生 size/Go 类型推导，使 MySQL/PostgreSQL/SQLite 都能建表",
							path, i+1, columnType)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s failed: %v", root, err)
		}
	}
	if scanned == 0 {
		t.Fatal("未扫描到任何 Go 源文件，守卫可能已失效")
	}
}
