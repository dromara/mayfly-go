package ymlx

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type probeServer struct {
	Port int    `yaml:"port"`
	Ctx  string `yaml:"context-path"`
}

type probeConf struct {
	Server probeServer `yaml:"server"`
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "conf.yml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestLoadYmlStrictRejectsUnknownKey 严格解析的核心价值：笔误键（context_path）必须报错，
// 非严格模式会静默吞掉它，应用以「没有 context-path」的错误配置启动。
func TestLoadYmlStrictRejectsUnknownKey(t *testing.T) {
	p := writeTemp(t, "server:\n  context_path: /devops\n")
	var c probeConf
	if err := LoadYmlStrict(p, &c); err == nil {
		t.Fatal("未知键 context_path 应报错，却被静默忽略")
	}
	// 嵌套层级的未知键同样必须报错（KnownFields 递归生效）
	p = writeTemp(t, "server:\n  port: 80\n  bogus: 1\n")
	if err := LoadYmlStrict(p, &c); err == nil {
		t.Fatal("嵌套未知键 server.bogus 应报错")
	}
	// 对照：正确键正常解码
	p = writeTemp(t, "server:\n  context-path: /devops\n  port: 18888\n")
	if err := LoadYmlStrict(p, &c); err != nil {
		t.Fatalf("合法键不应报错: %v", err)
	}
	if c.Server.Ctx != "/devops" || c.Server.Port != 18888 {
		t.Errorf("解码结果有误: %+v", c.Server)
	}
}

// TestLoadYmlStrictInlineEmbed 严格模式必须兼容 yaml:",inline" 嵌入（starter.Conf 的接入形态）。
func TestLoadYmlStrictInlineEmbed(t *testing.T) {
	type inner struct {
		A int `yaml:"a"`
	}
	type outer struct {
		inner `yaml:",inline"`
		B     int `yaml:"b"`
	}
	p := writeTemp(t, "a: 1\nb: 2\n")
	var o outer
	if err := LoadYmlStrict(p, &o); err != nil {
		t.Fatalf("inline 嵌入合法键不应报错: %v", err)
	}
	if o.A != 1 || o.B != 2 {
		t.Errorf("inline 解码结果有误: %+v", o)
	}
	p = writeTemp(t, "a: 1\nc: 3\n")
	if err := LoadYmlStrict(p, &o); err == nil {
		t.Fatal("inline 嵌入下未知键仍应报错")
	}
}

// TestLoadYmlStrictErrorClassification 错误分类是上层 fail-fast 的前提：
// 文件不存在返回原始 os 错误（可 errors.Is 判定），语法/类型错误返回解析错误。
func TestLoadYmlStrictErrorClassification(t *testing.T) {
	var c probeConf
	// 文件不存在
	err := LoadYmlStrict(filepath.Join(t.TempDir(), "nope.yml"), &c)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("文件不存在应返回 os.ErrNotExist，got: %v", err)
	}
	// 类型错误
	p := writeTemp(t, "server:\n  port: not-a-number\n")
	if err := LoadYmlStrict(p, &c); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("类型错误应返回解析错误（非 NotExist），got: %v", err)
	}
	// 语法错误
	p = writeTemp(t, "server: [unclosed\n")
	if err := LoadYmlStrict(p, &c); err == nil {
		t.Error("语法错误应报错")
	}
	// 空文件合法（全部走默认值），不报 EOF
	p = writeTemp(t, "")
	if err := LoadYmlStrict(p, &c); err != nil {
		t.Errorf("空文件应视为合法，got: %v", err)
	}
}
