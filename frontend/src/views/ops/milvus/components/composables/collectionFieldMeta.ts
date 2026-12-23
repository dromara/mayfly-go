import { DataTypeMap, fieldTypeGroups, IndexConfigByDataType, VectorTypes } from '../collection/constants';
import type { ApiField, CollectionField, FieldIndexParams, IndexConfig } from '../collection/types';

/**
 * Milvus Collection 字段的类型判断、展示名、索引配置查询与 API→表单转换。
 * 只依赖常量与类型，供 useCollectionForm 及其子组件共用。
 */

// ---- 类型判断辅助函数 ----

export const isVectorType = (type: number) => VectorTypes.has(type);
export const isGeometryType = (type: number) => type === DataTypeMap.Geometry;
export const isClockType = (type: number) => type === DataTypeMap.Timestamptz;
export const isArrayType = (type: number) => type === DataTypeMap.Array;
export const isVarCharType = (type: number) => type === DataTypeMap.VarChar;
export const isInt64Type = (type: number) => type === DataTypeMap.Int64;
export const canBePrimaryKey = (type: number) => type === DataTypeMap.Int64 || type === DataTypeMap.VarChar;

// 获取类型名称
export const getTypeName = (type: number): string => {
    const entry = Object.values(fieldTypeGroups)
        .flat()
        .find((t) => t.value === type);
    return entry?.label || String(type);
};

// 格式化字段类型显示
export const formatFieldType = (field: CollectionField) => {
    const typeName = getTypeName(field.dataType);
    if (isVectorType(field.dataType) && field.dim) {
        return `${typeName}(${field.dim})`;
    }
    if (isArrayType(field.dataType) && field.elementType) {
        return `Array<${getTypeName(field.elementType)}>`;
    }
    return typeName;
};

// 获取字段类型支持的索引配置
export const getFieldIndexConfig = (dataType: number): IndexConfig | null => {
    return (IndexConfigByDataType as Record<number, IndexConfig>)[dataType] || null;
};

// 判断字段是否支持索引
export const supportsIndex = (dataType: number) => {
    return !!getFieldIndexConfig(dataType);
};

// 按组组织索引类型
export const getIndexesByGroup = (dataType: number) => {
    const config = getFieldIndexConfig(dataType);
    if (!config) return {};

    const groups: Record<string, { value: string; label: string }[]> = {};
    for (const [key, index] of Object.entries(config.indexes)) {
        const group = index.group;
        if (!groups[group]) {
            groups[group] = [];
        }
        groups[group].push({ value: key, label: index.label });
    }
    return groups;
};

// 获取度量类型选项
export const getMetricOptions = (dataType: number) => {
    const config = getFieldIndexConfig(dataType);
    if (!config) return [];
    return config.metrics || [];
};

/** 查找某类型下指定索引类型的模板（用于校验索引类型与当前字段类型是否匹配） */
export const findIndexTemplate = (dataType: number, indexType?: string) => {
    if (!indexType) return undefined;
    return getFieldIndexConfig(dataType)?.indexes[indexType];
};

/** 生成字段列表内不冲突的字段名：base 未被占用直接使用，否则依次尝试 base_1、base_2…… */
export const uniqueFieldName = (existing: { name: string }[], base: string): string => {
    const names = new Set(existing.map((field) => field.name));
    if (!names.has(base)) return base;
    let index = 1;
    while (names.has(`${base}_${index}`)) {
        index += 1;
    }
    return `${base}_${index}`;
};

/** 复制字段：保留类型/维度/长度/索引等配置，清掉主键/自增/分区键/只读等唯一性或状态字段并生成唯一名 */
export const cloneCollectionField = (field: CollectionField, existing: { name: string }[]): CollectionField => ({
    ...field,
    name: uniqueFieldName(existing, field.name),
    isPrimaryKey: false,
    autoID: false,
    isPartitionKey: false,
    isClusteringKey: false,
    isDynamic: false,
    readonly: false,
    indexParams: { ...(field.indexParams || {}) },
});

/** 索引参数值转为后端要求的 map[string]string（跳过空值与对象/数组等非标量值） */
export const toIndexParamStrings = (params: Record<string, unknown>): Record<string, string> => {
    const result: Record<string, string> = {};
    for (const [key, value] of Object.entries(params)) {
        if (value === undefined || value === null || value === '') continue;
        if (typeof value === 'object') continue;
        result[key] = String(value);
    }
    return result;
};

const isPlainObject = (value: unknown): value is Record<string, unknown> => {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
};

/** 只把真正的数值或数字字符串转为数字；boolean/空串/非数字保持原样，避免 Number('')=0、Number(true)=1 的误转 */
const toFiniteNumber = (value: unknown): number | undefined => {
    if (typeof value === 'number') {
        return Number.isFinite(value) ? value : undefined;
    }
    if (typeof value === 'string' && value.trim() !== '') {
        const num = Number(value);
        return Number.isFinite(num) ? num : undefined;
    }
    return undefined;
};

const toFiniteInt = (value: unknown): number | undefined => {
    const num = toFiniteNumber(value);
    return num === undefined ? undefined : Math.trunc(num);
};

const parseIndexParams = (raw: unknown): Record<string, unknown> => {
    let source: unknown = raw;
    if (typeof raw === 'string') {
        try {
            source = JSON.parse(raw);
        } catch {
            return {};
        }
    }
    if (!isPlainObject(source)) return {};
    const result: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(source)) {
        const num = typeof value === 'boolean' ? undefined : toFiniteNumber(value);
        result[key] = num !== undefined ? num : value;
    }
    return result;
};

export const transformApiFieldToForm = (f: ApiField): CollectionField => {
    const dim = toFiniteInt(f.TypeParams?.dim);
    const maxLength = toFiniteInt(f.TypeParams?.max_length);
    const maxCapacity = toFiniteInt(f.TypeParams?.max_capacity);

    // 解析索引信息
    let indexType: string | undefined = undefined;
    let metricType: string | undefined = undefined;
    let indexParams: FieldIndexParams = {};

    // 优先从 IndexParams 中解析（后端 DescribeCollection 返回的结构）
    if (f.IndexParams && Object.keys(f.IndexParams).length > 0) {
        const ip = f.IndexParams;
        indexType = ip.index_type || ip.indexType;
        metricType = ip.metric_type || ip.metricType;

        // 解析 params 字段（可能是 JSON 字符串）
        const paramsObj: Record<string, unknown> = { ...parseIndexParams(ip.params) };
        // 提取其他参数（如 mmap.enabled, nlist 等）
        for (const key in ip) {
            if (['index_type', 'indexType', 'metric_type', 'metricType', 'params'].includes(key)) continue;
            const value = ip[key];
            const num = typeof value === 'boolean' ? undefined : toFiniteNumber(value);
            paramsObj[key] = num !== undefined ? num : value;
        }
        indexParams = paramsObj;
    } else if (f.Indexes && f.Indexes.length > 0) {
        // 兼容旧格式：从 Indexes 数组中获取
        const index = f.Indexes[0];
        indexType = index.IndexType || index.index_type;
        metricType = index.MetricType || index.metric_type;
        indexParams = parseIndexParams(index.Params || index.indexParams);
    }

    const mmapFlag = f.TypeParams?.['mmap.enabled'] ?? f.IndexParams?.['mmap.enabled'];
    return {
        name: f.Name || '',
        dataType: f.DataType ?? 0,
        isPrimaryKey: f.PrimaryKey || false,
        autoID: f.AutoID || false,
        description: f.Description || '',
        isDynamic: f.IsDynamic || false,
        isPartitionKey: f.IsPartitionKey || false,
        isClusteringKey: f.IsClusteringKey || false,
        nullable: f.Nullable || false,
        mmap: mmapFlag === true || mmapFlag === 'true',
        defaultValue: f.DefaultValue || '',
        dim,
        maxLength,
        elementType: f.ElementType,
        maxCapacity,
        readonly: false,
        // 索引信息
        indexType,
        metricType,
        indexParams,
    };
};
