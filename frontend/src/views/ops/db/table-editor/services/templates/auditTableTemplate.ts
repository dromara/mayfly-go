import type { TableTemplate } from '../../../types/schema';
import { createTimeColumn, primaryIdColumn } from './commonColumns';

/** 内置模板 `audit_table`（可翻译字段均为 i18n key，展示前经 localizeTemplate 统一翻译） */
export const auditTableTemplate: TableTemplate = {
    id: 'audit_table',
    name: 'db.tplAuditName',
    description: 'db.tplAuditDesc',
    category: 'log',
    tags: ['db.tplTagAudit', 'db.tplTagMonitor', 'db.tplTagSystem'],
    usageCount: 0,
    createdAt: Date.now(),
    columns: [
        primaryIdColumn(),
        {
            name: 'table_name',
            type: 'varchar',
            length: '100',
            nullable: false,
            comment: 'db.tplColTableName',
        },
        {
            name: 'record_id',
            type: 'bigint',
            length: '20',
            nullable: false,
            comment: 'db.tplColRecordId',
        },
        {
            name: 'action',
            type: 'varchar',
            length: '20',
            nullable: false,
            comment: 'db.tplColAction',
        },
        {
            name: 'old_values',
            type: 'json',
            nullable: true,
            comment: 'db.tplColOldValues',
        },
        {
            name: 'new_values',
            type: 'json',
            nullable: true,
            comment: 'db.tplColNewValues',
        },
        {
            name: 'changed_fields',
            type: 'varchar',
            length: '500',
            nullable: true,
            comment: 'db.tplColChangedFields',
        },
        {
            name: 'user_id',
            type: 'bigint',
            length: '20',
            nullable: true,
            comment: 'db.tplColUserId',
        },
        {
            name: 'user_name',
            type: 'varchar',
            length: '100',
            nullable: true,
            comment: 'db.tplColUsername',
        },
        {
            name: 'ip_address',
            type: 'varchar',
            length: '50',
            nullable: true,
            comment: 'db.tplColIp',
        },
        createTimeColumn(),
    ],
    indexes: [
        {
            name: 'idx_table_record',
            columns: [{ name: 'table_name' }, { name: 'record_id' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxTableRecord',
        },
        {
            name: 'idx_action',
            columns: [{ name: 'action' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxAction',
        },
        {
            name: 'idx_user_id',
            columns: [{ name: 'user_id' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxUserId',
        },
        {
            name: 'idx_create_time',
            columns: [{ name: 'create_time' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxCreateTime',
        },
    ],
};
