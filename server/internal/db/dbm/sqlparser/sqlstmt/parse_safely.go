package sqlstmt

import (
	"fmt"

	"mayfly-go/pkg/logx"
)

// ParseSafely 带 panic 兜底的解析入口：panic 记日志并转为错误返回，避免静默吞掉解析失败。
func ParseSafely(dialect string, parse func(string) (Stmt, error), sql string) (stmt Stmt, err error) {
	defer func() {
		if e := recover(); e != nil {
			logx.ErrorTrace(dialect+" sql parser err: ", e)
			err = fmt.Errorf("%s sql parse failed: %v", dialect, e)
		}
	}()
	return parse(sql)
}
