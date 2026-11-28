package api

import (
	"errors"
	"testing"

	"mayfly-go/internal/db/application"
	"mayfly-go/internal/db/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type maskAccessibleTagStub struct {
	tagapp.TagTreeService
	codes   []string
	queries int
}

func (s *maskAccessibleTagStub) GetAccountResourceCodes(_ uint64, _ string, _ ...tagentity.TagType) []string {
	s.queries++
	return s.codes
}

type maskDbLookupStub struct {
	application.Db
	db *entity.Db
}

func (s *maskDbLookupStub) GetByCond(cond any) error {
	query, ok := cond.(*model.QueryCond)
	if !ok {
		return errors.New("unexpected query condition")
	}
	dest, ok := query.GetDest().(*entity.Db)
	if !ok {
		return errors.New("query destination is required")
	}
	*dest = *s.db
	return nil
}

type maskAccessibleInstanceStub struct {
	application.Instance
	list    []*entity.DbInstance
	queries []*entity.DbInstanceQuery
}

func (s *maskAccessibleInstanceStub) GetPageList(condition *entity.DbInstanceQuery, _ ...string) (*model.PageResult[*entity.DbInstance], error) {
	s.queries = append(s.queries, condition)
	return &model.PageResult[*entity.DbInstance]{List: s.list, Total: int64(len(s.list)), PageNum: condition.PageNum, PageSize: condition.PageSize}, nil
}

func TestAccessibleInstanceIdsUsesAccountResourceCodes(t *testing.T) {
	tags := &maskAccessibleTagStub{codes: []string{"inst-a", "inst-b"}}
	instances := &maskAccessibleInstanceStub{list: []*entity.DbInstance{{Id: 1}, {Id: 2}, {Id: 2}}}
	api := &DbMask{tagApp: tags, instanceApp: instances}

	ids, err := api.accessibleInstanceIds(9)
	require.NoError(t, err)
	assert.Equal(t, []uint64{1, 2}, ids)
	require.Len(t, instances.queries, 1)
	assert.Equal(t, tags.codes, instances.queries[0].Codes)
	assert.Equal(t, 1, instances.queries[0].PageNum)
	assert.Equal(t, model.MaxPageSize, instances.queries[0].PageSize)
}

func TestResolveColumnDbDerivesInstanceFromCode(t *testing.T) {
	api := &DbMask{dbApp: &maskDbLookupStub{db: &entity.Db{
		Code:            "db-a",
		Name:            "resource-label",
		Database:        "app analytics",
		GetDatabaseMode: entity.DbGetDatabaseModeAssign,
		InstanceId:      7,
	}}}
	tag := &entity.DbMaskColumn{InstanceId: 999, DbCode: "db-a", DbName: "app"}

	api.resolveColumnDb(tag)
	assert.Equal(t, uint64(7), tag.InstanceId, "实例 id 必须由稳定 code 派生，不能信任客户端传值")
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

func TestAccessibleInstanceIdsWithoutCodesFailsClosed(t *testing.T) {
	tags := &maskAccessibleTagStub{}
	instances := &maskAccessibleInstanceStub{}
	api := &DbMask{tagApp: tags, instanceApp: instances}

	ids, err := api.accessibleInstanceIds(9)
	require.NoError(t, err)
	assert.Empty(t, ids)
	assert.Empty(t, instances.queries)
}
