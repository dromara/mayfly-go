<template>
    <el-dialog v-model="visible" :title="$t('machine.healthOverview')" width="1080px" :close-on-click-modal="false">
        <div class="mb-3 flex items-center justify-between gap-3">
            <div class="flex flex-wrap items-center gap-2">
                <template v-if="abnormalCount || offlineCount || unknownCount">
                    <el-tag v-if="offlineCount" type="danger" effect="dark" size="small">
                        {{ $t('machine.healthSummaryOffline', { n: offlineCount }) }}
                    </el-tag>
                    <el-tag v-if="abnormalCount" type="warning" effect="dark" size="small">
                        {{ $t('machine.healthSummaryAbnormal', { n: abnormalCount }) }}
                    </el-tag>
                    <el-tag v-if="unknownCount" type="info" effect="plain" size="small">
                        {{ $t('machine.healthSummaryUnknown', { n: unknownCount }) }}
                    </el-tag>
                </template>
                <el-tag v-else type="success" effect="plain" size="small">{{ $t('machine.healthAllOk') }}</el-tag>
            </div>
            <div class="flex shrink-0 items-center gap-3">
                <el-checkbox v-model="onlyAbnormal" size="small">{{ $t('machine.healthOnlyAbnormal') }}</el-checkbox>
                <el-button icon="refresh" circle plain size="small" @click="load" />
            </div>
        </div>

        <el-table v-loading="loading" :data="rows" size="small" stripe max-height="480">
            <!-- 命中明细走展开行：必须是 type="expand" 的列，插槽才会渲染 -->
            <el-table-column type="expand" width="44">
                <template #default="{ row }">
                    <div v-if="row.hits?.length" class="px-6 py-2">
                        <div class="mb-1 text-xs text-muted-foreground">{{ $t('machine.healthHitTip') }}</div>
                        <div v-for="(hit, i) in row.hits" :key="i" class="text-xs leading-6">
                            <el-tag size="small" effect="plain">{{ metricLabel(hit.metric) }}</el-tag>
                            <span class="ml-2 font-mono">{{ `${compareSymbol(hit.compare)} ${fmtNum(hit.threshold)}` }}</span>
                            <span class="ml-2 text-muted-foreground">{{ `→ ${fmtNum(hit.current)}` }}</span>
                            <span class="ml-3">{{ hit.ruleName }}</span>
                            <el-tag class="ml-2" size="small" :type="priorityTagType(hit.priority)" effect="light">
                                {{ priorityLabel(hit.priority) }}
                            </el-tag>
                        </div>
                    </div>
                </template>
            </el-table-column>
            <el-table-column :label="$t('machine.healthTriageColumn')" width="96" align="center">
                <template #default="{ row }">
                    <el-tag :type="triageTagType(row)" effect="light" size="small">{{ triageLabel(row) }}</el-tag>
                </template>
            </el-table-column>
            <el-table-column prop="name" :label="$t('machine.name')" min-width="120" show-overflow-tooltip />
            <el-table-column :label="$t('machine.ipAndPort')" min-width="150">
                <template #default="{ row }">
                    <span class="font-mono text-xs">{{ `${row.ip}:${row.port}` }}</span>
                </template>
            </el-table-column>
            <el-table-column :label="$t('machine.status')" width="80" align="center">
                <template #default="{ row }">
                    <el-tag :type="row.status === 1 ? 'success' : 'danger'" effect="plain" size="small">
                        {{ row.status === 1 ? $t('machine.healthOnline') : $t('machine.healthOffline') }}
                    </el-tag>
                </template>
            </el-table-column>
            <el-table-column label="CPU" min-width="150">
                <template #default="{ row }">
                    <el-progress :percentage="pct(row.cpuUsage)" :status="metricStatus(row, 'cpu_rate')" :stroke-width="10" />
                </template>
            </el-table-column>
            <el-table-column :label="$t('machine.memory')" min-width="150">
                <template #default="{ row }">
                    <el-progress :percentage="pct(row.memUsage)" :status="metricStatus(row, 'mem_rate')" :stroke-width="10" />
                </template>
            </el-table-column>
            <el-table-column :label="$t('machine.disk')" min-width="150">
                <template #default="{ row }">
                    <el-progress :percentage="pct(row.diskUsage)" :status="metricStatus(row, 'disk_usage')" :stroke-width="10" />
                </template>
            </el-table-column>
            <el-table-column :label="$t('machine.lastCollect')" min-width="170">
                <template #default="{ row }">
                    <span v-if="row.collectTime">{{ formatDate(row.collectTime) }}</span>
                    <span v-else class="text-xs text-muted-foreground">{{ $t('machine.healthNoCollection') }}</span>
                </template>
            </el-table-column>
            <el-table-column :label="$t('common.operation')" width="100" align="center" fixed="right">
                <template #default="{ row }">
                    <el-button type="primary" link @click="openTrend(row)">{{ $t('machine.healthViewTrend') }}</el-button>
                </template>
            </el-table-column>
        </el-table>
    </el-dialog>
</template>

<script lang="ts" setup>
import { computed, defineAsyncComponent, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { metricApi } from '../api';
import { formatDate } from '@/common/utils/format';
import { showResourceOpOverlay } from '@/views/ops/resource';
import {
    healthLabel,
    healthMetricStatus as metricStatus,
    healthPct as pct,
    healthRank as rank,
    healthTagType as triageTagType,
    priorityLabel as priorityLabelOf,
    priorityTagType,
} from '../health';
import type { MachineHealth } from '../types';

const MachineStatsComp = defineAsyncComponent(() => import('../MachineStats.vue'));

const { t } = useI18n();

const visible = defineModel<boolean>('visible', { default: false });

const emit = defineEmits<{ 'view-trend': [health: MachineHealth] }>();

const loading = ref(false);
const list = ref<MachineHealth[]>([]);
const onlyAbnormal = ref(false);

const sorted = computed(() => [...list.value].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name)));

const rows = computed(() => (onlyAbnormal.value ? sorted.value.filter((r) => rank(r) <= 5) : sorted.value));

const offlineCount = computed(() => list.value.filter((r) => r.status !== 1).length);
const abnormalCount = computed(() => list.value.filter((r) => r.status === 1 && r.priority >= 0).length);
const unknownCount = computed(() => list.value.filter((r) => r.status === 1 && r.priority < 0 && r.triaged === false).length);

// 排序 / 色阶 / 文案原语见 ../health.ts（与首页资源卡片同一真源，阈值判定由服务端告警规则给出）
const triageLabel = (row: MachineHealth) => healthLabel(row, t);

const priorityLabel = (priority: number) => priorityLabelOf(priority, t);

// 指标展示名与告警侧同源，避免总览与告警规则页对同一指标叫法不一致
const metricLabel = (metric: string) =>
    ({ cpu_rate: t('alert.metricCpuRate'), mem_rate: t('alert.metricMemRate'), disk_usage: t('alert.metricDiskUsage'), status: t('alert.metricStatus') })[
        metric
    ] ?? metric;

const compareSymbol = (compare: string) =>
    ({ gt: '>', gte: '≥', lt: '<', lte: '≤', eq: '=', neq: '≠' })[compare] ?? compare;

const fmtNum = (v: number) => {
    const n = Number(v);
    return Number.isFinite(n) ? String(Math.round(n * 10) / 10) : '-';
};

/** 下钻到单机监控历史：先收起总览，避免两层模态窗口叠加 */
const openTrend = (row: MachineHealth) => {
    emit('view-trend', row);
    visible.value = false;
    showResourceOpOverlay('machine_stats', MachineStatsComp, {
        machineCode: row.machineCode,
        title: `${t('machine.machineState')}: ${row.name} => ${row.ip}`,
    });
};

let loadSeq = 0;

const load = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const res = (await metricApi.healthOverview.request()) || [];
        if (seq === loadSeq) {
            list.value = res;
        }
    } catch {
        // 失败由统一请求层 toast；保留上一次列表，避免弹窗内容被清空
    } finally {
        if (seq === loadSeq) {
            loading.value = false;
        }
    }
};

// 必须 immediate：资源树/列表动作走 showResourceOpOverlay 打开时是「以可见态直接挂载」，
// EP 弹层在这种形态下不派发 open，非 immediate 的 watch 永不触发 → 总览永远显示「暂无数据」
watch(
    visible,
    (val) => {
        if (val) {
            void load();
        }
    },
    { immediate: true }
);
</script>
