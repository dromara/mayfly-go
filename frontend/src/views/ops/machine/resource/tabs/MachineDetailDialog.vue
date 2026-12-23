<template>
    <el-dialog v-model="dialogVisible" :title="$t('common.detail')" width="600px" :destroy-on-close="true">
        <el-descriptions v-loading="loading" :column="3" border label-width="90">
            <el-descriptions-item :span="1" :label="$t('common.code')">{{ machineDetail.code }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.name')">{{ machineDetail.name }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('machine.protocol')">{{ machineDetail.variant }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('tag.relateTag')"><TagCodePath :code="machineDetail.code" /></el-descriptions-item>

            <el-descriptions-item :span="2" label="IP">{{ machineDetail.host }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('machine.port')">{{ machineDetail.port }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('common.remark')">{{ machineDetail.remark }}</el-descriptions-item>

            <el-descriptions-item :span="1" :label="$t('machine.sshTunnel')">
                {{ machineDetail.sshTunnelMachineCode ? $t('common.yes') : $t('common.no') }}
            </el-descriptions-item>
            <el-descriptions-item :span="2" :label="$t('machine.terminalPlayback')">
                {{ (machineDetail.extra?.enableRecorder ?? machineDetail.enableRecorder) == 1 ? $t('common.yes') : $t('common.no') }}
            </el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.createTime')">{{ formatDate(machineDetail.createTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.creator')">{{ machineDetail.creator }}</el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.updateTime')">{{ formatDate(machineDetail.updateTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.modifier')">{{ machineDetail.modifier }}</el-descriptions-item>
        </el-descriptions>
    </el-dialog>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { TagCodePath } from '@/views/ops/component/ui';
import { ref, watch } from 'vue';
import { resourceApi } from '@/views/ops/resource';
import type { MachineVO } from '../../types';
import type { ResourceVO } from '@/views/ops/resource';

const props = defineProps({
    code: {
        type: String,
        required: true,
    },
});

const dialogVisible = defineModel<boolean>('visible', { default: false });
const loading = ref(false);
const machineDetail = ref<ResourceVO & Partial<MachineVO>>({} as ResourceVO & Partial<MachineVO>);

let detailSeq = 0;

const getMachineDetail = async () => {
    const seq = ++detailSeq;
    try {
        machineDetail.value = {} as ResourceVO & Partial<MachineVO>;
        loading.value = true;
        const detail = await resourceApi.detail.request({ code: props.code });
        if (seq === detailSeq) {
            machineDetail.value = detail;
        }
    } catch {
        // 失败原因由统一请求层 toast，避免未处理的 Promise rejection
    } finally {
        if (seq === detailSeq) {
            loading.value = false;
        }
    }
};

// 监听 visible 变化，打开时加载数据
watch(
    dialogVisible,
    (val: boolean) => {
        if (val) {
            void getMachineDetail();
        }
    },
    { immediate: true }
);
</script>
