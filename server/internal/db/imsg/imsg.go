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
	// db inst
	LogDbInstSave = iota + consts.ImsgNumDb
	LogDbInstDelete

	ErrDbInstExist

	// db
	LogDbSave
	LogDbDelete
	LogDbRunSQL
	LogDbRunSQLFile
	LogDbImportData
	LogDbDump

	SQLScripRunProgress
	ErrDbNameExist
	ErrDbNotAccess

	// 表级访问控制
	LogDbTableAclSave
	LogDbTableAclDelete
	LogDbColumnAclSave
	LogDbColumnAclDelete
	ErrTableAccessDenied
	ErrTableAclRolesUnavailable
	ErrTableAclTableRequired
	ErrTableNotAllowed
	ErrColumnAccessDenied
	ErrWholeTableReadDenied
	ErrColumnAclColumnRequired

	// 性能诊断
	ErrPerfUnsupported
	ErrMetricUnsupported
	ErrDdlPrecheckTables
	ErrRecoveryUnsupported
	ErrAccountsUnsupported
	ErrAclUnresolvable
	// 已废弃：ACL 表引用不可静态解析时的语义改为「盲区放行 + 出口按列名遮盖」，代码不再引用；
	// 保留占位冻结 iota 编号——历史操作日志按消息 id 渲染，中段删除会使后续全部 id 漂移
	ErrAccountsUnreadable
	ErrExportTicketNotFound
	ErrExportTicketMismatch
	ErrExportTicketNotApproved
	ErrExportTicketExpired
	ErrExportTicketNotOwner
	ErrExportTicketInvalid
	ErrExportTicketScopeMismatch
	ErrSlowQueryUnavailable
	ErrLockWaitUnavailable

	ErrExistRunFailSQL
	ErrNeedSubmitWorkTicket

	// 触发策略检查项命中原因（用于拦截提示）
	TriggerReasonDmlRequiresApproval
	TriggerReasonDmlWithoutWhere
	TriggerReasonDestructiveDdl
	TriggerReasonSqlSize
	ErrSQLExecCancelled
	ErrSQLSplitUnterminated

	// db transfer
	LogDtsSave
	LogDtsDelete
	LogDtsChangeStatus
	LogDtsRun
	LogDtsStop
	LogDtsDeleteFile
	LogDtsRunSQLFile
	LogDtsVerify

	// data sync
	LogDataSyncSave
	LogDataSyncDelete
	LogDataSyncChangeStatus
	DataSyncSuccessMsg
	DataSyncFailMsg
	DataSyncingMsg
	DataSyncValidationMsg
	DataSyncBiDirReverseCreated

	// db mask
	LogDbMaskRuleSave
	LogDbMaskRuleDelete
	LogDbMaskTagSave
	LogDbMaskTagDelete
	ErrMaskTagNeedAlgoOrRule

	// 定时调度（同步任务与迁移任务共用）
	ErrTaskCronInvalid

	// 迁移导出文件下载：数据类产物被谁取走必须可查，因此单独留痕。
	// 新增 id 一律追加在末尾：id 由 iota 连续生成，插入中间会重编号已写入历史日志的 id
	LogDtsDownloadFile

	ErrAtomicUnsupportedStmt
	ErrAtomicBatchRolledBack
	ErrSqlExecAuditAfterCommit

	ErrSqlExecNotFoundToCancel
	ErrSqlExecNotOwned

	// 变更预检与库侧派生事实
	TriggerReasonRowsExceed
	TriggerReasonFullScan
	TriggerReasonBigTableDdl
	TriggerReasonNoPrimaryKey
	TriggerReasonSelectStar
	TriggerReasonMultiTableDml
	TriggerReasonTableInList
	ErrReviewCheckNotEvaluated
	ErrReviewNoSqlToAnalyze
	ErrReviewNoTargetDb
	ErrReviewNoTargetTable
	ErrReviewNoTableStats
	ReviewEstimateUnavailable

	LogDbCancelSession
	LogDbCancelExec

	// 取消会话失败：库侧拒绝原因得包成人话再上抛，不能直接把 `Error 1094 ...` 丢给界面
	ErrSessionCancelFailed

	// 回滚 SQL 生成
	LogDbGenRollback
	ErrRollbackRecordNotFound
	ErrRollbackNotExecuted
	ErrRollbackUnsupportedType
	ErrRollbackNoOldValue
	ErrRollbackOldValueInvalid
	ErrRollbackNoTable
	ErrRollbackColumnGone
	ErrRollbackPkChanged
	RollbackTruncatedNote
	ErrRollbackNoPrimaryKey
	RollbackStmtUnparsedNote
	RollbackUnverifiedNote
	RollbackBlockedNote
	ErrRollbackNoInsertSnapshot

	// 结构对比（漂移检测）
	ErrSchemaDiffSameDb
	ErrSchemaDiffNoTables
	ErrSchemaDiffTooManyTables
	SchemaDiffTruncatedNote

	// 查询结果集全量导出
	ErrQueryExportEmptySql
	ErrQueryExportReadOnlyOnly
	ErrQueryExportFormatUnsupported
	LogDbExportQuery

	// 执行计划可视化：拿不到计划必须明说，不能给出一张空图让人以为「计划里没有扫描」
	ErrExplainUnavailable
	LogDbExplainPlan

	// 测试连接后读取「本连接实际是否加密」的观测缺口（能力缺失或库侧拒绝）
	ErrTLSStatusUnavailable

	// 列值采样（编辑器值补全）
	ErrColumnValuesNoColumn

	// 表结构漂移基线
	ErrSchemaBaselineEmpty
	SchemaBaselineTruncatedNote
	SchemaDriftColumnCount
	SchemaDriftPrimaryKeys
	SchemaDriftIndexCount
	SchemaDriftColumnDefs
	SchemaDriftNoPk
	SchemaDriftTableAdded
	SchemaDriftTableRemoved
	LogDbSchemaBaselineSave
	LogDbSchemaBaselineDel

	// 取消比结算晚到一步（如长语句尾点取消）：与「查无此执行」是两种事实，必须分开回答
	ErrSqlExecJustFinished

	// 跨属主 execId 碰撞：登记的顶替行为不得绕过取消侧的属主校验
	ErrSqlExecIdConflict

	// SQL 草稿（自然语言转 SQL）：生成侧的事实与降级口径。
	// 新增 id 一律追加在末尾：id 由 iota 连续生成，插入中间会重编号已写入历史日志的 id
	LogDbSqlDraft
	ErrSqlDraftUnavailable
	ErrSqlDraftIntentUnknown
	ErrSqlDraftPromptRequired
	ErrSqlDraftParseFailed
	ErrSqlDraftUnknownTable
	ErrSqlDraftUnknownColumn
	ErrSqlDraftTableRestricted
	ErrSqlDraftColumnRestricted
	ErrSqlDraftWriteHint
	ErrSqlDraftPolicyUnavailable
	ErrSqlDraftAclDenied
	ErrSqlDraftPlanFullScan
	ErrSqlDraftContextTruncated
	ErrSqlDraftTablesTruncated
	ErrSqlDraftLinkerDegraded
	ErrSqlDraftChooserDegraded
	ErrSqlDraftRepairFailed
	SqlDraftChooseReason
	ErrSqlDraftModelTimeout
	ErrSqlDraftModelFailed
	ErrSqlDraftNoTableLocated
	ErrSqlDraftNeedApproval
	ErrSqlDraftNeedWarnAck
	ErrSqlDraftValueNotSampled
	ErrSqlDraftTargetUnconfirmed
	SqlDraftSiblingReason
	SqlDraftIdentifierReason
	SqlDraftCommentReason
	SqlDraftRelationReason
	ErrSqlDraftChooserTruncated
	ErrSqlDraftMaterialTooLong
	SqlDraftReasonJoiner
	SqlDraftMaterialIdentifierReason

	// 文生 SQL 业务词典（语义层）：召回依据、审计文案与条目校验
	SqlDraftGlossaryReason
	LogDbAiTermSave
	LogDbAiTermDelete
	ErrAiTermRequired
	ErrAiTermLimitExceeded
	ErrAiTermNotFound
	ErrSqlDraftNoTableSource

	// 复制表：DDL/写库操作的审计留痕。新增 id 一律追加在末尾，不得插入中间重编号历史日志
	LogDbCopyTable

	// ErrWholeTableReadDeniedByRule 只有通配列规则、枚举不出具体列名时的整表拒绝。
	// 同样追加在末尾：插入中间会重编号后续消息 id。
	ErrWholeTableReadDeniedByRule

	// ErrRowFilterUnsupported 命中行级策略但语句形态无法安全改写。追加在末尾：iota 连续。
	ErrRowFilterUnsupported

	// ErrViewReadDeniedByRule 视图依赖的表命中列/行规则，或视图定义无法解析时拒绝访问视图。追加在末尾：iota 连续。
	ErrViewReadDeniedByRule

	// 资源能力（归一化 / 校验 / 删除守卫）错误：追加在末尾，保持既有 id 不变
	ErrDbTlsMaterialInvalid
	ErrDbTlsModeUnsupported
	ErrDbTypeUnsupported
	ErrDbTlsModeNotSupportedByDialect
	// 已废弃：删除实例改为级联删除名下库配置，不再报错拒绝；保留占位冻结 iota 编号（历史日志按消息 id 渲染）
	ErrDbInstanceHasDatabases

	// 活动会话诊断：追加在末尾，保持既有 id 不变
	ErrSessionsUnsupported
	ErrSessionsListFailed

	// 数据同步：互斥的配置组合（全量刷新 ↔ 双向冲突、删除对账 ↔ 过滤条件）
	ErrSyncFullRefreshBidirConflict
	ErrSyncReconcileWithFilter

	// 库配置挂载凭证校验：追加在末尾，保持既有 id 不变
	ErrDbAuthCertMismatch
)
