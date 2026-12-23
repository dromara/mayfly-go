import { describe, expect, it } from 'vitest';
import { consistencyCodeOf, consistencyNameOf } from '../components/collection/constants';
import { buildAlterPayload, buildCreatePayload, validateFieldsForSubmit } from '../components/collection/collectionPayload';
import { cloneCollectionField, transformApiFieldToForm, uniqueFieldName } from '../components/composables/collectionFieldMeta';
import type { CollectionField } from '../components/collection/types';

const baseField = (overrides: Partial<CollectionField> = {}): CollectionField => ({
    name: 'vec',
    dataType: 101,
    dim: 768,
    indexType: 'AUTOINDEX',
    metricType: 'COSINE',
    indexParams: {},
    ...overrides,
});

describe('milvus collection 表单契约', () => {
    it('一致性级别枚举与 Milvus commonpb 一致', () => {
        expect(consistencyCodeOf('Strong')).toBe(0);
        expect(consistencyCodeOf('Session')).toBe(1);
        expect(consistencyCodeOf('Bounded')).toBe(2);
        expect(consistencyCodeOf('Eventually')).toBe(3);
        expect(consistencyNameOf(0)).toBe('Strong');
        expect(consistencyNameOf(2)).toBe('Bounded');
        expect(consistencyNameOf(undefined)).toBe('Bounded');
        expect(consistencyCodeOf('unknown')).toBe(2);
    });

    it('创建请求把索引参数数值转成字符串并合并 index_type/metric_type', () => {
        const payload = buildCreatePayload(
            { name: ' coll ', description: '', shardsNum: 1, consistencyLevel: 'Bounded' },
            [baseField({ indexType: 'HNSW', metricType: 'L2', indexParams: { M: 16, efConstruction: 200, stale: '' } })],
            false,
            []
        );
        expect(payload.name).toBe('coll');
        expect(payload.consistency_level).toBe(2);
        const fields = payload.fields as Record<string, unknown>[];
        expect(fields[0].indexParams).toEqual({ M: '16', efConstruction: '200', index_type: 'HNSW', metric_type: 'L2' });
    });

    it('编辑请求仅提交新增字段并转 snake_case、index_params 字符串化', () => {
        const fields = [
            baseField({ name: 'id', dataType: 5, dim: undefined, readonly: true, isPrimaryKey: true }),
            baseField({ name: 'vec2', nullable: true, indexType: 'HNSW', indexParams: { M: 32 } }),
        ];
        const alter = buildAlterPayload(
            { name: 'newName', originalName: 'oldName', description: 'd', shardsNum: 1, consistencyLevel: 'Strong' },
            fields
        );
        expect(alter.newName).toBe('newName');
        expect(alter.consistency_level).toBe(0);
        const added = alter.fields as Record<string, unknown>[];
        expect(added).toHaveLength(1);
        expect(added[0]).toMatchObject({
            name: 'vec2',
            data_type: 101,
            nullable: true,
            index_params: { M: '32', index_type: 'HNSW' },
        });
    });

    it('名称冲突生成递增唯一名，复制字段保留配置并清理唯一约束', () => {
        const existing = [{ name: 'vec' }, { name: 'vec_1' }];
        expect(uniqueFieldName(existing, 'vec')).toBe('vec_2');
        const copy = cloneCollectionField(
            baseField({ isPrimaryKey: true, autoID: true, isPartitionKey: true, readonly: true, maxLength: 12 }),
            [{ name: 'vec' }]
        );
        expect(copy.name).toBe('vec_1');
        expect(copy.dim).toBe(768);
        expect(copy.indexType).toBe('AUTOINDEX');
        expect(copy.maxLength).toBe(12);
        expect(copy.isPrimaryKey).toBe(false);
        expect(copy.autoID).toBe(false);
        expect(copy.isPartitionKey).toBe(false);
        expect(copy.readonly).toBe(false);
    });

    it('API 字段转表单：非法 JSON 索引参数忽略、空串/布尔不误转数字、解析 max_capacity', () => {
        const field = transformApiFieldToForm({
            Name: 'arr',
            DataType: 22,
            ElementType: 5,
            TypeParams: { max_capacity: '1024', 'mmap.enabled': 'true' },
            IndexParams: { index_type: 'INVERTED', params: '{bad json' },
        });
        expect(field.maxCapacity).toBe(1024);
        expect(field.mmap).toBe(true);
        expect(field.indexParams).toEqual({});
        const field2 = transformApiFieldToForm({
            Name: 'x',
            DataType: 2,
            IndexParams: { index_type: 'INVERTED', empty: '', flag: true },
        });
        expect(field2.indexParams.empty).toBe('');
        expect(field2.indexParams.flag).toBe(true);
    });

    it('提交校验拦截重名/维度缺失/编辑新增字段非 nullable/动态索引必填', () => {
        expect(validateFieldsForSubmit([], false, [], false)?.key).toBe('milvus.addFieldRequired');
        expect(validateFieldsForSubmit([baseField(), baseField({ name: 'vec' })], false, [], false)?.key).toBe('milvus.fieldNameDuplicate');
        expect(validateFieldsForSubmit([baseField({ dim: undefined })], false, [], false)?.key).toBe('milvus.dimRequired');
        const idField = baseField({ name: 'id', dataType: 5, dim: undefined, isPrimaryKey: true, readonly: true });
        const newVec = baseField({ name: 'vec2', nullable: false });
        expect(validateFieldsForSubmit([idField, newVec], false, [], true)?.key).toBe('milvus.addFieldNullableRequired');
        expect(
            validateFieldsForSubmit(
                [idField, baseField({ name: 'vec2', nullable: true })],
                true,
                [{ indexName: '', indexType: 'AUTOINDEX', json_path: '', json_cast_type: 'varchar', field_name: 'f' }],
                false
            )?.key
        ).toBe('milvus.dynamicIndexRequired');
        expect(
            validateFieldsForSubmit(
                [baseField({ isPrimaryKey: false }), baseField({ name: 'id', dataType: 5, dim: undefined, isPrimaryKey: true })],
                false,
                [],
                false
            )
        ).toBeNull();
    });

    it('动态字段索引随创建请求提交', () => {
        const payload = buildCreatePayload(
            { name: 'c', description: '', shardsNum: 1, consistencyLevel: 'Bounded' },
            [baseField()],
            true,
            [{ indexName: 'idx', indexType: 'AUTOINDEX', json_path: '$meta["k"]', json_cast_type: 'varchar', field_name: 'k' }]
        );
        const fields = payload.fields as Record<string, unknown>[];
        expect(fields[1]).toMatchObject({ name: '$meta', dataType: 23, isDynamic: true });
        expect((fields[1].indexes as Record<string, unknown>[])[0]).toMatchObject({
            index_name: 'idx',
            json_path: '$meta["k"]',
            field_name: 'k',
        });
    });
});
