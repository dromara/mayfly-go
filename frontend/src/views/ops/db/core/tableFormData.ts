/**
 * 表编辑表单数据构建（单一真源）。
 *
 * 编辑表的预处理（onEditTable，抽屉打开前构建）与抽屉内回退路径（DbTableOp）共用本函数，
 * 两边不再各写一份列/索引转换。
 */
import { buildColumnDefinitions } from './columnDefinition';
import type { ColumnDefinition, IndexDefinition } from '../dialect/types';
import type { ColumnMetadata, DbTableIndex, TableFormData } from '../types';

export interface BuildTableFormDataInput {
    tableName: string;
    tableComment?: string;
    columns?: ColumnMetadata[] | null;
    indexes?: Record<string, unknown>[] | null;
    db?: string;
    primaryKeyName?: string;
}

/** 列元数据/索引元数据 → 表编辑表单数据（old* 为当前库现状的深拷贝，供变更比对） */
export function buildTableFormData(input: BuildTableFormDataInput): TableFormData {
    const { tableName, tableComment, columns, indexes, db, primaryKeyName } = input;
    const comment = tableComment ?? '';

    const fieldsRes: ColumnDefinition[] = buildColumnDefinitions(columns && Array.isArray(columns) ? columns : []);
    const fieldsOld: ColumnDefinition[] = fieldsRes.map((field) => structuredClone(field));
    const indexColumns: { name: string; comment: string }[] = fieldsRes.map((field) => ({ name: field.name, comment: field.comment }));
    const indexesRes: IndexDefinition[] = [];
    const indexesOld: IndexDefinition[] = [];

    if (indexes && Array.isArray(indexes) && indexes.length > 0) {
        // t-index 返回扁平结构，接口按动态字段声明；在单点按 DbTableIndex 契约收窄后构造索引定义
        (indexes as DbTableIndex[])
            .filter((a) => a.indexName !== 'PRIMARY')
            .forEach((idx) => {
                const index: IndexDefinition = {
                    indexName: idx.indexName,
                    columnNames: idx.columnName?.split(',') ?? [],
                    unique: idx.isUnique || false,
                    indexType: idx.indexType,
                    indexComment: idx.indexComment,
                };
                indexesRes.push(index);
                indexesOld.push(structuredClone(index));
            });
    }

    return {
        tableName,
        tableComment: comment,
        oldTableName: tableName,
        oldTableComment: comment,
        db,
        primaryKeyName,
        fields: { res: fieldsRes, oldFields: fieldsOld },
        indexes: { res: indexesRes, oldIndexes: indexesOld, columns: indexColumns },
    };
}
