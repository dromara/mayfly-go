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
	LogSave = iota + consts.ImsgNumMilvus
	LogDelete
	LogGetConn

	LogUpdateDocs
	LogDelDocs
	LogInsertDocs
	ErrInfoExist

	// ErrClientCreateFailed 构建 Milvus 客户端失败（含底层驱动原始报错）
	ErrClientCreateFailed
)
