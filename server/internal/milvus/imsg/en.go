package imsg

import "mayfly-go/pkg/i18n"

var En = map[i18n.MsgId]string{
	LogSave:       "Milvus - Save",
	LogDelete:     "Milvus - Delete",
	LogGetConn:    "Milvus - Conn",
	LogUpdateDocs: "Milvus - Update Documents",
	LogDelDocs:    "Milvus - Delete Documents",
	LogInsertDocs: "Milvus - Insert Documents",

	ErrInfoExist: "that information already exists",

	ErrClientCreateFailed: "failed to create the Milvus client: {{.err}}",
}
