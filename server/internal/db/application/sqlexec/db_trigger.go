package sqlexec

import (
	"context"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/dbm/sqlparser"
	"mayfly-go/internal/db/dbm/sqlparser/sqlstmt"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/internal/db/imsg"
	flowapp "mayfly-go/internal/flow/application"
	flowdto "mayfly-go/internal/flow/application/dto"
	flowentity "mayfly-go/internal/flow/domain/entity"
	"mayfly-go/internal/flow/domain/trigger"
	flowimsg "mayfly-go/internal/flow/imsg"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cast"
)

// StatementTableScope 计算语句的 ACL 表作用域（表清单 + 是否可静态确定）。
//
// 执行链与产物出口（如同步导出预检）必须共用同一口径：两处各算一套表清单/可信度，
// 会出现“执行侧拦截了但导出侧放行”的偏差。
func StatementTableScope(sql string, stmt sqlstmt.Stmt, parser sqlparser.SQLParser, cfg tokenizer.DialectConfig) (tables []string, resolvable bool) {
	return aclTableScope(sql, stmt, parser, cfg)
}

// 语句类型候选值，与执行器分派保持一致：
// select 为查询语句，read 为解析失败或无法归类的只读语句，merge 为 upsert 写语句，other 为其余语句
// dbStmtTypes 策略「语句类型」可选值：来自解析器的语句注册表（单一真源），
// 新增语句类型只要在 base/sharedStatementSpecs 填好 PolicyType 即自动出现。
var dbStmtTypes = sqlparser.PolicyStatementTypes()

// 破坏性 DDL 关键字默认集
var dbDestructiveKeywords = []string{"drop", "truncate", "rename"}

// 触发策略字段 key
const (
	dbFieldStmtType     = "stmtType"
	dbFieldSQL          = "sql"
	dbFieldSQLHasWhere  = "sqlHasWhere"
	dbFieldTargetTables = "targetTables"
	dbFieldSQLLength    = "sqlLength"
	// dbFieldSelectStar SELECT 列表里用了 * （含 t.* 与 UNION 各分支）
	dbFieldSelectStar = "selectStar"
	// dbFieldDmlTableCount 写语句涉及的表数量（>1 即多表更新/删除）
	dbFieldDmlTableCount = "dmlTableCount"
)

// 内置检查项 key
const (
	dbCheckDmlRequiresApproval = "db.dml-requires-approval"
	dbCheckDmlWithoutWhere     = "db.dml-without-where"
	dbCheckDestructiveDdl      = "db.destructive-ddl"
	dbCheckSqlSizeExceeds      = "db.sql-size-exceeds"
	dbCheckRowsExceeds         = "db.affected-rows-exceeds"
	dbCheckFullScan            = "db.full-scan"
	dbCheckBigTableDdl         = "db.ddl-on-large-table"
	dbCheckNoPrimaryKey        = "db.no-primary-key"
	dbCheckSelectStar          = "db.select-star"
	dbCheckMultiTableDml       = "db.multi-table-dml"
	dbCheckTableInList         = "db.table-in-list"
)

// init 注册 DBMS 执行 SQL 场景的触发策略能力。
//
// 元数据在包加载期注册，不依赖 IOC 实例；试算解析内部按需取用应用服务
func init() {
	flowapp.RegisterTriggerBiz(trigger.BizMeta{
		BizType: DbSQLExecFlowBizType,
		// 治理的资源类型：保存校验据此判断兜底级别在这些资源上落不落得了地
		GovernPaths:    [][]int8{{consts.ResourceTypeDbInstance, consts.ResourceTypeAuthCert, consts.ResourceTypeDbName}},
		Approvable:     true,
		Fields:         dbTriggerFields(),
		Checks:         dbTriggerChecks(),
		Presets:        dbTriggerPresets(),
		SimulateFields: dbSimulateInputs(),
		Simulate:       simulateDbTriggerInput,
	})
}

func dbTriggerFields() []trigger.TriggerField {
	return []trigger.TriggerField{
		{
			Key: dbFieldStmtType, TitleKey: "flow.field.stmtType", Group: "statement", Type: trigger.TypeEnum,
			Options: collx.ArrayMap(dbStmtTypes, func(item string) trigger.FieldOption {
				return trigger.FieldOption{Value: item}
			}),
		},
		{Key: dbFieldSQL, TitleKey: "flow.field.sql", Group: "statement", Type: trigger.TypeString},
		{
			Key: dbFieldSQLLength, TitleKey: "flow.field.sqlLength", Group: "statement", Type: trigger.TypeNumber,
			Resolve: func(tc *trigger.Context) (any, error) {
				sql, _ := tc.RawValue(dbFieldSQL)
				return len(sql), nil
			},
		},
		{Key: dbFieldSQLHasWhere, TitleKey: "flow.field.sqlHasWhere", Group: "risk", Type: trigger.TypeBool},
		{Key: dbFieldTargetTables, TitleKey: "flow.field.targetTables", Group: "target", Type: trigger.TypeStringList},
		{Key: dbFieldSelectStar, TitleKey: "flow.field.selectStar", Group: "statement", Type: trigger.TypeBool},
		{Key: dbFieldDmlTableCount, TitleKey: "flow.field.dmlTableCount", Group: "statement", Type: trigger.TypeNumber},
		// 以下四个都要查库，全部做成惰性派生：条件没引用到就不会付这次 EXPLAIN/内省的开销，
		// 未绑定流程定义的库更是完全不进入这条路径（见 evaluateSQLTrigger 的 procdef 空判）
		explainField(dbFieldEstimatedRows, "flow.field.estimatedRows", trigger.TypeNumber, func(res *dbi.ExplainResult) any { return res.Rows }),
		explainField(dbFieldEstimateKind, "flow.field.estimateKind", trigger.TypeString, func(res *dbi.ExplainResult) any { return res.EstimateKind }),
		explainField(dbFieldFullScan, "flow.field.fullScan", trigger.TypeBool, func(res *dbi.ExplainResult) any { return res.FullScan }),
		{
			Key: dbFieldTargetTableNoPk, TitleKey: "flow.field.targetTableNoPk", Group: "risk", Type: trigger.TypeBool,
			Resolve: func(tc *trigger.Context) (any, error) {
				missing, err := noPrimaryKeyTables(tc.GoContext(), tc)
				if err != nil {
					return nil, err
				}
				return len(missing) > 0, nil
			},
		},
		{
			Key: dbFieldTargetTableRows, TitleKey: "flow.field.targetTableRows", Group: "target", Type: trigger.TypeNumber,
			Resolve: func(tc *trigger.Context) (any, error) {
				return maxTargetTableRows(tc.GoContext(), tc)
			},
		},
	}
}

// explainField 构造由执行计划派生的惰性字段：三处风险字段共用同一份 explainOnce 结果。
func explainField(key, titleKey string, fieldType trigger.FieldType, pick func(res *dbi.ExplainResult) any) trigger.TriggerField {
	return trigger.TriggerField{
		Key: key, TitleKey: titleKey, Group: "risk", Type: fieldType,
		Resolve: func(tc *trigger.Context) (any, error) {
			res, err := explainOnce(tc)
			if err != nil {
				return nil, err
			}
			return pick(res), nil
		},
	}
}

// attachDbFacts 附加库定位信息，供上面这些要查库的派生字段按需取连接。
//
// 只放标量（dbCode + 库名）而不放连接对象：事实集合会被写进日志与试算回显，
// 放连接会让序列化出问题，也让「谁能取消谁的执行」这类判定误以为拿着连接就等于有权限
func attachDbFacts(attributes map[string]any, dbConn *dbi.DbConn) {
	if dbConn == nil || dbConn.Info == nil {
		return
	}
	attributes[dbAttrDbCode] = dbConn.Info.DbCode
	attributes[dbAttrDbName] = dbConn.Info.Database
}

// derivedValue 取派生字段的原始值；取不到（方言不支持、连接不可用、字段未提供）一律上抛 error，
// 由调用方决定 fail-closed 还是跳过，不得静默当成零值。
func derivedValue(tc *trigger.Context, key string) (any, error) {
	field, ok := trigger.FieldOf(DbSQLExecFlowBizType, key)
	if !ok {
		return nil, errorx.NewBizf("trigger field %s is not registered", key)
	}
	value, found, err := tc.FieldValue(field)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errorx.NewBizf("trigger field %s has no value for this statement", key)
	}
	return value, nil
}

// derivedNumber 取数值型派生字段。
//
// 取不到（方言不支持、连接不可用、字段未提供）一律上抛 error 而不是返回 0：
// 返回 0 会让「估算行数超阈值需审批」在算不出来的库上永远不命中，即配了规则却静默不生效
func derivedNumber(tc *trigger.Context, key string) (float64, error) {
	value, err := derivedValue(tc, key)
	if err != nil {
		return 0, err
	}
	return cast.ToFloat64(value), nil
}

// derivedBool 取布尔型派生字段，语义同 derivedNumber：算不出来就是无法判定
func derivedBool(tc *trigger.Context, key string) (bool, error) {
	value, err := derivedValue(tc, key)
	if err != nil {
		return false, err
	}
	return trigger.ParamBool(map[string]any{"value": value}, "value"), nil
}

// stmtWritesRows 语句是否会改动已有数据：只有这三类 DML 存在「影响行数」这个量。
//
// DDL 与查询没有影响行数：把按行数的规则套在 ALTER 上，要么根本取不到计划（mysql 的 EXPLAIN 不接受 DDL）
// 而按 fail-closed 报成高危，要么报个 0 行，两种结论都没信息量；结构变更的风险由
// ddl-on-large-table 承担，两条规则各管一段才不会互相抵消
func stmtWritesRows(stmtType string) bool {
	switch stmtType {
	case string(sqlstmt.StmtTypeInsert), string(sqlstmt.StmtTypeUpdate), string(sqlstmt.StmtTypeDelete):
		return true
	}
	return false
}

// stmtLocatesRows 语句是否需要在既有行上定位：只有 UPDATE/DELETE 存在「表没主键就无从按行回滚与审计」的问题，
// 往无主键表 INSERT 是建模问题，不该伪装成一条变更风险
func stmtLocatesRows(stmtType string) bool {
	return stmtType == string(sqlstmt.StmtTypeUpdate) || stmtType == string(sqlstmt.StmtTypeDelete)
}

// stmtHasPlan 语句能否拿到执行计划（与各方言 EXPLAIN 的支持范围一致）。
//
// 拿不到计划的语句（DDL、SHOW 等）不该因为「没有计划」被报一句提醒
func stmtHasPlan(stmtType string) bool {
	return stmtWritesRows(stmtType) || stmtType == string(sqlstmt.StmtTypeSelect)
}

func dbTriggerChecks() []trigger.CheckDef {
	return []trigger.CheckDef{
		{
			Key: dbCheckDmlRequiresApproval, TitleKey: "flow.check.dmlRequiresApproval", Summary: imsg.TriggerReasonDmlRequiresApproval,
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Params: []trigger.CheckParam{{
				Key: "stmtTypes", TitleKey: "flow.checkParam.stmtTypes", Type: trigger.TypeEnum, Required: true,
				Default: []string{"insert", "update", "delete", "merge", "ddl"},
				Options: collx.ArrayMap(dbStmtTypes, func(item string) trigger.FieldOption {
					return trigger.FieldOption{Value: item}
				}),
			}},
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				return trigger.OneOf(stmtType, trigger.ParamStrings(params, "stmtTypes")), nil
			},
		},
		{
			Key: dbCheckDmlWithoutWhere, TitleKey: "flow.check.dmlWithoutWhere", Summary: imsg.TriggerReasonDmlWithoutWhere,
			DescriptionKey: "flow.checkDesc.dmlWithoutWhere",
			BizTypes:       []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if stmtType != string(sqlstmt.StmtTypeUpdate) && stmtType != string(sqlstmt.StmtTypeDelete) {
					return false, nil
				}
				// 取值缺失说明调用方未提供解析结果，按存在无 WHERE 风险处理
				hasWhere, provided := tc.Attribute(dbFieldSQLHasWhere)
				return !provided || !trigger.ParamBool(map[string]any{"value": hasWhere}, "value"), nil
			},
		},
		{
			Key: dbCheckDestructiveDdl, TitleKey: "flow.check.destructiveDdl", Summary: imsg.TriggerReasonDestructiveDdl,
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Params: []trigger.CheckParam{{
				Key: "keywords", TitleKey: "flow.checkParam.keywords", Type: trigger.TypeStringList, Required: true,
				Default: dbDestructiveKeywords,
			}},
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if stmtType != string(sqlstmt.StmtTypeDDL) {
					return false, nil
				}
				sql, _ := tc.RawValue(dbFieldSQL)
				for _, keyword := range trigger.ParamStrings(params, "keywords") {
					if trigger.ContainsFold(sql, keyword) {
						return true, nil
					}
				}
				return false, nil
			},
		},
		{
			Key: dbCheckSqlSizeExceeds, TitleKey: "flow.check.sqlSizeExceeds", Summary: imsg.TriggerReasonSqlSize,
			DescriptionKey: "flow.checkDesc.sqlSizeExceeds",
			BizTypes:       []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityWarning,
			Params: []trigger.CheckParam{{
				Key: "maxKb", TitleKey: "flow.checkParam.maxKb", Type: trigger.TypeNumber, Required: true,
				Default: float64(2048), Min: ptrFloat(1), Max: ptrFloat(1024 * 1024),
			}},
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				sql, _ := tc.RawValue(dbFieldSQL)
				maxBytes := trigger.ParamFloat(params, "maxKb", 2048) * 1024
				return float64(len(sql)) > maxBytes, nil
			},
		},
		{
			Key: dbCheckRowsExceeds, TitleKey: "flow.check.affectedRowsExceeds", Summary: imsg.TriggerReasonRowsExceed,
			DescriptionKey: "flow.checkDesc.affectedRowsExceeds",
			BizTypes:       []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Params: []trigger.CheckParam{{
				Key: "maxRows", TitleKey: "flow.checkParam.maxRows", Type: trigger.TypeNumber, Required: true,
				Default: float64(100000), Min: ptrFloat(1),
			}},
			// 估算取不到时按命中处理（fail-closed）：这条规则的用途是「大改动必须有人看过」，
			// 算不出来就放行等于把最坏的情况留给自动通过
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if !stmtWritesRows(stmtType) {
					return false, nil
				}
				rows, err := derivedNumber(tc, dbFieldEstimatedRows)
				if err != nil {
					logx.WarnfContext(ctx, "db trigger: affected rows is unavailable, treated as hit: %s", err.Error())
					return true, nil
				}
				return rows > trigger.ParamFloat(params, "maxRows", 100000), nil
			},
		},
		{
			Key: dbCheckFullScan, TitleKey: "flow.check.fullScan", Summary: imsg.TriggerReasonFullScan,
			DescriptionKey: "flow.checkDesc.fullScan",
			// 默认「仅提醒」：这是性能提示，不是权限边界；且拿不到计划时选择不打扰用户
			// （安全兜底已由 affected-rows-exceeds 的 fail-closed 承担，两个检查各管一段才不会互相抵消）
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityWarning,
			Evaluate: func(ctx context.Context, tc *trigger.Context, _ map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if !stmtHasPlan(stmtType) {
					return false, nil
				}
				fullScan, err := derivedBool(tc, dbFieldFullScan)
				if err != nil {
					logx.WarnfContext(ctx, "db trigger: the execution plan is unavailable, skip the full-scan check: %s", err.Error())
					return false, nil
				}
				return fullScan, nil
			},
		},
		{
			Key: dbCheckBigTableDdl, TitleKey: "flow.check.ddlOnLargeTable", Summary: imsg.TriggerReasonBigTableDdl,
			DescriptionKey: "flow.checkDesc.ddlOnLargeTable",
			BizTypes:       []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Params: []trigger.CheckParam{{
				Key: "minRows", TitleKey: "flow.checkParam.minRows", Type: trigger.TypeNumber, Required: true,
				Default: float64(1000000), Min: ptrFloat(1),
			}},
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if stmtType != string(sqlstmt.StmtTypeDDL) {
					return false, nil
				}
				rows, err := derivedNumber(tc, dbFieldTargetTableRows)
				if err != nil {
					logx.WarnfContext(ctx, "db trigger: table statistics are unavailable, treated as hit: %s", err.Error())
					return true, nil
				}
				return rows >= trigger.ParamFloat(params, "minRows", 1000000), nil
			},
		},
		{
			Key: dbCheckNoPrimaryKey, TitleKey: "flow.check.noPrimaryKey", Summary: imsg.TriggerReasonNoPrimaryKey,
			DescriptionKey: "flow.checkDesc.noPrimaryKey",
			// 无主键表上 UPDATE/DELETE 无法按行定位（回滚与审计都失去依据），默认需审批
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Evaluate: func(ctx context.Context, tc *trigger.Context, _ map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if !stmtLocatesRows(stmtType) {
					return false, nil
				}
				noPk, err := derivedBool(tc, dbFieldTargetTableNoPk)
				if err != nil {
					logx.WarnfContext(ctx, "db trigger: primary key information is unavailable, treated as hit: %s", err.Error())
					return true, nil
				}
				return noPk, nil
			},
		},
		{
			Key: dbCheckSelectStar, TitleKey: "flow.check.selectStar", Summary: imsg.TriggerReasonSelectStar,
			DescriptionKey: "flow.checkDesc.selectStar",
			// 默认「仅提醒」：SELECT * 是性能与可维护性问题，不是权限边界。
			// 需要用它挡「大字段表全列拉取」时，管理员把它提级即可
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityWarning,
			Evaluate: func(ctx context.Context, tc *trigger.Context, _ map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if stmtType != string(sqlstmt.StmtTypeSelect) {
					return false, nil
				}
				// 事实缺失（只有关键字分类、没有 AST）时判不命中：这是风格规则，
				// 不能因为解析不出结构就拦人
				star, ok := tc.Attribute(dbFieldSelectStar)
				if !ok {
					return false, nil
				}
				matched, _ := star.(bool)
				return matched, nil
			},
		},
		{
			Key: dbCheckMultiTableDml, TitleKey: "flow.check.multiTableDml", Summary: imsg.TriggerReasonMultiTableDml,
			DescriptionKey: "flow.checkDesc.multiTableDml",
			// 多表更新/删除的旧值采集与回滚一律 fail-closed 跳过（无法按行定位），
			// 因此默认要求审批：让「改了什么、怎么退回去」在事前就有人看过
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Evaluate: func(ctx context.Context, tc *trigger.Context, _ map[string]any) (bool, error) {
				stmtType, _ := tc.RawValue(dbFieldStmtType)
				if stmtType != string(sqlstmt.StmtTypeUpdate) && stmtType != string(sqlstmt.StmtTypeDelete) {
					return false, nil
				}
				raw, ok := tc.Attribute(dbFieldDmlTableCount)
				if !ok {
					return false, nil
				}
				count, _ := raw.(int)
				return count > 1, nil
			},
		},
		{
			Key: dbCheckTableInList, TitleKey: "flow.check.tableInList", Summary: imsg.TriggerReasonTableInList,
			DescriptionKey: "flow.checkDesc.tableInList",
			// 把「指定表需审批」变成开箱可用的检查项：此前只能靠自定义条件手填目标表，
			// 而自定义条件不区分合规意图，配置期也看不出这条策略在保护什么
			BizTypes: []string{DbSQLExecFlowBizType}, Default: flowentity.SeverityRequired,
			Params: []trigger.CheckParam{{
				Key: "tables", TitleKey: "flow.checkParam.tables", Type: trigger.TypeStringList, Required: true,
			}},
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				configured := trigger.ParamStrings(params, "tables")
				if len(configured) == 0 {
					// 名单为空 = 没有要保护的表，不命中（而不是拦全部）
					return false, nil
				}
				for _, target := range targetTablesOf(tc) {
					for _, want := range configured {
						// 表名大小写随方言与建表方式变化：不区分大小写比对，
						// 否则把表名写成大写就绕过了保护名单
						if strings.EqualFold(target, want) {
							return true, nil
						}
					}
				}
				return false, nil
			},
		},
	}
}

// dbTriggerPresets 常见意图的预置组合，用户一键套用而不用自己拼条件
func dbTriggerPresets() []trigger.PolicyPreset {
	return []trigger.PolicyPreset{
		{Key: "standard", TitleKey: "flow.policy.presetStandard", CheckKeys: []string{dbCheckDmlRequiresApproval}},
		{Key: "strict", TitleKey: "flow.policy.presetStrict", CheckKeys: []string{
			dbCheckDmlRequiresApproval, dbCheckDmlWithoutWhere, dbCheckDestructiveDdl,
			dbCheckMultiTableDml, dbCheckSelectStar,
		}},
		{Key: "loose", TitleKey: "flow.policy.presetLoose", CheckKeys: []string{dbCheckDestructiveDdl}},
	}
}

// dbSimulateInputs 试算需要目标库与 SQL：语句分类依赖方言解析器，
// 不指定目标库就试算等于用另一套分类口径，结论可能与真实执行不一致
func dbSimulateInputs() []trigger.SimulateInput {
	return []trigger.SimulateInput{
		// 目标库让管理员从资源树里选：库里自增主键没人背得出来，手填 id 的表单等于不可用；
		// 选中后库名一并带出（NameKey），仍可改成同一资产下的其它库
		{Key: "dbCode", TitleKey: "flow.simulate.dbCode", Type: trigger.TypeString, EditorKey: "db-select", NameKey: "db", Required: true},
		{Key: "db", TitleKey: "flow.simulate.db", Type: trigger.TypeString},
		{Key: "sql", TitleKey: "flow.simulate.sql", Type: trigger.TypeString, PlaceholderKey: "flow.simulate.sqlPlaceholder", Required: true, Multiline: true},
	}
}

// ptrFloat 便于在参数定义里内联声明边界值
func ptrFloat(value float64) *float64 {
	return &value
}

// tableAclEnabled 该库是否配置了表访问控制规则
func (d *DbSQLExecAppImpl) tableAclEnabled(ctx context.Context, conn *dbi.DbConn) (bool, error) {
	if d.tableAcl == nil || conn == nil || conn.Info == nil {
		return false, nil
	}
	return d.tableAcl.HasRules(ctx, conn.Info.DbCode)
}

// assertTableAcl 表级权限闸门：语句的目标表命中保护名单即拒绝。
//
// 目标表取自与触发策略同一份事实（sqlTriggerFacts）：两处各判一套必然出现
// 「策略看到表 A、权限看不到」的偏差。未注入实现（单测直接构造）视为未配置规则。
func (d *DbSQLExecAppImpl) assertTableAcl(ctx context.Context, sqlExecParam *sqlExecParam) error {
	return d.assertTableAclMode(ctx, sqlExecParam, true)
}

// assertTableAclCheckOnly 与 assertTableAcl 同源，但**不消费**行谓词改写结果：
// 调用方拿到的是原 SQL（AI 只读查询、导入/同步预检），命中行谓词只能拒绝。
// 若误用执行版（改写局部副本但返回 nil），调用方仍会执行原 SQL，等于静默绕过。
func (d *DbSQLExecAppImpl) assertTableAclCheckOnly(ctx context.Context, sqlExecParam *sqlExecParam) error {
	return d.assertTableAclMode(ctx, sqlExecParam, false)
}

func (d *DbSQLExecAppImpl) assertTableAclMode(ctx context.Context, sqlExecParam *sqlExecParam, rewriteRowFilter bool) error {
	if d.tableAcl == nil || sqlExecParam == nil || sqlExecParam.DbConn == nil || sqlExecParam.DbConn.Info == nil {
		return nil
	}
	scope, err := d.aclScopeFor(ctx, sqlExecParam.DbConn, sqlExecParam.SQL, sqlExecParam.Stmt)
	if err != nil {
		return err
	}
	tables, resolvable := scope.Tables, scope.Resolvable
	dbCode := sqlExecParam.DbConn.Info.DbCode
	// 一条语句一次判定：可信度 + 表级 + 列级（列级与表级是两套独立规则，
	// 表没被整体挡住不等于列可以随便读）
	if err := d.tableAcl.AssertStatementAllowed(ctx, dbCode, tables, resolvable, statementColumnRefs(sqlExecParam.Stmt, sqlExecParam.DbConn.LexConfig())); err != nil {
		return err
	}
	// 视图投影列与底层列的对应关系无法静态建立：作用域内有视图时按整表只读口径保守判定，
	// 避免通过视图别名/表达式绕过底层表的列级与行级隔离
	if err := AssertViewScopeRulesAllowed(ctx, d.tableAcl, dbCode, scope); err != nil {
		return err
	}
	// 行级谓词：放在表/列判定之后、执行之前；无法安全改写即拒绝（不改写就不放行）
	if rewriteRowFilter {
		return d.applyRowFilters(ctx, sqlExecParam, tables, resolvable)
	}
	return d.applyRowFiltersForCheck(ctx, sqlExecParam, tables, resolvable)
}

// aclTableScope 从解析结果里取「表引用」并给出「这份清单是否可信」。
//
// 触发策略那侧的 targetTables 是给规则匹配用的粗口径，直接拿来做权限判定会漏人：
//   - 派生表在 AST 里只是名为 "(SELECT ...)" 的表引用，内层真实表根本不在清单里；
//   - INSERT…SELECT 只有写入目标，来源表缺失；
//   - 条件子查询（WHERE ... IN (SELECT ... FROM t_secret)）完全不进清单；
//   - 解析失败时 Stmt 为 nil，清单为空。
//
// 这些形态一律返回 resolvable=false。ACL 层对不可判定的处置是「放行执行 + 出口按列名
// 兜底遮盖被保护列」（见 AssertStatementAllowed）：清单里看得见的部分照常判，
// 盲区不再整条拒绝。
//
// OTHER 类（SHOW / EXPLAIN / CALL）要再分一层：
//   - EXPLAIN：内层语句才是真正的表引用来源，按内层语句的作用域判定；
//     带 ANALYZE 时会**真正执行**内层语句，作用域同样取内层——按不可判定处理反而会在
//     「不可判定即放行」的策略下退化成不判表的盲区。
//   - DESC/DESCRIBE 与 SHOW CREATE TABLE：会读取指定表的元数据，
//     提取表名交给表级 ACL 判定（受保护表被拒），不能按「无表清单」整体放行。
//   - 其余只读形态（SHOW TABLES、SET 等）：不碰业务表，按无表清单放行。
//   - CALL/EXECUTE 的过程体里访问哪些表在客户端无法判定——按不可判定处理：
//     表级拦不住过程体（出口遮盖只兜列值），这是已知边界而不是意外。
func aclTableScope(sql string, stmt sqlstmt.Stmt, parser sqlparser.SQLParser, cfg tokenizer.DialectConfig) (tables []string, resolvable bool) {
	if stmt == nil {
		return nil, false
	}
	tables, _ = sqlTriggerFacts(sql, stmt)[dbFieldTargetTables].([]string)
	for _, table := range tables {
		if strings.HasPrefix(strings.TrimSpace(table), "(") {
			return tables, false
		}
	}
	switch stmt.StmtKind() {
	case sqlstmt.KindSelect:
		if sel, ok := stmt.(*sqlstmt.SelectStmt); ok && (sel.WriteType != "" || sel.Into) {
			// 内嵌写（数据修改型 CTE / 嵌套写）与 SELECT INTO 的目标/内嵌源未完整建模，
			// 顶层表清单不能代表完整作用域：按不可静态判定处理
			return tables, false
		}
		// 条件子查询 / 标量子查询里的表**不在** targetTables 里（清单只收 FROM/JOIN/UNION）。
		// 语句里出现第二个 SELECT（或括号内的 TABLE 查询）就说明清单不完整：
		// `select * from t_db where id in (select id from t_secret)`
		// 此前按「清单可信」放行，等于用一条 IN 子查询即可读到被保护表。
		// 关键字计数按方言词法跳过字符串/引用标识符/注释，避免 `WHERE note = 'select'` 被误判。
		if cfg.CountKeyword(sql, "select") > 1 || hasNestedTableQuery(sql, cfg) {
			return tables, false
		}
		return tables, true
	case sqlstmt.KindInsert, sqlstmt.KindUpdate, sqlstmt.KindDelete:
		// 写语句里出现 SELECT 就意味着存在来源/子查询表，而它们不在清单里。
		// 空目标清单同样不能代表“没有表”：INSERT ALL 等形态解析器会主动跳过。
		if len(tables) == 0 || cfg.CountKeyword(sql, "select") > 0 || hasNestedTableQuery(sql, cfg) {
			return tables, false
		}
		return tables, true
	case sqlstmt.KindMerge:
		// MERGE 的 USING 源、ON 条件与 WHEN 子句未完整建模，只看到 INTO 目标不足以放行。
		return tables, false
	case sqlstmt.KindDdl:
		// CTAS/CREATE VIEW/过程/触发器等 DDL 的定义体可能读写未列出的表：标成不可判定
		// （目标表在清单里仍照判），不能用目标表清单冒充完整依赖。代价是 CTAS 会把
		// 盲区表的数据复制进新表——复制是写语句的固有形态，出口遮盖拦不住，属已知边界
		return tables, false
	case sqlstmt.KindWith:
		// CTE：内层真实表不一定出现在清单里
		return tables, false
	}
	// EXPLAIN：内层语句才是真正的表引用来源。纯 EXPLAIN 只出计划（只读），
	// EXPLAIN ANALYZE 则会**真正执行**内层语句（StmtKind 同为 KindOther）——
	// 两种形态的作用域都取内层：内层引用保护表照样被表级 ACL 挡住。
	// 早前 ANALYZE 按「一律不可判定」处理，在「不可判定即放行」的策略下反而退化成
	// 不判表的盲区（`EXPLAIN ANALYZE DELETE FROM t_secret` 会直接放行）。
	if _, ok := stmt.(*sqlstmt.ExplainStmt); ok {
		inner := explainInnerSQL(sql, cfg)
		if inner == "" || parser == nil {
			return nil, false
		}
		innerStmt, innerErr := parser.Parse(inner)
		if innerErr != nil {
			return nil, false
		}
		// 内层语句按同一套作用域规则判定：EXPLAIN SELECT * FROM t_secret 会被表级 ACL 挡住
		return aclTableScope(inner, innerStmt, parser, cfg)
	}
	// 读取指定表元数据的语句：提取表名交给表级 ACL 判定
	if table := aclMetadataTargetTable(sql, cfg); table != "" {
		return []string{table}, true
	}
	if otherStmtReadsNoTable(sql, cfg) {
		return nil, true
	}
	return nil, false
}

// explainInnerSQL 提取 EXPLAIN 的内层语句文本（去掉方言包装层与选项）。
// 实现统一在 tokenizer.ExplainInnerSQL（括号选项/EXPLAIN PLAN FOR/FORMAT/QUERY PLAN 等均支持）。
func explainInnerSQL(sql string, cfg tokenizer.DialectConfig) string {
	inner, _ := tokenizer.ExplainInnerSQL(sql, cfg)
	return inner
}

// hasNestedTableQuery 判断语句中是否存在括号内的 TABLE 查询（如 WHERE EXISTS (TABLE t_secret)）。
// 这类子查询的源表不在 AST 顶层表清单里，需按不可静态判定处理；
// 按 token 深度判定，跳过字符串/引用标识符/注释中的同名文本。
func hasNestedTableQuery(sql string, cfg tokenizer.DialectConfig) bool {
	toks := tokenizer.New(sql, cfg).Tokens
	depth := 0
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		if tok.IsEOF() {
			break
		}
		switch tok.Value {
		case "(":
			depth++
			continue
		case ")":
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 || !strings.EqualFold(tok.Value, "TABLE") {
			continue
		}
		if i+1 >= len(toks) {
			continue
		}
		next := toks[i+1]
		if next.Type == tokenizer.TokenIdentifier || next.Type == tokenizer.TokenKeyword || next.Type == tokenizer.TokenString {
			return true
		}
	}
	return false
}

// aclMetadataTargetTable 提取「读取指定表元数据」类语句的目标表；无则返回空串。
//
// 这类语句确实会读到表的结构信息，不能按「不读业务表」整体放行；
// 但也不必整体封禁：表名提出来后由表级 ACL 判定即可。
// 按方言词法取 token，跳过前导注释/可执行注释，并兼容 schema 限定与引用符。
func aclMetadataTargetTable(sql string, cfg tokenizer.DialectConfig) string {
	toks := tokenizer.New(sql, cfg).Tokens
	i := 0
	for i < len(toks) && toks[i].Value == ";" {
		i++
	}
	if i >= len(toks) || toks[i].IsEOF() {
		return ""
	}
	switch strings.ToUpper(toks[i].Value) {
	case "DESC", "DESCRIBE":
		i++
		if i < len(toks) && strings.EqualFold(toks[i].Value, "TABLE") {
			i++
		}
		if name, ok := qualifiedNameTokenAt(toks, i); ok {
			return aclTableKey(name)
		}
	case "SHOW":
		i++
		if i+1 < len(toks) && strings.EqualFold(toks[i].Value, "CREATE") && strings.EqualFold(toks[i+1].Value, "TABLE") {
			if name, ok := qualifiedNameTokenAt(toks, i+2); ok {
				return aclTableKey(name)
			}
		}
	}
	return ""
}

// qualifiedNameTokenAt 从 toks[i] 起读取一个可能带 schema 限定（a.b）的名称（保留原引用符）。
func qualifiedNameTokenAt(toks []tokenizer.Token, i int) (string, bool) {
	if i >= len(toks) || toks[i].IsEOF() || toks[i].Value == ";" {
		return "", false
	}
	tok := toks[i]
	if tok.Type != tokenizer.TokenIdentifier && tok.Type != tokenizer.TokenKeyword && tok.Type != tokenizer.TokenString {
		return "", false
	}
	name := tok.Value
	for i+2 < len(toks) && toks[i+1].Value == "." {
		next := toks[i+2]
		if next.Type != tokenizer.TokenIdentifier && next.Type != tokenizer.TokenKeyword && next.Type != tokenizer.TokenString {
			break
		}
		name += "." + next.Value
		i += 2
	}
	return name, true
}

// otherStmtReadsNoTable 判断 OTHER 类语句是否确定不访问业务表（导航/事务/会话类）。
//
// 采用**白名单**：只有列出的形态才算确定安全，新增形态默认按「不可判定」处理——
// 黑名单在这里是危险的，漏一个就等于漏一条绕过通道。
// BEGIN/START 与事务块的区分统一由 tokenizer.IsReadOnlyStatement 按方言语义判定。
func otherStmtReadsNoTable(sql string, cfg tokenizer.DialectConfig) bool {
	return tokenizer.IsReadOnlyStatement(sql, cfg)
}

// aclScopeFor 语句的 ACL 作用域：表清单 + 「清单是否可信」 + 视图展开结果。
//
// 断言（AssertStatementAllowed）、结果裁剪（doQuery/导出兜底）与同步预检必须用同一份作用域：
// 各自从 sqlTriggerFacts 取清单，会出现「判定时展开了视图、裁剪时没展开」的偏差，
// 表现为视图里的被保护列被原样返回。视图展开仅在库配置了规则时执行（避免无谓的系统表往返）；
// 规则读取失败按原样上抛（fail-closed），不能当成「没有规则」跳过展开。
func (d *DbSQLExecAppImpl) aclScopeFor(ctx context.Context, conn *dbi.DbConn, sql string, stmt sqlstmt.Stmt) (ViewScope, error) {
	// nil 防护必须在解引用之前：conn.GetDialect() 先于判空执行时，这层防护就是死代码
	if conn == nil || conn.Info == nil {
		return ViewScope{}, nil
	}
	tables, resolvable := aclTableScope(sql, stmt, conn.GetDialect().GetSQLParser(), conn.LexConfig())
	scope := ViewScope{Tables: tables, Resolvable: resolvable}
	if d.tableAcl == nil || len(tables) == 0 {
		return scope, nil
	}
	hasRules, err := d.tableAcl.HasRules(ctx, conn.Info.DbCode)
	if err != nil {
		return ViewScope{}, err
	}
	if !hasRules {
		return scope, nil
	}
	expanded, err := ExpandAclViewScope(ctx, d.tableAcl, conn, tables)
	if err != nil {
		return ViewScope{}, err
	}
	// 语句本身不可静态解析（子查询/CTE 等）时，即使视图展开成功也保持不可解析
	expanded.Resolvable = expanded.Resolvable && resolvable
	return expanded, nil
}

// checkSQLTrigger 按已绑定流程定义的触发策略判定该语句能否直接执行。
//
// 语句类型取自执行器已完成的分类，解析出的结构化事实一并透传，
// 避免在求值路径上重复解析，也保证分类口径与执行、审计一致
func (d *DbSQLExecAppImpl) checkSQLTrigger(ctx context.Context, sqlExecParam *sqlExecParam, stmtType string) error {
	return d.checkSQLTriggerMode(ctx, sqlExecParam, stmtType, true)
}

// checkSQLTriggerCheckOnly 与 checkSQLTrigger 同源，但**不消费**行谓词改写结果：
// 调用方仍执行原 SQL 的入口（文件导入等）命中行谓词只能拒绝；
// 若误用执行版（改写局部副本后放行），调用方执行的仍是原 SQL，等于静默绕过行级隔离。
func (d *DbSQLExecAppImpl) checkSQLTriggerCheckOnly(ctx context.Context, sqlExecParam *sqlExecParam, stmtType string) error {
	return d.checkSQLTriggerMode(ctx, sqlExecParam, stmtType, false)
}

func (d *DbSQLExecAppImpl) checkSQLTriggerMode(ctx context.Context, sqlExecParam *sqlExecParam, stmtType string, rewriteRowFilter bool) error {
	// 表级权限先于触发策略：它是「这张表能不能碰」，不是「要不要人批」。
	// 放在这里而不是各入口自己判，是为了让编辑器 / 网格 / 脚本执行共用同一口径
	tableAclCheck := d.assertTableAcl
	if !rewriteRowFilter {
		tableAclCheck = d.assertTableAclCheckOnly
	}
	if err := tableAclCheck(ctx, sqlExecParam); err != nil {
		return err
	}
	decision, err := d.evaluateSQLTrigger(ctx, sqlExecParam, stmtType)
	if err != nil || decision == nil {
		return err
	}
	// 阻断语义（含错误码与命中原因）由 flow 应用层统一给出，本模块只声明自己的话术
	if err := flowapp.NewBlockError(ctx, decision, dbBlockSpeech(sqlExecParam.RequireWarnAck), sqlExecParam.WarnAcknowledged); err != nil {
		return err
	}
	// 「仅提醒」不阻断执行，但结论必须回到操作者眼前，否则这一级别只进服务端日志等于没配
	sqlExecParam.Notices = append(sqlExecParam.Notices, policyNotices(decision)...)
	return nil
}

// evaluateSQLTrigger 求值这条 SQL 的触发策略结论；未绑定流程定义时返回 nil 表示无需治理
func (d *DbSQLExecAppImpl) evaluateSQLTrigger(ctx context.Context, sqlExecParam *sqlExecParam, stmtType string) (*trigger.Decision, error) {
	procdef := sqlExecParam.Procdef
	if procdef == nil {
		return nil, nil
	}
	return d.flowProcdefApp.CheckProcdefTrigger(ctx, procdef, &flowdto.TriggerRequest{
		BizType:    DbSQLExecFlowBizType,
		Raw:        map[string]string{dbFieldStmtType: stmtType, dbFieldSQL: sqlExecParam.SQL},
		Attributes: triggerAttributes(sqlExecParam),
	})
}

// triggerAttributes 构造本次求值的结构化事实：纯解析事实 + 库定位（供要查库的派生字段按需取用）
func triggerAttributes(sqlExecParam *sqlExecParam) map[string]any {
	attributes := sqlTriggerFacts(sqlExecParam.SQL, sqlExecParam.Stmt)
	attachDbFacts(attributes, sqlExecParam.DbConn)
	return attributes
}

// dbBlockSpeech 数据库入口给阻断判定器的话术与能力声明，交互执行与代执行共用一份
func dbBlockSpeech(requireWarnAck bool) flowapp.BlockSpeech {
	return flowapp.BlockSpeech{
		Forbidden:      flowimsg.ErrOperationForbidden,
		Approval:       imsg.ErrNeedSubmitWorkTicket,
		RequireWarnAck: requireWarnAck,
	}
}

// CheckSqlsWithoutTicket 判定「拿不到工单通道」的入口（AI Agent、数据导入）能否执行这批 SQL，返回与入参等长的提醒数组（无提醒为空串）。
// 任何一条的结论是「需审批」或「禁止执行」都直接返回 error，调用方不得继续执行。
//
// 语句分类、事实抽取与话术都复用交互执行那条链路，不让调用方另判一套：两处口径不一致就会出现
// 「界面拦得住、Agent 放过去」这种从日志里都看不出原因的偏差。流程定义按连接解析一次，
// 多条语句不会退化成每条两趟库查询。
//
// 与交互执行只差两点：① 提醒不追问（Agent 现场没有能点确认框的人，只回显）；
// ② 这里拿不到工单通道，因此「需审批」结论即拒绝——用户在 Agent 里点的「允许本次执行」
// 放行的只是这次工具调用，不等于管理员策略要求的工单审批，两者不能互相顶替
func (d *DbSQLExecAppImpl) CheckSqlsWithoutTicket(ctx context.Context, conn *dbi.DbConn, sqls []string) ([]string, error) {
	return d.checkSqlsWithoutTicket(ctx, conn, conn.Info.CodePath, conn.GetDialect(), sqls)
}

// AssertSqlsTableAcl 只过表级/列级权限，不过触发策略：语句清单逐条解析，任一条命中保护名单即拒绝。
//
// 与 checkSqlsWithoutTicket 共用同一个 assertTableAcl（表清单与可信度同一份事实），不另判一套；
// 差别在于本入口不执行语句：取执行计划不会改动数据（各方言只用 EXPLAIN 的不执行形态），
// 因此「需审批 / 禁止执行」这类关于执行的结论在这里不成立。未配保护名单时整批不付解析开销；
// 表引用不可解析（派生表/条件子查询/解析失败）与执行侧同口径：盲区放行 + 出口按列名遮盖，
// 清单里看得见的保护表/无权列照常拒（本入口没有结果出口，只有判定）。
//
// 注意：本方法内的行谓词改写只作用于局部副本且不执行，因此不构成行级隔离——任何接到
// 执行链的入口必须走 assertTableAcl + 应用改写结果（或 applyRowFiltersForCheck 拒绝），
// 不得把本方法当作「执行前闸门」复用。
func (d *DbSQLExecAppImpl) AssertSqlsTableAcl(ctx context.Context, conn *dbi.DbConn, sqls []string) error {
	aclEnabled, err := d.tableAclEnabled(ctx, conn)
	if err != nil {
		// 读不到规则不等于没配规则：不能当成「无保护名单」放行
		return err
	}
	if !aclEnabled {
		return nil
	}
	sp := conn.GetDialect().GetSQLParser()
	for _, sql := range sqls {
		stmt, _ := sp.Parse(sql)
		if err := d.assertTableAcl(ctx, &sqlExecParam{DbConn: conn, SQL: sql, Stmt: stmt}); err != nil {
			return err
		}
	}
	return nil
}

// PolicyBlockKind 把闸门返回的错误归类成「展示型结论」，供不执行语句的消费方使用。
//
// 存在动机：CheckSqlsWithoutTicket 对「需审批 / 仅提醒确认」是把结论包装成带错误码的
// 业务错误返回的，而 SQL 草稿只想把结论告诉用户、并不执行。若调用方把这类错误一律当成
// "读策略失败"，写语句的卡片就会显示「无法读取审批策略」——把一条明确的拦截结论说成了
// 系统故障（真机实测踩到）。分类留在这里，因为它已经依赖 flowapp；草稿侧只按字符串消费，
// 不必也无法 import flow（会成环）。
func (d *DbSQLExecAppImpl) PolicyBlockKind(err error) string {
	switch {
	case flowapp.IsNeedApprovalError(err):
		return PolicyBlockApproval
	case flowapp.IsWarnAckError(err):
		return PolicyBlockWarnAck
	}
	return ""
}

// checkSqlsWithoutTicket 判定本体：把「从连接取信息」与「判定」分开，前者是 I/O、后者可单测
func (d *DbSQLExecAppImpl) checkSqlsWithoutTicket(ctx context.Context, conn *dbi.DbConn, codePaths []string, dialect dbi.Dialect, sqls []string) ([]string, error) {
	notices := make([]string, len(sqls))
	procdef, err := d.flowProcdefApp.GetProcdefByCodePath(ctx, codePaths...)
	if err != nil {
		// 定位失败按「不可判定」拒绝整批，不能当成未绑定
		return nil, err
	}
	// 表级权限与触发策略相互独立：未绑定流程定义也要判，否则「配了保护名单但没绑工单」
	// 的库上，导出 / 导入 / AI 三个入口会全部绕过表级权限
	aclEnabled, err := d.tableAclEnabled(ctx, conn)
	if err != nil {
		return nil, err
	}
	if procdef == nil && !aclEnabled {
		// 既无策略也无保护名单：不必为每条语句付解析开销
		return notices, nil
	}
	sp, splitter := dialect.GetSQLParser(), dialect.GetSQLSplitter()
	for i, sql := range sqls {
		stmt, parseErr := sp.Parse(sql)
		// 必须带上连接：没有库定位就没有「要查哪个库」，估算行数/主键/表规模这类事实一律算不出来，
		// 而按无法判定处理会让导入与 Agent 入口在配了相应策略的库上全部被拦
		sqlExec := &sqlExecParam{DbConn: conn, SQL: sql, Stmt: stmt, Procdef: procdef}
		if err := d.assertTableAclCheckOnly(ctx, sqlExec); err != nil {
			return nil, err
		}
		if procdef == nil {
			continue
		}
		// 分类走 sqlparser.Classify：与交互执行、审计同一口径
		decision, err := d.evaluateSQLTrigger(ctx, sqlExec, string(sqlparser.Classify(sp, splitter, sql, stmt, parseErr)))
		if err != nil {
			return nil, err
		}
		if err := flowapp.NewBlockError(ctx, decision, dbBlockSpeech(false), false); err != nil {
			return nil, err
		}
		notices[i] = flowapp.WarnNotice(ctx, decision)
	}
	return notices, nil
}

// policyNotices 把不阻断的策略结论转成可随执行结果回传的提醒。
// 标题是前端 i18n key，后端不下发文案
func policyNotices(decision *trigger.Decision) []*dto.PolicyNotice {
	notices := decision.Notices()
	result := make([]*dto.PolicyNotice, 0, len(notices))
	for _, notice := range notices {
		result = append(result, &dto.PolicyNotice{Title: notice.Title, Detail: notice.Detail})
	}
	return result
}

// sqlTriggerFacts 由语句文本与解析出的 AST 计算触发策略所需的结构化事实。
//
// 真实执行路径与策略试算共用本函数，避免出现「试算说会拦、实际没拦」的判定漂移
func sqlTriggerFacts(sql string, stmt sqlstmt.Stmt) map[string]any {
	attributes := map[string]any{"sqlLength": len(sql)}
	switch typed := stmt.(type) {
	case *sqlstmt.UpdateStmt:
		attributes["sqlHasWhere"] = typed.Where != nil
		attributes["targetTables"] = tableRefNames(typed.Tables)
		attributes[dbFieldDmlTableCount] = len(typed.Tables)
	case *sqlstmt.DeleteStmt:
		attributes["sqlHasWhere"] = typed.Where != nil
		attributes["targetTables"] = tableRefNames(typed.Tables)
		attributes[dbFieldDmlTableCount] = len(typed.Tables)
	case *sqlstmt.InsertStmt:
		attributes["targetTables"] = []string{typed.Table.Name}
		attributes[dbFieldDmlTableCount] = 1
	case *sqlstmt.SelectStmt:
		attributes["sqlHasWhere"] = typed.Where != nil
		attributes[dbFieldSelectStar] = selectHasStar(typed)
		// 查询语句同样要给出目标表：「只读语句不许碰客户表」「某些表必须走工单」这类策略
		// 对 SELECT 一样成立。此前只在 DML/DDL 分支解析，条件里的 targetTables
		// 对查询恒不命中，等于这类策略配了却完全不生效
		if tables := selectTargetTables(typed); len(tables) > 0 {
			attributes["targetTables"] = tables
		}
	case *sqlstmt.DdlStmt:
		// 目标表以 AST 的 DdlStmt.Target 为准（解析器在骨架层提取，单一真源）；
		// ddlTargetTables 的文本抽取只作为**兜底**保留：它额外覆盖 `RENAME TABLE a TO b` 这类
		// AST 尚未建模的改名形态，两处结果合并去重，不丢既有能力。
		tables := ddlTargetTables(sql)
		if typed.Target != "" && !slices.ContainsFunc(tables, func(t string) bool { return strings.EqualFold(t, typed.Target) }) {
			tables = append([]string{typed.Target}, tables...)
		}
		if len(tables) > 0 {
			attributes["targetTables"] = tables
		}
	case *sqlstmt.MergeStmt:
		// MERGE INTO <target>：目标表由 AST 给出，使「指定表」策略与表级访问控制覆盖 upsert
		if typed.Target != "" {
			attributes["targetTables"] = []string{typed.Target}
		}
	}
	return attributes
}

// 被改动表名在 DDL 里的三种出现形态（详细取舍见 ddlTargetTables 注释）
var (
	// ddlTableRe TABLE/TRUNCATE 后的第一个标识符，容忍 TRUNCATE TABLE 的可选 TABLE 与 IF [NOT] EXISTS
	ddlTableRe = regexp.MustCompile(`(?i)\b(?:TABLE|TRUNCATE(?:\s+TABLE)?)\s+(?:IF\s+(?:NOT\s+)?EXISTS\s+)?([^\s(,;]+)`)
	// ddlIndexRe 只有 CREATE/DROP INDEX 的表名出现在 ON 之后；不先确认这个形态就扫 ON，
	// 外键约束里的 `REFERENCES users (id) ON DELETE CASCADE` 会把 DELETE 当成表名
	ddlIndexRe   = regexp.MustCompile(`(?i)\b(?:CREATE|DROP)\s+(?:UNIQUE\s+|FULLTEXT\s+|SPATIAL\s+)?(?:INDEX|KEY)\b`)
	ddlIndexOnRe = regexp.MustCompile(`(?i)\bON\s+([^\s(,;]+)`)
	// ddlRenameTableRe（MySQL 的 RENAME TABLE a TO b）与 renameToRe（ALTER TABLE t RENAME TO t2）：
	// 两者表名都在 TO 之后。单凭语句里含 RENAME 就扫 TO 会把 `RENAME COLUMN a TO b` 的列名 b 当成表
	ddlRenameTableRe = regexp.MustCompile(`(?i)\bRENAME\s+(?:IF\s+EXISTS\s+)?TABLE\b`)
	ddlRenameToRe    = regexp.MustCompile(`(?i)\bRENAME\s+TO\b`)
	ddlToNameRe      = regexp.MustCompile(`(?i)\bTO\s+([^\s(,;]+)`)
)

// ddlQuoteReplacer 标识符包裹符：` " [] 在各方言里只是引用差异，策略按表匹配与内省都用裸名
var ddlQuoteReplacer = strings.NewReplacer("`", "", "\"", "", "[", "", "]", "")

// ddlTargetTables 从 DDL 文本里取出被改动的表名。
//
// 宁少不多：误收一张无关的表会让「按表配置」的策略在错误的表上命中，比扫不出来更难排查。
// 因此只认三个固定形态，`RENAME TABLE a TO b, c TO d` 这类多对改名只能收到部分表名（已记录的
// 风险：此时表规模按已知表判定，而改名本身属于破坏性 DDL，由 destructive-ddl 规则覆盖）
func ddlTargetTables(sql string) []string {
	names := make([]string, 0, 2)
	seen := make(map[string]bool)
	collect := func(re *regexp.Regexp) {
		for _, sub := range re.FindAllStringSubmatch(sql, -1) {
			if len(sub) < 2 {
				continue
			}
			name := ddlQuoteReplacer.Replace(sub[1])
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			names = append(names, name)
		}
	}

	collect(ddlTableRe)
	if ddlIndexRe.MatchString(sql) {
		collect(ddlIndexOnRe)
	}
	if ddlRenameTableRe.MatchString(sql) || ddlRenameToRe.MatchString(sql) {
		collect(ddlToNameRe)
	}
	return names
}

// selectHasStar 判断一条查询是否在结果列里用了 *（含 t.*）。
//
// 必须是「结构判定」而不是扫文本：字符串字面量里的 '*'（如 LIKE '%*%'）与
// COUNT(*) 里的星号都不是「取全部列」，按文本判会给出误报。
// UNION 的每个分支单独判：外层没有星号不代表分支里没有。
func selectHasStar(stmt *sqlstmt.SelectStmt) bool {
	if stmt == nil {
		return false
	}
	for _, item := range stmt.Items {
		if item.IsStar() {
			return true
		}
	}
	for _, union := range stmt.Unions {
		if selectHasStar(union.Select) {
			return true
		}
	}
	return false
}

// selectTargetTables 收集一条查询真正读到的表：FROM、JOIN，以及 UNION 系列的每个子查询。
// 子查询里的表同样算，因为「碰了哪张表」的判定不看它出现在哪一层
func selectTargetTables(stmt *sqlstmt.SelectStmt) []string {
	names := make([]string, 0, len(stmt.From)+len(stmt.Joins))
	seen := make(map[string]bool)
	collect := func(refs ...sqlstmt.TableRef) {
		for _, name := range tableRefNames(refs) {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}

	collect(stmt.From...)
	for _, join := range stmt.Joins {
		collect(join.Table)
	}
	for _, union := range stmt.Unions {
		if union.Select != nil {
			for _, name := range selectTargetTables(union.Select) {
				collect(sqlstmt.TableRef{Name: name})
			}
		}
	}
	return names
}

func tableRefNames(tables []sqlstmt.TableRef) []string {
	names := make([]string, 0, len(tables))
	for _, table := range tables {
		if table.Name != "" {
			names = append(names, table.FullName())
		}
	}
	return names
}

// simulateDbTriggerInput 解析管理员粘贴的 SQL 用于策略试算。
//
// 语句分类依赖方言解析器，因此试算必须指定目标库；不猜测方言是为了不让试算结论与真实执行不一致
func simulateDbTriggerInput(ctx context.Context, raw map[string]string) (*trigger.SimulatedFacts, error) {
	sql := raw["sql"]
	if sql == "" {
		return nil, errorx.NewBizf("the simulated sql is required")
	}
	dbCode := raw["dbCode"]
	if dbCode == "" {
		return nil, errorx.NewBizf("a target database is required to simulate a sql trigger policy")
	}

	dbConn, connErr := ioc.Get[DbConnReader]().GetDbConn(ctx, dbCode, raw["db"])
	if connErr != nil {
		return nil, connErr
	}

	parser := dbConn.GetDialect().GetSQLParser()
	stmt, parseErr := parser.Parse(sql)
	stmtType := sqlparser.Classify(parser, dbConn.GetDialect().GetSQLSplitter(), sql, stmt, parseErr)
	if parseErr != nil {
		logx.WarnfContext(ctx, "flow trigger simulate: failed to parse the simulated sql, classified by keyword: %s", parseErr.Error())
	}
	return &trigger.SimulatedFacts{
		Raw: map[string]string{"sql": sql, "stmtType": string(stmtType)},
		Attributes: func() map[string]any {
			attributes := sqlTriggerFacts(sql, stmt)
			attachDbFacts(attributes, dbConn)
			return attributes
		}(),
	}, nil
}
