import type { TableTemplate } from '../../../types/schema';
import { auditColumns, primaryIdColumn } from './commonColumns';

/** 内置模板 `config_table`（可翻译字段均为 i18n key，展示前经 localizeTemplate 统一翻译） */
export const configTableTemplate: TableTemplate = {
    id: 'config_table',
    name: 'db.tplConfigName',
    description: 'db.tplConfigDesc',
    category: 'config',
    tags: ['db.tplTagConfig', 'db.tplTagSystem', 'db.tplTagSetting'],
    usageCount: 0,
    createdAt: Date.now(),
    columns: [
        primaryIdColumn(),
        {
            name: 'config_key',
            type: 'varchar',
            length: '100',
            nullable: false,
            comment: 'db.tplColConfigKey',
        },
        {
            name: 'config_value',
            type: 'text',
            nullable: true,
            comment: 'db.tplColConfigValue',
        },
        {
            name: 'config_type',
            type: 'varchar',
            length: '20',
            nullable: false,
            defaultValue: 'string',
            comment: 'db.tplColValueType',
        },
        {
            name: 'config_group',
            type: 'varchar',
            length: '50',
            nullable: true,
            comment: 'db.tplColConfigGroup',
        },
        {
            name: 'description',
            type: 'varchar',
            length: '500',
            nullable: true,
            comment: 'db.tplColConfigDesc',
        },
        {
            name: 'is_system',
            type: 'tinyint',
            length: '1',
            nullable: false,
            defaultValue: '0',
            comment: 'db.tplColIsSystem',
        },
        {
            name: 'is_editable',
            type: 'tinyint',
            length: '1',
            nullable: false,
            defaultValue: '1',
            comment: 'db.tplColIsEditable',
        },
        {
            name: 'sort_order',
            type: 'int',
            length: '11',
            nullable: false,
            defaultValue: '0',
            comment: 'db.tplColSort',
        },
        ...auditColumns(),
    ],
    indexes: [
        {
            name: 'uk_config_key',
            columns: [{ name: 'config_key' }],
            unique: true,
            type: 'BTREE',
            comment: 'db.tplIdxConfigKeyUnique',
        },
        {
            name: 'idx_config_group',
            columns: [{ name: 'config_group' }],
            unique: false,
            type: 'BTREE',
            comment: 'db.tplIdxConfigGroup',
        },
    ],
};
