package postgres

import (
	"sync"

	"mayfly-go/internal/db/dbm/dbi"
)

// PGUpsertMode 是 PG 兼容族内的 SQL 语法差异，不使用封闭厂商分支表达。
type PGUpsertMode uint8

const (
	PGUpsertOnConflict PGUpsertMode = iota
	PGUpsertGauss
)

// PGVariant 描述一个 PostgreSQL 兼容方言的局部差异。
// 精确 DbType 仍作为连接、元数据和类型身份；SyntaxFamily 由 dbi 单独登记。
type PGVariant struct {
	DbType            dbi.DbType
	DefaultDB         string
	CompatibleVersion dbi.DbVersion
	DSNParam          string
	Upsert            PGUpsertMode
	TypeOverlay       func(*dbi.TypeEngineBuilder)
	ConfigureCaps     func(dbi.MetadataCapabilities) dbi.MetadataCapabilities
	// SequenceStrategies 为空表示使用全部已注册策略；非空时按名称限定本变体可用的策略。
	SequenceStrategies []string
}

var (
	pgVariantsMu sync.RWMutex
	pgVariants   = make(map[dbi.DbType]PGVariant)
)

// RegisterPGVariant 注册一个 PG 兼容方言。重复注册直接 panic，避免后注册者静默覆盖既有行为。
// 外部薄方言包可导入 postgres 后调用本函数，并用 &postgres.Backend{} 注册到 dbi。
func RegisterPGVariant(variant PGVariant) {
	if variant.DbType == "" || variant.DefaultDB == "" {
		panic("postgres: PGVariant requires DbType and DefaultDB")
	}
	pgVariantsMu.Lock()
	defer pgVariantsMu.Unlock()
	if _, exists := pgVariants[variant.DbType]; exists {
		panic("postgres: duplicate PGVariant registration for " + string(variant.DbType))
	}
	pgVariants[variant.DbType] = variant
	dbi.RegisterSyntaxFamily(variant.DbType, "postgres")
	if variant.DbType != DbTypePostgres {
		dbi.RegisterTypeEngineOverlay(variant.DbType, DbTypePostgres, variant.TypeOverlay)
	}
}

func pgVariantFor(dbType dbi.DbType) PGVariant {
	pgVariantsMu.RLock()
	variant, ok := pgVariants[dbType]
	pgVariantsMu.RUnlock()
	if !ok {
		panic("postgres: PGVariant is not registered for " + string(dbType))
	}
	return variant
}
