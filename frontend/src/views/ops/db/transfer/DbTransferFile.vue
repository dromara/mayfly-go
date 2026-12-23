<template>
    <div class="db-transfer-file">
        <el-dialog
            :title="title"
            v-model="dialogVisible"
            :close-on-click-modal="false"
            :destroy-on-close="true"
            body-class="h-[65vh]"
            width="1000px"
        >
            <data-table
                ref="dataTableRef"
                v-model:query-form="state.query"
                :page-api="dbTransferApi.dbTransferFileList"
                :lazy="true"
                :show-selection="true"
                v-model:selection-data="state.selectionData"
                :columns="columns"
                :card="false"
            >
                <template #tableHeader>
                    <el-button v-auth="perms.del" :disabled="state.selectionData.length < 1" @click="onDel()" type="danger" icon="delete">
                        {{ $t('common.delete') }}
                    </el-button>
                </template>

                <template #fileKey="{ data }">
                    <!-- 导出文件是整库明文产物，服务端已标为私有：下载只能走本模块带 db:transfer:files:down 权限码的入口；文件名/大小由 FileInfo 组件按 fileKey 查询回显 -->
                    <FileInfo
                        :fileKey="data.fileKey"
                        :download-url="buildTransferFileDownloadUrl(data.id)"
                        show-file-size
                        :canDownload="actionBtns[perms.down] && data.status === 2"
                    />
                </template>

                <template #fileDbType="{ data }">
                    <span>
                        <SvgIcon :name="getDbDialect(data.fileDbType).getInfo().icon" :size="18" />
                        {{ data.fileDbType }}
                    </span>
                </template>

                <!-- 行内操作由表格统一渲染（见 actionColumn.setActions），列宽与按钮同源 -->
            </data-table>
        </el-dialog>

        <el-dialog :title="state.runDialog.title" v-model="state.runDialog.visible" :destroy-on-close="true" width="600px">
            <auto-form ref="runFormRef" v-model="state.runDialog.runForm" :items="runFormItems" label-width="auto">
                <template #dbType>
                    <span>
                        <SvgIcon :name="getDbDialect(state.runDialog.runForm.dbType).getInfo().icon" :size="18" />
                        {{ state.runDialog.runForm.dbType }}
                    </span>
                </template>
                <template #targetDbCode>
                    <db-select-tree
                        v-model:db-code="state.runDialog.runForm.targetDbCode"
                        v-model:db-name="state.runDialog.runForm.targetDbName"
                        v-model:db-type="state.runDialog.runForm.targetDbType"
                        @select-db="state.runDialog.onSelectRunTargetDb"
                    />
                </template>
            </auto-form>

            <template #footer>
                <el-button @click="state.runDialog.onCancel()">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="state.runDialog.loading" @click="state.runDialog.onConfirm">{{ $t('common.confirm') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { Rules } from '@/common/rule';
import { getClientId } from '@/common/utils/storage';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { hasPerms } from '@/components/auth/auth';
import FileInfo from '@/components/file/FileInfo.vue';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { Msg, useI18nDeleteConfirm, useI18nFormValidate } from '@/hooks/useI18n';
import DbSelectTree from '@/views/ops/db/widgets/DbSelectTree.vue';
import { getDbDialect } from '@/views/ops/db/dialect';
import { dbTransferApi, buildTransferFileDownloadUrl } from '@/views/ops/db/transfer/api';
import { DbTransferFileStatusEnum } from '@/views/ops/db/transfer/enums';
import { onMounted, nextTick, reactive, ref, useTemplateRef, watch, type PropType } from 'vue';
import { useI18n } from 'vue-i18n';
import type { DbTransferTaskListVO, DbNodeParams, DbTransferFile } from '../types';

interface RunForm {
    id: number;
    dbType: string;
    clientId: string;
    targetDbCode: string;
    targetDbName: string;
    targetDbType: string;
}

/** 运行表单初值（打开/取消弹窗均重置回该形状，避免残留上一次的目标库选择） */
const initialRunForm = (): RunForm => ({
    id: 0,
    dbType: '',
    clientId: '',
    targetDbCode: '',
    targetDbName: '',
    targetDbType: '',
});

const { t } = useI18n();

const props = defineProps({
    data: {
        type: Object as PropType<DbTransferTaskListVO | null>,
    },
    title: {
        type: String,
    },
});

const dialogVisible = defineModel<boolean>('visible', { default: false });

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const columns = ref([
    TableColumn.new('fileKey', 'db.file').setMinWidth(280).isSlot(),
    TableColumn.new('createTime', 'db.execTime').setMinWidth(180).isTime(),
    TableColumn.new('fileDbType', 'db.fileDbType').setMinWidth(90).isSlot(),
    TableColumn.new('status', 'common.status').typeTag(DbTransferFileStatusEnum),
]);

const perms = {
    del: 'db:transfer:files:del',
    down: 'db:transfer:files:down',
    run: 'db:transfer:files:run',
};

const actionBtns = hasPerms([perms.del, perms.down, perms.run]);

const actionColumn = TableColumn.new('action', 'common.operation').fixedRight().alignCenter().setActions<DbTransferFile>([
    {
        key: 'restore',
        label: 'db.restoreToDb',
        type: 'primary',
        perm: perms.run,
        show: (row) => row.status === DbTransferFileStatusEnum.Success.value,
        onClick: (row) => onOpenRun(row),
    },
]);

onMounted(() => {
    // 无恢复权限时整列不加入：该列没别的按钮，留一列空「操作」只是噪声
    if (actionBtns[perms.run]) {
        columns.value.push(actionColumn);
    }
});

const runFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('runFormRef');

/** 运行弹窗表单声明（dbType 仅展示文件库类型，targetDbCode 走 custom 插槽选择目标库） */
const runFormItems: AutoFormItem[] = [
    { prop: 'dbType', label: 'db.dbFileType', type: 'custom' },
    { prop: 'targetDbCode', label: 'db.targetDb', type: 'custom', rules: [Rules.requiredSelect('db.targetDb')] },
];

const state = reactive({
    query: {
        taskId: props.data?.id,
        name: null,
        pageNum: 1,
        pageSize: 10,
    },
    runDialog: {
        title: t('db.transferFileRunDialogTitle'),
        visible: false,
        runForm: initialRunForm(),
        loading: false,
        onCancel: function () {
            state.runDialog.visible = false;
            state.runDialog.runForm = initialRunForm();
        },
        onConfirm: async function () {
            if (state.runDialog.loading) return;
            try {
                await useI18nFormValidate(runFormRef);
            } catch {
                return;
            }
            if (state.runDialog.runForm.targetDbType !== state.runDialog.runForm.dbType) {
                Msg.warning('db.targetDbTypeSelectError', { dbType: state.runDialog.runForm.dbType });
                return false;
            }
            state.runDialog.loading = true;
            try {
                state.runDialog.runForm.clientId = getClientId();
                await dbTransferApi.dbTransferFileRun.request(state.runDialog.runForm);
                Msg.operateSuccess();
                state.runDialog.onCancel();
                await search();
            } catch {
                /* 请求层已提示 */
            } finally {
                state.runDialog.loading = false;
            }
        },
        onSelectRunTargetDb: function (params: DbNodeParams) {
            if ((params.type ?? '') !== state.runDialog.runForm.dbType) {
                Msg.warning('db.targetDbTypeSelectError', { dbType: state.runDialog.runForm.dbType });
            }
        },
    },
    selectionData: [] as DbTransferFile[], // 选中的数据
});

const search = async () => {
    void dataTableRef.value?.search();
};

const onDel = async function () {
    try {
        if (!(await useI18nDeleteConfirm(state.selectionData.map((x: DbTransferFile) => x.fileKey).join('、')))) {
            return;
        }
        await dbTransferApi.dbTransferFileDel.request({ fileId: state.selectionData.map((x: DbTransferFile) => x.id).join(',') });
        Msg.deleteSuccess();
        await search();
    } catch {
        /* 请求层已提示 */
    }
};

// 运行sql，弹出选择需要运行的库，默认运行当前数据库，需要保证数据库类型与sql文件一致
const onOpenRun = function (data: DbTransferFile) {
    state.runDialog.runForm = { ...initialRunForm(), id: data.id, dbType: data.fileDbType };
    state.runDialog.visible = true;
};

watch(dialogVisible, async (newValue: boolean) => {
    if (!newValue) {
        return;
    }
    state.query.taskId = props.data?.id || 0;
    state.query.pageNum = 1;
    state.query.pageSize = 10;
    // destroy-on-close 下 DataTable 随弹窗重建且 lazy 不自动查：等挂载后再触发首次查询
    await nextTick();
    await search();
});
</script>
