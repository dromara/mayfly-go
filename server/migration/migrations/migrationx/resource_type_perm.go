package migrationx

import (
	"fmt"
	"strings"

	"mayfly-go/internal/pkg/consts"

	"gorm.io/gorm"
)

// ResourceTypePermissionParentCode 统一资源权限按钮的挂载菜单（「我的资源」）。
const ResourceTypePermissionParentCode = "/my-resource"

// ResourceTypeGroupAnchorCode 返回资源类型权限按钮的归属分组节点 code。
// 分组节点位于「我的资源」菜单下，统一约定为 <typeKey>:base；
// Kafka 沿用历史分组节点 mq:kafka:base（挂在 mq:base 消息队列分组下）。
func ResourceTypeGroupAnchorCode(typeKey string) string {
	if typeKey == "kafka" {
		return "mq:kafka:base"
	}
	return typeKey + ":base"
}

// EnsureResourceTypePermissions 幂等补齐某资源类型的统一资源权限按钮：
// `resource:<key>:save` 与 `resource:<key>:del`，优先挂在该类型分组节点
// （ResourceTypeGroupAnchorCode，如 machine:base）下；分组节点不存在时回落「我的资源」菜单，
// 两者都缺失时挂根节点，保证按钮不丢。
//
// 返回两条按钮的资源 id，供调用方按需授权角色——写权限必须显式授予（GrantRoleResource /
// GrantResourceToParentRoles），本函数不隐式授权任何角色，避免新资源类型一上线就被默认放开。
//
// 幂等口径：按权限码查既有行（含软删行），命中则复用其 id（软删行由 InsertResource 复活并刷新字段），
// 未命中才分配新 id 插入；重复执行不会产生重复按钮，也不会改写管理员已调整过的既有按钮。
//
// 新增资源类型时在对应版本的迁移里调用一行即可，无需再手写按钮表与 id 分配。
func EnsureResourceTypePermissions(tx *gorm.DB, typeKey string) (saveId, delId int64, err error) {
	typeKey = strings.TrimSpace(typeKey)
	if typeKey == "" {
		return 0, 0, fmt.Errorf("resource type key cannot be empty")
	}
	if !tx.Migrator().HasTable("t_sys_resource") {
		// 静默跳过会让新资源类型在非管理员角色下完全不可用，且没有任何信号；这里显式失败
		return 0, 0, fmt.Errorf("t_sys_resource table not found: cannot ensure permissions for resource type %q", typeKey)
	}

	parentId, parentPath, err := resourcePermissionParent(tx, typeKey)
	if err != nil {
		return 0, 0, err
	}

	ids := make([]int64, 0, 2)
	for _, action := range []string{"save", "del"} {
		code := consts.ResourceTypePermCode(typeKey, action)
		id, err := ensureResourceButton(tx, parentId, parentPath, code, consts.ResourceTypePermNameKey(typeKey, action))
		if err != nil {
			return 0, 0, err
		}
		ids = append(ids, id)
	}
	return ids[0], ids[1], nil
}

// resourcePermissionParent 取按钮挂载父节点：优先类型分组节点（ResourceTypeGroupAnchorCode），
// 分组不存在时回落「我的资源」菜单，仍缺失则挂根节点，保证按钮不丢
func resourcePermissionParent(tx *gorm.DB, typeKey string) (id int64, uiPath string, err error) {
	for _, code := range []string{ResourceTypeGroupAnchorCode(typeKey), ResourceTypePermissionParentCode} {
		parentId, parentPath, found, err := findResourceParentByCode(tx, code)
		if err != nil {
			return 0, "", err
		}
		if found {
			return parentId, parentPath, nil
		}
	}
	return 0, "", nil
}

func findResourceParentByCode(tx *gorm.DB, code string) (id int64, uiPath string, found bool, err error) {
	type menuLoc struct {
		Id     int64  `gorm:"column:id"`
		UiPath string `gorm:"column:ui_path"`
	}
	var rows []menuLoc
	if err := tx.Table("t_sys_resource").
		Select("id, ui_path").
		Where("code = ? AND is_deleted = 0", code).
		Limit(1).Scan(&rows).Error; err != nil {
		return 0, "", false, err
	}
	if len(rows) == 0 {
		return 0, "", false, nil
	}
	path := rows[0].UiPath
	if path != "" && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return rows[0].Id, path, true, nil
}

// ensureResourceButton 幂等写入单条按钮权限，返回其资源 id
func ensureResourceButton(tx *gorm.DB, parentId int64, parentPath, code, name string) (int64, error) {
	type existingRow struct {
		Id int64 `gorm:"column:id"`
	}
	var rows []existingRow
	// 优先命中未删除行，其次软删行（后者交由 InsertResource 复活）
	if err := tx.Table("t_sys_resource").
		Select("id").
		Where("code = ?", code).
		Order("is_deleted ASC, id ASC").
		Limit(1).Scan(&rows).Error; err != nil {
		return 0, err
	}

	id := int64(0)
	if len(rows) > 0 {
		id = rows[0].Id
	} else {
		var maxId int64
		if err := tx.Raw("SELECT COALESCE(MAX(id), 0) FROM t_sys_resource").Scan(&maxId).Error; err != nil {
			return 0, err
		}
		id = maxId + 1
	}

	def := Resource(id, parentId, parentPath+code+"/", 2, name, code, 0, "null")
	if err := InsertResource(tx, def); err != nil {
		return 0, err
	}
	return id, nil
}
