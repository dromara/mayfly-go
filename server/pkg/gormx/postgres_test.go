package gormx

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQuoteIdentDelegatesToDialector(t *testing.T) {
	cases := map[string]struct {
		dialector gorm.Dialector
		want      string
	}{
		"mysql":    {mysql.New(mysql.Config{DSN: "user:pass@tcp(127.0.0.1:3306)/db", SkipInitializeWithVersion: true}), "`key`"},
		"postgres": {postgres.Open("host=127.0.0.1"), `"key"`},
		"sqlite":   {sqlite.Open(":memory:"), "`key`"},
	}
	for name, tc := range cases {
		db := &gorm.DB{Config: &gorm.Config{Dialector: tc.dialector}}
		if got := QuoteIdent(db, "key"); got != tc.want {
			t.Errorf("[%s] QuoteIdent(key) = %q, want %q", name, got, tc.want)
		}
	}
	if got := QuoteIdent(nil, "key"); got != "key" {
		t.Errorf("QuoteIdent(nil, key) = %q, want raw ident", got)
	}
}

func TestWithDefaultQueryExecMode(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{"keyword DSN 追加默认参数", "host=127.0.0.1 port=5432 user=postgres dbname=mayfly", "host=127.0.0.1 port=5432 user=postgres dbname=mayfly default_query_exec_mode=describe_exec"},
		{"已有显式配置不覆盖", "host=127.0.0.1 default_query_exec_mode=simple_protocol", "host=127.0.0.1 default_query_exec_mode=simple_protocol"},
		{"URL 无查询串", "postgres://u:p@127.0.0.1:5432/db", "postgres://u:p@127.0.0.1:5432/db?default_query_exec_mode=describe_exec"},
		{"URL 已有查询串", "postgres://u:p@127.0.0.1:5432/db?sslmode=disable", "postgres://u:p@127.0.0.1:5432/db?sslmode=disable&default_query_exec_mode=describe_exec"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := withDefaultQueryExecMode(tc.dsn); got != tc.want {
				t.Errorf("withDefaultQueryExecMode(%q) = %q, want %q", tc.dsn, got, tc.want)
			}
		})
	}
}
