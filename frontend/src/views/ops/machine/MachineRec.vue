<template>
    <div id="terminalRecDialog">
        <!-- 终端操作记录列表 -->
        <el-dialog
            modal-penetrable
            :modal="false"
            draggable
            :title="title"
            v-model="visible"
            :before-close="handleClose"
            :close-on-click-modal="false"
            :destroy-on-close="true"
            width="1000"
        >
            <!-- 取数时机由表格挂载驱动（destroy-on-close 保证每次打开都重建表格）：
                 不能挂 el-dialog 的 @open —— 该事件只在 modelValue 发生变化时派发，
                 资源树右键走 overlay 打开是「以可见态直接挂载」，EP dialog 走 onMounted 分支不 emit open，
                 于是请求永不发出、表格停在「假空」隐藏态，弹窗只剩一个空壳 -->
            <data-table :page-api="machineApi.termOpRecs" height="100%" v-model:query-form="query" :columns="columns" :card="false">
                <template #fileKey="{ data }">
                    <FileInfo :fileKey="data.fileKey" show-file-size />
                </template>

                <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
            </data-table>
        </el-dialog>

        <!-- 全屏终端回放 -->
        <Teleport to="body">
            <Transition name="rec-fade">
                <div v-if="playerVisible" class="rec-player-fullscreen">
                    <div class="rec-player__header">
                        <span class="rec-player__title">{{ title }}</span>
                        <el-button text @click="closePlayer">
                            <el-icon :size="18"><Close /></el-icon>
                        </el-button>
                    </div>
                    <div class="rec-player__body" ref="playerRef"></div>
                </div>
            </Transition>
        </Teleport>

        <!-- 命令记录弹窗 -->
        <el-dialog :title="$t('machine.execCmdRecord')" v-model="execCmdsDialogVisible" :destroy-on-close="true" width="760">
            <el-empty v-if="state.execCmds.length === 0" :description="$t('machine.noCmdRecord')" />
            <el-table v-else :data="state.execCmds" max-height="480" stripe size="small">
                <el-table-column prop="cmd" :label="$t('machine.cmd')" show-overflow-tooltip min-width="160px"> </el-table-column>
                <el-table-column :label="$t('machine.cmdStatus')" width="90px" align="center">
                    <template #default="scope">
                        <el-tag :type="scope.row.blocked ? 'danger' : 'success'" size="small">
                            {{ scope.row.blocked ? $t('machine.cmdBlocked') : $t('machine.cmdExecuted') }}
                        </el-tag>
                    </template>
                </el-table-column>
                <el-table-column prop="reason" :label="$t('machine.cmdBlockReason')" show-overflow-tooltip min-width="200px">
                    <template #default="scope">{{ scope.row.reason }}</template>
                </el-table-column>
                <el-table-column prop="time" :label="$t('machine.execTime')" min-width="130px" show-overflow-tooltip>
                    <template #default="scope">
                        {{ scope.row.time ? formatDate(new Date(scope.row.time * 1000)) : '-' }}
                    </template>
                </el-table-column>
            </el-table>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { toRefs, watch, ref, reactive, nextTick, onBeforeUnmount } from 'vue';
import { Close } from '@element-plus/icons-vue';
import { machineApi } from './api';
import * as AsciinemaPlayer from 'asciinema-player';
import 'asciinema-player/dist/bundle/asciinema-player.css';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { formatDate } from '@/common/utils/format';
import { getFileUrl } from '@/common/request';
import FileInfo from '@/components/file/FileInfo.vue';
import type { MachineTermOp, MachineTermOpExecCmd } from './types';

const props = defineProps({
    machineCode: { type: String },
    title: { type: String },
});

const emit = defineEmits(['cancel']);

const visible = defineModel<boolean>('visible', { default: false });

const columns = [
    TableColumn.new('creator', 'machine.operator').setMinWidth(120),
    TableColumn.new('createTime', 'machine.beginTime').isTime().setMinWidth(150),
    TableColumn.new('endTime', 'machine.endTime').isTime().setMinWidth(150),
    TableColumn.new('fileKey', 'machine.file').isSlot(),
    TableColumn.new('action', 'common.operation')
        .setActions<MachineTermOp & { playRecLoding?: boolean }>([
            { key: 'playback', label: 'machine.playback', type: 'primary', loading: (row) => !!row.playRecLoding, onClick: (row) => playRec(row) },
            { key: 'cmd', label: 'machine.cmd', type: 'primary', onClick: (row) => showExecCmds(row) },
        ])
        .fixedRight()
        .alignCenter(),
];

const playerRef = ref<HTMLElement | null>(null);
const state = reactive({
    query: {
        pageNum: 1,
        pageSize: 10,
        machineCode: '',
    },
    playerVisible: false,
    execCmdsDialogVisible: false,
    execCmds: [] as MachineTermOpExecCmd[],
});

const { query, playerVisible, execCmdsDialogVisible } = toRefs(state);

// 机器上下文只用于查询条件：弹窗标题直接取 props.title，不再复制一份 state.title
watch(
    [visible, () => props.machineCode],
    ([newVisible, newMachineId]) => {
        if (newVisible) {
            state.query.machineCode = newMachineId || '';
        }
    },
    { immediate: true }
);

const parseExecCmds = (raw?: string | null): MachineTermOpExecCmd[] => {
    if (!raw) {
        return [];
    }
    try {
        const parsed: unknown = JSON.parse(raw);
        return Array.isArray(parsed) ? (parsed as MachineTermOpExecCmd[]) : [];
    } catch {
        return [];
    }
};

const showExecCmds = (data: MachineTermOp) => {
    // 历史记录的 JSON 里没有 blocked/reason 字段，缺省按已执行处理；非法内容降级为空列表
    state.execCmds = parseExecCmds(data.execCmds);
    state.execCmdsDialogVisible = true;
};

let player: ReturnType<typeof AsciinemaPlayer.create> | null = null;

const disposePlayer = () => {
    if (player) {
        player.dispose();
        player = null;
    }
};

const playRec = async (rec: MachineTermOp & { playRecLoding?: boolean }) => {
    try {
        disposePlayer();
        rec.playRecLoding = true;
        // 播放器是盖在列表弹窗之上的全屏层（z-index 用 --z-window=9999，高于 el-dialog 的动态层级），
        // 这里绝不能再把 visible 置 false：资源树右键走 overlay 打开时，visible 变 false 会连带卸载
        // 整个组件，Teleport 里的播放器随实例一起消失，表现为「点回放毫无反应」
        state.playerVisible = true;

        // 等待 Teleport + Transition 完成 DOM 插入
        await nextTick();
        await nextTick();

        if (playerRef.value) {
            player = AsciinemaPlayer.create(getFileUrl(rec.fileKey), playerRef.value, {
                autoPlay: true,
                speed: 1.0,
                idleTimeLimit: 2,
                // fit:"both" 同时适配宽高，确保终端内容完整显示不截断
                fit: 'both',
                terminalFontSize: 14,
            });
        }
    } catch {
        disposePlayer();
        state.playerVisible = false;
    } finally {
        rec.playRecLoding = false;
    }
};

const closePlayer = () => {
    disposePlayer();
    state.playerVisible = false;
    // 列表弹窗全程未关闭（关掉它会卸载组件），收起播放器即回到列表，无需再开一次弹窗
};

onBeforeUnmount(disposePlayer);

watch(visible, (val) => {
    if (!val && state.playerVisible) {
        closePlayer();
    }
});

/**
 * 关闭取消按钮触发的事件
 */
const handleClose = () => {
    visible.value = false;
    emit('cancel');
};
</script>
<style>
#terminalRecDialog {
  overflow: hidden;
}

/* 全屏终端回放容器 */
.rec-player-fullscreen {
  position: fixed;
  inset: 0;
  z-index: var(--z-window);
  background: var(--app-player-bg);
  display: flex;
  flex-direction: column;
}

.rec-player__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 16px;
  background: var(--app-player-bg-elevated);
  color: var(--app-player-ink);
  flex-shrink: 0;
  border-bottom: 1px solid var(--app-player-border);
}

.rec-player__title {
  font-size: var(--font-size-base);
  font-weight: 500;
}

.rec-player__body {
  flex: 1;
  overflow: hidden;
  padding: 0;
  /* asciinema-player 占满容器 */
}
.rec-player__body > div {
  height: 100%;
}

/* 淡入淡出过渡 */
.rec-fade-enter-active,
.rec-fade-leave-active {
  transition: opacity 0.2s ease;
}

.rec-fade-enter-from,
.rec-fade-leave-to {
  opacity: 0;
}
</style>
