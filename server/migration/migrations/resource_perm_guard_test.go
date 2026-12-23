package migrations

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/migration/migrations/migtest"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// permissionCodePattern 路由上的权限码声明。全仓 89 处声明都是字面量字符串，
// 没有拼接或常量引用，因此静态提取是完备的；将来若出现动态码这里会提取不到，
// 由下方「数量下限」断言兜住
var permissionCodePattern = regexp.MustCompile("RequiredPermissionCode\\(\"([^\"]+)\"\\)")

// scanRoutePermissionCodes 从后端源码里提取所有路由声明的权限码。
// 测试的 cwd 是 migration/migrations，源码根在两层之上；路径全部由本文件常量拼成，无外部输入
func scanRoutePermissionCodes(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..", "internal")
	require.DirExists(t, root, "未找到后端源码目录，扫描权限码的前提已失效")

	set := map[string]bool{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, m := range permissionCodePattern.FindAllStringSubmatch(string(src), -1) {
			set[m[1]] = true
		}
		return nil
	}))

	codes := make([]string, 0, len(set))
	for c := range set {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}

// seededResourceCodes 迁移链跑完后资源表里的全部权限码
func seededResourceCodes(t *testing.T, db *gorm.DB) map[string]bool {
	t.Helper()
	var codes []string
	require.NoError(t, db.Table("t_sys_resource").Where("is_deleted = 0").Pluck("code", &codes).Error)
	set := make(map[string]bool, len(codes))
	for _, c := range codes {
		set[c] = true
	}
	return set
}

// TestAllRoutePermissionCodesAreSeeded 后端路由声明的每个权限码，都必须在跑完迁移链的
// t_sys_resource 里有对应行。
//
// 这条守卫盯的是本项目最容易静默出事的一类缺陷：权限码是 fail-closed 的，路由一旦声明
// RequiredPermissionCode 而资源表没有对应行，除已被授予该码的角色外所有人都会 403，
// 而界面上只表现为「点了没反应」，不报权限错、不留日志，排查成本极高。
//
// 靠人肉核对「路由加了码、迁移也补了行」必然有漏网（本次新增的活动会话两个码就是同批交付的），
// 所以直接从源码提取路由声明，与迁移结果做集合比对：漏一行这里就红
func TestAllRoutePermissionCodesAreSeeded(t *testing.T) {
	codes := scanRoutePermissionCodes(t)
	// 数量下限：扫描口径若因目录改名或正则失配而空转，集合比对会「全部通过」，
	// 因此必须显式钉住确实扫到了东西（当前全仓 89 处声明、去重后 60 余个码）
	require.Greater(t, len(codes), 50, "权限码扫描结果异常偏少，扫描口径可能已失效")

	db := migtest.OpenSqlite(t)
	require.NoError(t, migtest.NewChainMigrator(db, migtest.Concat(All()...)).Migrate())

	seeded := seededResourceCodes(t, db)
	var missing []string
	for _, c := range codes {
		if !seeded[c] {
			missing = append(missing, c)
		}
	}
	require.Empty(t, missing,
		"这些权限码在后端路由上声明了，但迁移没有对应的资源行，相关功能会对所有人 403")
}

// TestSeededResourceCodesAreUnique 同一个权限码只能对应一个资源行。
//
// insertSysResource 是按 id 查重后跳过的：若两个迁移给不同 code 用了同一个 id，后一条会被
// 静默跳过，于是「资源行存在」的表象下 code 其实是别人的。这类冲突在库层面不报错
// （主键各不相同），只能靠集合比对发现
func TestSeededResourceCodesAreUnique(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, migtest.NewChainMigrator(db, migtest.Concat(All()...)).Migrate())

	var seeded []string
	require.NoError(t, db.Table("t_sys_resource").Where("is_deleted = 0").Pluck("code", &seeded).Error)
	require.NotEmpty(t, seeded, "迁移链跑完不该一条资源都没有")

	seen := map[string]int{}
	for _, c := range seeded {
		seen[c]++
	}
	var dup []string
	for c, n := range seen {
		if n > 1 {
			dup = append(dup, c)
		}
	}
	sort.Strings(dup)
	require.Empty(t, dup, "同一权限码对应了多个资源行，授权与鉴权会指向不确定的那一条")
}

// TestResourceTypePermissionButtonsGroupedUnderTypeAnchors 统一资源的保存/删除按钮必须挂在各自类型分组节点下，
// 不能在「我的资源」下与分组节点平铺：“外面一堆按钮”既让授权树顶层啰嗦，也看不出按钮与哪类资源分组对应
func TestResourceTypePermissionButtonsGroupedUnderTypeAnchors(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, migtest.NewChainMigrator(db, migtest.Concat(All()...)).Migrate())

	// 我的资源下直接子节点不允许平铺 resource:<key>:save/del（resource:base 是页面入口码，保留）
	var direct []string
	require.NoError(t, db.Table("t_sys_resource AS r").
		Joins("JOIN t_sys_resource AS p ON r.pid = p.id").
		Where("p.code = ? AND r.is_deleted = 0 AND r.code LIKE ?", "/my-resource", "resource:%:%").
		Pluck("r.code", &direct).Error)
	require.Empty(t, direct, "resource:<key>:save/del 不得平铺在「我的资源」顶层")

	// 8 类主体资源的保存/删除按钮都必须挂在各自类型分组节点下（Kafka 为 mq:kafka:base）
	checked := 0
	for _, meta := range consts.ResourceTypeMetas() {
		if !meta.Subject || meta.Key == "" {
			continue
		}
		anchorCode := migrationx.ResourceTypeGroupAnchorCode(meta.Key)
		var anchorCount int64
		require.NoError(t, db.Table("t_sys_resource").Where("code = ? AND is_deleted = 0", anchorCode).Count(&anchorCount).Error)
		require.Equal(t, int64(1), anchorCount, "类型分组节点 %s 必须存在", anchorCode)
		for _, code := range []string{meta.PermSave, meta.PermDelete} {
			var parentCodes []string
			require.NoError(t, db.Table("t_sys_resource AS r").
				Joins("JOIN t_sys_resource AS p ON r.pid = p.id").
				Where("r.code = ? AND r.is_deleted = 0", code).
				Pluck("p.code", &parentCodes).Error)
			require.Len(t, parentCodes, 1, "%s 必须存在唯一的父节点", code)
			require.Equal(t, anchorCode, parentCodes[0], "%s 必须挂在类型分组 %s 下", code, anchorCode)
			checked++
		}
	}
	require.Equal(t, 16, checked, "应校验全部 8 类资源的 16 个保存/删除按钮")

	// 容器操作权限归入容器分组且不再与分组同名「容器」
	var container struct {
		ParentCode string `gorm:"column:parent_code"`
		Name       string `gorm:"column:name"`
	}
	require.NoError(t, db.Raw(`SELECT p.code AS parent_code, r.name AS name FROM t_sys_resource r
		JOIN t_sys_resource p ON r.pid = p.id WHERE r.code = 'container' AND r.is_deleted = 0`).Scan(&container).Error)
	require.Equal(t, "container:base", container.ParentCode)
	require.Equal(t, "menu.containerOp", container.Name)

	// 同一父节点下不允许重复 ui_path：按前缀级联启停会误伤同路径兄弟
	var dups []struct {
		Pid    int64  `gorm:"column:pid"`
		UiPath string `gorm:"column:ui_path"`
	}
	require.NoError(t, db.Raw(`SELECT pid, ui_path FROM t_sys_resource WHERE is_deleted = 0
		GROUP BY pid, ui_path HAVING COUNT(*) > 1`).Scan(&dups).Error)
	require.Empty(t, dups, "同组子项 ui_path 不得重复")
}
