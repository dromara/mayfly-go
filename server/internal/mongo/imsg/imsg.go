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
	LogMongoSave = iota + consts.ImsgNumMongo
	LogMongoDelete
	LogMongoRunCmd
	LogUpdateDocs
	LogDelDocs
	LogInsertDocs
	LogMongoQueryDocs
	LogMongoCreateCollection
	LogMongoDropCollection
	LogMongoDropDatabase
	LogMongoCreateIndex
	LogMongoDropIndex
	LogMongoBatchUpdate
	LogMongoBatchDelete
	LogMongoExport
	LogMongoAggregate

	ErrMongoInfoExist
	ErrMongoNotFound
	ErrMongoInvalidId
	ErrMongoDatabaseEmpty
	ErrMongoCollectionEmpty
	ErrMongoUriRequired
	ErrMongoConnFailed
	ErrMongoDocsEmpty
	ErrMongoUpdateOperatorForbidden
	ErrMongoJsonInvalid
	ErrMongoCommandEmpty
	ErrMongoCmdPermDenied
	ErrMongoIdTokenInvalid
	ErrMongoIdTokenMissing
	ErrMongoConfirmMismatch
	ErrMongoExecFailed
	ErrMongoExecTimeout
	ErrMongoDocNotMatched
	ErrMongoDocConflict
	ErrMongoUnauthorized
	ErrMongoPipelineInvalid
	ErrMongoIndexSpecsInvalid
	ErrMongoBatchCountMismatch
	ErrMongoFormatUnsupported

	// 命令语义级别的可读名称，用于拼进权限拒绝提示
	LevelReadName
	LevelDataSaveName
	LevelDataDelName
	LevelStructSaveName
	LevelStructDelName
	LevelAdminName

	// ErrMongoCollectionAccessDenied 集合级对象策略拒绝。追加在末尾：id 由 iota 连续生成。
	ErrMongoCollectionAccessDenied
	// ErrMongoScriptUnsupported 配置了集合策略时拒绝服务端 JavaScript：$where/$function/$accumulator
	// 可绕过集合目标的静态解析访问其它集合。同样追加在末尾以保持既有 id 不变。
	ErrMongoScriptUnsupported
	// ErrMongoInvalidCode 实例 code 不合法（统一资源模型口径以 code 定位资源）
	ErrMongoInvalidCode

	// 资源能力（归一化）错误：追加在末尾，保持既有 id 不变
	ErrMongoUriEmbeddedCredentials
	ErrMongoUriInvalid

	// 行级过滤策略（mongo.row）在数据面的处置结果：追加在末尾，保持既有 id 不变
	// ErrMongoRowFilterUnsupported 当前操作形态无法安全合并行级过滤条件（跨集合/写入/导出/命令控制台等），已拒绝执行
	ErrMongoRowFilterUnsupported
	// ErrMongoRowFilterWriteDenied 集合配置了行级过滤策略，禁止写入/修改/删除（写进去的行同样不可见）
	ErrMongoRowFilterWriteDenied
	// ErrMongoRowFilterInvalid 行级过滤条件配置无效（非 JSON 对象或包含脚本操作符），按 fail-closed 拒绝执行
	ErrMongoRowFilterInvalid
)
