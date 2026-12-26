package schema

// baseline 定时巡检必须按创建者身份执行，否则角色 ACL 会把无身份 Background 请求拒绝。

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/contextx"
)

type cronBaselineRepo struct {
	repository.SchemaBaseline
	row *entity.DbSchemaBaseline
}

func (r cronBaselineRepo) ListDbKeys(ctx context.Context) ([]*entity.DbSchemaBaseline, error) {
	return []*entity.DbSchemaBaseline{r.row}, nil
}
func (r cronBaselineRepo) ListByDb(context.Context, string, string) ([]*entity.DbSchemaBaseline, error) {
	return []*entity.DbSchemaBaseline{r.row}, nil
}
func (cronBaselineRepo) Save(context.Context, *entity.DbSchemaBaseline) error  { return nil }
func (cronBaselineRepo) UpdateByCond(context.Context, any, any) (int64, error) { return 0, nil }

type cronSchemaDiff struct {
	SchemaDiff
	accountId uint64
	snapshot  TableSnapshot
}

func (d *cronSchemaDiff) Snapshot(ctx context.Context, _ string, _ string, _ []string) ([]TableSnapshot, string, error) {
	if account := contextx.GetLoginAccount(ctx); account != nil {
		d.accountId = account.Id
	}
	return []TableSnapshot{d.snapshot}, "", nil
}

func TestCheckAllRebuildsCreatorIdentity(t *testing.T) {
	snapshot := TableSnapshot{Name: "t", DbType: "mysql"}
	row := &entity.DbSchemaBaseline{
		DbCode: "db_1", Db: "a", InstanceCode: "inst_2", Table: "t", CreatorId: 7, Creator: "creator",
		Fingerprint: SummarizeTable(snapshot).Fingerprint,
	}
	diff := &cronSchemaDiff{snapshot: snapshot}
	app := &SchemaBaselineAppImpl{baselineRepo: cronBaselineRepo{row: row}, schemaDiff: diff}

	app.CheckAll(context.Background())
	require.Equal(t, uint64(7), diff.accountId, "巡检必须使用基线创建者身份")
}
