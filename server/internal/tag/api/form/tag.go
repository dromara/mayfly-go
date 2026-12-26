package form

type TagTree struct {
	Id     uint64 `json:"id"`
	Name   string `json:"name" binding:"required,max=50" msg:"required=标签名称不能为空,max=标签名称长度不能超过50个字符"`
	Remark string `json:"remark" binding:"max=255" msg:"max=标签备注长度不能超过255个字符"`
	// ParentCodePath 上限 687 = TagTreeCodePathMaxLen(700) - 12 位随机标签编码 - 1 个 "/"，
	// 由校验框架保证拼接后的 codePath 不超过列宽约束
	ParentCodePath string `json:"parentCodePath" binding:"max=687" msg:"max=标签路径长度不能超过700个字符"` // 创建子标签时的父标签路径（空表示根标签）；层级只由 codePath 表达
}
