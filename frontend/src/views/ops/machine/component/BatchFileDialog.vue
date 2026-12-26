<template>
    <el-dialog v-model="visible" :title="$t('machine.batchFile')" width="720px" :close-on-click-modal="false" destroy-on-close>
        <BatchMachineTags :machines="machines" />

        <div class="mb-2 flex items-center gap-2">
            <el-upload action="#" :auto-upload="false" :limit="1" :show-file-list="false" :on-change="onFileChange" :disabled="running">
                <el-button icon="upload" plain :disabled="running">{{ $t('machine.selectFile') }}</el-button>
            </el-upload>
            <span class="text-sm">{{ file ? file.name : $t('machine.noFileSelected') }}</span>
        </div>

        <el-input v-model="remotePath" :disabled="running" :placeholder="$t('machine.remotePathPlaceholder')" class="mb-1" />
        <div class="mt-1 text-xs text-muted-foreground">{{ $t('machine.batchFileTips') }}</div>

        <div class="mt-2">
            <el-button type="primary" :disabled="!file || !remotePath.trim()" :loading="running" @click="onDispatch">
                {{ $t('machine.dispatchFile') }}
            </el-button>
        </div>

        <template v-if="results.length">
            <el-divider content-position="left">{{ $t('machine.execResult') }}</el-divider>
            <BatchResultTable :results="results">
                <template #between>
                    <el-table-column :label="$t('machine.size')" width="100">
                        <template #default="{ row }">{{ row.success ? formatByteSize(row.bytes) : '-' }}</template>
                    </el-table-column>
                </template>
                <template #trailing>
                    <el-table-column :label="$t('machine.errorReason')" min-width="160" show-overflow-tooltip>
                        <template #default="{ row }">{{ row.error || '-' }}</template>
                    </el-table-column>
                </template>
            </BatchResultTable>
        </template>
    </el-dialog>
</template>

<script lang="ts" setup>
import { ref, watch } from 'vue';
import { formatByteSize } from '@/common/utils/format';
import { Msg } from '@/hooks/useI18n';
import { batchFileApi, uploadFileToStore } from '../api';
import type { BatchFileResult, BatchTargetMachine } from '../types';
import BatchMachineTags from './BatchMachineTags.vue';
import BatchResultTable from './BatchResultTable.vue';
import type { UploadFile } from 'element-plus';

const props = defineProps({
    /** 已选中的机器列表（打开对话框时由父组件传入） */
    machines: { type: Array as () => BatchTargetMachine[], default: () => [] },
});

const visible = defineModel<boolean>('visible', { default: false });

const file = ref<File | null>(null);
const remotePath = ref('');
const running = ref(false);
const results = ref<BatchFileResult[]>([]);

// 每次打开重置上次结果与所选文件（选中机器可能已变化）
watch(visible, (val) => {
    if (val) {
        results.value = [];
        file.value = null;
    }
});

const onFileChange = (uploadFile: UploadFile) => {
    file.value = uploadFile.raw ?? null;
};

const onDispatch = async () => {
    if (!file.value || !remotePath.value.trim()) return;
    running.value = true;
    try {
        // 先上传到平台文件服务得到 fileKey，再逐台分发（reader 单次消费，必须落库中转）
        const fileKey = await uploadFileToStore(file.value);
        results.value = await batchFileApi.dispatch.request(
            {
                machineCodes: props.machines.map((m) => m.code),
                fileKey,
                remotePath: remotePath.value,
            },
            { silentError: true }
        );
    } catch (e) {
        Msg.error(e instanceof Error && e.message ? e.message : String(e));
    } finally {
        running.value = false;
    }
};
</script>
