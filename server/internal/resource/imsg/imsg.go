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
	// —— 自定义属性录入（资源属性管理页）的校验错误 ——
	// id 由 iota 连续生成且会随操作日志落库：新增一律追加到 const 块末尾，
	// 插在中间会让其后全部 id 重编号、历史日志的 id→文案映射错位，而编译与单测都不报错。
	ErrAttrLabelEmpty = iota + consts.ImsgNumResource
	ErrAttrDataTypeUnknown
	ErrAttrDataTypeNotCreatable
	ErrAttrNotSearchable
	ErrAttrNotUnique
	ErrAttrNotListVisible
	ErrAttrNoDefaultValue
	ErrAttrRequiresOptions
	ErrAttrUniqueNeedsSearchable
	ErrAttrKeyInvalid
	ErrAttrKeyReserved
	ErrAttrKeyConflictBuiltin
	ErrAttrKeyConflictColumn
	ErrAttrKeyExists
	ErrAttrKeyImmutable
	ErrAttrTypeImmutable
	ErrAttrOptionsOnlyEnum
	ErrAttrOptionsInvalidJson
	ErrAttrOptionsEmpty
	ErrAttrOptionValueEmpty
	ErrAttrOptionLabelEmpty
	ErrAttrOptionValueDuplicate
	ErrAttrRulesInvalidJson
	ErrAttrRulesPatternInvalid
	ErrAttrRulesNoStringRule
	ErrAttrRulesNoNumericRule
	ErrAttrRulesMinLenGtMaxLen
	ErrAttrRulesMinGtMax
	ErrAttrRulesPatternOnEnum
	ErrAttrRebuildCursorInvalid
	ErrAttrValueDuplicate
	ErrTypeStateNotReady

	// —— 资源保存时的属性取值校验（界面直接展示，同样追加在块尾） ——
	ErrResNameEmpty
	ErrResNameTooLong
	ErrResVariantInvalid
	ErrResVariantNotAllowed
	ErrResHostEmpty
	ErrResPortRange
	ErrResPortNotAllowed
	ErrResTunnelInvalid
	ErrResTunnelSelf
	ErrExtraCustomNotObject
	ErrCustomAttrUnknown
	ErrAttrUnknown
	ErrAttrRequired
	ErrAttrSecretRequired
	ErrNeedString
	ErrNeedInt
	ErrNeedNumber
	ErrNeedBool
	ErrNeedStringArray
	ErrNeedDateString
	ErrNeedDatetimeString
	ErrNeedUrlString
	ErrNeedObject
	ErrNeedArray
	ErrDateInvalid
	ErrDatetimeInvalid
	ErrIpInvalid
	ErrUrlInvalid
	ErrPatternRuleInvalid
	ErrPatternMismatch
	ErrValueNotInOptions
	ErrValueTooLongMax
	ErrValueTooLong
	ErrValueTooShort
	ErrItemsTooFew
	ErrItemsTooMany
	ErrBelowMin
	ErrAboveMax
	ErrObjectFieldRequired
	ErrObjectFieldUnknown
	ErrAttrDataTypeUnsupported

	// —— 资源查询/保存入口的入参校验 ——
	ErrQueryRequired
	ErrAttrFilterNeedsType
	ErrAttrNotSearchableFilter
	ErrRequestBodyRequired
	ErrStatusViaSave
	ErrResTypeImmutable
	ErrAuthCertRequired
	ErrTunnelNotFound
	ErrStatusInvalid
	ErrResTypeNotRegistered
	ErrResNotFound
	ErrResExist
	ErrSchemaOutdated
	ErrResDisabled
	ErrMetricProviderNotRegistered
	ErrInvalidAttrGeneric
	ErrSecretAttrConflict

	// ErrTunnelVariantNotSupported 隧道目标资源的子类型不能作隧道入口（追加在末尾，保持既有 id 不变）
	ErrTunnelVariantNotSupported

	// —— API 入口参数校验与能力缺失（追加在末尾，保持既有 id 不变） ——
	ErrResCodeNotEmptyOnCreate
	ErrResCodeImmutable
	ErrResTypeMismatch
	ErrConnTesterNotRegistered
	ErrAuthCertRefCodeEmpty

	// msgIdEnd 必须是本 const 块的最后一项：它只用于文案齐备性断言（见 imsg_test.go），
	// 不参与任何渲染。有了它，新增消息常量时无需再同步修改测试里的条数
	msgIdEnd
)
