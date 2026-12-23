/**
 * Milvus Collection 表单的校验与提交请求体构建（纯函数）。
 * 抽离在 composable 之外，避免表单状态管理文件过大，也便于单测直接覆盖请求体转换。
 */
import { DataTypeMap, consistencyCodeOf } from './constants';
import type { CollectionField, DynamicFieldIndex } from './types';
import { isArrayType, isVarCharType, isVectorType, supportsIndex, toIndexParamStrings } from '../composables/collectionFieldMeta';

export interface FieldIssue {
    key: string;
    params?: Record<string, unknown>;
}

export interface CollectionBaseInfo {
    name: string;
    originalName?: string;
    description: string;
    shardsNum: number;
    consistencyLevel: string;
}

/** 去掉 undefined/null/空字符串的提交字段，保留 false/0/空数组等合法值 */
const omitEmpty = (data: Record<string, unknown>): Record<string, unknown> => {
    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(data)) {
        if (value !== undefined && value !== null && value !== '') {
            result[key] = value;
        }
    }
    return result;
};

/** 合并索引类型/度量类型与参数并转成后端 map[string]string（数字值必须转字符串，否则 JSON 绑定失败） */
const buildIndexParams = (field: CollectionField): Record<string, string> => {
    const rest = { ...(field.indexParams || {}) };
    delete rest.index_type;
    delete rest.indexType;
    delete rest.metric_type;
    delete rest.metricType;
    return toIndexParamStrings({
        ...rest,
        index_type: field.indexType,
        metric_type: field.metricType,
    });
};

/** 提交前字段级校验：空名/重名/向量维度/VarChar 长度/Array 配置/编辑模式新增字段 nullable/主键/向量索引/动态索引必填 */
export const validateFieldsForSubmit = (
    fields: CollectionField[],
    dynamicEnabled: boolean,
    dynamicIndexes: DynamicFieldIndex[],
    isAlter: boolean
): FieldIssue | null => {
    if (fields.length === 0) {
        return { key: 'milvus.addFieldRequired' };
    }
    const names = new Set<string>();
    for (const field of fields) {
        const name = (field.name || '').trim();
        if (!name) {
            return { key: 'milvus.fieldNameRequired' };
        }
        if (names.has(name)) {
            return { key: 'milvus.fieldNameDuplicate', params: { name } };
        }
        names.add(name);
        if (isVectorType(field.dataType) && (!field.dim || field.dim <= 0)) {
            return { key: 'milvus.dimRequired', params: { name } };
        }
        if (isVarCharType(field.dataType) && (!field.maxLength || field.maxLength <= 0)) {
            return { key: 'milvus.maxLengthRequired', params: { name } };
        }
        if (isArrayType(field.dataType) && (!field.elementType || !field.maxCapacity || field.maxCapacity <= 0)) {
            return { key: 'milvus.arrayConfigRequired', params: { name } };
        }
        if (isAlter && !field.readonly && !field.nullable) {
            // Milvus 限制：编辑集合时新增的字段必须为 nullable
            return { key: 'milvus.addFieldNullableRequired', params: { name } };
        }
    }
    if (!isAlter && !fields.some((field) => field.isPrimaryKey)) {
        return { key: 'milvus.primaryKeyRequired' };
    }
    const vectorFieldsWithoutIndex = fields.filter((field) => isVectorType(field.dataType) && !field.indexType);
    if (vectorFieldsWithoutIndex.length > 0) {
        return {
            key: 'milvus.vectorFieldIndexRequired',
            params: { fields: vectorFieldsWithoutIndex.map((field) => field.name).join(', ') },
        };
    }
    if (dynamicEnabled && dynamicIndexes.length > 0) {
        const invalid = dynamicIndexes.some(
            (idx) => !(idx.json_path || '').trim() || !(idx.json_cast_type || '').trim() || !(idx.field_name || '').trim()
        );
        if (invalid) {
            return { key: 'milvus.dynamicIndexRequired' };
        }
    }
    return null;
};

const buildCreateField = (field: CollectionField): Record<string, unknown> => {
    const data: Record<string, unknown> = {
        name: field.name.trim(),
        dataType: field.dataType,
        isPrimaryKey: field.isPrimaryKey,
        autoID: field.autoID,
        description: field.description,
        isDynamic: field.isDynamic,
        isPartitionKey: field.isPartitionKey,
        isClusteringKey: field.isClusteringKey,
        nullable: field.nullable,
        mmap: field.mmap,
    };
    if (isVectorType(field.dataType) && field.dim) {
        data.dim = field.dim;
    }
    if (isVarCharType(field.dataType) && field.maxLength) {
        data.maxLength = field.maxLength;
    }
    if (isArrayType(field.dataType)) {
        data.elementType = field.elementType;
        data.maxCapacity = field.maxCapacity;
    }
    if (field.defaultValue) {
        data.defaultValue = field.defaultValue;
    }
    if (field.indexType && supportsIndex(field.dataType)) {
        data.indexParams = buildIndexParams(field);
    }
    return omitEmpty(data);
};

const buildAlterField = (field: CollectionField): Record<string, unknown> =>
    omitEmpty({
        name: field.name.trim(),
        data_type: field.dataType,
        is_primary_key: field.isPrimaryKey || false,
        auto_id: field.autoID || false,
        description: field.description || '',
        dim: field.dim,
        nullable: field.nullable || false,
        element_type: field.elementType,
        is_dynamic: field.isDynamic || false,
        is_partition_key: field.isPartitionKey || false,
        is_clustering_key: field.isClusteringKey || false,
        max_length: field.maxLength,
        max_capacity: field.maxCapacity,
        type_params: {},
        index_params: field.indexType && supportsIndex(field.dataType) ? buildIndexParams(field) : {},
    });

/** 动态字段（$meta）及其索引信息 */
const buildDynamicField = (indexes: DynamicFieldIndex[]): Record<string, unknown> | null => {
    if (indexes.length === 0) return null;
    return {
        name: '$meta',
        dataType: DataTypeMap.JSON,
        isDynamic: true,
        indexes: indexes.map((idx) =>
            omitEmpty({
                index_name: idx.indexName || '',
                index_type: idx.indexType,
                json_path: idx.json_path,
                json_cast_type: idx.json_cast_type,
                json_cast_function: idx.json_cast_function,
                field_name: idx.field_name,
            })
        ),
    };
};

/** 构建创建/复制 Collection 的请求体 */
export const buildCreatePayload = (
    base: CollectionBaseInfo,
    fields: CollectionField[],
    dynamicEnabled: boolean,
    dynamicIndexes: DynamicFieldIndex[]
): Record<string, unknown> => {
    const fieldsData = fields.map(buildCreateField);
    if (dynamicEnabled) {
        const dynamicField = buildDynamicField(dynamicIndexes);
        if (dynamicField) {
            fieldsData.push(dynamicField);
        }
    }
    return {
        name: base.name.trim(),
        description: base.description,
        shardsNum: base.shardsNum,
        consistency_level: consistencyCodeOf(base.consistencyLevel),
        fields: fieldsData,
    };
};

/** 构建编辑 Collection 的请求体（仅提交可修改的描述/重命名/一致性级别与新增字段） */
export const buildAlterPayload = (
    base: CollectionBaseInfo,
    fields: CollectionField[]
): Record<string, unknown> => {
    const alterData: Record<string, unknown> = {
        description: base.description,
        consistency_level: consistencyCodeOf(base.consistencyLevel),
    };
    if (base.name.trim() !== (base.originalName || '').trim()) {
        alterData.newName = base.name.trim();
    }
    const newFields = fields.filter((field) => !field.readonly);
    if (newFields.length > 0) {
        alterData.fields = newFields.map(buildAlterField);
    }
    return alterData;
};
