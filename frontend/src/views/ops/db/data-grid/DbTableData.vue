<template>
    <div class="db-table-data" :style="height ? { height } : {}">
        <VirtualTable
            ref="virtualTableRef"
            :data="datas"
            :columns="state.columns"
            :loading="state.loading"
            :header-height="showColumnTip && dbConfig.showColumnComment ? 44 : 30"
            :row-height="30"
            :row-class="rowClass"
            :row-event-handlers="rowEventHandlers"
            :height="height"
            @scroll-change="onScrollChange"
        >
            <!-- DB 特有的表头渲染（含列操作、备注信息） -->
            <template #header="{ columns }">
                <DbTableDataHeader
                    :columns="columns"
                    :row-no-column-key="rowNoColumnKey"
                    :show-column-tip="showColumnTip"
                    :show-column-comment="dbConfig.showColumnComment"
                    :sorts="sorts"
                    :show-column-action-sort="showColumnActionSort"
                    :show-column-action-fixed="showColumnActionFixed"
                    @sort-change="onHeaderSortChange"
                    @fix-change="onHeaderFixChange"
                />
            </template>

            <!-- DB 特有的单元格渲染（含编辑模式） -->
            <template #cell="{ rowData, column, rowIndex, columnIndex }">
                <!-- 空数据占位行：只维持横向滚动；空态由 VirtualTable #empty 插槽铺在 body 区域（行内放置会被固定行高裁切） -->
                <div v-if="rowData.__vt_empty_spacer__" class="table-data-cell"></div>

                <div v-else-if="!rowData.__vt_empty_spacer__" @contextmenu="onCellContextmenu($event, rowIndex, column, rowData)" class="table-data-cell">
                    <!-- 行号列 -->
                    <div v-if="column.key === rowNoColumnKey">
                        <b class="el-text el-text--small">
                            {{ (pageNum - 1) * pageSize + rowIndex + 1 }}
                        </b>
                    </div>

                    <!-- 数据列 -->
                    <div v-else @dblclick="onEnterEditMode(rowData, column, rowIndex, columnIndex)">
                        <div v-if="canEdit(rowIndex, columnIndex)">
                            <ColumnValueInput
                                v-model="rowData[column.key!]"
                                :data-type="column.dataType"
                                @blur="onExitEditMode(rowData, column, rowIndex)"
                                :column-name="column.columnName"
                                :binary="isBinaryColumnType(column.columnType)"
                                focus
                            />
                        </div>

                        <div v-else :class="isUpdated(rowIndex, column.key) ? 'update_field_active ml-0.5 mr-0.5' : 'ml-0.5 mr-0.5'">
                            <!-- NULL 占位符浅灰：须与真实值一眼可辨，同色会被误读成 "NULL" 字符串数据 -->
                            <span v-if="rowData[column.key!] === null" class="text-(--el-color-info-light-5)"> NULL </span>
                            <span v-else :title="String(rowData[column.key!])" class="el-text el-text--small is-truncated">
                                {{ rowData[column.key!] }}
                            </span>
                        </div>
                    </div>
                </div>
            </template>

            <!-- 空态：铺在表头之下的 body 区域，不被固定行高裁切；留白收紧见样式段 -->
            <template #empty>
                <el-empty :description="emptyText || $t('common.empty')" :image-size="40" class="db-table-data__empty" />
            </template>

            <!-- 加载覆盖层 -->
            <template #overlay>
                <div class="el-loading-mask flex flex-col items-center justify-center">
                    <div>
                        <SvgIcon class="is-loading" name="loading" color="var(--el-color-primary)" :size="28" />
                        <el-text class="ml-1" tag="b">{{ t('db.execTime') }} - {{ state.execTime.toFixed(1) }}s</el-text>
                    </div>
                    <div v-if="abortFn" class="mt-2!">
                        <el-button @click="abortFn()" type="info" size="small" plain>{{ t('common.cancel') }}</el-button>
                    </div>
                </div>
            </template>
        </VirtualTable>

        <el-dialog @close="state.genTxtDialog.visible = false" v-model="state.genTxtDialog.visible" :title="state.genTxtDialog.title" width="1000px">
            <template #header>
                <div class="mr-2" style="display: flex; justify-content: flex-end">
                    <el-button id="copyValue" @click="copyGenTxt(state.genTxtDialog.txt)" icon="CopyDocument" type="success" size="small">
                        {{ t('db.oneClickCopy') }}
                    </el-button>
                </div>
            </template>
            <el-input v-model="state.genTxtDialog.txt" type="textarea" :rows="20" />
        </el-dialog>

        <DbTableDataForm
            v-if="state.tableDataFormDialog.visible"
            :db-inst="getNowDbInst()"
            :db-name="db"
            :columns="columns!"
            :title="state.tableDataFormDialog.title"
            :table-name="table"
            v-model:visible="state.tableDataFormDialog.visible"
            v-model="state.tableDataFormDialog.data"
            @submit-success="changeUpdatedField"
        />

        <DbTableRowDetail
            v-model:visible="state.rowDetail.visible"
            :columns="columns ?? []"
            :db-type="state.dbType"
            :row="state.rowDetail.row"
            :title="state.table ? `'${state.table}' ${t('db.rowDetail')}` : t('db.rowDetail')"
        />

        <contextmenu :dropdown="state.contextmenu.dropdown" :items="state.contextmenu.items" ref="contextmenuRef" />
    </div>
</template>

<script lang="ts" setup>
import { copyToClipboard } from '@/common/utils/string';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu';
import SvgIcon from '@/components/svg-icon/index.vue';
import { VirtualTable } from '@/components/virtual-table';
import type { VirtualTableColumn } from '@/components/virtual-table/adapters';
import { DbInst, DbThemeConfig } from '@/views/ops/db/db';
import { useIntervalFn, useStorage } from '@vueuse/core';
import { computed, onBeforeUnmount, onMounted, reactive, ref, toRefs, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Msg } from '../../../../hooks/useI18n';
import { ColumnTypeSubscript, DataType, DbDialect, getDbDialect } from '../dialect/index';
import type { ColumnMetadata, TableColumnDef, TableExportStrategy } from '../types';
import ColumnValueInput from '../widgets/ColumnValueInput.vue';
import { isBinaryColumnType } from '../widgets/binaryValue';
import DbTableDataForm from './DbTableDataForm.vue';
import DbTableRowDetail from './DbTableRowDetail.vue';
import DbTableDataHeader from './DbTableDataHeader.vue';
import type { ColumnSort, SortAction } from './sortModel';
import { applySort } from './sortModel';
import { useTableSelection } from './composables/useTableSelection';
import { useTableEdit } from './composables/useTableEdit';
import { useTableExport } from './composables/useTableExport';

const { t } = useI18n();

/**
 * 事件契约（必须用类型式声明）
 *
 * 这里曾是数组式 `defineEmits(['changeUpdatedField', ...])`，payload 不进类型检查，
 * 于是重构时漏传参数只表现为「工具条的提交/取消按钮不见了」，编译与测试都不报错。
 * 改成类型式后，漏参或父级签名不符会直接被 vue-tsc 拦下。
 */
const emits = defineEmits<{
    /** 待提交变更集合变化，父级据此显隐工具条的「提交/取消」 */
    changeUpdatedField: [hasUpdatedFields: boolean];
    /** 按主键删除成功，回传被删行 */
    dataDelete: [deleteDatas: Record<string, unknown>[]];
    /** 表头排序变更 */
    sortChange: [sorts: ColumnSort[]];
}>();

const props = defineProps({
    dbId: {
        type: Number,
        required: true,
    },
    db: {
        type: String,
        required: true,
    },
    table: {
        type: String,
        default: '',
    },
    readonly: {
        type: Boolean,
        default: false,
    },
    data: {
        type: Array,
    },
    columns: {
        type: Array<TableColumnDef>,
    },
    columnMoreActions: {
        type: Array,
        default: () => ['sort', 'fixed'],
    },
    loading: {
        type: Boolean,
        default: false,
    },
    abortFn: {
        type: Function,
    },
    emptyText: {
        // 空串表示「宿主没给文案」，由模板回落到 common.empty；
        // 不写 'No Data' 这种硬编码英文默认值（展示文案必须走 i18n，且它会掩盖未传值的接线错误）
        type: String,
        default: '',
    },
    showColumnTip: {
        type: Boolean,
        default: false,
    },
    height: {
        type: String,
        default: '',
    },
    pageSize: {
        type: Number,
        default: 25,
    },
    pageNum: {
        type: Number,
        default: 1,
    },
});

// ==================== Refs ====================

const contextmenuRef = ref();
const virtualTableRef = ref<InstanceType<typeof VirtualTable>>();

// 行号列 key 常量
const rowNoColumnKey = 'tableDataRowNo';

// ==================== 状态 ====================

let dbDialect: DbDialect = null!;

const sorts = ref<ColumnSort[]>([]);

// 数据加载时间计时器
const { pause, resume } = useIntervalFn(() => {
    state.execTime += 0.1;
}, 100);

const state = reactive({
    dbId: 0,
    dbType: '',
    db: '',
    table: '',
    datas: [] as Record<string, unknown>[],
    columns: [] as VirtualTableColumn[],
    loading: false,
    execTime: 0,
    contextmenu: {
        dropdown: { x: 0, y: 0 },
        items: [] as ContextmenuItem[],
    },
    tableDataFormDialog: {
        data: {} as Record<string, unknown>,
        title: '',
        visible: false,
    },
    // 行详情：只读纵向摊开当前行，不受编辑权限限制（只读库上更需要看清值）
    rowDetail: {
        row: {} as Record<string, unknown>,
        visible: false,
    },
    genTxtDialog: {
        title: 'SQL',
        visible: false,
        txt: '',
    },
});

const { datas } = toRefs(state);
const dbConfig = useStorage('dbConfig', DbThemeConfig);

// ==================== Composables ====================

const { selectionRowsMap, isSelection, selectionRow, rowEventHandlers, rowClass, clearSelection } = useTableSelection(() => state.datas);

const {
    canEdit,
    isUpdated,
    hasUpdatedFields,
    onEnterEditMode,
    onExitEditMode: exitEdit,
    submitUpdateFields: doSubmitUpdate,
    cancelUpdateFields: doCancelUpdate,
    clearEditState,
} = useTableEdit({
    dbId: () => state.dbId,
    db: () => state.db,
    table: () => state.table,
    readonly: () => props.readonly,
});

const { executeStrategy, exportByKey, getExportStrategies, getGenStrategies } = useTableExport({
    dbId: () => state.dbId,
    db: () => state.db,
    table: () => state.table,
    datas: () => state.datas,
    columns: () => state.columns,
});

// 右键菜单项
const cmDataCopyCell = new ContextmenuItem('copyValue', 'common.copy')
    .withIcon('CopyDocument')
    .withOnClick(async (data: { rowData: Record<string, unknown>; column: { key: string } }) => {
        await copyToClipboard(data.rowData[data.column.key] as string);
    })
    .withHideFunc(() => selectionRowsMap.value.size > 1);

const cmDataDel = new ContextmenuItem('deleteData', 'common.delete')
    .withIcon('delete')
    .withOnClick(() => onDeleteData())
    .withHideFunc(() => state.table === '' || props.readonly);

const cmFormView = new ContextmenuItem('formView', 'db.formView')
    .withIcon('Document')
    .withOnClick(() => onEditRowData())
    .withHideFunc(() => state.table === '' || props.readonly);

// 行详情取菜单触发时的那一行（而不是选中集）：多选时菜单仍可用，但详情只能是一行
const cmRowDetail = new ContextmenuItem('rowDetail', 'db.rowDetail')
    .withIcon('Grid')
    .withOnClick((data: { rowData: Record<string, unknown> }) => openRowDetail(data.rowData))
    .withHideFunc(() => selectionRowsMap.value.size > 1);

/** 把导出策略翻译为菜单项：文案/图标/权限/可见性全部取自策略自描述，本组件不认识任何具体格式 */
const toStrategyMenuItem = (strategy: TableExportStrategy, onClick: () => void) => {
    const item = new ContextmenuItem(strategy.key, strategy.labelI18nKey).withOnClick(onClick);
    if (strategy.icon) {
        item.withIcon(strategy.icon);
    }
    if (strategy.permission) {
        item.withPermission(strategy.permission);
    }
    if (strategy.requireTable) {
        item.withHideFunc(() => state.table === '');
    }
    return item;
};

/** 生成类策略：对选中行执行，把返回的文本展示到弹窗 */
const onGenStrategy = async (strategy: TableExportStrategy) => {
    const txt = await executeStrategy(strategy, Array.from(selectionRowsMap.value.values()));
    if (typeof txt !== 'string') {
        return;
    }
    state.genTxtDialog.title = strategy.resultTitle ?? t(strategy.labelI18nKey);
    state.genTxtDialog.txt = txt;
    state.genTxtDialog.visible = true;
};

const cmDataGen = new ContextmenuItem('gen', 'db.gen')
    .withIcon('tickets')
    .withChildren(getGenStrategies().map((s) => toStrategyMenuItem(s, () => onGenStrategy(s))));

const cmDataExport = new ContextmenuItem('export', 'db.export')
    .withIcon('Download')
    .withChildren(getExportStrategies().map((s) => toStrategyMenuItem(s, () => exportByKey(s.key))));

// ==================== 计算属性 ====================

const showColumnActionSort = computed(() => props.columnMoreActions.includes('sort'));
const showColumnActionFixed = computed(() => props.columnMoreActions.includes('fixed'));

// ==================== Watchers ====================

watch(
    () => props.data,
    (newValue: unknown) => {
        setTableData(newValue as Record<string, unknown>[]);
    }
);

watch(
    () => props.columns,
    (newValue: TableColumnDef[] | undefined) => {
        if (newValue && newValue.length + 1 === state.columns.length) {
            for (let i = 0; i < newValue.length; i++) {
                state.columns[i + 1].hidden = !newValue[i].show;
            }
        }
    },
    { deep: true }
);

watch(
    () => props.table,
    (newValue: string) => {
        state.table = newValue;
    }
);

watch(
    () => props.loading,
    (newValue: boolean) => {
        state.loading = newValue;
        if (newValue) {
            startLoading();
        } else {
            endLoading();
        }
    }
);

// ==================== 生命周期 ====================

onMounted(() => {
    state.dbId = props.dbId;
    state.dbType = getNowDbInst().type;
    dbDialect = getDbDialect(state.dbType);
    state.db = props.db;
    state.table = props.table;
    setTableData((props.data ?? []) as Record<string, unknown>[]);

    // 同步 loading 初值：取消/报错会卸载本组件，再次执行时先清 cancelled/errorMsg 再置 loading=true，
    // 重新挂载那一刻 props.loading 已是 true，而 watch 不回调初值——不补这一下，
    // 遮罩与取消按钮会整轮丢失（页签标签转圈、表格区却看似空闲，且无法取消）。
    // watch 已在挂载前回调过则 state.loading 已同步，不重复启动计时器
    if (props.loading && !state.loading) {
        state.loading = true;
        startLoading();
    }
});

onBeforeUnmount(() => {
    endLoading();
});

// ==================== 数据与列管理 ====================

const setTableData = (datas: Record<string, unknown>[]) => {
    virtualTableRef.value?.scrollTo({ scrollLeft: 0, scrollTop: 0 });
    clearSelection();
    clearEditState();
    state.datas = datas;
    setTableColumns(props.columns ?? []);
};

const setTableColumns = (columns: TableColumnDef[]) => {
    state.columns = columns.map((x: TableColumnDef) => {
        const columnName = x.columnName;
        const dataType = dbDialect.getDataType(x.columnType ?? '');
        const dataTypeSubscript = ColumnTypeSubscript[dataType];
        const remark = `${x.columnType} ${x.columnComment ? ' |  ' + x.columnComment : ''}`;
        const title = x.masked ? `${columnName} [${t('db.maskedTag')}]` : columnName;
        // 单元格取值键与表头标题可能不一致（如执行结果表标题 'SQL'、数据键 'sql'），列宽须按数据键量算内容
        const dataKey = x.key ?? columnName;
        return {
            ...x,
            dataType,
            dataTypeSubscript,
            remark,
            key: dataKey,
            width: DbInst.flexColumnWidth(title, state.datas, dataKey),
            title,
            align: dataType === DataType.Number ? 'right' : 'left',
            headerClass: 'table-column',
            class: 'table-column',
            sortable: true,
            hidden: !x.show,
        };
    });
    if (state.columns.length > 0) {
        state.columns.unshift({
            title: 'No.',
            key: rowNoColumnKey,
            width: 45,
            fixed: true,
            align: 'center',
            headerClass: 'table-column',
            class: 'table-column',
        });
    }
};

// ==================== 加载控制 ====================

const startLoading = () => {
    state.execTime = 0;
    resume();
};

const endLoading = () => {
    pause();
};

// ==================== 滚动处理 ====================

let scrollLeftValue = 0;

const onScrollChange = (scroll: { scrollLeft: number; scrollTop: number }) => {
    scrollLeftValue = scroll.scrollLeft;
};

// ==================== 表头事件 ====================

const onHeaderSortChange = (sort: { key: string; order: SortAction }) => {
    // 有序列表在本组件维护（它是 UI 状态），父组件只拿到最终列表去拼 ORDER BY
    sorts.value = applySort(sorts.value, sort.key, sort.order);
    cancelUpdateFields();
    emits('sortChange', sorts.value);
};

const onHeaderFixChange = (column: VirtualTableColumn, fixed: boolean) => {
    state.columns.forEach((col) => {
        if (col.key === column.key) {
            col.fixed = fixed;
        }
    });
};

// ==================== 单元格事件 ====================

const onCellContextmenu = (event: MouseEvent, rowIndex: number, column: { key: string }, rowData: Record<string, unknown>) => {
    event.preventDefault();
    if (!isSelection(rowIndex)) {
        selectionRow(rowIndex, rowData);
    }
    const { clientX, clientY } = event;
    state.contextmenu.dropdown.x = clientX;
    state.contextmenu.dropdown.y = clientY;
    state.contextmenu.items = [cmDataCopyCell, cmRowDetail, cmDataDel, cmFormView, cmDataGen, cmDataExport];
    contextmenuRef.value?.openContextmenu({ column, rowData });
};

const onExitEditMode = (rowData: Record<string, unknown>, column: VirtualTableColumn, rowIndex = 0) => {
    exitEdit(rowData, column, rowIndex);
    changeUpdatedField();
};

// ==================== 数据操作 ====================

const onDeleteData = async () => {
    const deleteDatas = Array.from(selectionRowsMap.value.values());
    const dbInst = getNowDbInst();
    const delSql = await dbInst.genDeleteByPrimaryKeysSql(state.db, state.table, deleteDatas as Record<string, unknown>[]);
    if (!delSql) {
        // 无主键表：无法安全定位单行，禁止行内删除
        Msg.warning('db.needPkToOperate');
        return;
    }
    // 批量删除按一次原子批次提交：删到一半失败不会留下一半已删一半未删的状态
    dbInst.promptExeSql(
        state.db,
        delSql,
        undefined,
        () => {
            emits('dataDelete', deleteDatas);
        },
        true
    );
};

const onEditRowData = () => {
    const selectionDatas = Array.from(selectionRowsMap.value.values());
    if (selectionDatas.length > 1) {
        Msg.warning('db.onlySelectOneData');
        return;
    }
    state.tableDataFormDialog.data = { ...selectionDatas[0] };
    state.tableDataFormDialog.title = state.table ? `'${props.table}' ${t('db.formView')}` : t('db.formView');
    state.tableDataFormDialog.visible = true;
};

const copyGenTxt = async (txt: string) => {
    await copyToClipboard(txt);
    state.genTxtDialog.visible = false;
};

/** 打开行详情：拷一份引用而不是直接用菜单传进来的对象，避免后续刷数据时详情跟着变 */
function openRowDetail(rowData: Record<string, unknown>) {
    state.rowDetail.row = { ...rowData };
    state.rowDetail.visible = true;
}

const submitUpdateFields = async () => {
    await doSubmitUpdate(() => changeUpdatedField());
};

const cancelUpdateFields = () => {
    doCancelUpdate(() => changeUpdatedField());
};

const changeUpdatedField = () => {
    emits('changeUpdatedField', hasUpdatedFields.value);
};

const getNowDbInst = () => DbInst.getInst(state.dbId);

// ==================== 公开 API ====================

/** 激活表格，恢复滚动位置 */
const active = () => {
    setTimeout(() => virtualTableRef.value?.scrollToLeft(scrollLeftValue));
};

defineExpose({
    active,
    submitUpdateFields,
    cancelUpdateFields,
});
</script>

<style>
.db-table-data {
  height: 100%;
  display: flex;
  flex-direction: column;
}
/* 结果面板常被编辑器压到只剩一两百像素，el-empty 默认的 40px 上下留白会把说明文字顶出可视区；
   收紧留白并限高，让图标与文字在矮面板里也完整落在表头下方 */
.db-table-data__empty {
  padding: 6px 0;
  max-height: 100%;
}
.db-table-data .table-column {
  padding: 0 2px;
  font-size: var(--font-size-xs);
  border-right: var(--el-table-border);
}
.db-table-data .header-column-title {
  height: 30px;
  display: flex;
  justify-content: center;
}
.db-table-data .table-data-cell {
  width: 100%;
  height: 100%;
  line-height: 30px;
  cursor: pointer;
}
.db-table-data .data-selection {
  background-color: var(--el-table-current-row-bg-color);
}
.db-table-data .update_field_active {
  background-color: var(--el-color-success-light-3);
}
/* 类型下标 8px + info-light-3 浅灰为观感例外：勿按对比度计算值加深或放大 */
.db-table-data .column-type {
  color: var(--el-color-info-light-3);
  font-weight: bold;
  position: absolute;
  top: -7px;
  padding: 2px;
}
/* 列备注走可读 meta 档：info-light-3 压白底仅 2.1:1、暗底 2.9:1，不达 AA */
.db-table-data .header-column-comment {
  color: var(--app-text-meta);
  /* 字号降到 2xs 后行高也锚死：行盒超出表头剩余空间（44-3-22）时备注会被 overflow:hidden 切掉下半截 */
  line-height: 14px;
}
/* 两行表头：列名行收到自身行盒（22px）并留 3px 首边，使列名与备注贴成一组；
   沿用单行表头的 30px 行高会让两行之间空 9px，备注还会顶死在表头底边上 */
.db-table-data .header-stacked {
  padding-top: 3px;
}
.db-table-data .header-stacked .header-column-title {
  height: 22px;
}
/* 备注改块级：is-truncated 的 inline-block 会坐在基线上，额外撑出一段行前导，两行间距就压不下去 */
.db-table-data .header-stacked .header-column-comment {
  display: block;
}
.db-table-data .column-right {
  position: absolute;
  top: 2px;
  right: 0;
  padding: 2px;
  display: flex;
  align-items: center;
}
.db-table-data .column-actions-trigger {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  cursor: pointer;
}
.db-table-data .column-actions-trigger:hover {
  background-color: var(--el-fill-color-light);
}
.db-table-data .column-sort-order {
  font-size: var(--font-size-xs);
  line-height: 16px;
  color: var(--el-color-primary);
}
.db-table-data .column-more-icon {
  opacity: 0;
  transition: opacity 0.2s;
}
.db-table-data .column-more-icon-visible {
  opacity: 1 !important;
}
</style>
