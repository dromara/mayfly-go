/**
 * Milvus Collection 字段类型与索引配置常量
 */
import type { IndexConfig, IndexTemplateItem } from './types';

// 字段类型分组定义
export const fieldTypeGroups: Record<string, { label: string; value: number }[]> = {
    vector: [
        { label: 'FloatVector', value: 101 },
        { label: 'BinaryVector', value: 100 },
        { label: 'Float16Vector', value: 102 },
        { label: 'BFloat16Vector', value: 103 },
        { label: 'SparseFloatVector', value: 104 },
        { label: 'Int8Vector', value: 105 },
    ],
    numericBool: [
        { label: 'Int8', value: 2 },
        { label: 'Int16', value: 3 },
        { label: 'Int32', value: 4 },
        { label: 'Int64', value: 5 },
        { label: 'Float', value: 10 },
        { label: 'Double', value: 11 },
        { label: 'Bool', value: 1 },
    ],
    varcharJson: [
        { label: 'VarChar', value: 21 },
        { label: 'JSON', value: 23 },
    ],
    array: [{ label: 'Array', value: 22 }],
    other: [
        { label: 'Geometry', value: 24 },
        { label: 'Timestamptz', value: 26 },
    ],
};

/** 字段类型分类列表（顺序即 UI 展示顺序，文案由 milvus.fieldTypeCategory.<category> 提供） */
export const fieldTypeCategories = Object.keys(fieldTypeGroups);

/**
 * Milvus 一致性级别（与后端 entity.ConsistencyLevel / commonpb 枚举同源）：
 * Strong=0, Session=1, Bounded=2, Eventually=3
 */
export const ConsistencyLevels = ['Strong', 'Session', 'Bounded', 'Eventually'] as const;
export type ConsistencyLevelName = (typeof ConsistencyLevels)[number];
/** Milvus 默认一致性级别（entity.DefaultConsistencyLevel = Bounded） */
export const DEFAULT_CONSISTENCY_LEVEL: ConsistencyLevelName = 'Bounded';
export const ConsistencyLevelCode: Record<ConsistencyLevelName, number> = {
    Strong: 0,
    Session: 1,
    Bounded: 2,
    Eventually: 3,
};
/** 按枚举值取一致性级别名称，越界/缺省回落 Bounded */
export const consistencyNameOf = (code?: number): ConsistencyLevelName => {
    const name = typeof code === 'number' ? ConsistencyLevels[code] : undefined;
    return name ?? DEFAULT_CONSISTENCY_LEVEL;
};
/** 按名称取枚举值（容错未知名称） */
export const consistencyCodeOf = (name: string): number => {
    return (ConsistencyLevelCode as Record<string, number | undefined>)[name] ?? ConsistencyLevelCode[DEFAULT_CONSISTENCY_LEVEL];
};

// 数据类型常量映射
export const DataTypeMap = {
    Bool: 1,
    Int8: 2,
    Int16: 3,
    Int32: 4,
    Int64: 5,
    Float: 10,
    Double: 11,
    VarChar: 21,
    Array: 22,
    JSON: 23,
    Geometry: 24,
    Timestamptz: 26,
    BinaryVector: 100,
    FloatVector: 101,
    Float16Vector: 102,
    BFloat16Vector: 103,
    SparseFloatVector: 104,
    Int8Vector: 105,
} as const;

// 索引参数模板
export const IndexTemplates = {
    // 通用向量索引参数
    vectorCommon: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        FLAT: { label: 'FLAT', group: 'memory', params: {} },
        IVF_FLAT: { label: 'IVF_FLAT', group: 'memory', params: { nlist: 1024 } },
        IVF_SQ8: { label: 'IVF_SQ8', group: 'memory', params: { nlist: 1024 } },
        IVF_PQ: { label: 'IVF_PQ', group: 'memory', params: { nlist: 1024, m: 0, nbits: 8 } },
        IVF_RABITQ: { label: 'IVF_RABITQ', group: 'memory', params: { nlist: 1024 } },
        HNSW: { label: 'HNSW', group: 'memory', params: { M: 16, efConstruction: 200 } },
        HNSW_SQ: { label: 'HNSW_SQ', group: 'memory', params: { M: 16, efConstruction: 200 } },
        HNSW_PQ: { label: 'HNSW_PQ', group: 'memory', params: { M: 16, efConstruction: 200, m: 0, nbits: 8 } },
        HNSW_PRQ: { label: 'HNSW_PRQ', group: 'memory', params: { M: 16, efConstruction: 200, m: 0, nbits: 8 } },
        SCANN: { label: 'SCANN', group: 'memory', params: { nlist: 1024 } },
        DISKANN: { label: 'DISKANN', group: 'disk', params: {} },
        AISAQ: { label: 'AISAQ', group: 'disk', params: {} },
        GPU_CAGRA: { label: 'GPU_CAGRA', group: 'gpu', params: {} },
        GPU_IVF_FLAT: { label: 'GPU_IVF_FLAT', group: 'gpu', params: { nlist: 1024 } },
        GPU_IVF_PQ: { label: 'GPU_IVF_PQ', group: 'gpu', params: { nlist: 1024, m: 0, nbits: 8 } },
    },
    // BinaryVector 索引
    binaryVector: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        BIN_FLAT: { label: 'BIN_FLAT', group: 'memory', params: {} },
        BIN_IVF_FLAT: { label: 'BIN_IVF_FLAT', group: 'memory', params: { nlist: 1024 } },
        IVF_RABITQ: { label: 'IVF_RABITQ', group: 'memory', params: { nlist: 1024 } },
    },
    // SparseFloatVector 索引
    sparseVector: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        SPARSE_INVERTED_INDEX: { label: 'SPARSE_INVERTED_INDEX', group: 'memory', params: { drop_ratio_build: 0.0 } },
    },
    // 标量索引
    scalarInverted: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        INVERTED: { label: 'INVERTED', group: 'scalar', params: {} },
    },
    scalarSorted: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        INVERTED: { label: 'INVERTED', group: 'scalar', params: {} },
        STL_SORT: { label: 'STL_SORT', group: 'scalar', params: {} },
    },
    scalarBitmap: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        BITMAP: { label: 'BITMAP', group: 'scalarRecommended', params: {} },
        INVERTED: { label: 'INVERTED', group: 'scalar', params: {} },
    },
    varcharScalar: {
        AUTOINDEX: { label: 'AUTOINDEX', group: 'auto', params: {} },
        INVERTED: { label: 'INVERTED', group: 'scalar', params: {} },
        NGRAM: { label: 'NGRAM', group: 'scalar', params: {} },
        BITMAP: { label: 'BITMAP', group: 'scalar', params: {} },
        Trie: { label: 'Trie', group: 'scalar', params: {} },
    },
} as const;

// 辅助函数：创建向量索引配置
const createVectorIndexConfig = (indexes: Record<string, IndexTemplateItem>, metrics: string[]): IndexConfig => ({
    category: 'vector',
    indexes,
    metrics,
});

// 辅助函数：创建标量索引配置
const createScalarIndexConfig = (indexes: Record<string, IndexTemplateItem>): IndexConfig => ({
    category: 'scalar',
    indexes,
    metrics: [],
});

// 索引类型配置 - 根据字段数据类型分类
export const IndexConfigByDataType = {
    // 浮点向量类型（共享相同索引配置）
    [DataTypeMap.FloatVector]: createVectorIndexConfig(IndexTemplates.vectorCommon, ['COSINE', 'L2', 'IP']),
    [DataTypeMap.Float16Vector]: createVectorIndexConfig(IndexTemplates.vectorCommon, ['COSINE', 'L2', 'IP']),
    [DataTypeMap.BFloat16Vector]: createVectorIndexConfig(IndexTemplates.vectorCommon, ['COSINE', 'L2', 'IP']),
    [DataTypeMap.Int8Vector]: createVectorIndexConfig(IndexTemplates.vectorCommon, ['COSINE', 'L2', 'IP']),
    // BinaryVector
    [DataTypeMap.BinaryVector]: createVectorIndexConfig(IndexTemplates.binaryVector, ['HAMMING', 'JACCARD', 'MHJACCARD', 'TANIMOTO']),
    // SparseFloatVector
    [DataTypeMap.SparseFloatVector]: createVectorIndexConfig(IndexTemplates.sparseVector, ['IP', 'BM25']),

    // 标量类型
    [DataTypeMap.Int8]: createScalarIndexConfig(IndexTemplates.scalarSorted),
    [DataTypeMap.Int16]: createScalarIndexConfig(IndexTemplates.scalarSorted),
    [DataTypeMap.Int32]: createScalarIndexConfig(IndexTemplates.scalarSorted),
    [DataTypeMap.Int64]: createScalarIndexConfig(IndexTemplates.scalarSorted),
    [DataTypeMap.Float]: createScalarIndexConfig(IndexTemplates.scalarInverted),
    [DataTypeMap.Double]: createScalarIndexConfig(IndexTemplates.scalarInverted),
    [DataTypeMap.Bool]: createScalarIndexConfig(IndexTemplates.scalarBitmap),
    [DataTypeMap.VarChar]: createScalarIndexConfig(IndexTemplates.varcharScalar),
    [DataTypeMap.JSON]: createScalarIndexConfig(IndexTemplates.scalarInverted),
    [DataTypeMap.Array]: createScalarIndexConfig(IndexTemplates.scalarBitmap),
    [DataTypeMap.Geometry]: createScalarIndexConfig(IndexTemplates.scalarInverted),
    [DataTypeMap.Timestamptz]: createScalarIndexConfig(IndexTemplates.scalarSorted),
} as const;

// 向量类型集合
export const VectorTypes = new Set<number>([
    DataTypeMap.BinaryVector,
    DataTypeMap.FloatVector,
    DataTypeMap.Float16Vector,
    DataTypeMap.BFloat16Vector,
    DataTypeMap.SparseFloatVector,
    DataTypeMap.Int8Vector,
]);
