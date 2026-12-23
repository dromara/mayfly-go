<template>
    <div class="h-full">
        <data-table
            ref="dataTableRef"
            :page-api="dbTransferApi.dbTransferTasks"
            :searchItems="searchItems"
            v-model:query-form="query"
            :show-selection="true"
            v-model:selection-data="state.selectionData"
            :columns="columns"
        >
            <template #tableHeader>
                <el-button v-auth="perms.save" type="primary" icon="plus" @click="edit(false)">{{ $t('common.create') }}</el-button>
                <el-button v-auth="perms.del" :disabled="selectionData.length < 1" @click="del()" type="danger" icon="delete">
                    {{ $t('common.delete') }}
                </el-button>
            </template>

            <template #taskName="{ data }">
                <span :class="{ 'text-destructive-readable': !data.taskName }">
                    {{ data.taskName || $t('db.pleaseSetting') }}
                </span>
            </template>
            <template #srcDb="{ data }">
                <div class="flex min-w-0 flex-col gap-[4px]">
                    <div v-if="data.srcDbCode" class="min-w-0 truncate">
                        <tag-code-path :code="data.srcDbCode" @loaded="onPathLoaded(srcDbColumn, $event)" />
                    </div>
                    <span v-else class="block truncate">{{ data.srcDbName }}</span>
                    <span class="block truncate">
                        <SvgIcon v-if="data.srcDbType" :name="getDbDialect(data.srcDbType).getInfo().icon" :size="16" />
                        {{ data.srcDbName }}
                    </span>
                </div>
            </template>
            <template #targetDb="{ data }">
                <!-- 迁移到文件没有目标库，该列展示生成 SQL 所用的方言 -->
                <el-tooltip v-if="data.mode === DbTransferModeEnum.File.value" :content="fileTargetTip(data)">
                    <span class="block truncate">
                        <SvgIcon v-if="data.targetFileDbType" :name="getDbDialect(data.targetFileDbType).getInfo().icon" :size="18" />
                        {{ fileTargetDialectName(data.targetFileDbType) }}
                    </span>
                </el-tooltip>
                <div v-else class="flex min-w-0 flex-col gap-[4px]">
                    <div v-if="data.targetDbCode" class="min-w-0 truncate">
                        <tag-code-path :code="data.targetDbCode" @loaded="onPathLoaded(targetDbColumn, $event)" />
                    </div>
                    <span v-else class="block truncate">{{ data.targetDbName }}</span>
                    <span class="block truncate">
                        <SvgIcon :name="getDbDialect(data.targetDbType).getInfo().icon" :size="16" />
                        {{ data.targetDbName }}
                    </span>
                </div>
            </template>
            <!-- 迁移范围：全部表 / N 张表（悬停看表名清单）/ 未设置，用普通文本而非 tag，避免被当成状态标签 -->
            <template #checkedKeys="{ data }">
                <span v-if="isAllTables(data.checkedKeys)" class="block truncate">{{ $t('db.allTable') }}</span>
                <span v-else-if="!transferTables(data.checkedKeys).length" class="block truncate text-destructive-readable">{{ $t('db.pleaseSetting') }}</span>
                <el-tooltip v-else :content="transferTablesTip(data.checkedKeys)">
                    <span class="block truncate">{{ $t('db.transferTablesCount', { count: transferTables(data.checkedKeys).length }) }}</span>
                </el-tooltip>
            </template>

            <template #status="{ data }">
                <span v-if="actionBtns[perms.status]">
                    <!-- status 可能存在历史非法值（如 0），归一化后展示，避免 [ElSwitch] model-value 警告 -->
                    <el-switch
                        :model-value="data.status === 1 ? 1 : -1"
                        @change="(val: string | number | boolean) => updStatus(data.id, val === 1 ? 1 : -1)"
                        inline-prompt
                        :active-text="$t('common.enable')"
                        :inactive-text="$t('common.disable')"
                        :active-value="1"
                        :inactive-value="-1"
                    />
                </span>
                <span v-else>
                    <el-tag v-if="data.status == 1" class="ml-2" type="success">{{ $t('common.enable') }}</el-tag>
                    <el-tag v-else class="ml-2" type="danger">{{ $t('common.disable') }}</el-tag>
                </span>
            </template>

            <!-- 行内操作由表格统一渲染（见 actionColumn.setActions），列宽与按钮同源 -->
        </data-table>

        <db-transfer-edit @val-change="search()" :title="editDialog.title" v-model:visible="editDialog.visible" v-model:data="editDialog.data" />
        <db-transfer-file :title="filesDialog.title" v-model:visible="filesDialog.visible" v-model:data="filesDialog.data" />

        <!-- 迁移日志历史列表 -->
        <db-transfer-log :task-id="logsDialog.taskId" :running="logsDialog.running" v-model:visible="logsDialog.visible" @cancel="search" />
    </div>
</template>

<script lang="ts" setup>
import { hasPerms } from '@/components/auth/auth';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { Msg, useI18nConfirm, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { sleep } from '@/common/utils/loading';
import { getDbDialect } from '@/views/ops/db/dialect';
import { dbTransferApi } from '@/views/ops/db/transfer/api';
import {
    DbTransferRunningStateEnum,
    DbTransferModeEnum,
    DbTransferStrategyEnum,
    DbTransferDeleteTableEnum,
    DbTransferNameCaseEnum,
} from '@/views/ops/db/transfer/enums';
import { defineAsyncComponent, onMounted, reactive, ref, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import type { DbTransferTaskListVO } from '../types';
import { TagCodePath } from '@/views/ops/component/ui';

const DbTransferEdit = defineAsyncComponent(() => import('./DbTransferEdit.vue'));
const DbTransferFile = defineAsyncComponent(() => import('./DbTransferFile.vue'));
const DbTransferLog = defineAsyncComponent(() => import('./DbTransferLog.vue'));

const { t } = useI18n();

const perms = {
    save: 'db:transfer:save',
    del: 'db:transfer:del',
    status: 'db:transfer:status',
    log: 'db:transfer:log',
    run: 'db:transfer:run',
    stop: 'db:transfer:stop',
    verify: 'db:transfer:verify',
    // 文件面板的列表与下载走同一个码（后端 GET /db/transfers/files/:taskId 即此码）；
    // 旧值 db:transfer:files 在后端无任何强制点，会让「有下载权」的角色看不到入口
    files: 'db:transfer:files:down',
};

const searchItems = [SearchItem.input('name', 'common.name')];

/** 文件迁移的 SQL 方言名；历史任务可能未配置，不能回退成某个方言的名字展示，否则会误导为目标方言 */
const fileTargetDialectName = (dbType?: string) => (dbType ? getDbDialect(dbType).getInfo().name : t('db.pleaseSetting'));

/**
 * 默认收起的列：配置类列取值多为默认值（全量、不转换、并发度 4），
 * 创建/修改两组审计信息只需常驻一组，逐列常驻会把操作列顶到屏外；
 * 需要时在右上角「表格配置」里按需勾选
 */
const optionalColumns = [
    TableColumn.new('strategy', 'db.transferStrategy').typeTag(DbTransferStrategyEnum).alignCenter(),
    TableColumn.new('deleteTable', 'db.deleteTable').typeTag(DbTransferDeleteTableEnum).alignCenter(),
    TableColumn.new('nameCase', 'db.nameCase').typeTag(DbTransferNameCaseEnum).alignCenter(),
    TableColumn.new('concurrency', 'db.concurrency').alignCenter(),
    TableColumn.new('creator', 'common.creator'),
    TableColumn.new('createTime', 'common.createTime').isTime(),
];
optionalColumns.forEach((column) => (column.show = 0));

const srcDbColumn = reactive(
    TableColumn.new('srcDb', 'db.srcDb')
        .isSlot()
        .noShowOverflowTooltip()
        .setSlotText((row: DbTransferTaskListVO) => row.srcDbName ?? '')
        .setAutoWidthLimit(600)
        .setFlexible()
);
const targetDbColumn = reactive(
    TableColumn.new('targetDb', 'db.transferTarget')
        .isSlot()
        .noShowOverflowTooltip()
        .setSlotText((row: DbTransferTaskListVO) =>
            row.mode === DbTransferModeEnum.File.value ? fileTargetDialectName(row.targetFileDbType) : (row.targetDbName ?? '')
        )
        .setAutoWidthLimit(600)
        .setFlexible()
);
const onPathLoaded = (column: TableColumn, width: number) => column.refineMinWidthByDom(width);

const columns = ref([
    // 任务名是主识别信息，参与列宽自适应（含插槽内标记占位），过长由溢出 tooltip 兼底
    TableColumn.new('taskName', 'db.taskName').isSlot(),
    TableColumn.new('mode', 'db.transferMode').typeTag(DbTransferModeEnum).alignCenter(),
    // 资源路径按稳定 dbCode 实时展示；库名作为第二行，文件模式仍展示目标方言。
    srcDbColumn,
    targetDbColumn,
    TableColumn.new('checkedKeys', 'db.transferScope').alignCenter().isSlot().setMinWidth(100).noShowOverflowTooltip(),
    // 未启用定时时该列展示“手动”，不留空白占位符，避免被当成数据缺失
    TableColumn.new('cron', 'db.cronEnabled')
        .alignCenter()
        .setFormatFunc((data: DbTransferTaskListVO) => (data.cronEnabled === 1 ? data.cron : t('db.manual'))),
    TableColumn.new('runningState', 'db.runState').typeTag(DbTransferRunningStateEnum),
    // 状态列插槽渲染定宽 el-switch（圆钮不在字段文本里，离线估算与只量溢出回填都量不到）：+20 预留圆钮占位
    TableColumn.new('status', 'common.status').isSlot().setAddWidth(20),
    TableColumn.new('modifier', 'common.modifier'),
    TableColumn.new('updateTime', 'common.updateTime').isTime(),
    ...optionalColumns,
]);

/**
 * 迁移范围展示辅助：checkedKeys 为 'all'（源库全表）或逗号分隔的表名清单
 */
const isAllTables = (checkedKeys?: string) => checkedKeys === 'all';

const transferTables = (checkedKeys?: string) => (checkedKeys ? checkedKeys.split(',').filter(Boolean) : []);

/** 表名清单提示：全库迁移时只展示前若干个，避免提示框过长 */
const transferTablesTip = (checkedKeys?: string) => {
    const tables = transferTables(checkedKeys);
    return `${tables.slice(0, 20).join('、')}${tables.length > 20 ? ' …' : ''}`;
};

/** 文件迁移的目标信息：无目标库，按生成 SQL 的方言展示；保留天数非正数时后端不会自动清理文件，故不展示该项 */
const fileTargetTip = (data: DbTransferTaskListVO) => {
    const dialect = fileTargetDialectName(data.targetFileDbType);
    if (!data.fileSaveDays || data.fileSaveDays < 1) return `${t('db.transfer2File')} · ${dialect}`;
    return `${t('db.transfer2File')} · ${dialect} · ${t('db.fileSaveDays')}: ${data.fileSaveDays}${t('db.day')}`;
};

// 该用户拥有的的操作列按钮权限
const actionBtns = hasPerms([perms.save, perms.del, perms.status, perms.log, perms.run, perms.stop, perms.verify, perms.files]);
const actionColumn = TableColumn.new('action', 'common.operation')
    .fixedRight()
    .alignCenter()
    .setActions<DbTransferTaskListVO>([
        { key: 'edit', label: 'common.edit', type: 'primary', perm: perms.save, onClick: (row) => edit(row) },
        { key: 'log', label: 'db.log', type: 'warning', perm: perms.log, onClick: (row) => onOpenLog(row) },
        {
            key: 'stop',
            label: 'db.stop',
            type: 'danger',
            perm: perms.stop,
            group: 'runState',
            show: (row) => row.runningState === DbTransferRunningStateEnum.Running.value,
            onClick: (row) => stop(row.id),
        },
        {
            key: 'run',
            label: 'db.run',
            type: 'success',
            perm: perms.run,
            group: 'runState',
            show: (row) => row.runningState !== DbTransferRunningStateEnum.Running.value && row.status === 1,
            onClick: (row) => onReRun(row),
        },
        {
            key: 'verify',
            label: 'db.verify',
            type: 'info',
            perm: perms.verify,
            group: 'mode',
            show: (row) => row.mode === 1 && row.runningState !== DbTransferRunningStateEnum.Running.value,
            onClick: (row) => onVerify(row),
        },
        { key: 'files', label: 'db.file', type: 'success', perm: perms.files, group: 'mode', show: (row) => row.mode === 2, onClick: (row) => openFiles(row) },
    ]);
const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const state = reactive({
    /**
     * 选中的数据
     */
    selectionData: [],
    /**
     * 查询条件
     */
    query: {
        name: null,
        pageNum: 1,
        pageSize: 0,
    },
    editDialog: {
        visible: false,
        data: null as DbTransferTaskListVO | null,
        title: '',
    },
    logsDialog: {
        taskId: 0,
        visible: false,
        running: false,
    },
    filesDialog: {
        title: '',
        visible: false,
        data: null as DbTransferTaskListVO | null,
    },
});

const { selectionData, query, editDialog, logsDialog, filesDialog } = toRefs(state);

onMounted(() => {
    if (Object.keys(actionBtns).length > 0) {
        columns.value.push(actionColumn);
    }
});

const search = () => {
    void dataTableRef.value?.search();
};

const edit = (data: DbTransferTaskListVO | false) => {
    if (!data) {
        state.editDialog.data = null;
        state.editDialog.title = t('db.createDbTransferDialogTitle');
    } else {
        state.editDialog.data = data;
        state.editDialog.title = t('db.editDbTransferDialogTitle');
    }
    state.editDialog.visible = true;
};

const stop = async (id: number) => {
    if (!(await useI18nConfirm('db.stopConfirm'))) {
        return;
    }
    try {
        await dbTransferApi.stopDbTransferTask.request({ taskId: id });
        Msg.operateSuccess();
    } catch {
        /* 请求层已提示 */
        return;
    }

    // 停止状态由执行协程异步收尾，单次刷新可能仍读到运行中；持续刷新到当前行确实进入停止态。
    for (let attempt = 0; attempt < 30; attempt++) {
        const table = dataTableRef.value;
        if (!table) {
            return;
        }
        await table.search();
        const row = table.getData().find((item) => item.id === id) as DbTransferTaskListVO | undefined;
        if (row?.runningState === DbTransferRunningStateEnum.Stop.value) {
            return;
        }
        await sleep(500);
    }
};

const onOpenLog = (data: DbTransferTaskListVO, running = false) => {
    // 列表行是任务 VO，主键字段为 id（此前取 data.taskId 得到 undefined，日志接口会按空 taskId 请求）
    state.logsDialog.taskId = data.id;
    state.logsDialog.visible = true;
    state.logsDialog.running = running || data.runningState === DbTransferRunningStateEnum.Running.value;
};

const onReRun = async (data: DbTransferTaskListVO) => {
    if (!(await useI18nConfirm('db.runConfirm'))) {
        return;
    }
    try {
        await dbTransferApi.runDbTransferTask.request({ taskId: data.id });
        Msg.operateSuccess();
        // 执行后弹出日志弹窗
        onOpenLog(data, true);
    } catch {
        /* 请求层已提示 */
    }
    // 延迟2秒执行，后端异步执行
    setTimeout(() => {
        search();
    }, 2000);
};

const onVerify = async (data: DbTransferTaskListVO) => {
    if (!(await useI18nConfirm('db.verifyConfirm'))) {
        return;
    }
    try {
        await dbTransferApi.verifyDbTransferTask.request({ taskId: data.id });
        Msg.operateSuccess();
        // 校验为异步任务，弹出日志弹窗查看校验报告
        onOpenLog(data, true);
    } catch {
        /* 请求层已提示 */
    }
};

const openFiles = (data: DbTransferTaskListVO) => {
    state.filesDialog.visible = true;
    state.filesDialog.title = t('db.transferFileManage');
    state.filesDialog.data = data;
};
const updStatus = async (id: number, status: 1 | -1) => {
    try {
        await dbTransferApi.updateDbTransferTaskStatus.request({ taskId: id, status });
        Msg.operateSuccess();
        search();
    } catch {
        /* 请求层已提示 */
    }
};

const del = async () => {
    try {
        if (!(await useI18nDeleteConfirm(state.selectionData.map((x: DbTransferTaskListVO) => x.taskName).join('、')))) {
            return;
        }
        await dbTransferApi.deleteDbTransferTask.request({ taskId: state.selectionData.map((x: DbTransferTaskListVO) => x.id).join(',') });
        Msg.deleteSuccess();
        search();
    } catch {
        /* 请求层已提示 */
    }
};
</script>
<style></style>
