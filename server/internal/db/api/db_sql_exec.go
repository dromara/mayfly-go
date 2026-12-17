package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mayfly-go/internal/db/api/form"
	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/imsg"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/writerx"
	"time"

	"github.com/spf13/cast"

	"sort"
	"strings"
)

type DbSQLExec struct {
	dbSQLExecApp sqlexec.DbSQLExec `inject:"T"`
	// 执行记录含 SQL 原文与行级旧/新值，读取面必须按账号可达的库收敛
	tagApp tagapp.TagTreeReader `inject:"T"`
	dbApp  application.Db       `inject:"T"`
}

func (d *DbSQLExec) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取所有数据库sql执行记录列表
		req.NewGet("/sql-execs", d.DbSQLExecs).RequiredPermissionCode("db:sqlscript:run"),

		// 依据执行记录当时采到的旧值生成回滚 SQL（只生成文本，不执行）。
		// 权限取「能执行SQL脚本」这一档：旧值里可能含明文数据，但能对着同一个库跑 SELECT 的人
		// 本就取到过它们；生成动作本身留痕，因为回滚文本会被带进工单或口头交接
		req.NewGet("/sql-execs/:execId/rollback-sql", d.RollbackSQL).Log(req.NewLogSaveI(imsg.LogDbGenRollback)).RequiredPermissionCode("db:sqlscript:run"),

		// 全量导出一次查询的结果集（不受结果集行数上限约束）。
		// 权限取「能执行SQL脚本」这一档：导出会重跑这条语句，不能宽于执行入口；
		// 产物是数据本身，得留痕「这次被拉走了多少行」——语句与行数写入日志字段，不落文件
		req.NewPost(":dbId/export-query", d.ExportQuery).Log(req.NewLogSaveI(imsg.LogDbExportQuery)).RequiredPermissionCode("db:sqlscript:run").NoRes(),
	}

	return req.NewConfs("/dbs", reqs[:]...)
}

// RollbackSQL 生成指定执行记录的回滚 SQL
func (d *DbSQLExec) RollbackSQL(rc *req.Ctx) {
	execId := cast.ToUint64(rc.PathParam("execId"))
	biz.IsTrue(execId > 0, "execId error")

	res, err := d.dbSQLExecApp.GenRollback(rc.MetaCtx, execId)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// ExportQuery 全量导出查询结果集：直接写响应体，不走统一结果封装
func (d *DbSQLExec) ExportQuery(rc *req.Ctx) {
	dbId := cast.ToUint64(rc.PathParam("dbId"))
	biz.IsTrue(dbId > 0, "dbId error")

	reqForm := rc.BindJson[form.QueryExportForm]()
	// 格式留空走 csv：前端不必为了「默认值」再了解一次后端约定
	if strings.TrimSpace(reqForm.Format) == "" {
		reqForm.Format = "csv"
	}
	// 先记下「对哪个库做了什么」：导出中途失败时后面那次赋值跑不到，而审计恰恰需要在这时候
	// 看得到语句本体（操作日志在响应处理完之后才落，拿的就是这里的值）
	rc.ReqParam = collx.Kvs("dbId", dbId, "db", reqForm.Db, "format", reqForm.Format, "sql", reqForm.SQL)

	// 末次进度上报的累计行数，收尾时写进操作日志
	var exportRows int64

	// 产物写入器由应用层在校验全部通过后才创建，因此 close 也必须发生在其后：
	// 用局部变量持有，校验失败时它仍为 nil，响应也就是一次正常的 JSON 错误
	var gzipWriter *writerx.GzipWriter
	// exportDone 表示整批结果已写完并交到了格式层的收尾。只有这一条路径允许补 gzip 尾块：
	// 中途失败时统一响应层会把错误 JSON 追加进已开始的流里，此时若仍 Close 出合法尾块，
	// 前端按魔术号校验就会通过并存盘——用户拿到的是一份看起来正常、实际少了尾巴的数据文件。
	// 故意不 Close 才是这里正确的做法：产物解压即报错，失败出声而不是静默少行
	exportDone := false
	defer func() {
		if gzipWriter == nil || !exportDone {
			return
		}
		// 尾块写入失败会让整份文件解压报错，而界面已经告知过「导出成功」：必须留得下日志行
		if closeErr := gzipWriter.Close(); closeErr != nil {
			logx.ErrorfContext(rc.MetaCtx, "close query export gzip writer failed, dbId=%d, traceId=%s: %v", dbId, contextx.GetTraceId(rc.MetaCtx), closeErr)
		}
	}()

	biz.ErrIsNil(d.dbSQLExecApp.ExportQuery(rc.MetaCtx, &dto.QueryExportReq{
		DbId:   dbId,
		Db:     reqForm.Db,
		SQL:    reqForm.SQL,
		Format: reqForm.Format,
	}, func() (io.Writer, error) {
		headerName := fmt.Sprintf("%s-%s.%s.gz", reqForm.Db, time.Now().Format("20060102150405"), reqForm.Format)
		rc.Header("Content-Type", "application/octet-stream")
		rc.Header("Content-Disposition", contentDisposition(headerName))
		// 与 dump 一致地 gzip：导出不走上限，体积可能远大于页面结果，不压缩会白送一倍流量
		gzipWriter = writerx.NewGzipWriter(rc.GetWriter())
		return gzipWriter, nil
	}, func(rows int64) {
		exportRows = rows
	}))
	exportDone = true

	// 全量导出有意不受结果集行数上限约束，「被拉走了多少行」就必须能在审计里回答出来
	// （与 dump 入口的 exportRows 同一口径）：取末次上报而非累加，进度回调每批报的都是累计值
	rc.ReqParam = collx.Kvs("dbId", dbId, "db", reqForm.Db, "format", reqForm.Format, "sql", reqForm.SQL, "exportRows", exportRows)
}

// hiddenAuditSnapshot 审计快照的隐藏标记（与缺失快照同形）：读不出或无权展示时整份遮盖。
const hiddenAuditSnapshot = "-"

// auditSnapshotColumnNames 从审计快照 JSON（[{列: 值}]）取出去限定符的列名。
//
// 列级判定必须基于真实列名：只按模式枚举枚举不出通配规则（如 t_* / *.phone），
// 那会让审计详情把受保护列的原值原样展示。
func auditSnapshotColumnNames(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" || raw == hiddenAuditSnapshot {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var rows []map[string]any
	if err := decoder.Decode(&rows); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	names := make([]string, 0)
	for _, row := range rows {
		for key := range row {
			name := key
			if idx := strings.LastIndexByte(name, '.'); idx >= 0 {
				name = name[idx+1:]
			}
			name = strings.ToLower(name)
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	return names, nil
}

func redactAuditSnapshot(raw string, denied map[string]struct{}) (string, error) {
	if strings.TrimSpace(raw) == "" || raw == hiddenAuditSnapshot {
		return raw, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var rows []map[string]any
	if err := decoder.Decode(&rows); err != nil {
		return "", err
	}
	for _, row := range rows {
		for key := range row {
			name := key
			if idx := strings.LastIndexByte(name, '.'); idx >= 0 {
				name = name[idx+1:]
			}
			if _, blocked := denied[strings.ToLower(name)]; blocked {
				delete(row, key)
			}
		}
	}
	data, err := json.Marshal(rows)
	return string(data), err
}

func (d *DbSQLExec) DbSQLExecs(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.DbSQLExecQuery]()
	if statusStr := rc.Query("status"); statusStr != "" {
		queryCond.Status = collx.ArrayMap[string, int8](strings.Split(statusStr, ","), func(val string) int8 {
			return cast.ToInt8(val)
		})
	}

	// 资源范围收敛：先按账号可达的库解析出 dbId 集合，再交给仓储层过滤。
	// 此前本接口只校验「已登录」，任何人传个 dbId（甚至不传）就能分页拉全平台的
	// SQL 原文与行级旧值/新值——这是本模块最直接的数据外泄面。
	codes := d.tagApp.GetAccountResourceCodes(rc.GetLoginAccount().Id, "", tagentity.TagTypeDb)
	if len(codes) == 0 {
		rc.ResData = model.NewEmptyPageResult[*entity.DbSQLExec]()
		return
	}
	dbs, err := d.dbApp.ListByCond(model.NewCond().In("code", codes), "id")
	biz.ErrIsNil(err)
	queryCond.ScopeDbIds = collx.ArrayMap(dbs, func(db *entity.Db) uint64 { return db.Id })

	// 表级 ACL 必须在分页前生效：先取审计涉及的表清单，按当前账号可见性计算拒绝集合，
	// 再让仓储把拒绝表从 COUNT/OFFSET 中排除。否则当前页过滤后改写 Total 会让后续记录不可达。
	auditTables, err := d.dbSQLExecApp.ListAuditTables(rc.MetaCtx, queryCond.ScopeDbIds)
	biz.ErrIsNil(err)
	acl := sqlexec.GetTableAclGate()
	queryCond.DeniedTables, err = auditDeniedTables(rc.MetaCtx, acl, auditTables)
	biz.ErrIsNil(err)

	res, err := d.dbSQLExecApp.GetPageList(queryCond)
	biz.ErrIsNil(err)
	filtered, err := filterAuditRecords(rc.MetaCtx, acl, res.List)
	biz.ErrIsNil(err)
	res.List = filtered
	rc.ResData = res
}

// filterAuditRecords 对当前页审计记录做表级与列级裁剪。
//
// 快照无法解析或脱敏失败时不丢行：分页 Total 已按保留记录计数，丢行会让页内条数
// 与总数对不上且审计记录静默消失。保守按库保护面处理：该库有任一保护规则就整份
// 快照隐藏（与未知原值不可展示同向），无规则才保留原值。
func filterAuditRecords(ctx context.Context, acl sqlexec.TableAclGate, records []*entity.DbSQLExec) ([]*entity.DbSQLExec, error) {
	filtered := make([]*entity.DbSQLExec, 0, len(records))
	for _, record := range records {
		if record == nil || record.Table == "" || record.Table == hiddenAuditSnapshot {
			filtered = append(filtered, record)
			continue
		}
		if acl != nil {
			if err := acl.AssertTablesAllowed(ctx, record.DbId, []string{record.Table}); err != nil {
				continue
			}
		}
		var denied map[string]struct{}
		if acl != nil {
			// 列级判定必须基于快照里的真实列名：按模式枚举枚举不出通配规则
			oldNames, oldErr := auditSnapshotColumnNames(record.OldValue)
			newNames, newErr := auditSnapshotColumnNames(record.NewValue)
			if oldErr != nil || newErr != nil {
				hasRules, rulesErr := acl.HasRules(ctx, record.DbId)
				if rulesErr != nil {
					return nil, rulesErr
				}
				if hasRules {
					record.OldValue, record.NewValue = hiddenAuditSnapshot, hiddenAuditSnapshot
				}
				filtered = append(filtered, record)
				continue
			}
			var deniedErr error
			denied, deniedErr = acl.DeniedColumnNames(ctx, record.DbId, []string{record.Table}, append(oldNames, newNames...))
			if deniedErr != nil {
				return nil, deniedErr
			}
		}
		if len(denied) > 0 {
			oldValue, oldErr := redactAuditSnapshot(record.OldValue, denied)
			newValue, newErr := redactAuditSnapshot(record.NewValue, denied)
			if oldErr != nil || newErr != nil {
				// 解析成功过的快照正常不会失败；真失败时整体隐藏而不是丢弃这条记录
				record.OldValue, record.NewValue = hiddenAuditSnapshot, hiddenAuditSnapshot
			} else {
				record.OldValue, record.NewValue = oldValue, newValue
			}
		}
		filtered = append(filtered, record)
	}
	return filtered, nil
}

// auditDeniedTables 按当前账号的表级可见性计算拒绝表集合；只处理审计真实出现的表，
// 避免为每个可达库全量拉取元数据。返回表名统一小写，与仓储 LOWER(table) 判定一致。
func auditDeniedTables(ctx context.Context, acl sqlexec.TableAclGate, rows []*entity.DbSQLExec) (map[uint64][]string, error) {
	if acl == nil || len(rows) == 0 {
		return nil, nil
	}
	candidates := make(map[uint64]map[string]string)
	for _, row := range rows {
		if row == nil || row.DbId == 0 || strings.TrimSpace(row.Table) == "" || row.Table == "-" {
			continue
		}
		if candidates[row.DbId] == nil {
			candidates[row.DbId] = make(map[string]string)
		}
		key := strings.ToLower(row.Table)
		candidates[row.DbId][key] = row.Table
	}
	denied := make(map[uint64][]string)
	dbIds := make([]uint64, 0, len(candidates))
	for id := range candidates {
		dbIds = append(dbIds, id)
	}
	sort.Slice(dbIds, func(i, j int) bool { return dbIds[i] < dbIds[j] })
	for _, dbId := range dbIds {
		byKey := candidates[dbId]
		names := make([]string, 0, len(byKey))
		for _, name := range byKey {
			names = append(names, name)
		}
		sort.Strings(names)
		visible, err := acl.VisibleTables(ctx, dbId, names)
		if err != nil {
			return nil, err
		}
		visibleKeys := make(map[string]bool, len(visible))
		for _, name := range visible {
			visibleKeys[strings.ToLower(name)] = true
		}
		for key, name := range byKey {
			if !visibleKeys[key] {
				denied[dbId] = append(denied[dbId], strings.ToLower(name))
			}
		}
		sort.Strings(denied[dbId])
	}
	return denied, nil
}
