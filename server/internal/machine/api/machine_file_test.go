package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	msgdto "mayfly-go/internal/msg/application/dto"
	"mayfly-go/pkg/utils/collx"
)

// TestBuildUploadProgressEventIsImmutable 每次进度发布必须是独立快照
//
// 缺陷形态：早期实现复用了同一个 MsgTmplSendEvent 指针并原地改写 Params，
// 而事件订阅在独立 goroutine 里异步消费并持有 Params 引用，
// 于是「已发布的进度事件」会被后续的改写影响（进度乱序、终态被中间态覆盖），
// 且跨 goroutine 读写同一 map 是不可 recover 的数据竞争。
func TestBuildUploadProgressEventIsImmutable(t *testing.T) {
	base := collx.M{
		"uploadId":  "upload-1",
		"filename":  "a.txt",
		"totalSize": int64(100),
	}
	receiverIds := []uint64{7}

	first := buildUploadProgressEvent(msgdto.MsgTmplMachineFileUploadProgress, base, receiverIds, "uploading", 40)
	second := buildUploadProgressEvent(msgdto.MsgTmplMachineFileUploadProgress, base, receiverIds, "complete", 100)

	if first == second {
		t.Fatal("每次发布必须返回新的事件指针")
	}
	if first.Params == nil || second.Params == nil {
		t.Fatal("进度事件必须带 Params")
	}
	// map 不可直接比较，用「改写一份不影响另一份」验证二者不是同一个 map
	first.Params["__probe__"] = "x"
	if _, leaked := second.Params["__probe__"]; leaked {
		t.Fatal("两次发布共用了同一个 Params map")
	}
	delete(first.Params, "__probe__")

	// 后发布的事件不得影响先发布的事件内容
	if first.Params["status"] != "uploading" {
		t.Fatalf("先发布事件的 status 被后续发布改写，实际: %v", first.Params["status"])
	}
	if first.Params["uploadedSize"] != int64(40) {
		t.Fatalf("先发布事件的 uploadedSize 被后续发布改写，实际: %v", first.Params["uploadedSize"])
	}
	if second.Params["status"] != "complete" {
		t.Fatalf("终态事件 status 不正确，实际: %v", second.Params["status"])
	}
	if second.Params["uploadedSize"] != int64(100) {
		t.Fatalf("终态事件 uploadedSize 不正确，实际: %v", second.Params["uploadedSize"])
	}
	if first.Params["uploadId"] != "upload-1" || first.Params["totalSize"] != int64(100) {
		t.Fatalf("公共字段必须被完整继承，实际: %v", first.Params)
	}
	if first.Params["timestamp"] == nil || second.Params["timestamp"] == nil {
		t.Fatal("进度事件必须带时间戳，前端据此计算速度")
	}
}

// TestBuildUploadProgressEventKeepsBaseIntact 公共字段所在 map 不得被写入
func TestBuildUploadProgressEventKeepsBaseIntact(t *testing.T) {
	base := collx.M{"uploadId": "upload-2"}
	buildUploadProgressEvent(msgdto.MsgTmplMachineFileUploadProgress, base, []uint64{1}, "uploading", 10)

	if _, ok := base["status"]; ok {
		t.Fatal("公共字段 map 被写入了 status")
	}
	if _, ok := base["uploadedSize"]; ok {
		t.Fatal("公共字段 map 被写入了 uploadedSize")
	}
	if _, ok := base["timestamp"]; ok {
		t.Fatal("公共字段 map 被写入了 timestamp")
	}
}

// oneByteReader 每次只吐一个字节，用于稳定复现节流行为而不受分片大小影响
type oneByteReader struct {
	data []byte
	pos  int
}

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	p[0] = r.data[r.pos]
	r.pos++
	return 1, nil
}

// TestProgressReaderThrottle 进度回调必须节流，且回传累计字节数
//
// 缺陷形态：不节流时每次 Read 都发一条 ws 消息，大文件上传会瞬间把消息通道打满；
// 而若按「单次增量」而非「累计值」上报，前端进度条会来回跳。
func TestProgressReaderThrottle(t *testing.T) {
	var reported []int64
	r := &progressReader{
		reader:     &oneByteReader{data: []byte("abcdefg")},
		onProgress: func(readSize int64) { reported = append(reported, readSize) },
	}

	buf := make([]byte, 1)
	for i := 0; i < 6; i++ {
		if _, err := r.Read(buf); err != nil {
			t.Fatalf("第 %d 次读取失败: %v", i+1, err)
		}
	}
	// 首次读取立即通知，1 秒窗口内不再重复通知
	if len(reported) != 1 || reported[0] != 1 {
		t.Fatalf("首次通知应只发一次且为 1，实际: %v", reported)
	}

	// 时间窗滑过后按「累计」字节数通知，而不是单次增量
	r.lastNotify = time.Now().Add(-2 * time.Second)
	if _, err := r.Read(buf); err != nil {
		t.Fatalf("第 7 次读取失败: %v", err)
	}
	if len(reported) != 2 || reported[1] != 7 {
		t.Fatalf("节流窗口结束后应上报累计 7 字节，实际: %v", reported)
	}

	// 读到 EOF（n=0）不得再发通知
	if _, err := r.Read(buf); err != io.EOF {
		t.Fatalf("应读到 EOF，实际: %v", err)
	}
	if len(reported) != 2 {
		t.Fatalf("EOF 不应触发进度通知，实际: %v", reported)
	}
}

// TestLimitUploadBody 长度未知（chunked）时必须在读取过程中限流
//
// 缺陷形态：只用 Content-Length 拦超限。chunked 请求没有该头（Go 里为 -1），
// 旧实现直接放行，超限文件会被完整写进目标机器。
func TestLimitUploadBody(t *testing.T) {
	// 已知长度：上限已在读取前用 Content-Length 比对过，原样返回
	known := io.NopCloser(strings.NewReader("abc"))
	if got := limitUploadBody(httptest.NewRecorder(), known, 3, 1024); got != known {
		t.Fatal("已知长度时不应再包一层读取限流器")
	}

	// 长度未知：必须包上读取限流器
	unknown := io.NopCloser(strings.NewReader("0123456789"))
	limited := limitUploadBody(httptest.NewRecorder(), unknown, -1, 4)
	if limited == unknown {
		t.Fatal("长度未知时必须包装读取限流，否则超限内容会被完整写入")
	}
	defer limited.Close()

	if _, err := io.ReadAll(limited); err == nil {
		t.Fatal("超过上限的读取必须报错")
	} else {
		var maxErr *http.MaxBytesError
		if !errors.As(err, &maxErr) {
			t.Fatalf("超限读取应返回 *http.MaxBytesError，实际: %v", err)
		}
	}
}

// failingWriter 模拟 SFTP 写端：写入 remain 字节后连接断开
type failingWriter struct {
	remain int
	err    error
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.remain <= 0 {
		return 0, w.err
	}
	if len(p) > w.remain {
		n := w.remain
		w.remain = 0
		return n, w.err
	}
	w.remain -= len(p)
	return len(p), nil
}

// TestUploadFailureKeepsRealByteCount 传输中途失败时的字节数语义
//
// 故障注入：写端（SFTP 文件句柄）写到一半返回连接断开错误。
// 契约：
// 1. io.Copy 必须返回真实已写字节数与错误 —— 这是 UploadFile 回给 handler 的终态数据；
// 2. 终态事件必须用这个真实值，而不是进度回调的「已读取」读数（读取领先于写入）；
// 3. 该结果必须被判为失败，不得显示成功。
func TestUploadFailureKeepsRealByteCount(t *testing.T) {
	var reported []int64
	reader := &progressReader{
		reader:     io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("x"), 10))),
		onProgress: func(readSize int64) { reported = append(reported, readSize) },
	}
	writer := &failingWriter{remain: 4, err: errors.New("sftp: connection broken")}

	written, err := io.Copy(writer, reader)
	if err == nil {
		t.Fatal("写端中断必须返回错误，否则前端会把半截文件显示成成功")
	}
	if written != 4 {
		t.Fatalf("io.Copy 必须返回真实已写字节数 4，实际: %d", written)
	}

	if finalErr := resolveUploadOutcome(written, 10, true, err); finalErr == nil {
		t.Fatal("应用层失败必须被判为失败")
	}

	event := buildUploadProgressEvent(msgdto.MsgTmplMachineFileUploadProgress, collx.M{"uploadId": "upload-fault"}, []uint64{1}, "error", written)
	if event.Params["status"] != "error" {
		t.Fatalf("失败终态 status 不正确: %v", event.Params["status"])
	}
	if event.Params["uploadedSize"] != int64(4) {
		t.Fatalf("终态必须带真实写入字节数 4，实际: %v", event.Params["uploadedSize"])
	}
	// 进度回调报的是「已读取」字节，会领先于「已写入」：不能拿它充当终态值
	if len(reported) == 0 || reported[len(reported)-1] <= written {
		t.Fatalf("本用例要求读取量领先于写入量才有意义，实际回调: %v", reported)
	}
}

// TestUploadOverLimitStopsMidStream 超限（chunked）在上传过程中被拦住
//
// 故障注入：长度未知 + 实际字节数超过上限。
// 契约：读取以 *http.MaxBytesError 结束；只有上限内的字节被写出；最终判失败。
func TestUploadOverLimitStopsMidStream(t *testing.T) {
	limited := limitUploadBody(httptest.NewRecorder(), io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("x"), 10))), -1, 4)
	defer limited.Close()

	var reported []int64
	reader := &progressReader{
		reader:     limited,
		onProgress: func(readSize int64) { reported = append(reported, readSize) },
	}

	var sink bytes.Buffer
	written, err := io.Copy(&sink, reader)
	if err == nil {
		t.Fatal("超限读取必须报错")
	}
	var maxErr *http.MaxBytesError
	if !errors.As(err, &maxErr) {
		t.Fatalf("应返回 *http.MaxBytesError，实际: %v", err)
	}
	if written != 4 || sink.Len() != 4 {
		t.Fatalf("只有上限内的字节能写入，实际 written=%d sink=%d", written, sink.Len())
	}
	for _, n := range reported {
		if n > 4 {
			t.Fatalf("进度不得报出超过上限的字节数，实际: %v", reported)
		}
	}
	if finalErr := resolveUploadOutcome(written, -1, false, err); finalErr == nil {
		t.Fatal("超限必须被判为失败")
	}
}

// TestResolveUploadOutcome 上传结果判定：完成与否只取决于「真实写入字节数」与「应用层错误」
func TestResolveUploadOutcome(t *testing.T) {
	cases := []struct {
		name          string
		uploadedSize  int64
		contentLength int64
		known         bool
		appErr        error
		wantErr       bool
	}{
		{name: "全部写入", uploadedSize: 100, contentLength: 100, known: true},
		{name: "客户端中断（写入字节数不足）", uploadedSize: 40, contentLength: 100, known: true, wantErr: true},
		{name: "应用层失败", uploadedSize: 40, contentLength: 100, known: true, appErr: errors.New("sftp: connection broken"), wantErr: true},
		{name: "长度未知且应用层成功", uploadedSize: 40, contentLength: -1, known: false},
		{name: "长度未知但应用层失败", uploadedSize: 40, contentLength: -1, known: false, appErr: errors.New("broken pipe"), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := resolveUploadOutcome(tc.uploadedSize, tc.contentLength, tc.known, tc.appErr)
			if (err != nil) != tc.wantErr {
				t.Fatalf("wantErr=%v, 实际: %v", tc.wantErr, err)
			}
			if tc.appErr != nil && !errors.Is(err, tc.appErr) {
				t.Fatalf("必须保留应用层原始错误，实际: %v", err)
			}
		})
	}
}
