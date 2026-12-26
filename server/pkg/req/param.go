package req

import (
	"strconv"
	"strings"

	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/i18n"
)

// parsePathId 将字符串参数解析为正整数 id（允许首尾空白）。
func parsePathId(raw string) (uint64, bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

// PathId 严格解析路径中的正整数 id：缺失、非法或非正数按 msgId 抛出业务错误。
// 避免 id=0 落入「按 id 为新增」的保存分支或零值查询条件。
// 非法时以 id 属性传入原始值，供带 {{.id}} 占位符的模块文案渲染。
func (rc *Ctx) PathId(key string, msgId i18n.MsgId) uint64 {
	raw := rc.PathParam(key)
	id, ok := parsePathId(raw)
	if !ok {
		panic(errorx.NewBizI(rc.MetaCtx, msgId, "id", strings.TrimSpace(raw)))
	}
	return id
}

// PathIds 解析路径参数中以逗号分隔的正整数 id 列表（去重保序）；
// 任一项非法或非正数按 msgId 抛出业务错误，避免部分删除却返回成功。
// 非法项以 id 属性传入，供带 {{.id}} 占位符的模块文案渲染。
func (rc *Ctx) PathIds(key string, msgId i18n.MsgId) []uint64 {
	parts := strings.Split(rc.PathParam(key), ",")
	ids := make([]uint64, 0, len(parts))
	seen := make(map[uint64]struct{}, len(parts))
	for _, part := range parts {
		id, ok := parsePathId(part)
		if !ok {
			panic(errorx.NewBizI(rc.MetaCtx, msgId, "id", strings.TrimSpace(part)))
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}
