package vo

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func menuItem(id, pid int, code, meta string) AccountResourceVO {
	return AccountResourceVO{Id: id, Pid: pid, Code: &code, Type: 1, Meta: meta}
}

func menuIds(list AccountResourceVOList) []int {
	ids := make([]int, 0, len(list))
	for _, v := range list {
		ids = append(ids, v.Id)
	}
	return ids
}

func TestNormalizeMenusPrunesEmptyGroup(t *testing.T) {
	// /dbms(36) 在全量中是分组，唯一可下发的子菜单因未被授权而只剩空分组
	groupIds := map[int]struct{}{36: {}, 4: {}}
	menus := AccountResourceVOList{
		menuItem(1, 0, "/home", "{}"),
		menuItem(36, 0, "/dbms", "{}"),
		menuItem(4, 0, "/sys", "{}"),
		menuItem(11, 4, "roles", "{}"),
		// 不在 groupIds 的无子节点节点是页面（如 /my-resource、assistant），不能误删
		menuItem(20, 0, "/my-resource", "{}"),
	}
	got := menus.NormalizeMenus(groupIds)
	require.Equal(t, []int{1, 4, 11, 20}, menuIds(got))
	// 不修改入参
	require.Len(t, menus, 5)
}

func TestNormalizeMenusPrunesNestedEmptyGroups(t *testing.T) {
	// 分组 → 子分组 → 唯一子菜单被裁掉：子分组先空、父分组随后也空，需迭代收敛
	groupIds := map[int]struct{}{10: {}, 11: {}}
	menus := AccountResourceVOList{
		menuItem(1, 0, "/home", "{}"),
		menuItem(10, 0, "/a", "{}"),
		menuItem(11, 10, "b", "{}"),
		// id=12（b 的唯一子菜单）已被裁剪不在集合里：b 空 → 剔除；随后 a 也空 → 剔除
	}
	require.Equal(t, []int{1}, menuIds(menus.NormalizeMenus(groupIds)))
}

func TestNormalizeMenusDropsDanglingRedirect(t *testing.T) {
	groupIds := map[int]struct{}{4: {}}
	menus := AccountResourceVOList{
		menuItem(4, 0, "/sys", `{"icon":"Setting","isKeepAlive":true,"redirect":"/sys/resources","routeName":"sys"}`),
		menuItem(11, 4, "roles", `{"component":"system/role/RoleList","routeName":"RoleList"}`),
	}
	got := menus.NormalizeMenus(groupIds)
	require.Len(t, got, 2)
	meta := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(got[0].Meta), &meta))
	require.NotContains(t, meta, "redirect")
	// 其它 meta 字段原样保留
	require.Equal(t, "Setting", meta["icon"])
	require.Equal(t, "sys", meta["routeName"])
	require.Equal(t, true, meta["isKeepAlive"])
	// 子菜单没有 redirect，不受影响
	require.Equal(t, `{"component":"system/role/RoleList","routeName":"RoleList"}`, got[1].Meta)
}

func TestNormalizeMenusKeepsValidRedirect(t *testing.T) {
	groupIds := map[int]struct{}{4: {}}
	menus := AccountResourceVOList{
		menuItem(4, 0, "/sys", `{"redirect":"/sys/resources"}`),
		menuItem(5, 4, "resources", "{}"),
		menuItem(11, 4, "roles", "{}"),
	}
	got := menus.NormalizeMenus(groupIds)
	require.Len(t, got, 3)
	require.Contains(t, got[0].Meta, `"redirect":"/sys/resources"`)
}

func TestNormalizeMenusResolvesRelativeRedirect(t *testing.T) {
	// 相对 redirect 按父路径拼接后命中已保留子菜单 → 保留
	groupIds := map[int]struct{}{4: {}}
	menus := AccountResourceVOList{
		menuItem(4, 0, "/sys", `{"redirect":"resources"}`),
		menuItem(5, 4, "resources", "{}"),
	}
	got := menus.NormalizeMenus(groupIds)
	require.Contains(t, got[0].Meta, `"redirect":"resources"`)

	// 目标未下发 → 摘掉
	menus2 := AccountResourceVOList{
		menuItem(4, 0, "/sys", `{"redirect":"resources"}`),
		menuItem(11, 4, "roles", "{}"),
	}
	got2 := menus2.NormalizeMenus(groupIds)
	require.NotContains(t, got2[0].Meta, "redirect")
}

func TestNormalizeMenusToleratesBadMeta(t *testing.T) {
	groupIds := map[int]struct{}{4: {}}
	menus := AccountResourceVOList{
		menuItem(4, 0, "/sys", `not-json`),
		menuItem(11, 4, "roles", `null`),
		menuItem(12, 4, "configs", ``),
	}
	got := menus.NormalizeMenus(groupIds)
	require.Len(t, got, 3)
	require.Equal(t, `not-json`, got[0].Meta)
	require.Equal(t, `null`, got[1].Meta)
	require.Equal(t, ``, got[2].Meta)
	require.Empty(t, AccountResourceVOList(nil).NormalizeMenus(groupIds))
	require.Len(t, got[0].Meta, 8)
}
