import type { ColumnTemplate } from '../../../types/schema';

/**
 * 内置表模板的公共列：主键 ID、创建时间与审计六列。
 * 五个模板各自抄一份时字段类型/长度/默认值容易漂移，收拢到单点按需展开
 */

/** 自增主键列：所有内置模板的第一列 */
export function primaryIdColumn(): ColumnTemplate {
    return {
        name: 'id',
        type: 'bigint',
        length: '20',
        nullable: false,
        isPrimaryKey: true,
        autoIncrement: true,
        comment: 'db.tplColPriId',
    };
}

/** 创建时间列：日志/审计表只需创建时间 */
export function createTimeColumn(): ColumnTemplate {
    return {
        name: 'create_time',
        type: 'datetime',
        nullable: false,
        defaultValue: 'CURRENT_TIMESTAMP',
        comment: 'db.tplColCreateTime',
    };
}

/** 审计六列：创建人/创建时间/修改人/修改时间（配置/字典/用户表共用） */
export function auditColumns(): ColumnTemplate[] {
    return [
        {
            name: 'creator_id',
            type: 'bigint',
            length: '20',
            nullable: false,
            comment: 'db.tplColCreatorId',
        },
        {
            name: 'creator',
            type: 'varchar',
            length: '100',
            nullable: false,
            comment: 'db.tplColCreator',
        },
        createTimeColumn(),
        {
            name: 'updator_id',
            type: 'bigint',
            length: '20',
            nullable: false,
            comment: 'db.tplColUpdatorId',
        },
        {
            name: 'updator',
            type: 'varchar',
            length: '100',
            nullable: false,
            comment: 'db.tplColUpdator',
        },
        {
            name: 'update_time',
            type: 'datetime',
            nullable: false,
            defaultValue: 'CURRENT_TIMESTAMP',
            comment: 'db.tplColUpdateTime',
        },
    ];
}
