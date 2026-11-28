package application

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// errAfterReader 先吐 limit 字节，再返回连接错误（模拟传输中途断开）
type errAfterReader struct {
	data  []byte
	pos   int
	limit int
}

func (r *errAfterReader) Read(p []byte) (int, error) {
	if r.pos >= r.limit {
		return 0, errors.New("connection reset by peer")
	}
	end := r.limit
	if end > len(r.data) {
		end = len(r.data)
	}
	n := copy(p, r.data[r.pos:end])
	r.pos += n
	return n, nil
}

// TestUploadLocalFileSuccess RDP 分支的成功路径：写入字节数如实返回
func TestUploadLocalFileSuccess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rdp", "files")
	payload := []byte("hello-rdp")

	written, err := uploadLocalFile(dir, "a.txt", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if written != int64(len(payload)) {
		t.Fatalf("返回字节数应为 %d，实际 %d", len(payload), written)
	}

	content, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatalf("读取落地文件失败: %v", err)
	}
	if string(content) != string(payload) {
		t.Fatalf("落地内容不一致: %q", content)
	}
}

// TestUploadLocalFileKeepsRealByteCountOnFailure 传输中途失败必须返回真实已写字节数
//
// 缺陷形态：旧实现丢弃 io.Copy 的返回值，失败时上报 0 字节，
// 前端终态通知会把「已传了一半」显示成「一个字节都没传」。
func TestUploadLocalFileKeepsRealByteCountOnFailure(t *testing.T) {
	dir := t.TempDir()
	reader := &errAfterReader{data: []byte("0123456789"), limit: 4}

	written, err := uploadLocalFile(dir, "partial.bin", reader)
	if err == nil {
		t.Fatal("读端中断必须返回错误，否则半截文件会被当成上传成功")
	}
	if !strings.Contains(err.Error(), "copy file error") {
		t.Fatalf("错误信息应包含 copy file error，实际: %v", err)
	}
	if written != 4 {
		t.Fatalf("必须返回真实已写字节数 4，实际: %d", written)
	}

	// 已送达的部分必须真的落盘（取消/失败后目标目录里留下的就是这几个字节）
	info, statErr := os.Stat(filepath.Join(dir, "partial.bin"))
	if statErr != nil {
		t.Fatalf("部分文件应已创建: %v", statErr)
	}
	if info.Size() != 4 {
		t.Fatalf("落盘字节数应为 4，实际: %d", info.Size())
	}
}

// TestUploadLocalFileCreateDirError 目录创建失败时不产生任何写入
func TestUploadLocalFileCreateDirError(t *testing.T) {
	base := t.TempDir()
	// 用一个普通文件占住目录路径，MkdirAll 必然失败
	filePath := filepath.Join(base, "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0644); err != nil {
		t.Fatalf("准备占位文件失败: %v", err)
	}

	written, err := uploadLocalFile(filePath, "a.txt", strings.NewReader("data"))
	if err == nil {
		t.Fatal("目录创建失败必须返回错误")
	}
	if !strings.Contains(err.Error(), "create dir error") {
		t.Fatalf("错误信息应包含 create dir error，实际: %v", err)
	}
	if written != 0 {
		t.Fatalf("创建目录就失败时不应有写入，实际: %d", written)
	}
}

// TestUploadLocalFileWriteErrorAtCreate os.Create 失败（目标目录不可写）时返回 0 且错误透出
func TestUploadLocalFileCreateError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 会绕过目录权限，无法构造 os.Create 失败")
	}
	dir := filepath.Join(t.TempDir(), "readonly")
	if err := os.MkdirAll(dir, 0555); err != nil {
		t.Fatalf("准备只读目录失败: %v", err)
	}
	defer os.Chmod(dir, 0755)

	written, err := uploadLocalFile(dir, "a.txt", strings.NewReader("data"))
	if err == nil {
		t.Fatal("不可写目录必须返回错误")
	}
	if written != 0 {
		t.Fatalf("创建文件失败时不应有写入，实际: %d", written)
	}
}

// TestUploadLocalFileRejectsPathTraversal filename 来自请求参数，不得写出目标目录
func TestUploadLocalFileRejectsPathTraversal(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "rdp")
	target := filepath.Join(base, "escape.txt")

	written, err := uploadLocalFile(dir, "../escape.txt", strings.NewReader("evil"))
	if err == nil {
		t.Fatalf("路径穿越必须被拒绝，实际写入了 %d 字节", written)
	}
	if _, statErr := os.Stat(target); statErr == nil {
		t.Fatalf("不得在目标目录外创建文件: %s", target)
	}
}

var _ io.Reader = (*errAfterReader)(nil)
