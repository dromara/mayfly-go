package api

import (
	"context"
	"errors"
	"testing"

	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type maskAccessibleTagStub struct {
	tagapp.TagTreeReader
	codes   []string
	queries int
}

func (s *maskAccessibleTagStub) GetAccountResourceCodes(ctx context.Context, _ uint64, _ string, _ ...tagentity.TagType) []string {
	s.queries++
	return s.codes
}

type maskDbLookupStub struct {
	application.Db
	db *entity.Db
}

func (s *maskDbLookupStub) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	if s.db != nil && s.db.Code == code {
		return s.db, nil
	}
	return nil, errors.New("db not found")
}

func TestAccessibleInstanceCodesUsesAccountResourceCodes(t *testing.T) {
	tags := &maskAccessibleTagStub{codes: []string{"inst-a", "inst-b", "inst-a"}}
	api := &DbMask{tagApp: tags}

	codes := api.accessibleInstanceCodes(context.Background(), 9)
	assert.Equal(t, []string{"inst-a", "inst-b"}, codes)
	assert.Equal(t, 1, tags.queries)
}

func TestResolveColumnDbDerivesInstanceFromCode(t *testing.T) {
	api := &DbMask{dbApp: &maskDbLookupStub{db: &entity.Db{
		Code:            "db-a",
		Name:            "resource-label",
		Database:        "app analytics",
		GetDatabaseMode: entity.DbGetDatabaseModeAssign,
		InstanceCode:    "inst_7",
	}}}
	tag := &entity.DbMaskColumn{InstanceCode: "inst_999", DbCode: "db-a", DbName: "app"}

	api.resolveColumnDb(context.Background(), tag)
	assert.Equal(t, "inst_7", tag.InstanceCode, "实例 code 必须由稳定库 code 派生，不能信任客户端传值")
}

func TestMaskColumnDbNameMatches(t *testing.T) {
	db := &entity.Db{Name: "vastbase", Database: "app analytics", GetDatabaseMode: entity.DbGetDatabaseModeAssign}
	assert.False(t, maskColumnDbNameMatches(db, "vastbase"), "资源记录名不是物理库名，不能作为运行时匹配身份")
	assert.True(t, maskColumnDbNameMatches(db, "analytics"))
	assert.True(t, maskColumnDbNameMatches(db, ""), "空库名表示资源下全部物理库")
	assert.False(t, maskColumnDbNameMatches(db, "missing"))

	db.GetDatabaseMode = entity.DbGetDatabaseModeAuto
	assert.True(t, maskColumnDbNameMatches(db, "physical_db"))
}

func TestAccessibleInstanceCodesWithoutCodesFailsClosed(t *testing.T) {
	tags := &maskAccessibleTagStub{}
	api := &DbMask{tagApp: tags}

	codes := api.accessibleInstanceCodes(context.Background(), 9)
	require.Empty(t, codes)
	assert.Equal(t, 1, tags.queries)
}
