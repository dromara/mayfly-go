package persistence

// transfer 列表的资源范围：DB→File 只有源库，DB→DB 才校验两侧。
// 这条用例锁定「文件迁移任务不能被 target_db_id=0 静默过滤」以及「跨库任务不能只见一侧」。

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/model"
)

func TestDbTransferTaskListScopeIncludesFileMode(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&entity.DbTransferTask{}))
	prev := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = prev })

	rows := []*entity.DbTransferTask{
		{TaskName: "file", TaskKey: "file", SrcDbCode: "db_1", SrcDbName: "a", TargetDbCode: "", TargetDbName: "", TargetDbType: "pg", Mode: entity.DbTransferTaskModeFile},
		{TaskName: "file-stale-target", TaskKey: "file-stale-target", SrcDbCode: "db_1", SrcDbName: "a", TargetDbCode: "db_2", TargetDbName: "c", TargetDbType: "pg", Mode: entity.DbTransferTaskModeFile},
		{TaskName: "db-visible", TaskKey: "db-visible", SrcDbCode: "db_1", SrcDbName: "a", TargetDbCode: "db_1", TargetDbName: "b", TargetDbType: "pg", Mode: entity.DbTransferTaskModeDb},
		{TaskName: "target-denied", TaskKey: "target-denied", SrcDbCode: "db_1", SrcDbName: "a", TargetDbCode: "db_2", TargetDbName: "c", TargetDbType: "pg", Mode: entity.DbTransferTaskModeDb},
		{TaskName: "source-denied", TaskKey: "source-denied", SrcDbCode: "db_2", SrcDbName: "c", TargetDbCode: "db_1", TargetDbName: "b", TargetDbType: "pg", Mode: entity.DbTransferTaskModeDb},
	}
	for _, row := range rows {
		now := time.Now()
		row.CreateTime = &now
		row.UpdateTime = &now
		require.NoError(t, db.Create(row).Error)
	}

	page, err := newDbTransferTaskRepo().GetPageList(context.Background(), &entity.DbTransferTaskQuery{
		PageParam:         model.PageParam{PageNum: 1, PageSize: 10},
		AccessibleDbCodes: []string{"db_1"},
	})
	require.NoError(t, err)
	require.Equal(t, int64(3), page.Total)
	names := make([]string, 0, len(page.List))
	for _, row := range page.List {
		names = append(names, row.TaskName)
	}
	require.ElementsMatch(t, []string{"file", "file-stale-target", "db-visible"}, names)
}
