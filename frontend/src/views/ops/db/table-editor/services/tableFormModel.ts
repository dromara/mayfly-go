import type { ColumnDefinition, IndexDefinition } from '../../dialect';
import type { TableColumnDefinition, TableDefinition, TableIndexDefinition } from '../../types/schema';
import { validationService } from './validationService';
import { schemaDiffService } from './schemaDiffService';

/**
 * 表编辑表单模型转换（方言层 ⇄ 表编辑子系统领域模型）。
 *
 * 列/索引映射、模板回填、校验与结构对比都是纯模型转换，与组件状态无关；
 * 组件只保留表单编排与提交。
 */

/** 方言层列定义 → 领域模型列定义（验证、DDL 预览与结构对比共用同一映射口径） */
export function toTableColumns(fields: ColumnDefinition[]): TableColumnDefinition[] {
    return fields.map((r) => ({
        name: r.name,
        type: r.type || 'varchar',
        length: String(r.length ?? ''),
        numScale: String(r.numScale ?? ''),
        nullable: !!r.nullable,
        isPrimaryKey: !!r.isPrimaryKey,
        autoIncrement: !!r.autoIncrement,
        value: r.value || '',
        comment: r.comment || '',
    }));
}

/**
 * 方言层索引定义 → 领域模型索引定义。
 * 注释统一取空串而非 undefined：before/after 两侧都经本函数构造，取值口径一致才不会误报变更。
 */
export function toTableIndexes(indexes: IndexDefinition[]): TableIndexDefinition[] {
    return indexes.map((idx) => ({
        name: idx.indexName,
        columns: (Array.isArray(idx.columnNames) ? idx.columnNames : []).map((name) => ({ name })),
        unique: !!idx.unique,
        type: (idx.indexType || 'BTREE') as TableIndexDefinition['type'],
        comment: idx.indexComment || '',
    }));
}

/** 表单值 → 表定义领域模型（SchemaDiffView 与 validationService 消费） */
export function buildTableDefinition(fields: ColumnDefinition[], dialectIndexes: IndexDefinition[], tableName: string): TableDefinition {
    return {
        name: tableName,
        columns: toTableColumns(fields),
        indexes: toTableIndexes(dialectIndexes),
        constraints: [],
    };
}

/** 表单当前内容校验（一次校验同时给出错误与告警，避免组件对同一表算两遍） */
export function validateDraftTable(tableName: string, columns: TableColumnDefinition[], indexes: TableIndexDefinition[]) {
    return validationService.validateTable({ name: tableName, columns, indexes, constraints: [] });
}

/** 表单 before/after 表定义 → 结构对比结果 */
export function buildDraftSchemaDiff(db: string, beforeTable: TableDefinition, afterTable: TableDefinition) {
    const before = { database: db, tables: [beforeTable], timestamp: 0 };
    const after = { database: db, tables: [afterTable], timestamp: Date.now() };
    return schemaDiffService.diff(before, after);
}

/** 模板（领域模型）→ 方言层表单值（与 buildTableDefinition 方向相反） */
export function applyTemplateToForm(
    table: TableDefinition,
    defaultIndexType: string
): { fields: ColumnDefinition[]; indexes: IndexDefinition[] } {
    const fields: ColumnDefinition[] = table.columns.map((col) => ({
        name: col.name,
        oldName: col.name,
        type: col.type,
        value: col.value || '',
        length: col.length ?? '',
        numScale: col.numScale ?? '',
        nullable: !!col.nullable,
        isPrimaryKey: !!col.isPrimaryKey,
        autoIncrement: !!col.autoIncrement,
        comment: col.comment || '',
    }));

    const indexes: IndexDefinition[] = (table.indexes || []).map((idx) => ({
        indexName: idx.name,
        columnNames: (idx.columns || []).map((c) => c.name),
        unique: !!idx.unique,
        // 模板未指定索引类型时取本方言缺省值（mssql 为 NONCLUSTERED、oracle/dm 为 NORMAL）
        indexType: idx.type || defaultIndexType,
        indexComment: '',
    }));

    return { fields, indexes };
}
