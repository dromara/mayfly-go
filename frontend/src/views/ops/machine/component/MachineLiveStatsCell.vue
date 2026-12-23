<template>
    <!-- loading 只表示「正在刷新」：有上一次读数就继续显示（淡出提示更新中），不能抹成 '-'，
         否则每次列表刷新这两列都会空 1~2s（看起来就是页面闪一下） -->
    <span v-if="failed || !value">-</span>
    <div v-else :class="{ 'opacity-60': loading }">
        <el-row>
            <el-text size="small" class="text-xs">
                {{ $t('machine.memberInfo') }}:
                <span :class="usageClass(Number(value.memInfo?.available ?? 0), Number(value.memInfo?.total ?? 0))">
                    {{ formatByteSize(Number(value.memInfo?.available ?? 0), 1) }}/{{ formatByteSize(Number(value.memInfo?.total ?? 0), 1) }}
                </span>
            </el-text>
        </el-row>
        <el-row>
            <el-text class="text-xs" size="small">
                {{ $t('machine.cpuInfo') }}:
                <span :class="usageClass(Number(value.cpu?.idle ?? 0), 100)">{{ Number(value.cpu?.idle ?? 0).toFixed(0) }}%</span>
            </el-text>
        </el-row>
    </div>
</template>

<script lang="ts" setup>
import { formatByteSize } from '@/common/utils/format';
import type { MachineStats } from '../types';
import type { ResourceVO } from '@/views/ops/resource';
import { usageClass } from '../health';

/**
 * 机器列表运行态「运行状态」单元格：
 * 值来自 ResourceConfig.list.liveColumns 的统一批量取数（按 code），本组件只负责渲染。
 */
defineProps<{
    row?: ResourceVO;
    value?: MachineStats;
    loading?: boolean;
    failed?: boolean;
}>();
</script>
