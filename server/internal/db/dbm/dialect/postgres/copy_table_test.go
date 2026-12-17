package postgres

import (
	"testing"

	"mayfly-go/internal/db/dbm/dbi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRebindPgForeignKeyDefinition(t *testing.T) {
	quote := dbi.DefaultQuoter.QuoteIdent
	tests := []struct {
		name       string
		definition string
		target     string
		want       string
	}{
		{
			name:       "非限定自引用表改绑新表并保留级联与列清单",
			definition: `FOREIGN KEY (parent_id) REFERENCES orders(id) ON DELETE CASCADE`,
			target:     "orders_copy_1",
			want:       `FOREIGN KEY (parent_id) REFERENCES "orders_copy_1"(id) ON DELETE CASCADE`,
		},
		{
			name:       "带 schema 与引号标识符",
			definition: `FOREIGN KEY ("parent id") REFERENCES "public"."order parent" ("id") DEFERRABLE INITIALLY DEFERRED`,
			target:     "order parent 2",
			want:       `FOREIGN KEY ("parent id") REFERENCES "order parent 2" ("id") DEFERRABLE INITIALLY DEFERRED`,
		},
		{
			name:       "大小写与空白不敏感定位 REFERENCES 且保留列清单与其余原文",
			definition: `FOREIGN KEY (a) references   t(b) ON UPDATE SET NULL`,
			target:     "t_new",
			want:       `FOREIGN KEY (a) references "t_new"(b) ON UPDATE SET NULL`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rebindPgForeignKeyDefinition(tt.definition, tt.target, quote)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRebindPgForeignKeyDefinitionMalformed(t *testing.T) {
	quote := dbi.DefaultQuoter.QuoteIdent
	_, err := rebindPgForeignKeyDefinition("", "t", quote)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	_, err = rebindPgForeignKeyDefinition("FOREIGN KEY (a) REFERENCES", "t", quote)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)

	// 引号内/字符串字面量里的 REFERENCES 不是关键字，不得误命中
	_, err = rebindPgForeignKeyDefinition(`FOREIGN KEY ("references") CHECK (x = 'REFERENCES t')`, "t", quote)
	require.Error(t, err)
	assert.ErrorIs(t, err, dbi.ErrUnsupportedSQL)
}
