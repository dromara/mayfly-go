package dbtool

import (
	"context"

	"mayfly-go/internal/ai/imsg"
	"mayfly-go/internal/ai/tools"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/i18n"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type QueryTablesParam struct {
	DbId   int64  `json:"dbId" jsonschema_description:"数据库ID。取值逻辑：1. 用户本次明确指定；2. 从前序工具的输入输出中继承已选定的数据库ID；3. 若均无，传0以触发参数补全。禁止凭空猜测。"`
	DbName string `json:"dbName" jsonschema_description:"数据库名称（可选）。取值逻辑：1. 用户本次明确指定；2. 从前序工具的输入输出中继承已选定的数据库名称；3. 留空则使用资产配置的默认库。禁止凭空猜测。"`
}

type QueryTablesOutput struct {
	DbId   int64       `json:"dbId" jsonschema_description:"数据库ID"`
	DbName string      `json:"dbName" jsonschema_description:"数据库名称"`
	DbType string      `json:"dbType" jsonschema_description:"数据库类型，如mysql、postgresql等"`
	Tables []dbi.Table `json:"tables" jsonschema_description:"数据库表列表"`
}

func GetQueryTables() (tool.InvokableTool, error) {
	return utils.InferTool("DbQueryTables",
		i18n.T(imsg.DbQueryTablesToolInfo),
		func(ctx context.Context, param *QueryTablesParam) (*QueryTablesOutput, error) {
			// 优先从 resume 上下文恢复已补全的参数（解决 eino 框架 resume 时使用原始 arguments 的问题）
			tools.TryApplyResumedParams(ctx, param)
			// 检查必要参数，触发参数完善（dbName 可选，留空使用资产默认库）
			if param.DbId == 0 {
				if err := tools.InterruptOrResumeParamCompletion(ctx, "DbQueryTables", param, i18n.TC(ctx, imsg.DbInfoIncomplete), "db", []tools.CompletionParamInfo{
					{Param: "dbId", Name: "数据库ID"},
					{Param: "dbName", Name: "数据库名称（可选，留空使用默认库）"},
				}, queryDbOptions(ctx)); err != nil {
					return nil, err
				}
			}

			conn, err := ensureDbConn(ctx, param.DbId, param.DbName)
			if err != nil {
				return nil, err
			}

			tables, err := conn.Metadata().GetTables()
			if err != nil {
				return nil, tools.NewToolError(err, tools.RecoverRetry)
			}
			names := make([]string, 0, len(tables))
			for _, table := range tables {
				names = append(names, table.TableName)
			}
			visible, err := sqlexec.GetTableAclGate().VisibleTables(ctx, uint64(param.DbId), names)
			if err != nil {
				return nil, tools.NewToolError(err, tools.RecoverNone)
			}
			allowed := make(map[string]struct{}, len(visible))
			for _, name := range visible {
				allowed[name] = struct{}{}
			}
			filtered := tables[:0]
			for _, table := range tables {
				if _, ok := allowed[table.TableName]; ok {
					filtered = append(filtered, table)
				}
			}
			tables = filtered

			output := &QueryTablesOutput{
				DbId:   param.DbId,
				DbName: param.DbName,
				DbType: string(conn.Info.Type),
				Tables: tables,
			}
			return output, nil
		},
	)
}
