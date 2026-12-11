package mcm

import (
	"bytes"
	"io"
	"testing"
	"testing/iotest"

	"golang.org/x/text/transform"
)

func TestResolveTerminalCharset(t *testing.T) {
	tests := []struct {
		name   string
		locale string
	}{
		{"utf-8", ""},
		{"gbk", "zh_CN.GBK"},
		{"gb18030", "zh_CN.GB18030"},
		{"big5", "zh_TW.Big5"},
		{"latin-1", "en_US.ISO-8859-1"},
		{"windows-1252", "en_US.ISO-8859-1"},
		{"shift-jis", "ja_JP.SJIS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			charset, err := resolveTerminalCharset(tt.name)
			if err != nil {
				t.Fatalf("解析字符集失败: %v", err)
			}
			if charset.Encoding == nil || charset.locale != tt.locale {
				t.Fatalf("字符集配置不正确: encoding=%v locale=%q", charset.Encoding, charset.locale)
			}
		})
	}

	for _, alias := range []string{"", "utf8", " UTF_8 "} {
		if _, err := resolveTerminalCharset(alias); err != nil {
			t.Fatalf("UTF-8 别名 %q 应可用: %v", alias, err)
		}
	}
	if _, err := resolveTerminalCharset("not-a-charset"); err == nil {
		t.Fatal("未知字符集必须拒绝，不能静默按 UTF-8 处理")
	}
}

func TestTerminalCharsetStreamDecodeAcrossReadBoundaries(t *testing.T) {
	tests := []struct {
		charset string
		text    string
	}{
		{"utf-8", "中文😀"},
		{"gbk", "中文终端"},
		{"gb18030", "中文😀"},
		{"big5", "繁體中文"},
		{"latin-1", "café"},
		{"windows-1252", "€"},
		{"shift-jis", "日本語"},
	}
	for _, tt := range tests {
		t.Run(tt.charset, func(t *testing.T) {
			charset, err := resolveTerminalCharset(tt.charset)
			if err != nil {
				t.Fatalf("解析字符集失败: %v", err)
			}
			encoded, err := charset.Encoding.NewEncoder().Bytes([]byte(tt.text))
			if err != nil {
				t.Fatalf("编码测试文本失败: %v", err)
			}

			// 每次只读一个字节，强制多字节字符跨 Read 边界，验证不会按单字节错误切分
			reader := transform.NewReader(iotest.OneByteReader(bytes.NewReader(encoded)), charset.Encoding.NewDecoder())
			decoded, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("流式解码失败: %v", err)
			}
			if string(decoded) != tt.text {
				t.Fatalf("解码结果=%q, want %q", decoded, tt.text)
			}
		})
	}
}

func TestTerminalCharsetEncodesSSHInput(t *testing.T) {
	charset, err := resolveTerminalCharset("gbk")
	if err != nil {
		t.Fatalf("解析字符集失败: %v", err)
	}
	encoded, err := charset.Encoding.NewEncoder().Bytes([]byte("中文\r"))
	if err != nil {
		t.Fatalf("编码 SSH 输入失败: %v", err)
	}
	want := []byte{0xd6, 0xd0, 0xce, 0xc4, '\r'}
	if !bytes.Equal(encoded, want) {
		t.Fatalf("GBK 输入=%x, want %x", encoded, want)
	}
}

func TestNewTerminalSessionRejectsUnknownCharsetBeforeSSH(t *testing.T) {
	// Cli 故意为空：未知字符集必须在创建 SSH 会话前返回错误，而不是解引用空客户端
	if _, err := NewTerminalSession(&CreateTerminalSessionParam{Charset: "not-a-charset"}); err == nil {
		t.Fatal("未知字符集应拒绝创建终端会话")
	}
}

func TestTerminalCharsetRejectsUnencodableInput(t *testing.T) {
	charset, err := resolveTerminalCharset("latin-1")
	if err != nil {
		t.Fatalf("解析字符集失败: %v", err)
	}
	if _, err := charset.Encoding.NewEncoder().Bytes([]byte("😀")); err == nil {
		t.Fatal("Latin-1 不能编码 emoji，应返回错误而不是静默替换")
	}
}
