package sqlexec

// 列级规则的「按 id 取记录」必须落在 t_db_column_acl 上。
//
// 真机复现过的失效：TableAcl 接口嵌的是 base.App[*entity.DbTableAcl]，其 GetById 只会查表级表。
// api 层拿它做列规则的存在性与归属库校验，导致
//   - 列保护规则根本删不掉（表级无同号行 → record not found）；
//   - 表级恰有同号行时，assertDbResourceAccess 用的是那条表级记录的 dbId，越权判定打在别的库上。

import (
	"os"
	"strings"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/pkg/base"
)

type wiringTableRepo struct {
	repository.DbTableAcl
	hit *bool
}

func (r *wiringTableRepo) GetById(_ uint64, _ ...string) (*entity.DbTableAcl, error) {
	*r.hit = true
	return nil, nil
}

type wiringColumnRepo struct {
	repository.DbColumnAcl
	hit  *bool
	got  uint64
	done bool
}

func (r *wiringColumnRepo) GetById(id uint64, _ ...string) (*entity.DbColumnAcl, error) {
	*r.hit = true
	r.got = id
	r.done = true
	acl := &entity.DbColumnAcl{DbId: 1, Table: "t_sys_account", Column: "password"}
	acl.Id = id
	return acl, nil
}

func TestGetColumnByIdReadsColumnRepo(t *testing.T) {
	tableHit, columnHit := false, false
	colRepo := &wiringColumnRepo{hit: &columnHit}
	app := &tableAclAppImpl{
		AppImpl:       base.AppImpl[*entity.DbTableAcl, repository.DbTableAcl]{Repo: &wiringTableRepo{hit: &tableHit}},
		columnAclRepo: colRepo,
	}

	acl, err := app.GetColumnById(13)
	if err != nil {
		t.Fatalf("GetColumnById: %v", err)
	}
	if !colRepo.done || colRepo.got != 13 {
		t.Fatal("GetColumnById 必须按 id 查列级仓储")
	}
	if !columnHit {
		t.Fatal("GetColumnById 未触达列级仓储")
	}
	if tableHit {
		t.Fatal("GetColumnById 不得触碰表级仓储（那会查 t_db_table_acl）")
	}
	// 归属库必须来自列级行本身，api 层的越权校验才有正确依据
	if acl == nil || acl.DbId != 1 {
		t.Fatalf("返回的列规则归属库不对: %+v", acl)
	}
}

// TestColumnAclApiWiredToColumnRepo 钉住 api 层接线：列级入口不得再调用嵌入口的 GetById。
// 这类错位不报错、只让功能静默不可用，静态门禁与编译全看不出。
func TestColumnAclApiWiredToColumnRepo(t *testing.T) {
	src, err := os.ReadFile("../../api/db_column_acl.go")
	if err != nil {
		t.Fatalf("read api/db_column_acl.go: %v", err)
	}
	body := string(src)
	if strings.Contains(body, "columnAclApp.GetById(") {
		t.Fatal("列级入口不得用 columnAclApp.GetById（嵌入口查的是 t_db_table_acl）")
	}
	if strings.Count(body, "GetColumnById(") < 2 {
		t.Fatal("列级入口的存在性/归属校验必须经 GetColumnById")
	}
}
