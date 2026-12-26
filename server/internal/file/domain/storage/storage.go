// Package storage 文件存储的领域端口：application 只依赖这里的抽象解析与读写存储，
// 具体介质实现（本地磁盘 / S3）位于 infra/storage，经 IOC 注入。
package storage

import (
	"context"
	"io"
)

// 存储介质类型标识（与 t_sys_file.storage_type 取值一致）
const (
	TypeLocal = "local"
	TypeS3    = "s3"
)

// Info 存储介质信息
type Info struct {
	Type string
	// Bucket s3 存储桶名，仅 s3 介质有值
	Bucket string
}

// Storage 文件存储抽象，屏蔽底层存储介质（本地磁盘、s3 对象存储等）差异。
// key 为全局唯一的文件路径标识，统一使用 '/' 作为分隔符（s3 object key 格式）。
type Storage interface {
	// OpenWriter 创建指定 key 的文件写入器，调用方负责关闭。
	// 关闭后数据才会完整写入底层存储，关闭错误需视为写入失败
	OpenWriter(ctx context.Context, key string) (io.WriteCloser, error)

	// OpenReader 打开指定 key 的文件读取器，调用方负责关闭
	OpenReader(ctx context.Context, key string) (io.ReadCloser, error)

	// Remove 删除指定 key 的文件，文件不存在时不视为错误
	Remove(ctx context.Context, key string) error
}

// Resolver 存储解析端口：按当前配置或文件记录的介质元信息取存储实现。
type Resolver interface {
	// CurrentInfo 获取当前配置对应的存储介质信息
	CurrentInfo(ctx context.Context) Info

	// GetStorage 获取当前配置对应的存储实现
	GetStorage(ctx context.Context) (Storage, error)

	// GetByFileInfo 根据文件记录的存储元信息获取对应的存储实现。
	// storageType 为空视为 local（存量数据兼容）；
	// s3 文件会校验其记录的 bucket 与当前 s3 配置的一致性，避免 bucket 变更后对文件产生误操作
	GetByFileInfo(ctx context.Context, storageType string, extraBucket string) (Storage, error)
}
