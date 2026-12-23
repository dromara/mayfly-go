<template>
    <div class="w-full py-1">
        <!-- 路径行：统一走 NotificationPathRow（auto-fold + 裁切兜底），长路径不得把通知面板撑出横向滚动条 -->
        <NotificationPathRow :code="progress.authCertName" />

        <!-- 文件路径 -->
        <div v-if="progress.path" class="mb-3 px-1">
            <span class="text-xs text-muted-foreground truncate block" :title="progress.path">
                {{ progress.path }}
            </span>
        </div>

        <!-- 文件名 -->
        <div class="flex items-center gap-2 mb-2">
            <SvgIcon name="Document" :size="16" class="text-primary flex-shrink-0" />
            <span class="flex-1 text-sm font-semibold text-gray-700 dark:text-gray-200 truncate" :title="progress.filename">
                {{ progress.filename }}
            </span>
            <!-- 取消按钮：仅上传中可取消，终态后按钮必须失效 -->
            <el-button
                v-if="progress.status === 'uploading'"
                type="danger"
                size="small"
                text
                :loading="cancelLoading"
                @click="handleCancel"
            >
                <SvgIcon name="Close" :size="14" />
                {{ $t('common.cancel') }}
            </el-button>
        </div>

        <!-- 进度条 -->
        <div class="flex items-center gap-2 mb-3">
            <div class="flex-1">
                <el-progress :percentage="percent" :status="progressStatus" :stroke-width="10" :show-text="false" />
            </div>
            <span class="text-sm font-bold text-primary min-w-[45px] text-right"> {{ percent }}% </span>
        </div>

        <!-- 详细信息 -->
        <!-- 辅助指标走 2xs 微型档：xs 与上方文件名同为可读正文档，三项并排时既抢层次又会把标签挤到断字换行。 -->
        <!-- 整组 nowrap + 可收缩换行：放不下时整组下移，禁止「总大/小」这类词中断行 -->
        <div class="bg-gray-50 dark:bg-gray-800 rounded-md px-3 py-2">
            <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-2xs">
                <span class="flex items-center gap-1 shrink-0 whitespace-nowrap text-gray-600 dark:text-muted-foreground">
                    <SvgIcon name="Files" :size="12" />
                    {{ $t('components.terminal.machineFileUpload.totalSize') }}
                    <span class="font-mono font-medium text-gray-800 dark:text-gray-200">
                        {{ formatByteSize(progress.totalSize) }}
                    </span>
                </span>

                <span class="flex items-center gap-1 shrink-0 whitespace-nowrap text-gray-600 dark:text-muted-foreground">
                    <SvgIcon name="Upload" :size="12" />
                    {{ $t('components.terminal.machineFileUpload.uploaded') }}
                    <span class="font-mono font-medium text-gray-800 dark:text-gray-200">
                        {{ formatByteSize(progress.uploadedSize) }}
                    </span>
                </span>

                <span class="flex items-center gap-1 shrink-0 whitespace-nowrap text-gray-600 dark:text-muted-foreground">
                    <SvgIcon name="Odometer" :size="12" />
                    {{ $t('components.terminal.machineFileUpload.speed') }}
                    <span class="font-mono font-medium text-primary">
                        {{ speed }}
                    </span>
                </span>
            </div>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { formatByteSize } from '@/common/utils/format';
import NotificationPathRow from '../NotificationPathRow.vue';
import { computed, ref, watch } from 'vue';
import type { FileUploadProgress } from './machine-file-upload-progress';

const cancelLoading = ref(false);

interface Props {
    progress?: FileUploadProgress;
    onCancel?: () => void;
}

const props = withDefaults(defineProps<Props>(), {
    progress: () => ({
        authCertName: '',
        path: '',
        filename: '',
        uploadedSize: 0,
        totalSize: 0,
        status: 'uploading',
        timestamp: 0,
    }),
    onCancel: undefined,
});

const progressStatus = computed(() => {
    if (props.progress.status === 'complete') {
        return 'success';
    } else if (props.progress.status === 'error') {
        return 'danger';
    } else {
        return 'primary';
    }
});

// 计算百分比：总量未知（0）时保持 0%，不能出现除零产生的 NaN
const percent = computed(() => {
    const total = props.progress.totalSize;
    const uploaded = props.progress.uploadedSize;
    if (!Number.isFinite(total) || total <= 0 || !Number.isFinite(uploaded) || uploaded <= 0) {
        return 0;
    }
    return Math.min(100, Math.floor((uploaded / total) * 100));
});

/**
 * 计算速度
 *
 * 速度依赖「相邻两次进度快照」的时间差与字节差，所以必须用 watch 记录上一次快照，
 * 不能在 computed 里写状态（computed 的重算时机由依赖决定，写入 ref 会造成读到半更新值）。
 */
const speed = ref('0 B/s');
let lastTimestamp = 0;
let lastUploadedSize = 0;

watch(
    () => [props.progress.timestamp, props.progress.uploadedSize] as const,
    ([timestamp, uploadedSize]) => {
        if (!timestamp || !uploadedSize) {
            return;
        }
        // 首次更新只记录基线，没有时间差无法算速度
        if (lastTimestamp === 0) {
            lastTimestamp = timestamp;
            lastUploadedSize = uploadedSize;
            return;
        }

        const timeDiff = (timestamp - lastTimestamp) / 1000;
        const sizeDiff = uploadedSize - lastUploadedSize;
        lastTimestamp = timestamp;
        lastUploadedSize = uploadedSize;

        if (timeDiff <= 0 || sizeDiff < 0) {
            return;
        }
        speed.value = `${formatByteSize(sizeDiff / timeDiff)}/s`;
    },
    { immediate: true }
);

// 处理取消上传
const handleCancel = () => {
    if (!props.onCancel || cancelLoading.value) return;
    cancelLoading.value = true;
    try {
        props.onCancel();
    } catch (error) {
        console.error('cancel upload failed:', error);
    } finally {
        // onCancel 为同步触发；无 aborter 或状态未变化时也要复位，避免按钮永久 loading
        cancelLoading.value = false;
    }
};
</script>
