package api

import (
	"archive/zip"
	"fmt"
	"io"
	"mayfly-go/internal/es/api/form"
	"mayfly-go/internal/es/application"
	"mayfly-go/internal/es/esm/esi"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/req"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Instance struct {
	inst application.Instance `inject:"T"`
}

func (d *Instance) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// /es/instance/proxy 反向代理es接口请求
		// NoRes：响应体由反代原样写出，不能再由框架追写统一成功包装（会拼出两段 JSON 导致前端解析失败）
		req.NewAny("/proxy/:code/*path", d.Proxy).NoRes(),

		// /es/instance/export/:code 导出索引数据
		req.NewPost("/export/:code", d.ExportData).NoRes(),

		// /es/instance/export/progress/:exportId 查询导出进度
		req.NewGet("/export/progress/:exportId", d.ExportProgress),
	}

	return req.NewConfs("/es/instance", reqs[:]...)
}

func (d *Instance) Proxy(rc *req.Ctx) {
	path := rc.PathParam("path")
	code := getInstanceCode(rc)
	// 去掉request中的 id 和 path参数，否则es会报错

	r := rc.GetRequest()
	// 写/删动词必须带 es:data:* 权限码（动词→码的映射见 proxy_permission.go）；拒绝时 panic 原错，
	// 以保住 ErrPermission 的 501，与路由级 RequiredPermissionCode 同一口径
	if perm := esProxyPermission(r.Method, path); perm != "" {
		rc = rc.WithRequiredPermission(req.NewPermission(perm))
		if err := req.PermissionHandler(rc); err != nil {
			panic(err)
		}
	}
	_ = RemoveQueryParam(r, "id", "path")

	err := d.inst.DoConn(rc.MetaCtx, code, func(conn *esi.EsConn) error {
		conn.Proxy(rc.GetWriter(), r, path)
		return nil
	})

	biz.ErrIsNil(err)
}

func getInstanceCode(rc *req.Ctx) string {
	code := rc.PathParam("code")
	biz.NotEmpty(code, "code is required")
	return code
}

// ---- Export progress tracking ----

type exportProgress struct {
	Total     int64  `json:"total"`
	Processed int64  `json:"processed"`
	Phase     string `json:"phase"`
	Done      bool   `json:"done"`
	Error     string `json:"error,omitempty"`
	UpdatedAt int64  `json:"-"`
}

var exportProgressMap sync.Map

func setProgress(id string, p *exportProgress) {
	p.UpdatedAt = time.Now().Unix()
	exportProgressMap.Store(id, p)
}

func getProgress(id string) *exportProgress {
	if v, ok := exportProgressMap.Load(id); ok {
		return v.(*exportProgress)
	}
	return nil
}

func deleteProgress(id string) {
	exportProgressMap.Delete(id)
}

// ExportData 导出索引数据（scroll 全量数据 -> 文件 -> zip -> 下载）
func (d *Instance) ExportData(rc *req.Ctx) {
	code := getInstanceCode(rc)
	exportForm := rc.BindJson[form.EsExportForm]()

	rc.ReqParam = exportForm

	err := d.inst.DoConn(rc.MetaCtx, code, func(conn *esi.EsConn) error {
		return doExportData(rc, conn, exportForm)
	})

	biz.ErrIsNil(err)
}

// ExportProgress 查询导出进度
func (d *Instance) ExportProgress(rc *req.Ctx) {
	exportId := rc.PathParam("exportId")
	biz.IsTrue(exportId != "", "exportId is required")

	p := getProgress(exportId)
	if p == nil {
		rc.ResData = &exportProgress{Phase: "unknown", Done: true}
		return
	}
	// Clean up completed/old entries
	if p.Done || time.Now().Unix()-p.UpdatedAt > 600 {
		deleteProgress(exportId)
	}
	rc.ResData = p
}

const scrollSize = 10000
const scrollTimeout = "2m"

func doExportData(rc *req.Ctx, conn *esi.EsConn, exportForm *form.EsExportForm) error {
	idxName := exportForm.IdxName
	exportType := exportForm.ExportType
	exportId := exportForm.ExportId

	// Progress tracking helper
	var progress *exportProgress
	if exportId != "" {
		progress = &exportProgress{Phase: "querying"}
		setProgress(exportId, progress)
		defer func() {
			if p := getProgress(exportId); p != nil && !p.Done {
				p.Done = true
				if r := recover(); r != nil {
					p.Error = fmt.Sprintf("%v", r)
				}
				setProgress(exportId, p)
			}
		}()
	}
	updateProgress := func(phase string, total, processed int64) {
		if progress != nil {
			progress.Phase = phase
			progress.Total = total
			progress.Processed = processed
			setProgress(exportId, progress)
		}
	}

	// Build search body
	searchBody := map[string]any{
		"size": scrollSize,
	}
	if exportForm.SearchQuery != nil {
		if sq, ok := exportForm.SearchQuery.(map[string]any); ok {
			for k, v := range sq {
				searchBody[k] = v
			}
		}
	}
	if _, hasQuery := searchBody["query"]; !hasQuery {
		searchBody["query"] = map[string]any{"match_all": map[string]any{}}
	}

	// When specific fields are requested, use _source filtering to reduce ES data transfer
	predefinedFields := exportForm.Fields
	if len(predefinedFields) > 0 {
		var sourceFields []string
		hasIdField := false
		for _, f := range predefinedFields {
			if f == "_id" {
				hasIdField = true
				continue
			}
			sourceFields = append(sourceFields, f)
		}
		if len(sourceFields) > 0 {
			searchBody["_source"] = sourceFields
		}
		// Build fields list directly (_id first if included)
		var finalFields []string
		if hasIdField {
			finalFields = append(finalFields, "_id")
		}
		sort.Strings(sourceFields)
		finalFields = append(finalFields, sourceFields...)
		if len(finalFields) == 0 {
			return fmt.Errorf("no valid fields selected")
		}
		predefinedFields = finalFields
	}

	// extractHits extracts hit documents from scroll response, adding _id to _source
	fieldSet := make(map[string]struct{})
	extractHits := func(res map[string]any) []map[string]any {
		hitsObj, ok := res["hits"].(map[string]any)
		if !ok {
			return nil
		}
		hitsArr, ok := hitsObj["hits"].([]any)
		if !ok {
			return nil
		}
		result := make([]map[string]any, 0, len(hitsArr))
		for _, h := range hitsArr {
			hit, ok := h.(map[string]any)
			if !ok {
				continue
			}
			source, _ := hit["_source"].(map[string]any)
			if source == nil {
				source = map[string]any{}
			}
			if id, hasId := hit["_id"]; hasId {
				source["_id"] = id
			}
			if predefinedFields == nil {
				for k := range source {
					fieldSet[k] = struct{}{}
				}
			}
			result = append(result, source)
		}
		return result
	}

	// Get accurate total via _count API for progress tracking (scroll's total.value may be capped at 10000)
	var totalHits int64
	countBody := map[string]any{}
	if q, ok := searchBody["query"]; ok {
		countBody["query"] = q
	}
	countPath := fmt.Sprintf("/%s/_count", idxName)
	if countRes, err := conn.Info.ExecApi("post", countPath, countBody, 30); err == nil {
		if v, ok := countRes["count"].(float64); ok {
			totalHits = int64(v)
		}
	}
	updateProgress("querying", totalHits, 0)

	// First scroll request - used to discover field names
	scrollPath := fmt.Sprintf("/%s/_search?scroll=%s", idxName, scrollTimeout)
	res, err := conn.Info.ExecApi("post", scrollPath, searchBody, 120)
	if err != nil {
		return fmt.Errorf("es search failed: %w", err)
	}

	firstHits := extractHits(res)
	if len(firstHits) == 0 {
		return fmt.Errorf("no data to export")
	}

	// Fallback: use scroll response total if _count didn't return a value
	if totalHits == 0 {
		if hitsObj, ok := res["hits"].(map[string]any); ok {
			if totalObj, ok := hitsObj["total"].(map[string]any); ok {
				if v, ok := totalObj["value"].(float64); ok {
					totalHits = int64(v)
				}
			}
		}
	}
	processed := int64(len(firstHits))
	updateProgress("exporting", totalHits, processed)

	scrollId, _ := res["_scroll_id"].(string)
	defer func() {
		// Clean up scroll context on exit
		if scrollId != "" {
			if _, delErr := conn.Info.ExecApi("delete", "/_search/scroll", map[string]any{"scroll_id": scrollId}); delErr != nil {
				logx.Debugf("cleanup es scroll failed: %v", delErr)
			}
		}
	}()

	// Collect and sort field names (_id always first)
	var fields []string
	if predefinedFields != nil {
		fields = predefinedFields
	} else {
		if _, hasId := fieldSet["_id"]; hasId {
			fields = append(fields, "_id")
			delete(fieldSet, "_id")
		}
		sortedFields := make([]string, 0, len(fieldSet))
		for f := range fieldSet {
			sortedFields = append(sortedFields, f)
		}
		sort.Strings(sortedFields)
		fields = append(fields, sortedFields...)
	}

	// Create temp directory
	tmpDir, err := os.MkdirTemp("", "es-export-*")
	if err != nil {
		return fmt.Errorf("create temp dir failed: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create stream writer for the export type
	dataFileName := idxName + "." + exportTypeExt(exportType)
	dataFilePath := filepath.Join(tmpDir, dataFileName)

	sw, err := newStreamWriter(exportType, dataFilePath, fields)
	if err != nil {
		return err
	}

	// Stream write first batch (no memory accumulation)
	if err := sw.WriteBatch(firstHits); err != nil {
		sw.Close()
		return err
	}

	// Stream write remaining scroll batches
	for scrollId != "" {
		scrollReqBody := map[string]any{
			"scroll":    scrollTimeout,
			"scroll_id": scrollId,
		}
		scrollRes, err := conn.Info.ExecApi("post", "/_search/scroll", scrollReqBody, 120)
		if err != nil {
			break
		}
		hits := extractHits(scrollRes)
		if len(hits) == 0 {
			break
		}
		if err := sw.WriteBatch(hits); err != nil {
			sw.Close()
			return err
		}
		processed += int64(len(hits))
		updateProgress("exporting", totalHits, processed)
		scrollId, _ = scrollRes["_scroll_id"].(string)
	}

	if err := sw.Close(); err != nil {
		return err
	}
	updateProgress("compressing", totalHits, processed)

	// Collect all output files (CSV may produce multiple when exceeding row limit)
	outputFiles := sw.Files()

	// Stream zip directly to HTTP response via pipe (no intermediate zip file on disk)
	pr, pw := io.Pipe()
	pipeErr := make(chan error, 1)
	gox.Go(func() {
		defer pw.Close()
		zw := zip.NewWriter(pw)
		for _, outFile := range outputFiles {
			entryName := filepath.Base(outFile)
			fw, err := zw.Create(entryName)
			if err != nil {
				pipeErr <- err
				return
			}
			f, err := os.Open(outFile)
			if err != nil {
				zw.Close()
				pipeErr <- err
				return
			}
			if _, err := io.Copy(fw, f); err != nil {
				f.Close()
				zw.Close()
				pipeErr <- err
				return
			}
			f.Close()
		}
		pipeErr <- zw.Close()
	})

	rc.Download(pr, idxName+".zip")
	if err := <-pipeErr; err != nil {
		logx.Errorf("es export zip streaming failed: %v", err)
		if progress != nil {
			progress.Error = err.Error()
		}
	}
	if progress != nil {
		progress.Done = true
		progress.Phase = "completed"
		setProgress(exportId, progress)
	}
	return nil
}
