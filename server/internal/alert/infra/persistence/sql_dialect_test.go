package persistence

import (
	"testing"

	"gorm.io/gorm"
)

func TestDialectExpressions(t *testing.T) {
	cases := []struct {
		name     string
		d        dialectExprs
		hourSlot string
		seconds  string
		now      string
	}{
		{
			name:     "mysql",
			d:        mysqlExprs{},
			hourSlot: "DATE_FORMAT(send_time, '%Y-%m-%d %H:00')",
			seconds:  "TIMESTAMPDIFF(SECOND, first_trigger_time, recover_time)",
			now:      "NOW()",
		},
		{
			name:     "postgres",
			d:        postgresExprs{},
			hourSlot: "TO_CHAR(send_time, 'YYYY-MM-DD HH24:00')",
			seconds:  "CAST(EXTRACT(EPOCH FROM (recover_time - first_trigger_time)) AS DOUBLE PRECISION)",
			now:      "NOW()",
		},
		{
			name:     "sqlite",
			d:        sqliteExprs{},
			hourSlot: "strftime('%Y-%m-%d %H:00', send_time, 'localtime')",
			seconds:  "((julianday(recover_time) - julianday(first_trigger_time)) * 86400.0)",
			now:      "CURRENT_TIMESTAMP",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.d.hourSlot("send_time"); got != tc.hourSlot {
				t.Errorf("hourSlot = %q, want %q", got, tc.hourSlot)
			}
			if got := tc.d.secondsBetween("first_trigger_time", "recover_time"); got != tc.seconds {
				t.Errorf("secondsBetween = %q, want %q", got, tc.seconds)
			}
			if got := tc.d.now(); got != tc.now {
				t.Errorf("now = %q, want %q", got, tc.now)
			}
		})
	}
}

func TestDialectExprLookupRejectsUnknown(t *testing.T) {
	if _, err := exprDialect(nil); err == nil {
		t.Error("exprDialect(nil) should fail")
	}
	if _, err := exprDialect(&gorm.DB{}); err == nil {
		t.Error("exprDialect without dialector should fail")
	}
	for _, name := range []string{"mysql", "postgres", "sqlite"} {
		if _, ok := dialectExprsRegistry[name]; !ok {
			t.Errorf("dialect %s not registered", name)
		}
	}
}
