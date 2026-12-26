package application

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"mayfly-go/internal/file/domain/entity"
	sysentity "mayfly-go/internal/sys/domain/entity"
	sysrepository "mayfly-go/internal/sys/domain/repository"

	"mayfly-go/pkg/base"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
)

// fakeSysConfigApp 只提供文件模块读取存储配置所需的 GetConfig
type fakeSysConfigApp struct {
	base.AppImpl[*sysentity.Config, sysrepository.Config]
	value string
}

func (f *fakeSysConfigApp) GetConfig(_ context.Context, key string) *sysentity.Config {
	return &sysentity.Config{Model: model.Model{Id: 1}, Value: f.value}
}

func (f *fakeSysConfigApp) GetPageList(_ context.Context, condition *sysentity.Config, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*sysentity.Config], error) {
	return nil, nil
}

func (f *fakeSysConfigApp) Save(ctx context.Context, config *sysentity.Config) error {
	return nil
}

// setupFileStorage 把本地存储指向临时目录，避免测试产物落到仓库里
func setupFileStorage(t *testing.T) string {
	t.Helper()
	basePath := t.TempDir()
	ioc.Register(&fakeSysConfigApp{value: fmt.Sprintf(`{"basePath":%q}`, basePath)})
	return basePath
}

// 先登记后写：写入还没结束时文件记录就要在库里。
//
// 否则写入过程被进程杀掉时，物理文件成了无主孤儿 ——
// 没有文件记录就没人能下载它，清理任务也只能按文件记录回收，于是它永远占着空间
func TestNewWriterWithRecord_RecordExistsBeforeClose(t *testing.T) {
	basePath := setupFileStorage(t)
	db := setupFileDb(t)
	f := newFileApp()
	ctx := context.Background()

	fileKey, writer, closeFunc, err := f.NewWriterWithRecord(ctx, "rec.cast", entity.FileAccessModePublic)
	require.NoError(t, err)

	var rec entity.File
	require.NoError(t, db.Where("file_key = ?", fileKey).First(&rec).Error)
	require.Equal(t, entity.FileAccessModePublic, rec.AccessMode)
	require.NotEmpty(t, rec.Path)

	_, err = writer.Write([]byte("hello cast"))
	require.NoError(t, err)

	// 正常收尾：记录更新为最终大小，物理文件留在原处
	require.NoError(t, closeFunc(nil))

	var rec2 entity.File
	require.NoError(t, db.Where("file_key = ?", fileKey).First(&rec2).Error)
	require.Equal(t, int64(len("hello cast")), rec2.Size)
	_, statErr := os.Stat(filepath.Join(basePath, filepath.FromSlash(rec2.Path)))
	require.NoError(t, statErr)
}

// 写入失败：物理文件与文件记录一并清理。
//
// 只删物理文件会留下一条指向已删文件的记录 ——
// 使用方只拿到一个坏链接，而这条记录又永远等不到有人来清理
func TestNewWriterWithRecord_FailureRemovesRecordAndFile(t *testing.T) {
	basePath := setupFileStorage(t)
	db := setupFileDb(t)
	f := newFileApp()
	ctx := context.Background()

	fileKey, writer, closeFunc, err := f.NewWriterWithRecord(ctx, "fail.cast", entity.FileAccessModePublic)
	require.NoError(t, err)

	var rec entity.File
	require.NoError(t, db.Where("file_key = ?", fileKey).First(&rec).Error)

	_, err = writer.Write([]byte("partial"))
	require.NoError(t, err)

	writeErr := errors.New("business failed")
	require.Error(t, closeFunc(&writeErr))

	// 文件记录走的是软删除：行仍在，但已标记删除（应用层按 is_deleted=0 查不到它）
	var deleted entity.File
	require.NoError(t, db.Where("file_key = ?", fileKey).First(&deleted).Error)
	require.Equal(t, int8(1), deleted.IsDeleted)

	var count int64
	require.NoError(t, db.Model(&entity.File{}).Where("file_key = ? AND is_deleted = 0", fileKey).Count(&count).Error)
	require.Zero(t, count, "写入失败后文件记录必须一并删除")

	_, statErr := os.Stat(filepath.Join(basePath, filepath.FromSlash(rec.Path)))
	require.True(t, os.IsNotExist(statErr), "写入失败后物理文件必须删除")
}

// 常规写入（NewWriter）不能改变原有语义：文件记录仍在收尾时才落库
func TestNewWriter_RecordNotCreatedBeforeClose(t *testing.T) {
	setupFileStorage(t)
	db := setupFileDb(t)
	f := newFileApp()
	ctx := context.Background()

	fileKey, writer, closeFunc, err := f.NewWriter(ctx, "", "plain.cast", entity.FileAccessModePublic)
	require.NoError(t, err)

	var count int64
	require.NoError(t, db.Model(&entity.File{}).Where("file_key = ?", fileKey).Count(&count).Error)
	require.Zero(t, count)

	_, err = writer.Write([]byte("data"))
	require.NoError(t, err)
	require.NoError(t, closeFunc(nil))

	require.NoError(t, db.Model(&entity.File{}).Where("file_key = ?", fileKey).Count(&count).Error)
	require.Equal(t, int64(1), count)
}
