package imsg

import (
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"
)

func init() {
	i18n.AppendLangMsg(i18n.Zh_CN, Zh_CN)
	i18n.AppendLangMsg(i18n.En, En)
}

const (
	// tag
	LogTagSave = iota + consts.ImsgNumTag
	LogTagDelete

	ErrNoAdminCreateTag
	ErrNoPermissionCreateTag
	ErrNoPermissionOpResource
	ErrNoPermissionDeleteTag
	ErrConflictingCodePath

	// team
	LogTeamSave
	LogTeamDelete
	LogTeamAddMember
	LogTeamRemoveMember

	ErrNameExist
	ErrMemeberExist

	// ac
	LogAcShowPwd
	LogAcSave
	LogAcDelete

	ErrPublicAcRelated
	ErrResourceNoBindAc
	ErrAcNameExist
	ErrResourceTagNotExist
	ErrResourceNotExist
	ErrPublicAcNotAllowModifyType
	ErrPublicAcNotExist

	// 追加在 const 块末尾：iota 生成的消息 id 会写进历史操作日志，插在中间会让已有条目错位
	ErrTagNameEmpty
)
