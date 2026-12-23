import type { AutoFormTab } from '@/components/auto-form';
import { Rules } from '@/common/rule';
import type { ComputedRef } from 'vue';
import {
    DbDataSyncDuplicateStrategyEnum,
    DbDataSyncModeEnum,
    DbNullStrategyEnum,
    DbSchemaEvolveModeEnum,
    DbConflictStrategyEnum,
    DbCursorInclusivityEnum,
} from './enums';
import { getDbDialect, getDialectCapabilities } from '@/views/ops/db/dialect';

/** 同步任务编辑抽屉的表单页签编号（模板中的上一页/下一页按这些常量跳转） */
export const basicTab = 'basic';
export const fieldTab = 'field';
export const advancedTab = 'advanced';
export const sqlPreviewTab = 'sqlPreview';

export interface SyncTaskTabsDeps {
    t: (key: string) => string;
    targetTableOptions: () => Promise<{ value: string; label: string }[]>;
    /** 基础页字段是否已满足进入高级/预览页的条件 */
    baseFieldCompleted: ComputedRef<boolean>;
    onDuplicateStrategyChange: () => void;
}

/**
 * 同步任务编辑抽屉的页签与字段声明：纯表单 schema 声明，依赖以 deps 注入；
 * 模板只消费返回值，组件脚本专注数据加载与提交。
 */
export function buildSyncTaskTabs(deps: SyncTaskTabsDeps): AutoFormTab[] {
    const { t, targetTableOptions, baseFieldCompleted, onDuplicateStrategyChange } = deps;

return [
    {
        name: basicTab,
        label: 'common.basic',
        items: [
            { prop: 'taskName', label: 'db.taskName', required: true, span: 12 },
            { prop: 'taskCron', label: 'cron', type: 'custom', required: true, span: 8 },
            {
                prop: 'status',
                label: 'common.status',
                type: 'switch',
                required: true,
                span: 4,
                props: { inlinePrompt: true, activeText: t('common.enable'), inactiveText: t('common.disable'), activeValue: 1, inactiveValue: -1 },
            },
            {
                prop: 'syncMode',
                label: 'db.syncMode',
                type: 'enum',
                enums: DbDataSyncModeEnum,
                required: true,
                span: 8,
                tooltip: 'db.syncModeTips',
            },
            { prop: 'srcDbCode', label: 'db.srcDb', type: 'custom', rules: [Rules.requiredSelect('db.srcDb')] },
            { prop: 'targetDbCode', label: 'db.targetDb', type: 'custom', rules: [Rules.requiredSelect('db.targetDb')] },
            { prop: 'dataSql', label: 'db.srcDataSql', type: 'monaco', required: true, props: { language: 'sql', height: '200px' } },
            { prop: 'targetTableName', label: 'db.targetDbTable', type: 'select', required: true, span: 12, options: targetTableOptions },
            { prop: 'pageSize', label: 'db.pageSize', type: 'number', required: true, span: 12, placeholder: 'db.pageSizePlaceholder' },
            { prop: 'updField', label: 'db.updateField', tooltip: 'db.updateFieldTips', placeholder: 'db.updateFiledPlaceholder', span: 12 },
            { prop: 'updFieldVal', label: 'db.updateFieldValue', tooltip: 'db.updateFieldValueTips', placeholder: 'db.updateFieldValuePlaceholder', span: 12 },
            { prop: 'updFieldSrc', label: 'db.fieldValueSrc', tooltip: 'db.fieldValueSrcTips', placeholder: 'db.fieldValueSrcPlaceholder', span: 12 },
            // 辅助增量字段
            {
                prop: 'updFieldSecondary',
                label: 'db.updFieldSecondary',
                tooltip: 'db.updFieldSecondaryTips',
                placeholder: 'db.updFieldSecondaryPlaceholder',
                span: 12,
            },
        ],
    },
    {
        name: fieldTab,
        label: 'db.fieldMap',
        disabled: () => !baseFieldCompleted.value,
        items: [{ prop: 'fieldMap', label: 'db.fieldMap', type: 'custom', required: true }],
    },
    // 高级配置 tab
    {
        name: advancedTab,
        label: 'db.advancedSettings',
        disabled: () => !baseFieldCompleted.value,
        items: [
            // 数据转换与过滤
            { prop: 'filterCondition', label: 'db.filterCondition', tooltip: 'db.filterConditionTips', placeholder: 'db.filterConditionPlaceholder', span: 12 },
            {
                prop: 'nullStrategy',
                label: 'db.nullStrategy',
                type: 'enum',
                enums: DbNullStrategyEnum,
                tooltip: 'db.nullStrategyTips',
                span: 8,
            },
            { prop: 'nullDefault', label: 'db.nullDefault', placeholder: 'db.nullDefaultPlaceholder', span: 8 },
            // Schema 演化
            {
                prop: 'schemaEvolveMode',
                label: 'db.schemaEvolveMode',
                type: 'enum',
                enums: DbSchemaEvolveModeEnum,
                tooltip: 'db.schemaEvolveTips',
                span: 8,
            },
            // 双向同步
            {
                prop: 'biDirEnabled',
                label: 'db.biDirEnabled',
                type: 'switch',
                tooltip: 'db.biDirEnabledTips',
                span: 6,
                props: { inlinePrompt: true, activeText: t('common.enable'), inactiveText: t('common.disable') },
            },
            {
                prop: 'conflictStrategy',
                label: 'db.conflictStrategy',
                type: 'enum',
                enums: DbConflictStrategyEnum,
                tooltip: 'db.conflictStrategyTips',
                span: 8,
                when: (f) => !!f.biDirEnabled,
            },
            {
                prop: 'biDirTimestampField',
                label: 'db.biDirTimestampField',
                placeholder: 'db.biDirTimestampFieldPlaceholder',
                span: 10,
                when: (f) => !!f.biDirEnabled,
            },
            // 交付语义与节流（P0）：存于后端 Extra，非查询维度不占列
            {
                prop: 'cursorInclusivity',
                label: 'db.cursorInclusivity',
                type: 'enum',
                enums: DbCursorInclusivityEnum,
                tooltip: 'db.cursorInclusivityTips',
                span: 8,
            },
            {
                prop: 'sleepBetweenBatchesMs',
                label: 'db.sleepBetweenBatchesMs',
                type: 'number',
                tooltip: 'db.sleepBetweenBatchesTips',
                props: { min: 0, max: 60000, step: 100 },
                span: 8,
            },
            // P1：跳过增量字段索引校验（视图/函数索引/无法定位单表时的逃生阀）
            {
                prop: 'skipIndexValidation',
                label: 'db.skipIndexValidation',
                type: 'switch',
                tooltip: 'db.skipIndexValidationTips',
                span: 8,
                props: { inlinePrompt: true },
            },
            // 源侧主键分片扫描的单片行数（0=自动）；上限与语义真源在服务端 application/shard
            {
                prop: 'shardTargetRows',
                label: 'db.shardTargetRows',
                type: 'number',
                tooltip: 'db.shardTargetRowsTips',
                props: { min: 0, max: 5000000, step: 1000 },
                span: 8,
            },
            // 写入前冲突键探测开关：纯观测口径，关掉可省每批 PageSize/100 条 COUNT 探测
            {
                prop: 'countWriteSplit',
                label: 'db.countWriteSplit',
                type: 'switch',
                tooltip: 'db.countWriteSplitTips',
                span: 8,
                props: { inlinePrompt: true },
            },
        ],
    },
    {
        name: sqlPreviewTab,
        label: 'db.sqlPreview',
        disabled: () => !baseFieldCompleted.value,
        items: [
            {
                prop: 'duplicateStrategy',
                label: 'db.keyDuplicateStrategy',
                type: 'enum',
                enums: DbDataSyncDuplicateStrategyEnum,
                // 校验模式不写数据，重复策略无意义
                when: (f) =>
                    !!f.targetDbType &&
                    f.syncMode !== DbDataSyncModeEnum.Validation.value &&
                    getDialectCapabilities(getDbDialect(f.targetDbType)).supportsDuplicateStrategy,
                onChange: () => onDuplicateStrategyChange(),
            },
            { prop: 'previewDataSql', label: 'db.selectSql', type: 'custom' },
            {
                prop: 'previewInsertSql',
                label: 'db.insertSql',
                type: 'custom',
                // 校验模式不写数据，插入 SQL 预览无意义（与键冲突策略同语义）
                when: (f) => f.syncMode !== DbDataSyncModeEnum.Validation.value,
            },
        ],
    },
];
}
