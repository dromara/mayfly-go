package application

// mongo 行级过滤查询改写接缝（mongo.row 策略的消费方）。
//
// 安全边界（与 db.row 同口径，见 sqlexec/row_filter.go）：
//   - 过滤文档由管理员在策略里配置（Filter 字段，JSON 文档字符串），引擎不解释其字段语义，
//     只负责把它「安全合并」进业务查询：与原有条件整体 AND（用户条件含 $or 时也保持语义）；
//   - 仅支持单集合只读查询（find 条件文档）与无跳集合/写阶段的简单聚合（前置 $match）；
//   - 写入/修改/删除、导出、命令控制台的非 find 命令、跨集合（$lookup/$unionWith/$out/$merge 等）
//     与无法确认安全的形态一律拒绝（fail-closed），不做尽力而为的改写；
//   - 策略过滤文档必须是 JSON 对象且不含服务端脚本操作符（$where/$function/$accumulator），
//     配置错误按 fail-closed 拒绝执行（不能把非法策略当成「没有过滤」放行）。

import (
	"context"
	"encoding/json"
	"errors"
	"mayfly-go/internal/mongo/mgm"
	"strings"

	"mayfly-go/internal/mongo/application/mongodoc"
	"mayfly-go/internal/mongo/imsg"
	"mayfly-go/pkg/errorx"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	// errRowFilterInvalid 行级过滤策略配置无效（非 JSON 对象 / 空对象 / 含脚本操作符）
	errRowFilterInvalid = errors.New("mongo row filter policy is invalid")
	// errRowFilterUnsupported 当前操作形态无法安全应用行级过滤（跨集合/写入/非 find 命令等）
	errRowFilterUnsupported = errors.New("mongo row filter cannot be applied to this operation")
)

// rowFilterBizError 把内部哨兵错误映射为带消息号的可读业务错误（按请求语言渲染）
func rowFilterBizError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errRowFilterInvalid):
		return errorx.NewBizI(ctx, imsg.ErrMongoRowFilterInvalid)
	case errors.Is(err, errRowFilterUnsupported):
		return errorx.NewBizI(ctx, imsg.ErrMongoRowFilterUnsupported)
	default:
		return err
	}
}

// parseRowFilterDoc 解析并校验一条策略过滤文档。
func parseRowFilterDoc(raw string) (bson.D, error) {
	trimmed := strings.TrimSpace(raw)
	// 只接受 JSON 对象：数组/标量/null 不是过滤条件
	if trimmed == "" || trimmed[0] != '{' {
		return nil, errRowFilterInvalid
	}
	doc, err := mongodoc.Decode(json.RawMessage(trimmed))
	if err != nil || len(doc) == 0 {
		return nil, errRowFilterInvalid
	}
	if hasScriptOperator(doc) {
		return nil, errRowFilterInvalid
	}
	return doc, nil
}

// mergeRowFilterDocs 把策略过滤文档与业务条件合并为一份过滤条件（整体 AND）。
//
// 用户条件原样保留（不拆不改，含其自身的 $or 语义）；空过滤返回原条件。
// 用户条件里出现服务端脚本操作符时直接拒绝（脚本可脱离静态过滤模型，fail-closed）。
func mergeRowFilterDocs(user bson.D, rawFilters []string) (bson.D, error) {
	if len(rawFilters) == 0 {
		return user, nil
	}
	if len(user) > 0 && hasScriptOperator(user) {
		return nil, errRowFilterUnsupported
	}
	parts := make(bson.A, 0, len(rawFilters)+1)
	if len(user) > 0 {
		parts = append(parts, user)
	}
	for _, raw := range rawFilters {
		doc, err := parseRowFilterDoc(raw)
		if err != nil {
			return nil, err
		}
		parts = append(parts, doc)
	}
	if len(parts) == 1 {
		return parts[0].(bson.D), nil
	}
	return bson.D{{Key: "$and", Value: parts}}, nil
}

// rowFilterBlockedOperators 聚合管道里会让行级过滤失效或越出单集合只读模型的阶段/操作符：
//   - 跨集合取数/写入：$lookup/$graphLookup/$unionWith/$out/$merge/$facet（子管道可能再套跨集合）
//   - 集合元数据/系统态：$collStats/$indexStats/$planCacheStats/$currentOp/$listSessions/$changeStream
//   - 服务端脚本：名单只维护在 mongodoc.scriptOperators，此处经 isRowFilterBlockedKey 复用
var rowFilterBlockedOperators = map[string]struct{}{
	"$lookup":            {},
	"$graphlookup":       {},
	"$unionwith":         {},
	"$out":               {},
	"$merge":             {},
	"$facet":             {},
	"$collstats":         {},
	"$indexstats":        {},
	"$plancachestats":    {},
	"$currentop":         {},
	"$listlocalsessions": {},
	"$listsessions":      {},
	"$changestream":      {},
}

// rowFilterRunCommand 命令控制台的行级过滤闸门（对象级授权由调用方逐目标完成）：
// 命中策略的目标集合只允许可安全合并谓词的 find，其余命令（aggregate/count/update/explain 等）
// 无法证明谓词只作用于该集合，一律拒绝。所有目标都未命中策略时仍需兜底——命令里能用
// $lookup/$unionWith 或服务端脚本从别的集合捞出被过滤的行。
func (m *mongoDataAppImpl) rowFilterRunCommand(ctx context.Context, conn *mgm.MongoConn, database string, command bson.D, targets []commandTarget) (bson.D, error) {
	cmd := command
	filtered := false
	for _, target := range targets {
		if target.denyIfRules {
			continue
		}
		targetDB := target.database
		if targetDB == "" {
			targetDB = database
		}
		rowFilters, err := m.collectionRowFilters(ctx, conn, targetDB, target.collection)
		if err != nil {
			return nil, err
		}
		if len(rowFilters) == 0 {
			continue
		}
		filtered = true
		rewritten, ok, err := rewriteRowFilteredFindCommand(cmd, rowFilters)
		if err != nil {
			return nil, rowFilterBizError(ctx, err)
		}
		if !ok {
			return nil, rowFilterBizError(ctx, errRowFilterUnsupported)
		}
		cmd = rewritten
	}
	if !filtered {
		if err := m.assertNoRowFilterUnsafePayload(ctx, conn, command); err != nil {
			return cmd, err
		}
	}
	return cmd, nil
}

// assertNoRowFilterUnsafePayload 目标集合自身未命中行级策略时的兜底：实例内存在行级策略，
// 而本次请求的管道/命令里出现跨集合取数、写出、元数据或服务端脚本时，无法证明被过滤的行没有
// 被读出来，一律拒绝（能证明安全的只有「谓词直接作用于该集合」这一种形态）。
func (m *mongoDataAppImpl) assertNoRowFilterUnsafePayload(ctx context.Context, conn *mgm.MongoConn, payload any) error {
	hasRowRules, err := m.hasRowFilterRules(ctx, conn)
	if err != nil {
		return err
	}
	if hasRowRules && containsRowFilterBlockedOperator(payload) {
		return rowFilterBizError(ctx, errRowFilterUnsupported)
	}
	return nil
}

// isRowFilterBlockedKey 键名是否为行级过滤不允许出现的阶段/操作符：阻塞表加上服务端
// 脚本名单（脚本能让谓词在 JS 里任意取数，名单只维护一份，两处各写会漏）。
func isRowFilterBlockedKey(key string) bool {
	if _, blocked := rowFilterBlockedOperators[strings.ToLower(key)]; blocked {
		return true
	}
	return mongodoc.IsScriptOperator(key)
}

// containsRowFilterBlockedOperator 递归扫描 BSON 值中是否出现阻塞阶段/操作符键
func containsRowFilterBlockedOperator(value any) bool {
	switch typed := value.(type) {
	case bson.D:
		for _, e := range typed {
			if isRowFilterBlockedKey(e.Key) {
				return true
			}
			if containsRowFilterBlockedOperator(e.Value) {
				return true
			}
		}
	case []bson.D:
		for _, item := range typed {
			if containsRowFilterBlockedOperator(item) {
				return true
			}
		}
	case bson.A:
		for _, item := range typed {
			if containsRowFilterBlockedOperator(item) {
				return true
			}
		}
	case []bson.E:
		for _, e := range typed {
			if isRowFilterBlockedKey(e.Key) {
				return true
			}
			if containsRowFilterBlockedOperator(e.Value) {
				return true
			}
		}
	case bson.E:
		if isRowFilterBlockedKey(typed.Key) {
			return true
		}
		return containsRowFilterBlockedOperator(typed.Value)
	case map[string]any:
		for key, val := range typed {
			if isRowFilterBlockedKey(key) {
				return true
			}
			if containsRowFilterBlockedOperator(val) {
				return true
			}
		}
	}
	return false
}

// pipelineHasRowFilterUnsafeStage 聚合管道是否包含行级过滤无法安全改写的阶段（递归扫描所有嵌套）
func pipelineHasRowFilterUnsafeStage(pipeline []bson.D) bool {
	return containsRowFilterBlockedOperator(pipeline)
}

// prependRowFilterMatch 在聚合管道最前面注入 $match（过滤源文档）；过滤条件为多个时 AND 合并。
func prependRowFilterMatch(pipeline []bson.D, filters []string) ([]bson.D, error) {
	if len(filters) == 0 {
		return pipeline, nil
	}
	combined, err := mergeRowFilterDocs(nil, filters)
	if err != nil {
		return nil, err
	}
	out := make([]bson.D, 0, len(pipeline)+1)
	out = append(out, bson.D{{Key: "$match", Value: combined}})
	out = append(out, pipeline...)
	return out, nil
}

// rewriteRowFilteredFindCommand 命令控制台的 find 命令改写：把策略过滤文档 AND 进命令的 filter 字段。
//
// 返回值 ok=false 表示命令不是 find（无法安全应用行级过滤的命令由调用方直接拒绝）。
// 首键必须保持 "find"（Mongo 以首字段名识别命令），其余字段原样保留。
func rewriteRowFilteredFindCommand(command bson.D, filters []string) (bson.D, bool, error) {
	if len(command) == 0 || strings.ToLower(command[0].Key) != "find" {
		return nil, false, nil
	}
	if len(filters) == 0 {
		return command, true, nil
	}
	var userFilter bson.D
	hasFilter := false
	out := make(bson.D, 0, len(command)+1)
	out = append(out, command[0])
	for _, e := range command[1:] {
		if strings.EqualFold(e.Key, "filter") {
			if hasFilter {
				return nil, false, errRowFilterInvalid
			}
			hasFilter = true
			if e.Value == nil {
				userFilter = bson.D{}
				continue
			}
			doc, ok := e.Value.(bson.D)
			if !ok {
				return nil, false, errRowFilterInvalid
			}
			userFilter = doc
			continue
		}
		out = append(out, e)
	}
	merged, err := mergeRowFilterDocs(userFilter, filters)
	if err != nil {
		return nil, false, err
	}
	out = append(out, bson.E{Key: "filter", Value: merged})
	return out, true, nil
}
