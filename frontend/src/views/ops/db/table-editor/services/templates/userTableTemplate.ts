import type { TableTemplate } from '../../../types/schema';
import { auditColumns, primaryIdColumn } from './commonColumns';

/** 内置模板 `user_table`（可翻译字段均为 i18n key，展示前经 localizeTemplate 统一翻译） */
export const userTableTemplate: TableTemplate = {
    id: 'user_table',
    name: 'db.tplUserName',
    description: 'db.tplUserDesc',
    category: 'user',
    tags: ['db.tplTagUser', 'db.tplTagBasic', 'db.tplTagAuth'],
    usageCount: 0,
    createdAt: Date.now(),
    columns: [
        primaryIdColumn(),
        {
            name: 'username',
            type: 'varchar',
            length: '50',
            nullable: false,
            comment: 'db.tplColUsername',
        },
        {
            name: 'email',
            type: 'varchar',
            length: '100',
            nullable: true,
            comment: 'db.tplColEmail',
        },
        {
            name: 'phone',
            type: 'varchar',
            length: '20',
            nullable: true,
            comment: 'db.tplColPhone',
        },
        {
            name: 'password_hash',
            type: 'varchar',
            length: '255',
            nullable: false,
            comment: 'db.tplColPwdHash',
        },
        {
            name: 'avatar_url',
            type: 'varchar',
            length: '500',
            nullable: true,
            comment: 'db.tplColAvatar',
        },
        {
            name: 'status',
            type: 'tinyint',
            length: '1',
            nullable: false,
            defaultValue: '1',
            comment: 'db.tplColStatus',
        },
        {
            name: 'last_login_time',
            type: 'datetime',
            nullable: true,
            comment: 'db.tplColLastLogin',
        },
        ...auditColumns(),
        {
            name: 'is_deleted',
            type: 'tinyint',
            length: '1',
            nullable: false,
            defaultValue: '0',
            comment: 'db.tplColIsDeleted',
        },
    ],
    indexes: [
        {
            name: 'uk_username',
            columns: [{ name: 'username' }],
            unique: true,
            type: 'BTREE',
            comment: 'db.tplIdxUsernameUnique',
        },
        {
            name: 'idx_email',
            columns: [{ name: 'email' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxEmail',
        },
        {
            name: 'idx_phone',
            columns: [{ name: 'phone' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxPhone',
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
