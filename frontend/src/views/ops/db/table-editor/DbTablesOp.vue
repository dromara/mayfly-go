<template>
    <div class="db-table h-full flex flex-col gap-1">
        <el-row class="mb-1">
            <!-- 数据字典：导出结构事实（表/列/索引/注释），不含数据；有勾选表则只导这些表 -->
            <el-dropdown class="ml-1" @command="exportDataDict">
                <el-button type="primary" plain size="small">{{ $t('db.dataDict') }}</el-button>
                <template #dropdown>
                    <el-dropdown-menu>
                        <el-dropdown-item command="csv">CSV</el-dropdown-item>
                        <el-dropdown-item command="md">Markdown</el-dropdown-item>
                    </el-dropdown-menu>
                </template>
            </el-dropdown>

            <el-popover v-model:visible="state.dumpInfo.visible" trigger="click" :width="470" placement="right">
                <template #reference>
                    <el-button v-auth="'db:data:export'" :disabled="state.dumpInfo.tables?.length == 0" class="ml-1" type="success" size="small">
                        {{ $t('db.dump') }}
                    </el-button>
                </template>
                <el-form-item :label="$t('db.exportContent')">
                    <el-radio-group v-model="dumpInfo.type">
                        <el-radio :value="1" size="small">{{ $t('db.structure') }}</el-radio>
                        <el-radio :value="2" size="small">{{ $t('db.data') }}</el-radio>
                        <el-radio :value="3" size="small">{{ $t('db.structure') }} ＋ {{ $t('db.data') }}</el-radio>
                    </el-radio-group>
                </el-form-item>

                <el-form-item>
                    <el-table :data="state.dumpInfo.tables" :empty-text="$t('db.selectExportTable')" max-height="300" size="small">
                        <el-table-column property="tableName" :label="$t('db.table')" min-width="150" show-overflow-tooltip> </el-table-column>
                        <el-table-column property="tableComment" :label="$t('db.comment')" min-width="150" show-overflow-tooltip> </el-table-column>
                    </el-table>
                </el-form-item>

                <div style="text-align: right">
                    <el-button @click="state.dumpInfo.visible = false" size="small">{{ $t('common.cancel') }}</el-button>
                    <!-- 被触发策略拦下时，用户可以改走审批：工单批准后凭工单下载同一次导出 -->
                    <el-button @click="applyExportTicket()" size="small">{{ $t('db.exportApplyTicket') }}</el-button>
                    <el-button @click="dump(db)" type="success" size="small">{{ $t('common.confirm') }}</el-button>
                </div>
            </el-popover>

            <!-- 库级只读诊断：与「数据字典」同属「看这个库的全貌」，放在文字按钮区而不是顶部图标行 -->
            <el-button v-auth="'db:session:list'" size="small" type="primary" plain @click="emit('open-diagnostics')">{{ $t('db.sessionList') }}</el-button>
            <el-button size="small" @click="showErDiagram()">ER{{ $t('db.diagram') }}</el-button>
            <el-button v-auth="'db:sqlscript:run'" type="primary" size="small" @click="openEditTable(false)">{{ $t('db.createTable') }}</el-button>
            <!-- 表级权限的配置入口放在表清单旁：管理员看到「有哪些表」的地方才是决定「保护哪张表」的地方 -->
            <el-button v-auth="'db:save'" size="small" @click="aclVisible = true">{{ $t('db.tableAcl.entry') }}</el-button>
            <el-button size="small" @click="sensitiveVisible = true">{{ $t('db.sensitive.entry') }}</el-button>
            <!-- 词典入口与表保护同处：管理员在「看得见有哪些表」的地方决定「这个词对应哪张表」。
                 AI 未配置时不显示（与编辑器里的 AI 入口同一门控判据） -->
            <el-button v-if="aiEnabled" v-auth="'db:save'" size="small" @click="termsVisible = true">{{ $t('db.aiTerms.menu') }}</el-button>
        </el-row>

        <DbTableAclDialog v-model:visible="aclVisible" :db-code="dbCode" :db-name="db" />
        <DbSensitiveScanDialog v-model:visible="sensitiveVisible" :db-code="dbCode" :db="db" />
        <DbAiTermsDialog v-model:visible="termsVisible" :db-code="dbCode" :db-name="db" />

        <el-table v-loading="loading" @selection-change="handleDumpTableSelectionChange" border stripe :data="filterTableInfos" size="small" :height="height">
            <el-table-column type="selection" width="30" />

            <el-table-column property="tableName" :label="$t('db.table')" min-width="150" show-overflow-tooltip>
                <template #header>
                    <el-input v-model="tableNameSearch" size="small" :placeholder="$t('db.tableNamePlaceholder')" clearable />
                </template>
            </el-table-column>
            <el-table-column property="tableComment" :label="$t('db.comment')" min-width="150" show-overflow-tooltip>
                <template #header>
                    <el-input v-model="tableCommentSearch" size="small" :placeholder="$t('db.commentPlaceholder')" clearable />
                </template>
            </el-table-column>
            <el-table-column
                prop="tableRows"
                label="Rows"
                min-width="70"
                sortable
                :sort-method="(a: DbTableInfo, b: DbTableInfo) => sortNumber(a.tableRows) - sortNumber(b.tableRows)"
            ></el-table-column>
            <el-table-column
                property="dataLength"
                :label="$t('db.dataSize')"
                sortable
                :sort-method="(a: DbTableInfo, b: DbTableInfo) => sortNumber(a.dataLength) - sortNumber(b.dataLength)"
            >
                <template #default="scope">
                    {{ formatByteSize(scope.row.dataLength) }}
                </template>
            </el-table-column>
            <el-table-column
                property="indexLength"
                :label="$t('db.indexSize')"
                sortable
                :sort-method="(a: DbTableInfo, b: DbTableInfo) => sortNumber(a.indexLength) - sortNumber(b.indexLength)"
            >
                <template #default="scope">
                    {{ formatByteSize(scope.row.indexLength) }}
                </template>
            </el-table-column>
            <el-table-column v-if="dialectCapabilities.mysqlCompatible" property="createTime" :label="$t('common.createTime')" min-width="150">
            </el-table-column>
            <el-table-column :label="$t('common.more')" min-width="160">
                <template #default="scope">
                    <el-link @click.prevent="showColumns(scope.row)" type="primary">{{ $t('db.column') }}</el-link>
                    <el-link class="ml-1" @click.prevent="showTableIndex(scope.row)" type="success">{{ $t('db.index') }}</el-link>
                    <el-link class="ml-1" v-if="dialectCapabilities.supportsTableEdit" v-auth="'db:sqlscript:run'" @click.prevent="openEditTable(scope.row)" type="warning">
                        {{ $t('db.editTable') }}
                    </el-link>
                    <el-link class="ml-1" @click.prevent="showCreateDdl(scope.row)" type="info">DDL</el-link>
                </template>
            </el-table-column>
            <el-table-column :label="$t('common.operation')" min-width="80">
                <template #default="scope">
                    <el-link v-auth="'db:sqlscript:run'" @click.prevent="dropTable(scope.row)" type="danger">{{ $t('common.delete') }}</el-link>
                </template>
            </el-table-column>
        </el-table>

        <el-dialog width="40%" :title="`${chooseTableName} ${$t('db.column')}`" v-model="columnDialog.visible" append-to-body>
            <el-table border stripe :data="columnDialog.columns" size="small">
                <el-table-column prop="columnName" :label="$t('db.columnName')" show-overflow-tooltip> </el-table-column>
                <el-table-column width="120" prop="columnType" :label="$t('common.type')" show-overflow-tooltip> </el-table-column>
                <el-table-column width="80" prop="nullable" :label="$t('db.nullable')" show-overflow-tooltip> </el-table-column>
                <el-table-column prop="columnComment" :label="$t('db.comment')" show-overflow-tooltip> </el-table-column>
            </el-table>
        </el-dialog>

        <el-dialog width="40%" :title="`${chooseTableName} ${$t('db.index')}`" v-model="indexDialog.visible" append-to-body>
            <el-table border stripe :data="indexDialog.indexes" size="small">
                <el-table-column prop="indexName" :label="$t('common.name')" min-width="120" show-overflow-tooltip> </el-table-column>
                <el-table-column prop="columnName" :label="$t('db.columnName')" min-width="120" show-overflow-tooltip> </el-table-column>
                <el-table-column prop="seqInIndex" :label="$t('db.seqInIndex')" show-overflow-tooltip> </el-table-column>
                <el-table-column prop="indexType" :label="$t('common.type')"> </el-table-column>
                <el-table-column prop="indexComment" :label="$t('db.comment')" min-width="130" show-overflow-tooltip> </el-table-column>
            </el-table>
        </el-dialog>

        <el-dialog width="55%" :title="`'${chooseTableName}' DDL`" v-model="ddlDialog.visible" append-to-body>
            <monaco-editor height="400px" language="sql" v-model="ddlDialog.ddl" :options="{ readOnly: true }" />
        </el-dialog>

        <!-- 画布要拖拽平移：鼠标按下后很可能拖出弹窗范围、在遮罩上松开，
             默认的点击遮罩关闭会把整个图关掉，所以这里必须关掉它 -->
        <el-dialog
            :title="$t('db.erDiagram')"
            v-model="erDialog.visible"
            width="90%"
            top="5vh"
            destroy-on-close
            append-to-body
            :close-on-click-modal="false"
            :close-on-press-escape="false"
        >
            <div v-loading="erDialog.loading" style="height: 70vh">
                <ErDiagram v-if="erDialog.tables.length > 0" :tables="erDialog.tables" @table-click="onErTableClick" />
                <el-empty v-else-if="!erDialog.loading" :description="$t('db.erDiagramEmpty')" />
            </div>
        </el-dialog>

        <db-table-op
            :title="tableCreateDialog.title"
            :dbCode="dbCode"
            :db="db"
            :dbType="dbType"
            :version="version"
            :data="tableCreateDialog.data"
            v-model:visible="tableCreateDialog.visible"
            @submit-sql="onSubmitSql"
        >
        </db-table-op>
    </div>
</template>

<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onMounted, reactive, ref, toRefs, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { hasPerm } from '@/components/auth/auth';
import { formatByteSize } from '@/common/utils/format';
import { dbApi } from '@/views/ops/db/api';
import { useSqlAiEnabled } from '../sql-ai/useSqlAiEnabled';
import { openTicket } from '@/views/flow/ticketService';
import SqlExecBox from '../sql-editor/SqlExecBox';
import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import { isTrue } from '@/common/assert';
import { getDbDialect, getDialectCapabilities } from '../dialect/index';
import { DbInst } from '../db';
import { declaredColumnArgs } from '../core/columnDefinition';
import type { DbTableInfo, ColumnMetadata, DbTableIndex, TableOpData } from '../types';
import { formatSql } from '../sql-editor/utils/formatSql';
import { fuzzyMatchField } from '@/common/utils/string';
import { useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import ErDiagram from './ErDiagram.vue';
import type { TableDefinition, TableColumnDefinition, TableIndexDefinition, IndexColumnDefinition } from '../types/schema';

const DbTableOp = defineAsyncComponent(() => import('./DbTableOp.vue'));
const DbTableAclDialog = defineAsyncComponent(() => import('./DbTableAclDialog.vue'));
const DbSensitiveScanDialog = defineAsyncComponent(() => import('./DbSensitiveScanDialog.vue'));
// 词典弹窗只在点开时加载：低频配置入口，不该占表清单页的首次渲染
const DbAiTermsDialog = defineAsyncComponent(() => import('../sql-ai/DbAiTermsDialog.vue'));
// DDL 查看是低频动作，编辑器主体（约 3.9M）随弹窗首次打开才加载
const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

// 库级诊断入口：由宿主（DbDataOp）打开诊断页签，本组件只负责触发
const emit = defineEmits<{ (e: 'open-diagnostics'): void }>();

const { t } = useI18n();

const props = defineProps({
    height: {
        type: [String],
        default: '65vh',
    },
    dbCode: {
        type: [String],
        required: true,
    },
    db: {
        type: [String],
        required: true,
    },
    dbType: {
        type: [String],
        required: true,
    },
    version: {
        type: String,
        default: '',
    },
});

// 表访问控制弹窗的开关状态：低频动作，弹窗内才加载角色与规则
const aclVisible = ref(false);
// 敏感列扫描同样低频，弹窗打开才跑（一次扫描要逐表取列元数据）
const sensitiveVisible = ref(false);
// AI 业务词典（语义层）：只在配了模型时才出现入口，弹窗本身也是点开才加载
const termsVisible = ref(false);
const { aiEnabled } = useSqlAiEnabled();

const state = reactive({
    loading: false,
    tables: [] as DbTableInfo[],
    tableNameSearch: '',
    tableCommentSearch: '',
    dumpInfo: {
        visible: false,
        type: 3,
        tables: [] as DbTableInfo[],
    },
    chooseTableName: '',
    columnDialog: {
        visible: false,
        columns: [] as ColumnMetadata[],
    },
    indexDialog: {
        visible: false,
        indexes: [] as Record<string, unknown>[],
    },
    ddlDialog: {
        visible: false,
        ddl: '',
    },
    erDialog: {
        visible: false,
        loading: false,
        tables: [] as TableDefinition[],
    },
    tableCreateDialog: {
        title: '',
        visible: false,
        data: {
            // 修改表时，传递修改数据
            edit: false,
            row: {},
            indexes: [],
            columns: [],
        } as TableOpData,
    },
});

const { loading, tableNameSearch, tableCommentSearch, dumpInfo, chooseTableName, columnDialog, indexDialog, ddlDialog, erDialog, tableCreateDialog } =
    toRefs(state);

/** 方言能力：MySQL 专属列与表编辑入口的唯一判据，新增方言无需改动本文件 */
const dialectCapabilities = computed(() => getDialectCapabilities(getDbDialect(props.dbType, props.version)));

// 建表/改表/删表最终都经 exec-sql 执行 DDL，后端要求 db:sqlscript:run
const canRunSql = computed(() => hasPerm('db:sqlscript:run'));

/** 表格排序数字归一口径：非数字（如 '-'）按 0 处理，避免 NaN 造成排序不稳定 */
const sortNumber = (value: unknown) => Number(value) || 0;

const filterTableInfos = computed(() => {
    const tables = state.tables;
    const tableNameSearch = state.tableNameSearch;
    const tableCommentSearch = state.tableCommentSearch;
    if (!tableNameSearch && !tableCommentSearch) {
        return tables;
    }

    if (tableNameSearch) {
        return fuzzyMatchField(tableNameSearch, tables, (table: DbTableInfo) => table.tableName);
    }
    return fuzzyMatchField(tableCommentSearch, tables, (table: DbTableInfo) => table.tableComment);
});

let tablesSeq = 0;
const getTables = async () => {
    const seq = ++tablesSeq;
    state.loading = true;
    state.tables = [];
    try {
        const tables = await dbApi.tableInfos.request({ dbCode: props.dbCode, db: props.db });
        // 仅最新一次请求写回：父子组件切换库时旧响应不得覆盖新列表
        if (seq === tablesSeq) state.tables = tables;
    } catch {
        /* 请求层已提示 */
    } finally {
        if (seq === tablesSeq) state.loading = false;
    }
};

onMounted(getTables);

// 仅这些 props 变化时重新拉表：避免父级其他属性更新引发无谓请求
watch(
    () => [props.dbCode, props.db, props.dbType, props.version],
    () => {
        void getTables();
    }
);

/**
 * 选择导出数据库表
 */
const handleDumpTableSelectionChange = (vals: DbTableInfo[]) => {
    state.dumpInfo.tables = vals;
};

/**
 * 申请导出工单
 *
 * 与即席导出的区别：策略型拦截（需审批/禁止）可以走这条通道；表/列权限命中不行——
 * 那是硬边界，审批不能替代「这个人本来就不该看到这张表」。因此这里不做前置判定，
 * 由后端在下载时再判一次权限（工单只能解决「要不要人批」）。
 */
const applyExportTicket = () => {
    isTrue(state.dumpInfo.tables.length > 0, 'db.selectExportTable');
    openTicket({
        bizType: 'db_export_flow',
        bizForm: {
            dbCode: props.dbCode,
            dbName: props.db,
            tables: state.dumpInfo.tables.map((x: DbTableInfo) => x.tableName),
            dumpType: String(state.dumpInfo.type),
            reason: '',
        },
        remark: t('db.exportTicketRemark', { db: props.db }),
    });
    state.dumpInfo.visible = false;
};

/**
 * 数据库信息导出
 */
const encodeTables = (tables: DbTableInfo[]) => tables.map((x) => encodeURIComponent(x.tableName)).join(',');

/** 数据字典导出：勾选了表就只导这些表，否则整库 */
const exportDataDict = (format: string) => {
    const tablesParam = state.dumpInfo.tables.length > 0 ? `&tables=${encodeTables(state.dumpInfo.tables)}` : '';
    const a = document.createElement('a');
    a.setAttribute(
        'href',
        `${config.baseApiUrl}/dbs/${encodeURIComponent(props.dbCode)}/data-dict?db=${encodeURIComponent(props.db)}&format=${encodeURIComponent(format)}${tablesParam}&${joinClientParams()}`
    );
    a.click();
};

const dump = (db: string) => {
    isTrue(state.dumpInfo.tables.length > 0, 'db.selectExportTable');
    const a = document.createElement('a');
    a.setAttribute(
        'href',
        `${config.baseApiUrl}/dbs/${encodeURIComponent(props.dbCode)}/dump?db=${encodeURIComponent(db)}&type=${state.dumpInfo.type}&tables=${encodeTables(state.dumpInfo.tables)}&${joinClientParams()}`
    );
    a.click();
    state.dumpInfo.visible = false;
};

// 列/索引/DDL 三个详情弹窗共用序号：连续点击不同表时只采用最后一次请求的回包，避免标题与内容串表
let detailSeq = 0;

const showColumns = async (row: DbTableInfo) => {
    const seq = ++detailSeq;
    try {
        const columns = await dbApi.columnMetadata.request({ dbCode: props.dbCode, db: props.db, tableName: row.tableName });
        if (seq !== detailSeq) return;
        DbInst.initColumns(columns);
        state.chooseTableName = row.tableName;
        state.columnDialog.columns = columns;
        state.columnDialog.visible = true;
    } catch {
        /* 请求层已提示 */
    }
};

const showTableIndex = async (row: DbTableInfo) => {
    const seq = ++detailSeq;
    try {
        const indexes = await dbApi.tableIndex.request({ dbCode: props.dbCode, db: props.db, tableName: row.tableName });
        if (seq !== detailSeq) return;
        state.chooseTableName = row.tableName;
        state.indexDialog.indexes = indexes;
        state.indexDialog.visible = true;
    } catch {
        /* 请求层已提示 */
    }
};

const showCreateDdl = async (row: DbTableInfo) => {
    const seq = ++detailSeq;
    try {
        const res = await dbApi.tableDdl.request({ dbCode: props.dbCode, db: props.db, tableName: row.tableName });
        if (seq !== detailSeq) return;
        const ddl = await formatSql(res, getDbDialect(props.dbType, props.version).getInfo().formatSqlDialect);
        if (seq !== detailSeq) return;
        state.chooseTableName = row.tableName;
        state.ddlDialog.ddl = ddl;
        state.ddlDialog.visible = true;
    } catch {
        /* 请求层已提示 */
    }
};

/** 打开 ER 图对话框，加载所有表的元数据 */
const showErDiagram = async () => {
    if (state.erDialog.loading) return;
    state.erDialog.visible = true;
    state.erDialog.loading = true;
    state.erDialog.tables = [];

    try {
        const tables: TableDefinition[] = [];
        for (const tableInfo of state.tables) {
            const [columns, indexes] = await Promise.all([
                dbApi.columnMetadata.request({ dbCode: props.dbCode, db: props.db, tableName: tableInfo.tableName }),
                dbApi.tableIndex.request({ dbCode: props.dbCode, db: props.db, tableName: tableInfo.tableName }).catch(() => []),
            ]);

            const colDefs: TableColumnDefinition[] = columns.map((c: ColumnMetadata) => {
                const { length, numScale } = declaredColumnArgs(c);
                return {
                    name: c.columnName,
                    type: c.dataType || 'varchar',
                    length: String(length ?? ''),
                    numScale: String(numScale ?? ''),
                    nullable: c.nullable ?? false,
                    isPrimaryKey: c.isPrimaryKey || false,
                    autoIncrement: c.autoIncrement || false,
                    value: c.columnDefault ? String(c.columnDefault).replace(/^'|'$/g, '') : '',
                    comment: c.columnComment || '',
                };
            });

            // 后端 t-index 下发的是扁平结构（DbTableIndex），此处转为表编辑子系统的领域模型
            const idxDefs: TableIndexDefinition[] = (indexes as DbTableIndex[])
                .filter((idx) => idx.indexName !== 'PRIMARY')
                .map((idx) => ({
                    name: idx.indexName,
                    columns: (idx.columnName || '')
                        .split(',')
                        .filter(Boolean)
                        .map((n): IndexColumnDefinition => ({ name: n.trim() })),
                    unique: !!idx.isUnique,
                    type: (idx.indexType || 'BTREE') as TableIndexDefinition['type'],
                }));

            tables.push({
                name: tableInfo.tableName,
                comment: tableInfo.tableComment || '',
                columns: colDefs,
                indexes: idxDefs,
                constraints: [],
            });
        }
        state.erDialog.tables = tables;
    } catch (e) {
        //
    } finally {
        state.erDialog.loading = false;
    }
};

/** ER 图点击表名，打开编辑表对话框 */
const onErTableClick = async (tableName: string) => {
    state.erDialog.visible = false;
    const row = state.tables.find((t) => t.tableName === tableName);
    if (row) {
        await openEditTable(row);
    }
};

/**
 * 删除表
 */
const dropTable = async (row: DbTableInfo) => {
    if (!canRunSql.value) return;
    const tableName = row.tableName;
    if (!(await useI18nDeleteConfirm(tableName))) {
        // 取消或关掉弹窗：不继续后续操作
        return;
    }

    const dialect = getDbDialect(props.dbType, props.version);
    SqlExecBox({
        // 删表 DDL 由方言生成：schema 型方言须带 schema 限定，否则会删到默认 schema 下的同名表
        sql: dialect.getDropTableSql(props.db, tableName),
        dbCode: props.dbCode,
        db: props.db,
        formatDialect: dialect.getInfo().formatSqlDialect,
        runSuccessCallback: async () => {
            await getTables();
        },
    });
};

// 打开编辑表
//
// 顺序不可颠倒：**先把 data 备好再置 visible**。子组件以 visible 的 false→true 作为表单初始化时机，
// 若先开抽屉再异步取列元数据，watch 会带着旧 data 跑一遍（实测：创建表成功后自动进入编辑态时，
// 表单留着创建时的脏行/空白表单，oldFields 与显示内容都对不上）。
// 抽屉已开着（创建表成功后的自动进入编辑态）时还要先关一次，否则 visible 不变、watch 不会重跑。
const openEditTable = async (row: DbTableInfo | { tableName: string } | false) => {
    if (!canRunSql.value) return;
    if (state.tableCreateDialog.visible) {
        state.tableCreateDialog.visible = false;
        await nextTick();
    }

    if (row === false) {
        state.tableCreateDialog.data = { edit: false, row: {}, indexes: [], columns: [] };
        state.tableCreateDialog.title = useI18nCreateTitle('db.table');
    }

    if (row && row.tableName) {
        state.tableCreateDialog.title = useI18nEditTitle('db.table');
        try {
            const [indexes, columns] = await Promise.all([
                dbApi.tableIndex.request({ dbCode: props.dbCode, db: props.db, tableName: row.tableName }),
                dbApi.columnMetadata.request({ dbCode: props.dbCode, db: props.db, tableName: row.tableName }),
            ]);
            state.tableCreateDialog.data = { edit: true, row: { ...row }, indexes, columns };
        } catch {
            /* 请求层已提示：元数据取不到时不打开抽屉，避免表单基线为空 */
            return;
        }
    }

    state.tableCreateDialog.visible = true;
};

const onSubmitSql = async (row: { tableName: string }) => {
    await openEditTable(row);
    await getTables();
};
</script>
<style>
.db-table > .el-table {
  flex: 1;
  min-height: 0;
}
</style>
