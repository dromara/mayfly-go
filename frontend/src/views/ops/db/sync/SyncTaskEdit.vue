<template>
    <div class="sync-task-edit">
        <auto-form-drawer
            ref="drawerRef"
            v-model:visible="dialogVisible"
            :title="title"
            v-model:active-tab="tabActiveName"
            :tabs="tabs"
            :data="editData"
            size="45%"
            :confirm-api="btnOk"
            @opened="onOpened"
            @cancel="emit('cancel')"
        >
            <!-- cron 表达式编辑器 -->
            <template #taskCron="{ form }">
                <CrontabInput v-model="form.taskCron" />
            </template>

            <!-- 源库选择 -->
            <template #srcDbCode="{ form }">
                <db-select-tree
                    v-model:db-code="form.srcDbCode"
                    v-model:db-name="form.srcDbName"
                    v-model:db-type="form.srcDbType"
                    @select-db="onSelectSrcDb"
                />
            </template>

            <!-- 目标库选择 -->
            <template #targetDbCode="{ form }">
                <db-select-tree
                    v-model:db-code="form.targetDbCode"
                    v-model:db-name="form.targetDbName"
                    v-model:db-type="form.targetDbType"
                    @select-db="onSelectTargetDb"
                />
            </template>

            <!-- 字段映射表格编辑 -->
            <template #fieldMap="{ form }">
                <el-table :data="form.fieldMap" :max-height="state.fieldMapTableHeight">
                    <el-table-column prop="src" :label="$t('db.srcField')" :width="200"></el-table-column>
                    <el-table-column prop="target" :label="$t('db.targetField')">
                        <template #default="scope">
                            <el-select v-model="scope.row.target" allow-create filterable>
                                <el-option
                                    v-for="item in state.targetColumnList"
                                    :key="item.columnName"
                                    :label="`${item.columnType}${item.columnComment && ' - ' + item.columnComment}`"
                                    :value="item.columnName"
                                >
                                    <div class="flex justify-between">
                                        {{ item.columnName }}
                                        <el-text size="small"> {{ item.columnType }}{{ item.columnComment && ' - ' + item.columnComment }} </el-text>
                                    </div>
                                </el-option>
                            </el-select>
                        </template>
                    </el-table-column>
                    <!-- 转换类型列 -->
                    <el-table-column prop="transformType" :label="$t('db.transformRules')" :width="160">
                        <template #default="scope">
                            <el-select v-model="scope.row.transformType" size="small">
                                <el-option :label="$t('db.none')" value="column"></el-option>
                                <el-option :label="$t('db.transformTypeConstant')" value="constant"></el-option>
                                <el-option :label="$t('db.transformTypeExpr')" value="expr"></el-option>
                            </el-select>
                        </template>
                    </el-table-column>
                    <!-- 转换配置列 -->
                    <el-table-column prop="transformConfig" :label="$t('db.transformConfig')" :width="200">
                        <template #default="scope">
                            <el-input
                                v-if="scope.row.transformType === 'constant'"
                                v-model="scope.row.transformConfig"
                                size="small"
                                :placeholder="$t('db.transformConstantPlaceholder')"
                            />
                            <el-input
                                v-if="scope.row.transformType === 'expr'"
                                v-model="scope.row.transformConfig"
                                size="small"
                                :placeholder="$t('db.transformExprPlaceholder')"
                            />
                        </template>
                    </el-table-column>
                </el-table>
            </template>

            <!-- SQL 预览 -->
            <template #previewDataSql>
                <el-input type="textarea" :model-value="state.previewDataSql" readonly :rows="10" />
            </template>
            <template #previewInsertSql>
                <el-input type="textarea" :model-value="state.previewInsertSql" readonly :rows="10" />
            </template>

            <template #footer>
                <div>
                    <el-button v-if="tabActiveName != basicTab" @click="moveTab(-1)">{{ $t('common.previousStep') }}</el-button>
                    <el-button v-if="tabActiveName != sqlPreviewTab" :disabled="!baseFieldCompleted" @click="moveTab(1)">{{ $t('common.nextStep') }}</el-button>

                    <el-button @click="cancel()">{{ $t('common.cancel') }}</el-button>
                    <el-button type="primary" :loading="drawerRef?.submitting" @click="drawerRef?.submit()">{{ $t('common.confirm') }}</el-button>
                </div>
            </template>
        </auto-form-drawer>
    </div>
</template>

<script lang="ts" setup>
import CrontabInput from '@/components/crontab/CrontabInput.vue';
import { AutoFormDrawer } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { Msg } from '@/hooks/useI18n';
import { dbApi } from '@/views/ops/db/api';
import DbSelectTree from '@/views/ops/db/widgets/DbSelectTree.vue';
import { DbInst } from '@/views/ops/db/db';
import { createSqlCompletionScope } from '@/views/ops/db/completion/lazy';
import { getDbDialect, getDialectCapabilities } from '@/views/ops/db/dialect';
import { dbSyncApi } from '@/views/ops/db/sync/api';
import { advancedTab, basicTab, buildSyncTaskTabs, fieldTab, sqlPreviewTab } from '@/views/ops/db/sync/syncTaskFormTabs';
import { TASK_EXTRA_KEYS, readExtraNumber, readExtraBool } from '@/views/ops/db/sync/taskExtra';
import { DbDataSyncModeEnum } from '@/views/ops/db/sync/enums';
import { computed, onBeforeUnmount, reactive, ref, useTemplateRef, watch, type PropType } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ColumnMetadata, DataSyncTaskListVO, Db, DbNodeParams, DbTableInfo } from '@/views/ops/db/types';

const { t } = useI18n();

const sqlCompletion = createSqlCompletionScope();
onBeforeUnmount(() => sqlCompletion.release());

const props = defineProps({
    data: {
        type: Object as PropType<DataSyncTaskListVO | null>,
        default: null,
    },
    title: {
        type: String,
    },
});

const emit = defineEmits<{
    cancel: [];
    'val-change': [form: SyncTaskForm];
}>();

const dialogVisible = defineModel<boolean>('visible', { default: false });

const drawerRef = useTemplateRef<{ validate: (...args: unknown[]) => Promise<unknown>; submitting: boolean; submit: () => Promise<void> }>('drawerRef');

const targetTableOptions = () =>
    Promise.resolve(state.targetTableList.map((item) => ({ value: item.tableName, label: item.tableName + (item.tableComment && '-' + item.tableComment) })));

const tabs = computed(() =>
    buildSyncTaskTabs({
        t: (key) => t(key),
        targetTableOptions,
        baseFieldCompleted,
        onDuplicateStrategyChange: handleDuplicateStrategy,
    })
);

type SyncTaskForm = {
    id?: number;
    taskName?: string;
    taskCron: string;
    srcDbCode?: string;
    srcDbName?: string;
    srcDbType?: string;
    targetDbCode?: string;
    targetDbName?: string;
    targetTableName?: string;
    targetDbType?: string;
    dataSql?: string;
    pageSize?: number;
    updField?: string;
    updFieldVal?: string;
    updFieldSrc?: string;
    updFieldSecondary?: string;
    fieldMap?: { src: string; target: string; transformType?: string; transformConfig?: string }[];
    status?: number;
    syncMode?: number;
    softDeleteField?: string;
    softDeleteValue?: string;
    filterCondition?: string;
    nullStrategy?: number;
    nullDefault?: string;
    schemaEvolveMode?: number;
    biDirEnabled?: boolean;
    conflictStrategy?: number;
    biDirTimestampField?: string;
    duplicateStrategy?: number;
    // P0：交付语义与节流（后端存于 Extra，前端表单作为一等字段读写，onOpened 从 extra 回填）
    cursorInclusivity?: number;
    sleepBetweenBatchesMs?: number;
    // P1：跳过增量字段索引校验的逃生阀，同样存于 Extra
    skipIndexValidation?: boolean;
    // 源侧主键分片扫描的单片行数（0=自动），同样存于 Extra
    shardTargetRows?: number;
    // 写入前冲突键探测（新增/更新拆分计数），同样存于 Extra；默认开启
    countWriteSplit?: boolean;
};

/**
 * 解析实体存储的 fieldMap JSON 串为表单行数组。
 * 无值或非法 JSON 回退空数组；旧数据缺 transformType 时补列映射默认值。
 */
function parseFieldMapRows(raw?: string): NonNullable<SyncTaskForm['fieldMap']> {
    if (!raw) {
        return [];
    }
    try {
        const parsed = JSON.parse(raw) as Record<string, string>[];
        return parsed.map((fm) => ({
            src: fm.src,
            target: fm.target,
            transformType: fm.transformType || 'column',
            transformConfig: fm.transformConfig || '',
        }));
    } catch {
        return [];
    }
}

const basicFormData: SyncTaskForm = {
    taskCron: '',
    srcDbCode: '',
    targetDbCode: '',
    dataSql: 'select * from',
    pageSize: 1000,
    updField: '',
    updFieldVal: '0',
    updFieldSecondary: '',
    fieldMap: [{ src: 'a', target: 'b', transformType: 'column', transformConfig: '' }],
    status: 1,
    syncMode: 1,
    softDeleteField: '',
    softDeleteValue: '',
    filterCondition: '',
    nullStrategy: 0,
    nullDefault: '',
    schemaEvolveMode: 0,
    biDirEnabled: false,
    conflictStrategy: 1,
    biDirTimestampField: '',
    duplicateStrategy: -1,
    cursorInclusivity: 0,
    sleepBetweenBatchesMs: 0,
    skipIndexValidation: false,
    shardTargetRows: 0,
    countWriteSplit: true,
};

const editData: SyncTaskForm = { ...basicFormData };

const state = reactive({
    targetTableList: [] as { tableName: string; tableComment: string }[],
    targetColumnList: [] as ColumnMetadata[],
    srcDbInst: {} as DbInst,
    targetDbInst: {} as DbInst,
    previewRes: {} as Record<string, unknown>,
    previewDataSql: '',
    previewInsertSql: '',
    previewFieldArr: [] as string[],
    fieldMapTableHeight: window.innerHeight - 50,
});

const tabActiveName = ref('basic');
const tabOrder = [basicTab, fieldTab, advancedTab, sqlPreviewTab];
const moveTab = (offset: -1 | 1) => {
    const index = tabOrder.indexOf(tabActiveName.value);
    if (index < 0 || index + offset < 0 || index + offset >= tabOrder.length) return;
    tabActiveName.value = tabOrder[index + offset];
};

// 宿主抽屉的内部表单在 @opened 接管（指向宿主同一个响应式对象）：
// 交互期读取（提交/字段联动/表加载）走 requireForm；
// 渲染期派生状态只能读 form —— 抽屉关闭时宿主也会渲染 #footer 与 Tab 的 disabled，此时尚未接管表单
const { form: hostForm, openedWith, requireForm } = useAutoFormModel<SyncTaskForm>();
const internalForm = computed(requireForm);

const baseFieldCompleted = computed(() => {
    const form = hostForm.value;
    return !!form && !!form.srcDbCode && !!form.srcDbName && !!form.targetDbCode && !!form.targetDbName && !!form.targetTableName;
});

const { execute: saveExec } = dbSyncApi.saveDatasyncTask.useApi();

const onOpened = openedWith(async () => {
    tabActiveName.value = 'basic';
    const propsData = props.data;
    if (!propsData?.id) {
        return;
    }

    const data = await dbSyncApi.getDatasyncTask.request({ taskId: propsData.id }).catch(() => null);
    if (!data) {
        return;
    }
    // 实体里的 fieldMap 是 JSON 串，必须先解析成行数组，剩下的字段才能整体当表单视图模型用
    const { fieldMap: fieldMapJson, ...taskFields } = data;
    const formData: SyncTaskForm = { ...taskFields, fieldMap: parseFieldMapRows(fieldMapJson) };
    if (!formData.duplicateStrategy) {
        formData.duplicateStrategy = -1;
    }
    if (formData.nullStrategy === undefined) {
        formData.nullStrategy = 0;
    }
    if (formData.schemaEvolveMode === undefined) {
        formData.schemaEvolveMode = 0;
    }
    if (formData.conflictStrategy === undefined) {
        formData.conflictStrategy = 1;
    }
    // cursorInclusivity / sleepBetweenBatchesMs / skipIndexValidation 存于后端 Extra（非查询维度）；
    // 集中经 taskExtra 访问器读取，避免 key 名散落各处后端改名时静默失效。
    const extra = (taskFields as { extra?: Record<string, unknown> }).extra;
    formData.cursorInclusivity = readExtraNumber(extra, TASK_EXTRA_KEYS.cursorInclusivity);
    formData.sleepBetweenBatchesMs = readExtraNumber(extra, TASK_EXTRA_KEYS.sleepBetweenBatchesMs);
    formData.skipIndexValidation = readExtraBool(extra, TASK_EXTRA_KEYS.skipIndexValidation);
    formData.shardTargetRows = readExtraNumber(extra, TASK_EXTRA_KEYS.shardTargetRows);
    // 默认开启：只有显式 false 才表示关闭（与后端 ShouldCountWriteSplit 的默认口径对称）
    formData.countWriteSplit = readExtraBool(extra, TASK_EXTRA_KEYS.countWriteSplit, true);
    Object.assign(internalForm.value, formData);
    const { srcDbCode, srcDbName, targetDbCode } = formData;

    if (srcDbCode) {
        const dbInfoRes = await dbApi.dbs.request({ code: srcDbCode }).catch(() => null);
        const db = dbInfoRes?.list?.[0] as (Db & { databases?: string[] }) | undefined;
        if (db) {
            db.databases = (db.database ?? '').split(' ').filter(Boolean).sort();
            state.srcDbInst = DbInst.getOrNewInst(db);
            internalForm.value.srcDbType = state.srcDbInst.type;
        }
    }

    if (targetDbCode) {
        const dbInfoRes = await dbApi.dbs.request({ code: targetDbCode }).catch(() => null);
        const db = dbInfoRes?.list?.[0] as (Db & { databases?: string[] }) | undefined;
        if (db) {
            db.databases = (db.database ?? '').split(' ').filter(Boolean).sort();
            state.targetDbInst = DbInst.getOrNewInst(db);
            internalForm.value.targetDbType = state.targetDbInst.type;
        }
    }

    if (targetDbCode && formData.targetDbName) {
        await loadDbTables(targetDbCode, formData.targetDbName);
    }

    if (srcDbCode && srcDbName) {
        sqlCompletion.register(srcDbCode, srcDbName, state.srcDbInst.databases, state.srcDbInst.type);
    }
});

watch(tabActiveName, async (newValue: string) => {
    switch (newValue) {
        case fieldTab:
            await handleGetSrcFields();
            await handleGetTargetFields();
            break;
        case sqlPreviewTab:
            const targetDbDialect = getDbDialect(state.targetDbInst.type ?? '');
            const updField = internalForm.value.updField ?? '';
            const dataSql = internalForm.value.dataSql ?? '';

            const hasCondition = /where/i.test(dataSql);
            if (internalForm.value.syncMode === DbDataSyncModeEnum.Validation.value) {
                // 校验模式执行时按整条 DataSQL 查全表比对行数（buildSyncQuery 的水位条件不参与），
                // 且不写目标表：select 预览展示真正会执行的查询本身，插入语句预览不生成
                state.previewDataSql = dataSql.trim() || t('db.noDataSqlMsg');
                state.previewInsertSql = '';
                return;
            }
            state.previewDataSql = `${dataSql.trim() || t('db.noDataSqlMsg')} \n ${hasCondition ? 'and' : 'where'} ${updField} > '${internalForm.value.updFieldVal || ''}'`;

            const fields = new Set<string>();
            internalForm.value.fieldMap?.forEach((a) => {
                if (a.target) {
                    fields.add(a.target);
                }
            });
            if (fields.size < (internalForm.value.fieldMap?.length || 0)) {
                Msg.warning('db.fieldMapError');
                state.previewInsertSql = '';
                return;
            }

            const fieldArr = internalForm.value.fieldMap?.map((a) => targetDbDialect.quoteIdentifier(a.target)) || [];
            state.previewFieldArr = fieldArr;
            refreshPreviewInsertSql();
            break;
        default:
            break;
    }
});

const refreshPreviewInsertSql = () => {
    const targetDbDialect = getDbDialect(state.targetDbInst.type ?? '');
    state.previewInsertSql = targetDbDialect.getBatchInsertPreviewSql(
        internalForm.value.targetTableName ?? '',
        state.previewFieldArr,
        internalForm.value.duplicateStrategy ?? -1
    );
};

const onSelectSrcDb = (params: DbNodeParams) => {
    state.srcDbInst = DbInst.getOrNewInst({ ...params, code: params.dbCode, instanceCode: params.instCode, databases: params.dbs });
    sqlCompletion.register(params.dbCode, params.db, params.dbs, params.type ?? '');
};

const onSelectTargetDb = async (params: DbNodeParams) => {
    state.targetDbInst = DbInst.getOrNewInst({ ...params, code: params.dbCode, instanceCode: params.instCode, databases: params.dbs });
    await loadDbTables(params.dbCode, params.db);
};

const loadDbTables = async (dbCode: string, db: string) => {
    try {
        const data = await dbApi.tableInfos.request({ dbCode, db });
        state.targetTableList = data;
        if (data && data.length > 0) {
            const names = data.map((a: DbTableInfo) => a.tableName);
            if (!names.includes(internalForm.value.targetTableName ?? '')) {
                internalForm.value.targetTableName = data[0].tableName;
            }
        }
    } catch {
        /* 请求层已提示 */
    }
};

const handleGetSrcFields = async () => {
    const dataSql = internalForm.value.dataSql;
    if (!dataSql || !dataSql.trim()) {
        Msg.warning('db.noDataSqlMsg');
        return;
    }
    if (!/^select/i.test(dataSql.trim())) {
        Msg.warning('db.notSelectSql');
        return;
    }
    if (/;/i.test(dataSql)) {
        Msg.warning('db.notOneSql');
        return;
    }

    const sql = getDbDialect(internalForm.value.srcDbType ?? '').getPreviewSql(dataSql);
    const res = await dbApi.sqlExec
        .request({
            dbCode: internalForm.value.srcDbCode ?? '',
            db: internalForm.value.srcDbName,
            sql,
        })
        .catch(() => null);
    if (!res) {
        return;
    }

    const data = res[0];
    if (!data || !data.columns) {
        Msg.warning('db.notColumnSql');
        return;
    }

    const filedMap: Record<string, { target: string; transformType: string; transformConfig: string }> = {};
    if (internalForm.value.fieldMap && internalForm.value.fieldMap.length > 0) {
        internalForm.value.fieldMap.forEach((a) => {
            filedMap[a.src] = { target: a.target, transformType: a.transformType || 'column', transformConfig: a.transformConfig || '' };
        });
    }

    const srcColumns = data.columns ?? [];
    internalForm.value.fieldMap = srcColumns.map((a) => {
        const existing = filedMap[a.name];
        return {
            src: a.name,
            target: existing?.target || '',
            transformType: existing?.transformType || 'column',
            transformConfig: existing?.transformConfig || '',
        };
    });

    state.previewRes = data;
};

const handleGetTargetFields = async () => {
    if (internalForm.value.targetDbName && internalForm.value.targetTableName) {
        const columns = await state.targetDbInst.loadColumns(internalForm.value.targetDbName, internalForm.value.targetTableName).catch(() => null);
        if (columns && Array.isArray(columns)) {
            state.targetColumnList = columns;
            const names = columns.map((a) => a.columnName?.toLowerCase());

            internalForm.value.fieldMap?.forEach((a) => {
                if (a.target && !names.includes(a.target)) {
                    a.target = '';
                }
                if (names.includes(a.src?.toLowerCase())) {
                    const res = columns.find((col) => col.columnName?.toLowerCase() === a.src?.toLowerCase());
                    if (res) {
                        a.target = res.columnName;
                    }
                }
            });
        }
    }
};

// 提交动作：组装 fieldMap（含转换规则）后走统一提交
const btnOk = async () => {
    const form = requireForm();
    // 字段映射（含转换类型与配置）序列化为 JSON 后提交
    const reqForm = { ...form, fieldMap: JSON.stringify(form.fieldMap ?? []) };
    await saveExec(reqForm);
    emit('val-change', form);
};

const cancel = () => {
    dialogVisible.value = false;
    emit('cancel');
};

const handleDuplicateStrategy = () => {
    refreshPreviewInsertSql();
};
</script>
<style>
.sync-task-edit .el-select {
  width: 100%;
}
.sync-task-edit .task-sql {
  width: 100%;
}
</style>
