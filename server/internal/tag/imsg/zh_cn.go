package imsg

import "mayfly-go/pkg/i18n"

var Zh_CN = map[i18n.MsgId]string{
	// tag
	LogTagSave:   "标签树-保存信息",
	LogTagDelete: "标签树-删除信息",

	ErrNoAdminCreateTag:       "非管理员无法添加根标签",
	ErrNoPermissionCreateTag:  "无权添加该标签",
	ErrNoPermissionOpResource: "您无权操作该资源",
	ErrNoPermissionDeleteTag:  "您无权删除该标签",
	ErrConflictingCodePath:    "存在冲突的编号路径",

	// team
	LogTeamSave:         "团队-保存信息",
	LogTeamDelete:       "团队-删除信息",
	LogTeamAddMember:    "团队-新增成员",
	LogTeamRemoveMember: "团队-移除成员",

	ErrNameExist:    "团队名已存在",
	ErrMemeberExist: "成员已存在",

	// ac
	LogAcShowPwd: "授权凭证-查看密文",
	LogAcSave:    "授权凭证-保存",
	LogAcDelete:  "授权凭证-删除",

	ErrPublicAcRelated:            "该公共授权凭证已被关联",
	ErrResourceNoBindAc:           "资源至少需要绑定一个授权凭证，无法删除该凭证",
	ErrAcCodeExist:                "授权凭证编码[{{.acCode}}]已存在",
	ErrResourceTagNotExist:        "资源标签[{{.resourceCode}}]不存在, 请检查资源编号是否正确",
	ErrResourceNotExist:           "该授权凭证关联的资源信息不存在, 请检查资源编号",
	ErrPublicAcNotAllowModifyType: "公共授权凭证不允许修改凭证类型",
	ErrPublicAcNotExist:           "公共授权凭证[{{.acCode}}]不存在",

	ErrTagNameEmpty:          "标签/团队名称不能为空",
	ErrResourceTagProtected:  "资源标签节点由资源投影维护，不能在标签管理中直接修改或删除",
	ErrNoPermissionUpdateTag: "您无权修改该标签",
	ErrTagHasChildren:        "该标签存在子节点，请先删除子节点后再删除该标签",

	ErrLoginAccountNotFound:       "未获取到当前登录账号信息",
	ErrTagNotFound:                "标签不存在",
	ErrParentTagNotFound:          "父标签不存在",
	ErrTagNameTooLong:             "标签名称长度[{{.actual}}]超出限制[{{.max}}]",
	ErrTagRemarkTooLong:           "标签备注长度[{{.actual}}]超出限制[{{.max}}]",
	ErrTagCodePathTooLong:         "标签路径长度[{{.actual}}]超出限制[{{.max}}]",
	ErrResourceTagParamNil:        "保存资源标签参数不能为空",
	ErrResourceTagCodeEmpty:       "资源编码不能为空",
	ErrResourceTagTypeInvalid:     "资源类型[{{.type}}]无效",
	ErrResourceTagParentNotExist:  "存在无效的资源分组",
	ErrResourceTagParentNotPlain:  "资源分组[{{.codePath}}]不是普通标签",
	ErrRelateTagPathInvalid:       "存在无效的标签路径",
	ErrAuthCertRelateParamNil:     "关联授权凭证参数不能为空",
	ErrAuthCertResourceCodeEmpty:  "授权凭证关联的资源编码不能为空",
	ErrAuthCertResourceTypeEmpty:  "授权凭证关联的资源类型不能为空",
	ErrAuthCertNil:                "授权凭证不能为空",
	ErrAuthCertNotFound:           "授权凭证不存在",
	ErrPublicAcBindPublic:         "公共授权凭证不允许再绑定其他公共授权凭证",
	ErrPrivateAcToPublic:          "非公共授权凭证不允许修改为公共授权凭证",
	ErrAuthCertCodeTooLong:        "授权凭证编码长度不能超过{{.max}}个字符",
	ErrAuthCertCodeInvalid:        "授权凭证编码不能包含'/'或'|'",
	ErrPublicAcRefCodeEmpty:       "引用的公共授权凭证编码不能为空",
	ErrAuthCertCodeNotUnique:      "授权凭证编码[{{.acCode}}]不唯一",
	ErrAuthCertAccountNotExist:    "该资源不存在授权凭证账号",
	ErrOpLogTagNotFound:           "资源标签不存在",
	ErrTeamNotFound:               "团队不存在",
	ErrAccountNotExist:            "账号不存在",
	ErrAuthCertCodeEmpty:          "授权凭证编码不能为空",
	ErrAuthCertCiphertextRequired: "密文类型已变更，请重新输入密文",

	ErrTeamValidityInvalid:           "团队生效开始时间必须早于结束时间",
	ErrResourceTagParentRequired:     "资源至少需要归属一个资源分组",
	ErrConcurrentOperation:           "操作正在进行中，请稍后重试",
	ErrAuthCertTypeInvalid:           "授权凭证类型不合法",
	ErrAuthCertCiphertextTypeInvalid: "授权凭证密文类型不合法",
}
