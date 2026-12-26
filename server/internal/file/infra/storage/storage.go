package storage

import (
	"context"
	"fmt"
	"sync"

	"mayfly-go/internal/file/config"
	domainstorage "mayfly-go/internal/file/domain/storage"
	"mayfly-go/internal/file/imsg"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
)

// Resolver 文件存储解析器（domainstorage.Resolver 端口实现），经 IOC 注册注入 application。
type Resolver struct{}

var _ domainstorage.Resolver = (*Resolver)(nil)

// InitIoc 注册存储解析器组件
func InitIoc() {
	ioc.Register(new(Resolver))
}

// CurrentInfo 获取当前配置对应的存储介质信息
func (r *Resolver) CurrentInfo(ctx context.Context) domainstorage.Info {
	cfg := config.GetFileConfig(ctx)
	if cfg.S3 != nil {
		return domainstorage.Info{Type: domainstorage.TypeS3, Bucket: cfg.S3.Bucket}
	}
	return domainstorage.Info{Type: domainstorage.TypeLocal}
}

// GetStorage 获取当前配置对应的存储实现
func (r *Resolver) GetStorage(ctx context.Context) (domainstorage.Storage, error) {
	return r.getStorageByType(ctx, r.CurrentInfo(ctx).Type)
}

// GetByFileInfo 根据文件记录的存储元信息获取对应的存储实现。
// storageType 为空视为 local（存量数据兼容）；
// s3 文件会校验其记录的 bucket 与当前 s3 配置的一致性，避免 bucket 变更后对文件产生误操作
func (r *Resolver) GetByFileInfo(ctx context.Context, storageType string, extraBucket string) (domainstorage.Storage, error) {
	if storageType == "" {
		storageType = domainstorage.TypeLocal
	}
	s, err := r.getStorageByType(ctx, storageType)
	if err != nil {
		return nil, err
	}

	if storageType == domainstorage.TypeS3 && extraBucket != "" {
		if info := r.CurrentInfo(ctx); info.Type == domainstorage.TypeS3 && extraBucket != info.Bucket {
			return nil, errorx.NewBizI(ctx, imsg.ErrS3BucketMismatch, "bucket", extraBucket, "current", info.Bucket)
		}
	}
	return s, nil
}

type storageHolder struct {
	fingerprint string
	storage     domainstorage.Storage
}

var (
	mutex   sync.Mutex
	holders = map[string]*storageHolder{} // key: 存储介质类型
)

// getStorageByType 获取指定类型的存储实现（按类型缓存实例，配置指纹变更后自动重建；
// 开闭原则：新增存储介质只需实现 domainstorage.Storage 接口并在此扩展选择逻辑）。
// 若指定 s3 但未配置 s3 则返回错误
func (r *Resolver) getStorageByType(ctx context.Context, storageType string) (domainstorage.Storage, error) {
	cfg := config.GetFileConfig(ctx)

	var fp string
	var build func() (domainstorage.Storage, error)
	switch storageType {
	case domainstorage.TypeS3:
		if cfg.S3 == nil {
			return nil, errorx.NewBizI(ctx, imsg.ErrS3NotConfigured)
		}
		fp = configFingerprint(cfg.S3)
		build = func() (domainstorage.Storage, error) { return newS3Storage(cfg.S3) }
	case domainstorage.TypeLocal:
		fp = "local:" + cfg.BasePath
		build = func() (domainstorage.Storage, error) { return newLocalStorage(cfg.BasePath), nil }
	default:
		return nil, fmt.Errorf("unknown storage type: %s", storageType)
	}

	mutex.Lock()
	defer mutex.Unlock()
	if h := holders[storageType]; h != nil && h.fingerprint == fp {
		return h.storage, nil
	}

	s, err := build()
	if err != nil {
		return nil, err
	}
	holders[storageType] = &storageHolder{fingerprint: fp, storage: s}
	return s, nil
}

// configFingerprint 生成s3配置指纹，用于判断配置是否变更需要重建存储实现
func configFingerprint(cfg *config.S3Config) string {
	return fmt.Sprintf("s3:%s|%s|%s|%s|%s|%t", cfg.Endpoint, cfg.Region, cfg.Bucket, cfg.AccessKey, cfg.SecretKey, cfg.UsePathStyle)
}
