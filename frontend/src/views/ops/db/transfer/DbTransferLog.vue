<template>
    <div class="db-transfer-logs">
        <el-dialog v-model="dialogVisible" :before-close="cancel" :destroy-on-close="false" width="1200px">
            <template #header>
                <span class="mr-2">{{ $t('db.log') }}</span>
                <el-switch v-model="realTime" @change="watchPolling" inline-prompt :active-text="$t('db.realTime')" :inactive-text="$t('db.noRealTime')" />
                <el-button @click="search" icon="Refresh" circle size="small" :loading="realTime" class="ml-2"></el-button>
            </template>

            <data-table
                ref="logTableRef"
                :page-api="dbTransferApi.dbTransferTaskLogs"
                v-model:query-form="query"
                :tool-button="false"
                :columns="columns"
                size="small"
                :card="false"
            >
                <template #durationMs="{ data }">
                    <span :class="{ 'text-destructive-readable': data.durationMs > 30000 }">{{ data.durationMs ? formatDurationMs(data.durationMs) : '-' }}</span>
                </template>
                <template #runLog="{ data }">
                    <el-button type="primary" link size="small" @click="showRunLog(data)">
                        {{ $t('db.transferRunLog') }}
                    </el-button>
                </template>
            </data-table>

            <!-- 运行日志弹窗（使用通用 LogViewer） -->
            <el-dialog v-model="runLogVisible" :title="$t('db.transferRunLog')" width="900px" :destroy-on-close="true" @close="runLogUserClosed = true">
                <LogViewer
                    v-if="runLogLines.length > 0 || runLogLoading"
                    :lines="runLogLines"
                    :loading="runLogLoading"
                    :finished="!state.realTime"
                    :total-lines="runLogLines.length"
                    :theme="runLogTheme"
                    style="height: 500px"
                    @download="downloadRunLog"
                />
                <el-empty v-else :description="$t('db.transferRunLogEmpty')" />
            </el-dialog>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { reactive, ref, toRefs, watch, nextTick, useTemplateRef } from 'vue';

import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { LogViewer } from '@/components/log-viewer';
import { useDbRunLog } from '@/views/ops/db/core/useDbRunLog';
import { useLogPolling } from '@/views/ops/db/core/useLogPolling';
import { dbTransferApi } from '@/views/ops/db/transfer/api';
import { DbTransferLogStatusEnum, DbTransferLogPurposeEnum } from '@/views/ops/db/transfer/enums';
import type { DbTransferLogListVO } from '@/views/ops/db/types';
import { formatDurationMs } from '@/common/utils/format';

const props = defineProps({
    taskId: {
        type: Number,
    },
    running: {
        type: Boolean,
        default: false,
    },
});

const dialogVisible = defineModel<boolean>('visible', { default: false });

const columns = ref([
    TableColumn.new('purpose', 'db.transferPurpose').alignCenter().typeTag(DbTransferLogPurposeEnum).setMinWidth(90),
    TableColumn.new('status', 'common.status').alignCenter().typeTag(DbTransferLogStatusEnum).setMinWidth(80),
    TableColumn.new('createTime', 'db.execTime').alignCenter().isTime().setMinWidth(160),
    TableColumn.new('durationMs', 'db.transferDuration').alignCenter().isSlot().setMinWidth(100),
    TableColumn.new('totalRows', 'db.transferTotalRows').alignCenter().setMinWidth(100),
    TableColumn.new('tableCount', 'db.transferTableCount').alignCenter().setMinWidth(90),
    // 目标文件名只在导出文件类执行里有值；错误信息只在失败执行里有值，两者均靠 tooltip 展示全文
    TableColumn.new('targetFile', 'db.transferTargetFile').setMinWidth(160),
    TableColumn.new('errText', 'db.errText').setMinWidth(160),
    TableColumn.new('runLog', 'db.transferRunLog').alignCenter().isSlot().setMinWidth(100),
]);

// 用户是否手动关闭过运行日志弹窗
const runLogUserClosed = ref(false);

const {
    runLogVisible,
    runLogLoading,
    runLogLines,
    runLogTheme,
    loadRunLog,
    downloadRunLog,
    showRunLog: openRunLog,
} = useDbRunLog({
    fetchRunLog: async (logId) => (await dbTransferApi.dbTransferTaskLogRun.request({ logId }))?.runLog,
    downloadPrefix: 'transfer-run-log',
});

const showRunLog = (data: DbTransferLogListVO) => {
    runLogUserClosed.value = false; // 用户主动打开，重置关闭标记
    openRunLog(data);
};

watch(dialogVisible, (newValue) => {
    if (!newValue) {
        watchPolling(false);
        return;
    }

    // 重新打开日志弹窗时重置用户关闭标记，允许自动弹出运行日志
    runLogUserClosed.value = false;
    runLogVisible.value = false;

    state.query.taskId = props.taskId ?? 0;
    search();
    state.realTime = props.running;
    watchPolling(props.running);
});

const { watchPolling } = useLogPolling(() => {
    void search();
});

const logTableRef = useTemplateRef<{ search: () => Promise<void> }>('logTableRef');

const search = async () => {
    try {
        void logTableRef.value?.search();
        // 实时模式下，获取最新一条执行日志的运行日志内容并自动更新展示
        if (state.realTime && state.query.taskId) {
            const res = await dbTransferApi.dbTransferTaskLogs.request({
                taskId: state.query.taskId,
                pageNum: 1,
                pageSize: 1,
            });
            if (res?.list?.length > 0) {
                const latestLog = res.list[0];
                // 用户未手动关闭过运行日志弹窗时，按需拉取最新日志的运行内容，有内容则自动弹出
                if (!runLogUserClosed.value && (await loadRunLog(latestLog.id))) {
                    if (!runLogVisible.value) {
                        nextTick(() => {
                            runLogVisible.value = true;
                        });
                    }
                }
                // 任务已完成（status 为成功或失败），停止实时模式并关闭运行日志弹窗
                if (latestLog.status === DbTransferLogStatusEnum.Success.value || latestLog.status === DbTransferLogStatusEnum.Fail.value) {
                    state.realTime = false;
                    watchPolling(false);
                    runLogVisible.value = false;
                    // 任务完成后刷新列表以显示最新状态和数据
                    void logTableRef.value?.search();
                }
            }
        }
    } catch {
        /* 请求层已提示 */
    }
};

const emit = defineEmits<{
    cancel: [];
}>();
const cancel = () => {
    dialogVisible.value = false;
    emit('cancel');
    watchPolling(false);
};

const state = reactive({
    realTime: props.running,
    query: {
        taskId: 0,
        pageNum: 1,
        pageSize: 0,
    },
});

const { query, realTime } = toRefs(state);
</script>
