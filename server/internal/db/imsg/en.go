package imsg

import "mayfly-go/pkg/i18n"

var En = map[i18n.MsgId]string{
	LogDbInstSave:   "DB - Save Instance",
	LogDbInstDelete: "DB - Delete Instance",

	ErrDbInstExist: "The database instance already exists",

	// db
	LogDbSave:       "DB - Save DB",
	LogDbDelete:     "DB - Delete DB",
	LogDbRunSQL:     "DB - Run SQL",
	LogDbRunSQLFile: "DB - Run SQL File",
	LogDbImportData: "DB - Import Data File",
	LogDbDump:       "DB - Export DB",

	SQLScripRunProgress: "sql execution progress",
	ErrDbNameExist:      "The database name already exists in this instance",
	ErrDbNotAccess:      "The operation permissions of database [{{.dbName}}] are not configured",
	LogDbTableAclSave:   "DB - Save table access control",
	LogDbTableAclDelete: "DB - Delete table access control",

	LogDbColumnAclSave:   "DB - Save column access control",
	LogDbColumnAclDelete: "DB - Delete column access control",

	ErrExportTicketNotFound:      "Export ticket not found",
	ErrExportTicketMismatch:      "This ticket is not an export ticket and cannot be used to download a backup",
	ErrExportTicketNotApproved:   "This export ticket has not been approved yet",
	ErrExportTicketExpired:       "This export ticket has expired (downloadable within 24 hours after approval)",
	ErrExportTicketNotOwner:      "Only the requester of this ticket may use it to download",
	ErrExportTicketInvalid:       "The ticket does not record a valid export scope (database and tables), so it cannot authorize a download",
	ErrExportTicketScopeMismatch: "The requested database or tables do not match the scope approved by the ticket",

	// Deprecated: kept for rendering historical audit logs; id must stay frozen (see imsg.go)
	ErrAclUnresolvable:      "This database enforces table/column access control, but the table references of this statement cannot be statically determined (derived table, subquery or parse failure); execution denied",
	ErrAccountsUnreadable:   "Cannot read accounts of this instance (usually missing read-only privileges): {{.reason}}",
	ErrAccountsUnsupported:  "Cannot inspect accounts on this instance: {{.reason}}",
	ErrRecoveryUnsupported:  "Cannot inspect recovery readiness on this instance: {{.reason}}",
	ErrDdlPrecheckTables:    "Precheck incomplete: failed to read table statistics ({{.err}})",
	ErrMetricUnsupported:    "Unsupported metric: {{.metric}}",
	ErrPerfUnsupported:      "This database type does not implement this performance diagnostic",
	ErrSlowQueryUnavailable: "Slow query statistics unavailable on this instance: {{.reason}}",
	ErrLockWaitUnavailable:  "Lock wait chains are unavailable on this instance: {{.reason}}. Check that performance_schema is enabled and the version supports it",

	ErrColumnAccessDenied:         "Access to column {{.column}} is denied (it is on the administrator's protected list)",
	ErrWholeTableReadDeniedByRule: "This table has protected columns (wildcard rules); exporting or copying the whole table would bypass column protection. Use query export with explicit columns instead",
	ErrWholeTableReadDenied:       "This table has columns you may not read ({{.columns}}); exporting or copying the whole table would bypass column protection. Use query export with explicit columns instead",
	ErrColumnAclColumnRequired:    "Select a column to protect",

	ErrTableAccessDenied:        "Access to table {{.table}} is denied (it is on the administrator's protected list)",
	ErrTableAclRolesUnavailable: "The account's roles could not be resolved, so table-level access is denied",
	ErrTableAclTableRequired:    "Select a table to protect",
	ErrTableNotAllowed:          "Access to table {{.table}} is denied (this database uses an allow-list and the table is not on it)",

	ErrExistRunFailSQL:      "There is an execution error in sql",
	ErrNeedSubmitWorkTicket: "this operation needs approval via a work ticket, and is executed automatically once approved",

	TriggerReasonDmlRequiresApproval: "the statement type is one of the selected types",
	TriggerReasonDmlWithoutWhere:     "the update or delete has no WHERE clause",
	TriggerReasonDestructiveDdl:      "it contains destructive DDL",
	TriggerReasonSqlSize:             "the SQL size exceeds the limit",
	ErrSQLExecCancelled:              "SQL execution cancelled",
	ErrSQLSplitUnterminated:          "unterminated {{.kind}} region at line {{.line}}, the statement boundary cannot be determined",

	// db transfer
	LogDtsSave:         "dts - Save data transfer task",
	LogDtsDelete:       "dts - Delete data transfer task",
	LogDtsChangeStatus: "dts - Change status",
	LogDtsRun:          "dts - Run data transfer task",
	LogDtsStop:         "dts - Stop data transfer task",
	LogDtsDeleteFile:   "dts - Delete transfer file",
	LogDtsRunSQLFile:   "dts - Run SQL File",
	LogDtsVerify:       "dts - Verify data",

	// data sync
	LogDataSyncSave:             "datasync - Save data sync task",
	LogDataSyncDelete:           "datasync - Delete data sync task",
	LogDataSyncChangeStatus:     "datasync - Change status",
	DataSyncSuccessMsg:          "the synchronous task was executed successfully. New data: {{.count}}",
	DataSyncFailMsg:             "execution failure: {{.msg}}",
	DataSyncingMsg:              "during the execution of this task, {{.count}} has been synchronized",
	DataSyncValidationMsg:       "data validation: source={{.srcCount}}, target={{.targetCount}}, diff={{.diff}}",
	DataSyncBiDirReverseCreated: "bidirectional sync: reverse task [{{.reverseTaskId}}] created for forward task [{{.forwardTaskId}}]",

	// db mask
	LogDbMaskRuleSave:        "mask - Save masking rule",
	LogDbMaskRuleDelete:      "mask - Delete masking rule",
	LogDbMaskTagSave:         "mask - Save masking column tag",
	LogDbMaskTagDelete:       "mask - Delete masking column tag",
	ErrMaskTagNeedAlgoOrRule: "A bind-action column tag requires an algorithm or a related rule",

	// scheduled task
	ErrTaskCronInvalid: "The cron expression [{{.cron}}] of the scheduled task is invalid, so it will never run as planned: {{.reason}}",

	// transfer export file
	LogDtsDownloadFile: "dts - Download transfer export file",

	// atomic batch execution
	ErrAtomicUnsupportedStmt:   "atomic execution supports only INSERT/UPDATE/DELETE, statement [{{.sql}}] is none of them: DDL is committed implicitly on some databases and cannot be rolled back, and query results take no part in rollback",
	ErrAtomicBatchRolledBack:   "statement {{.index}} of {{.total}} failed, the whole batch has been rolled back (previously succeeded statements took no effect either): {{.error}}",
	ErrSqlExecAuditAfterCommit: "SQL has executed and committed on the target database, but the audit record could not be saved; do NOT retry blindly, verify target state and ask an administrator to backfill the audit: {{.error}}",

	ErrSqlExecNotFoundToCancel: "no such running execution to cancel (it finished a while ago, ran on another serving instance, or the serving process restarted)",
	ErrSqlExecJustFinished:     "the execution just finished on its own; there is nothing to cancel",
	ErrSqlExecIdConflict:       "the execution id collides with another user's running execution; this request is rejected, please retry",
	ErrSqlExecNotOwned:         "only executions started by yourself can be cancelled",

	TriggerReasonRowsExceed:    "the estimated affected rows reach the threshold (or this database cannot produce an estimate)",
	TriggerReasonFullScan:      "the execution plan contains a full table/index scan",
	TriggerReasonBigTableDdl:   "the target table reaches the large-table threshold, confirm locking and duration risks before the structural change",
	TriggerReasonNoPrimaryKey:  "the target table has no primary key",
	TriggerReasonSelectStar:    "the query selects all columns with SELECT *",
	TriggerReasonMultiTableDml: "a multi-table update/delete cannot address old values per row",
	TriggerReasonTableInList:   "the target table is on the administrator's protected list",
	ErrReviewCheckNotEvaluated: "this check produced no verdict, which does not mean it did not match: {{.reason}}",
	ErrReviewNoSqlToAnalyze:    "no statement to analyze",
	ErrReviewNoTargetDb:        "a target database is required, otherwise the statement cannot be parsed and estimated with its dialect",
	ErrReviewNoTargetTable:     "the target table cannot be determined, so its size is unavailable",
	ErrReviewNoTableStats:      "statistics of the target table are unavailable, so its size cannot be judged",
	ReviewEstimateUnavailable:  "no row estimate is available this time: {{.reason}} (this does not mean zero rows affected, nor that the statement is safe)",

	LogDbCancelSession: "db - Cancel database session",
	LogDbCancelExec:    "db - Cancel SQL execution",

	ErrSessionCancelFailed: "failed to cancel session {{.sessionId}} (it may have already ended, or the statement finished): {{.reason}}",

	LogDbGenRollback: "db - Generate rollback SQL",

	ErrRollbackRecordNotFound:   "the sql execution record (id={{.id}}) was not found, so the old values captured at that time are unavailable",
	ErrRollbackNotExecuted:      "the sql execution record (id={{.id}}) is not a successfully executed change: the old values belong to a statement that never took effect, so rolling back would write stale values into live data",
	ErrRollbackUnsupportedType:  "only UPDATE, DELETE and INSERT execution records carry row data usable for rollback, this record is of type [{{.type}}]",
	ErrRollbackNoOldValue:       "this execution record has no old values: the capture either failed at execution time (see server logs) or the statement cannot be located row by row, so no rollback sql can be generated",
	ErrRollbackOldValueInvalid:  "the recorded row data cannot be parsed into a row set, no rollback sql was generated: {{.reason}}",
	ErrRollbackNoTable:          "the target table [{{.table}}] no longer exists or is unreadable, rollback sql cannot be shaped against it",
	ErrRollbackColumnGone:       "column [{{.column}}] from the captured row data no longer exists in table [{{.table}}]; generating anyway would misalign values with columns, so no rollback sql was generated",
	ErrRollbackPkChanged:        "the statement changed primary key column [{{.column}}]; old values hold only the previous key, so the updated rows cannot be located and no rollback sql was generated",
	RollbackTruncatedNote:       "row data is captured up to {{.cap}} rows, anything beyond was never recorded, so this covers only the captured rows",
	ErrRollbackNoPrimaryKey:     "table [{{.table}}] has no primary key, so rows cannot be located uniquely; a rollback without a key condition would affect other rows sharing the same values, so no rollback sql was generated",
	RollbackStmtUnparsedNote:    "the original statement could not be parsed; if that UPDATE also changed primary key columns, only the non-key columns are restored here (key restore needs manual handling)",
	RollbackUnverifiedNote:      "no post-execution row snapshot is available for this record (created before the snapshot feature or capture failed at that time), so no concurrency check was performed: the rollback may overwrite later modifications to these rows",
	RollbackBlockedNote:         "{{.count}} row(s) were modified, deleted or cannot be located after the change; their rollback statements were not generated and need manual reconciliation",
	ErrRollbackNoInsertSnapshot: "this INSERT record carries no captured insertion values (statement shape unsupported or capture failed at that time), so the newly inserted rows cannot be located and no rollback sql was generated",

	ErrSchemaDiffSameDb:        "a schema comparison needs two different databases: comparing a database with itself only yields 'no difference', which is not a result",
	ErrSchemaDiffNoTables:      "no table is available to compare on either side (the table list is empty, or the current account can read no tables)",
	ErrSchemaDiffTooManyTables: "at most {{.max}} tables can be compared at a time, please narrow the table list",
	SchemaDiffTruncatedNote:    "no table list was given, so only the first {{.max}} tables were compared ({{.total}} in total on both sides); the rest took part in neither verdict",

	LogDbExportQuery: "db - Export query result set",

	ErrQueryExportEmptySql:          "there is no statement to export",
	ErrQueryExportReadOnlyOnly:      "exporting re-executes the statement, so only querying statements are allowed; the current statement type is [{{.type}}]",
	ErrQueryExportFormatUnsupported: "the export format [{{.format}}] does not apply to a query result set, supported formats: {{.supported}}",

	LogDbExplainPlan: "db - Read SQL execution plan",

	ErrExplainUnavailable:   "no execution plan is available this time: {{.reason}} (this does not mean the statement needs no plan, nor that it is safe)",
	ErrTLSStatusUnavailable: "unable to read the encryption status of this connection: {{.reason}} (this means neither encrypted nor unencrypted)",

	ErrColumnValuesNoColumn: "column [{{.column}}] does not exist in table [{{.table}}] (or it has been dropped), so its values were not sampled",

	ErrSchemaBaselineEmpty:      "no table structure could be read from this database, so a baseline cannot be taken",
	SchemaBaselineTruncatedNote: "the baseline covers only the first {{.max}} tables ({{.total}} in this database); changes to the remaining tables are not reported as drift",
	SchemaDriftColumnCount:      "column count {{.from}}→{{.to}}",
	SchemaDriftPrimaryKeys:      "primary key {{.from}}→{{.to}}",
	SchemaDriftIndexCount:       "index count {{.from}}→{{.to}}",
	SchemaDriftColumnDefs:       "column definitions or column order changed",
	SchemaDriftNoPk:             "no primary key",
	SchemaDriftTableAdded:       "a table that the baseline does not contain",
	SchemaDriftTableRemoved:     "a table the baseline contains is no longer in the database",
	LogDbSchemaBaselineSave:     "db - Take table structure baseline",
	LogDbSchemaBaselineDel:      "db - Delete table structure baseline",

	// SQL draft (natural language to SQL)
	LogDbSqlDraft:                    "db - Generate SQL draft",
	ErrSqlDraftUnavailable:           "no usable AI model is configured, SQL draft is unavailable",
	ErrSqlDraftIntentUnknown:         "unsupported generation intent [{{.intent}}]",
	ErrSqlDraftPromptRequired:        "please describe what you need first",
	ErrSqlDraftParseFailed:           "the model output could not be parsed as SQL; an automatic repair was attempted",
	ErrSqlDraftUnknownTable:          "table [{{.table}}] does not exist in the target database",
	ErrSqlDraftUnknownColumn:         "column [{{.column}}] does not exist in the selected tables",
	ErrSqlDraftTableRestricted:       "the statement references a table that is not visible to this account, so it cannot be verified",
	ErrSqlDraftColumnRestricted:      "the statement references a field this account is not allowed to access",
	ErrSqlDraftWriteHint:             "this is a [{{.type}}] statement; running it requires confirmation or a work ticket according to policy",
	ErrSqlDraftPolicyUnavailable:     "the approval policy could not be read, so whether this statement needs approval is unconfirmed",
	ErrSqlDraftAclDenied:             "this statement would be rejected by table/column permissions; adjust it and try again",
	ErrSqlDraftPlanFullScan:          "the plan shows a full scan (about {{.rows}} rows estimated)",
	ErrSqlDraftContextTruncated:      "context exceeded the budget; low-priority fragments were dropped: {{.fragments}} (the result may miss that information)",
	ErrSqlDraftTablesTruncated:       "more than {{.max}} related tables found; only the first {{.max}} were included",
	ErrSqlDraftLinkerDegraded:        "table recall strategy [{{.linker}}] failed and was skipped",
	ErrSqlDraftChooserDegraded:       "no related table could be located from the table list; the result may reference non-existent tables",
	ErrSqlDraftRepairFailed:          "the automatic repair produced nothing parseable; the previous draft was kept",
	SqlDraftChooseReason:             "selected by the model from the table list",
	ErrSqlDraftModelTimeout:          "the model did not respond in time; retry later or make the request more specific",
	ErrSqlDraftModelFailed:           "the model call failed; check the model configuration or retry later: {{.reason}}",
	ErrSqlDraftNoTableLocated:        "no related table could be located from the description; name the table explicitly (or add business comments to tables/columns) and retry",
	ErrSqlDraftNeedApproval:          "this statement must go through a work ticket before it runs (the draft is never executed)",
	ErrSqlDraftNeedWarnAck:           "this statement matches a warning policy; confirm before running it",
	ErrSqlDraftValueNotSampled:       "value [{{.value}}] does not appear in the sampled values of column [{{.column}}] (see candidates); confirm whether this value really exists",
	ErrSqlDraftTargetUnconfirmed:     "the write target table [{{.table}}] is not a table matched from the request; please confirm it is not the wrong table",
	SqlDraftSiblingReason:            "sibling table sharing the same name suffix (included for column comparison)",
	SqlDraftIdentifierReason:         "the table name appears in the request description",
	SqlDraftCommentReason:            "the table comment matches the request",
	SqlDraftRelationReason:           "foreign key relation with an already selected table",
	ErrSqlDraftChooserTruncated:      "the database has {{.total}} tables, more than {{.max}}; only the {{.max}} most relevant ones were offered to the model",
	ErrSqlDraftMaterialTooLong:       "the request or editor material is too long (over {{.max}} characters); shorten it and retry",
	SqlDraftReasonJoiner:             "; ",
	SqlDraftMaterialIdentifierReason: "the table name appears in the editor selection or the statement under the cursor",
	SqlDraftGlossaryReason:           "table registered for the glossary term [{{.term}}]",
	LogDbAiTermSave:                  "db - Save SQL business glossary entry",
	LogDbAiTermDelete:                "db - Delete SQL business glossary entry",
	ErrAiTermRequired:                "the business term is required",
	ErrAiTermLimitExceeded:           "a database allows at most {{.max}} glossary entries; shorten it and retry",
	ErrAiTermNotFound:                "glossary entry not found",
	ErrSqlDraftNoTableSource:         "the statement references no table, so it cannot be verified against the schema; ignore this if a constant or function result is what you wanted",
	LogDbCopyTable:                   "DB - Copy Table",
	ErrRowFilterUnsupported:          "row-level policy is configured but this statement cannot be safely rewritten (only single-table SELECT is supported; UPDATE/DELETE, subqueries, joins and CTEs are rejected)",
	ErrViewReadDeniedByRule:          "a table this view depends on has column or row access policies (or the view definition cannot be resolved), so the mapping between view columns and base columns cannot be determined statically; access to the view is denied. Query the base table directly with explicit allowed columns instead",

	ErrDbTlsMaterialInvalid:           "the TLS certificate material is malformed, please upload it again",
	ErrDbTlsModeUnsupported:           "unsupported TLS mode [{{.mode}}]",
	ErrDbTypeUnsupported:              "unsupported database type [{{.variant}}]",
	ErrDbTlsModeNotSupportedByDialect: "database type [{{.variant}}] does not support TLS mode [{{.mode}}]",
	// Deprecated: instance deletion now cascades to its databases; kept to freeze the message id (see imsg.go)
	ErrDbInstanceHasDatabases: "this instance still has databases configured, please delete them first",

	ErrSessionsUnsupported: "the current database type does not support listing active sessions",
	ErrSessionsListFailed:  "failed to list active sessions: %s",

	ErrSyncFullRefreshBidirConflict: "full refresh replaces all target rows, so it cannot be combined with bidirectional conflict resolution; turn off bidirectional sync or use incremental merge mode instead",
	ErrSyncReconcileWithFilter:      "delete reconciliation requires the complete source set, so it cannot be combined with a filter condition: filtered-out rows would be treated as surplus on the target side and deleted",

	ErrDbAuthCertMismatch: "authorization credential [{{.acCode}}] does not belong to the selected database instance, please choose one under this instance",
}
