package vo

import (
	"encoding/json"
	"strings"
	"time"
)

type AccountResourceVO struct {
	Id   int     `json:"id"`
	Pid  int     `json:"pid"`
	Name *string `json:"name"`
	Code *string `json:"code"`
	Type int8    `json:"type"`
	Meta string  `json:"meta"`
}

// 账号拥有的资源vo
type AccountResourceVOList []AccountResourceVO

type resourceItem struct {
	AccountResourceVO
	Children []resourceItem `json:"children"`
}

func (m *AccountResourceVOList) ToTrees(pid int) []resourceItem {
	var resourceTree []resourceItem

	list := m.findChildren(pid)
	if len(list) == 0 {
		return resourceTree
	}

	for _, v := range list {
		Children := m.ToTrees(int(v.Id))
		resourceTree = append(resourceTree, resourceItem{v, Children})
	}

	return resourceTree
}

func (m *AccountResourceVOList) findChildren(pid int) []AccountResourceVO {
	child := []AccountResourceVO{}

	for _, v := range *m {
		if v.Pid == pid {
			child = append(child, v)
		}
	}
	return child
}

// NormalizeMenus 归一化「按角色授权裁剪后的菜单集合」（返回新切片，不修改入参）：
//
//  1. 剔除空分组：账号菜单是「角色授权 ∩ 资源可用」的裁剪结果，分组节点可能只剩自身而
//     子菜单全被裁掉（子菜单未授予或已停用）。这类节点前端没有注册组件可渲染，会退化成
//     导航里一个点开 404 的入口，且每次进系统都触发「菜单与前端路由存在脱节」告警。仅凭
//     裁剪后的集合分不清「本来就是叶子页面」与「分组被裁空」，因此以全量菜单里充当过父
//     节点的 id 集合 groupIds 作为分组判定依据。
//  2. 摘掉悬空 redirect：分组的 meta.redirect 指向固定子菜单（如 /sys → /sys/resources），
//     该子菜单未被授权时 redirect 落空。前端路由归一化对「没有 redirect」的分组会静默落到
//     第一个可渲染后代；留着悬空 redirect 则被当成配置错误报出。后端知晓裁剪结果，直接摘掉
//     redirect 字段——真正的配置错误（全量下发时仍悬空的 redirect）继续由前端归一向导报出，
//     脱节检测能力不受影响。
func (m AccountResourceVOList) NormalizeMenus(groupIds map[int]struct{}) AccountResourceVOList {
	if len(m) == 0 {
		return m
	}
	// 1. 自底向上反复剔除「在全量中是分组、裁剪后已没有任何子节点」的菜单，
	//    多层嵌套（分组 → 子分组 → 子菜单全被裁掉）也能收敛
	kept := pruneEmptyMenuGroups(m, groupIds)
	// 2. 复刻前端 backEndRouterConverter 的路径拼接，摘掉悬空 redirect
	return pruneDanglingMenuRedirects(kept)
}

// pruneEmptyMenuGroups 自底向上反复剔除「在全量中是分组、裁剪后已没有任何子节点」的菜单，
// 多层嵌套（分组 → 子分组 → 子菜单全被裁掉）也能收敛
func pruneEmptyMenuGroups(m AccountResourceVOList, groupIds map[int]struct{}) AccountResourceVOList {
	kept := make(AccountResourceVOList, len(m))
	copy(kept, m)
	for {
		hasChild := make(map[int]bool, len(kept))
		for _, v := range kept {
			hasChild[v.Pid] = true
		}
		changed := false
		next := make(AccountResourceVOList, 0, len(kept))
		for _, v := range kept {
			if _, isGroup := groupIds[v.Id]; isGroup && !hasChild[v.Id] {
				changed = true
				continue
			}
			next = append(next, v)
		}
		kept = next
		if !changed {
			break
		}
	}
	return kept
}

// pruneDanglingMenuRedirects 摘掉指向未授权子菜单的 meta.redirect。
// 前端路由归一化对「没有 redirect」的分组会静默落到第一个可渲染后代；留着悬空 redirect
// 则被当成配置错误报出。后端知晓裁剪结果，直接摘掉 redirect 字段——真正的配置错误
// （全量下发时仍悬空的 redirect）继续由前端归一向导报出，脱节检测能力不受影响。
func pruneDanglingMenuRedirects(kept AccountResourceVOList) AccountResourceVOList {
	// 复刻前端 backEndRouterConverter 的路径拼接，算出每个保留节点的绝对路径
	byId := make(map[int]AccountResourceVO, len(kept))
	for _, v := range kept {
		byId[v.Id] = v
	}
	pathCache := make(map[int]string, len(kept))
	pathOf := func(v AccountResourceVO) string {
		if p, ok := pathCache[v.Id]; ok {
			return p
		}
		// 沿 pid 链向上找最近一个已算出路径的祖先再逐级拼回；设步数上限防脏数据成环时打转
		chain := make([]AccountResourceVO, 0, 4)
		base := ""
		cur := v
		for {
			if p, ok := pathCache[cur.Id]; ok {
				base = p
				break
			}
			chain = append(chain, cur)
			if len(chain) > len(kept) {
				break
			}
			parent, ok := byId[cur.Pid]
			if !ok || parent.Id == cur.Id {
				break
			}
			cur = parent
		}
		for i := len(chain) - 1; i >= 0; i-- {
			node := chain[i]
			code := ""
			if node.Code != nil {
				code = *node.Code
			}
			if strings.HasPrefix(code, "/") {
				base = code
			} else {
				base = joinMenuPath(base, code)
			}
			pathCache[node.Id] = base
		}
		if p, ok := pathCache[v.Id]; ok {
			return p
		}
		return base
	}
	paths := make(map[string]struct{}, len(kept))
	for _, v := range kept {
		paths[pathOf(v)] = struct{}{}
	}
	for i := range kept {
		v := kept[i]
		if strings.TrimSpace(v.Meta) == "" {
			continue
		}
		var meta map[string]json.RawMessage
		if err := json.Unmarshal([]byte(v.Meta), &meta); err != nil || meta == nil {
			continue
		}
		raw, ok := meta["redirect"]
		if !ok {
			continue
		}
		var redirect string
		if err := json.Unmarshal(raw, &redirect); err != nil || redirect == "" {
			continue
		}
		if _, ok := paths[absMenuPath(pathOf(v), redirect)]; ok {
			continue
		}
		delete(meta, "redirect")
		b, err := json.Marshal(meta)
		if err != nil {
			continue
		}
		kept[i].Meta = string(b)
	}
	return kept
}

// joinMenuPath 复刻前端 backEndRouterConverter 的路径拼接：相对 code 拼到父绝对路径下并折叠斜杠
func joinMenuPath(parent, code string) string {
	if parent == "" {
		parent = "/"
	}
	return collapseSlashes(parent + "/" + code)
}

// absMenuPath 复刻前端 toAbsolutePath：以 / 开头的 redirect 视为绝对路径，否则按父路径拼接
func absMenuPath(base, target string) string {
	if strings.HasPrefix(target, "/") {
		return target
	}
	return collapseSlashes(base + "/" + target)
}

func collapseSlashes(p string) string {
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return p
}

// 系统管理/资源管理
type ResourceManageVO struct {
	Id   int    `json:"id"`
	Pid  int    `json:"pid"`
	Name string `json:"name"`
	// Code 权限码（菜单为路由 path，按钮为 v-auth 用的码）：角色授权树与资源管理页都需要它才能
	// 把「界面上那个节点」和「代码里的拦截条件」对上；早前 VO 不返回它，前端类型却声明了
	// code: string，于是按码排查权限时只能靠猜
	Code       string     `json:"code"`
	Type       int        `json:"type"`
	Status     int        `json:"status"`
	Weight     int        `json:"weight"`
	Meta       string     `json:"meta"`
	Creator    string     `json:"creator"`
	CreateTime *time.Time `json:"createTime"`
}

type ResourceManageVOList []ResourceManageVO

type resourceManageItem struct {
	ResourceManageVO
	Children []resourceManageItem `json:"children"`
}

func (m *ResourceManageVOList) ToTrees(pid int) []resourceManageItem {
	var resourceTree []resourceManageItem

	list := m.findChildren(pid)
	if len(list) == 0 {
		return resourceTree
	}

	for _, v := range list {
		Children := m.ToTrees(int(v.Id))
		resourceTree = append(resourceTree, resourceManageItem{v, Children})
	}

	return resourceTree
}

func (m *ResourceManageVOList) findChildren(pid int) []ResourceManageVO {
	child := []ResourceManageVO{}

	for _, v := range *m {
		if v.Pid == pid {
			child = append(child, v)
		}
	}
	return child
}
