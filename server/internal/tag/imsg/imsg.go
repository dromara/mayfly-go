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
	ErrAcCodeExist
	ErrResourceTagNotExist
	ErrResourceNotExist
	ErrPublicAcNotAllowModifyType
	ErrPublicAcNotExist

	// 追加在 const 块末尾：iota 生成的消息 id 会写进历史操作日志，插在中间会让已有条目错位
	ErrTagNameEmpty
	ErrResourceTagProtected
	ErrNoPermissionUpdateTag
	ErrTagHasChildren

	// 标签管理、资源标签投影与授权凭证校验文案（追加在 const 块末尾，保持既有消息 id 不变）
	ErrLoginAccountNotFound
	ErrTagNotFound
	ErrParentTagNotFound
	ErrTagNameTooLong
	ErrTagRemarkTooLong
	ErrTagCodePathTooLong
	ErrResourceTagParamNil
	ErrResourceTagCodeEmpty
	ErrResourceTagTypeInvalid
	ErrResourceTagParentNotExist
	ErrResourceTagParentNotPlain
	ErrRelateTagPathInvalid
	ErrAuthCertRelateParamNil
	ErrAuthCertResourceCodeEmpty
	ErrAuthCertResourceTypeEmpty
	ErrAuthCertNil
	ErrAuthCertNotFound
	ErrPublicAcBindPublic
	ErrPrivateAcToPublic
	ErrAuthCertCodeTooLong
	ErrAuthCertCodeInvalid
	ErrPublicAcRefCodeEmpty
	ErrAuthCertCodeNotUnique
	ErrAuthCertAccountNotExist
	ErrOpLogTagNotFound

	// 团队与凭证入口参数校验（追加在 const 块末尾，保持既有消息 id 不变）
	ErrTeamNotFound
	ErrAccountNotExist
	ErrAuthCertCodeEmpty
	ErrAuthCertCiphertextRequired

	// 团队有效期、资源分组必填与并发互斥（追加在 msgIdEnd 之前，保持既有消息 id 不变）
	ErrTeamValidityInvalid
	ErrResourceTagParentRequired
	ErrConcurrentOperation

	// 凭证枚举合法性（追加在 msgIdEnd 之前，保持既有消息 id 不变）
	ErrAuthCertTypeInvalid
	ErrAuthCertCiphertextTypeInvalid

	// msgIdEnd 消息常量哨兵：新增常量须追加在它之前（仅用于齐备性测试，不参与渲染）
	msgIdEnd
)
