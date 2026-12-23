<template>
    <!-- 与「运行状态」单元格同口径：刷新中保留上一次读数并淡出，不跟着列表刷新抹成 '-' -->
    <span v-if="failed || !value?.fSInfos?.length">-</span>
    <div v-else :class="{ 'opacity-60': loading }">
        <el-row v-for="(i, idx) in value.fSInfos.slice(0, 2)" :key="i.mountPoint">
            <el-text class="text-xs" size="small" :class="usageClass(Number(i.free ?? 0), Number(i.used ?? 0) + Number(i.free ?? 0))">
                {{ i.mountPoint }} => {{ formatByteSize(Number(i.free ?? 0), 0) }}/{{ formatByteSize(Number(i.used ?? 0) + Number(i.free ?? 0), 0) }}
            </el-text>

            <!-- 展示剩余的磁盘信息 -->
            <el-popover v-if="value.fSInfos.length > 2 && idx == 1" :show-after="300" placement="top-start" width="230" trigger="hover">
                <template #reference>
                    <SvgIcon class="mt-1 ml-1" color="var(--el-color-primary)" name="MoreFilled" />
                </template>
                <el-row v-for="i in value.fSInfos.slice(2)" :key="i.mountPoint">
                    <el-text class="text-xs" size="small" :class="usageClass(Number(i.free ?? 0), Number(i.used ?? 0) + Number(i.free ?? 0))">
                        {{ i.mountPoint }} => {{ formatByteSize(Number(i.free ?? 0), 0) }}/{{ formatByteSize(Number(i.used ?? 0) + Number(i.free ?? 0), 0) }}
                    </el-text>
                </el-row>
            </el-popover>
        </el-row>
    </div>
</template>

<script lang="ts" setup>
import { formatByteSize } from '@/common/utils/format';
import type { MachineStats } from '../types';
import type { ResourceVO } from '@/views/ops/resource';
import { usageClass } from '../health';

/** 机器列表运行态「磁盘」单元格（数据来自 liveColumns 统一按 code 批量取数） */
defineProps<{
    row?: ResourceVO;
    value?: MachineStats;
    loading?: boolean;
    failed?: boolean;
}>();
</script>
