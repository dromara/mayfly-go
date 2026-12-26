package dto

import "mayfly-go/pkg/model"

type SaveTeam struct {
	Id                uint64          `json:"id"`
	Name              string          `json:"name" binding:"required,max=36" msg:"required=团队名称不能为空,max=团队名称长度不能超过36个字符"` // 名称
	ValidityStartDate *model.JsonTime `json:"validityStartDate"`                                                          // 生效开始时间
	ValidityEndDate   *model.JsonTime `json:"validityEndDate"`                                                            // 生效结束时间
	Remark            string          `json:"remark" binding:"max=255" msg:"max=团队备注长度不能超过255个字符"`                        // 备注说明

	CodePaths []string `json:"codePaths"` // 关联标签信息
}
