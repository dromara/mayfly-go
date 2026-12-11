package mcm

import (
	"fmt"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

type terminalCharset struct {
	encoding.Encoding
	locale string
}

// resolveTerminalCharset 将界面选择的字符集收敛为服务端可执行的编解码器。
// 空值保留 UTF-8 默认语义；未知值必须拒绝，不能静默按 UTF-8 解码造成乱码。
func resolveTerminalCharset(name string) (terminalCharset, error) {
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "_", "-")
	switch normalized {
	case "", "utf-8", "utf8":
		return terminalCharset{Encoding: unicode.UTF8}, nil
	case "gbk":
		return terminalCharset{Encoding: simplifiedchinese.GBK, locale: "zh_CN.GBK"}, nil
	case "gb18030":
		return terminalCharset{Encoding: simplifiedchinese.GB18030, locale: "zh_CN.GB18030"}, nil
	case "big5":
		return terminalCharset{Encoding: traditionalchinese.Big5, locale: "zh_TW.Big5"}, nil
	case "latin-1", "latin1", "iso-8859-1":
		return terminalCharset{Encoding: charmap.ISO8859_1, locale: "en_US.ISO-8859-1"}, nil
	case "windows-1252":
		return terminalCharset{Encoding: charmap.Windows1252, locale: "en_US.ISO-8859-1"}, nil
	case "shift-jis", "shiftjis":
		return terminalCharset{Encoding: japanese.ShiftJIS, locale: "ja_JP.SJIS"}, nil
	default:
		return terminalCharset{}, fmt.Errorf("unsupported terminal charset: %s", name)
	}
}
