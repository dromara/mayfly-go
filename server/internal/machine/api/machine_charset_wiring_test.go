package api

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTerminalCharsetWiring 字符集必须从 WebSocket 查询参数完整穿过 API 与 application，
// 任一层丢参都会静默回落 UTF-8，因此用接线断言锁住真实调用点。
func TestTerminalCharsetWiring(t *testing.T) {
	apiSource, err := os.ReadFile("machine.go")
	require.NoError(t, err)
	require.Regexp(t, `TermConn\(rc\.MetaCtx, cli, wsConn, rows, cols, rc\.Query\("charset"\)\)`, string(apiSource), "WsSSH 必须把 charset 查询参数传给 TermConn")

	appSource, err := os.ReadFile("../application/machine_term_op.go")
	require.NoError(t, err)
	require.Regexp(t, `Charset:\s+charset,`, string(appSource), "TermConn 必须把 charset 传给终端会话参数")
}
