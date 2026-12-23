<template>
    <el-popover @before-enter="getMachineDetail" width="500" :title="$t('common.detail')" trigger="click">
        <template #reference>
            <el-link type="primary" class="machine-detail-link" :class="{ 'is-small': props.size == 'small' }">
                <slot>{{ props.code }}</slot>
            </el-link>
        </template>

        <el-descriptions v-loading="state.loading" :size="props.size" :column="3" border label-width="90">
            <el-descriptions-item :span="1" :label="$t('common.code')">{{ state.machineDetail.code }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.name')">{{ state.machineDetail.name }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('machine.protocol')">{{ state.machineDetail.variant }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('tag.relateTag')"><TagCodePath :code="state.machineDetail.code" /></el-descriptions-item>

            <el-descriptions-item :span="2" label="IP">{{ state.machineDetail.host }}</el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('machine.port')">{{ state.machineDetail.port }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('common.remark')">{{ state.machineDetail.remark }}</el-descriptions-item>

            <el-descriptions-item :span="1" :label="$t('machine.sshTunnel')">
                {{ state.machineDetail.sshTunnelMachineCode ? $t('common.yes') : $t('common.no') }}
            </el-descriptions-item>
            <el-descriptions-item :span="2" :label="$t('machine.terminalPlayback')">
                {{ (state.machineDetail.extra?.enableRecorder ?? state.machineDetail.enableRecorder) == 1 ? $t('common.yes') : $t('common.no') }}
            </el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.createTime')">{{ formatDate(state.machineDetail.createTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.creator')">{{ state.machineDetail.creator }}</el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.updateTime')">{{ formatDate(state.machineDetail.updateTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.modifier')">{{ state.machineDetail.modifier }}</el-descriptions-item>
        </el-descriptions>
    </el-popover>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { TagCodePath } from '@/views/ops/component/ui';
import { reactive } from 'vue';
import { resourceApi } from '@/views/ops/resource';
import type { MachineVO } from '../types';
import type { ResourceVO } from '@/views/ops/resource';

const props = defineProps({
    code: {
        type: [String],
        required: true,
    },
    size: {
        type: String,
        default: 'default',
    },
});

const state = reactive({
    loading: false,
    machineDetail: {} as ResourceVO & Partial<MachineVO>,
});

let detailSeq = 0;

const getMachineDetail = async () => {
    const seq = ++detailSeq;
    try {
        state.machineDetail = {} as ResourceVO & Partial<MachineVO>;
        state.loading = true;
        const detail = await resourceApi.detail.request({ code: props.code });
        if (seq === detailSeq) {
            state.machineDetail = detail;
        }
    } catch {
        // 失败已由统一请求层提示，详情弹层保持空态以便重试
    } finally {
        if (seq === detailSeq) {
            state.loading = false;
        }
    }
};
</script>

<style scoped>
.machine-detail-link {
    font-size: var(--font-size-base);
    vertical-align: baseline;
}
.machine-detail-link.is-small {
    font-size: var(--font-size-xs);
}
</style>
