package vo

// ExportResult 导出结果。
//
// 内容作为普通字段回传而不走文件流：NoRes 流式响应下框架不输出错误体，
// 权限不足/超时会让前端拿到一个「成功但空」的响应；文件名与下载由前端负责。
type ExportResult struct {
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	Count       int    `json:"count"`
	Content     string `json:"content"`
}
