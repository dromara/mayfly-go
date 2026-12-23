/**
 * Milvus Collection 创建/编辑相关类型定义
 *
 * API 返回的字段/集合结构与主类型文件中的 IMilvusField / IMilvusCollectionDetail 同源，
 * 这里只做别名导出，避免同一份后端契约在编辑态与详情态各抄一遍后漂移。
 */
import type { IMilvusCollectionDetail, IMilvusField } from '../../types';

/** 索引参数 (各索引类型动态参数，已知字段 + 索引签名) */
export interface FieldIndexParams {
    M?: number;
    efConstruction?: number;
    m?: number;
    nbits?: number;
    nlist?: number;
    drop_ratio_build?: number;
    [key: string]: unknown;
}

/** Collection 字段表单结构 (已知字段 + 索引签名容纳动态字段) */
export interface CollectionField {
    name: string;
    dataType: number;
    isPrimaryKey?: boolean;
    autoID?: boolean;
    description?: string;
    isDynamic?: boolean;
    isPartitionKey?: boolean;
    isClusteringKey?: boolean;
    nullable?: boolean;
    mmap?: boolean;
    defaultValue?: string;
    dim?: number;
    maxLength?: number;
    elementType?: number;
    maxCapacity?: number;
    readonly?: boolean;
    indexType?: string;
    metricType?: string;
    indexParams: FieldIndexParams;
    [key: string]: unknown;
}

/** 索引模板项 */
export interface IndexTemplateItem {
    label: string;
    group: string;
    params: FieldIndexParams;
}

/** 字段类型索引配置 */
export interface IndexConfig {
    category: string;
    indexes: Record<string, IndexTemplateItem>;
    metrics: string[];
}

/** API 返回的字段结构（与详情接口的 IMilvusField 同形，单测/编辑表单沿用旧名） */
export type ApiField = IMilvusField;

/** API 返回的 Collection 结构（编辑/复制时的 editData） */
export type ApiCollection = IMilvusCollectionDetail;

/** 动态字段索引项 */
export interface DynamicFieldIndex {
    indexName: string;
    indexType: string;
    json_path?: string;
    json_cast_type?: string;
    json_cast_function?: string;
    field_name?: string;
}
