<template>
    <el-dialog :title="title" v-model="visible" :close-on-click-modal="true" :destroy-on-close="true" :before-close="cancel" width="1050px">
        <el-row :gutter="20">
            <el-col :lg="12" :md="12">
                <el-descriptions size="small" :title="$t('machine.basicInfo')" :column="2" border label-width="100">
                    <template #extra>
                        <el-link @click="onRefresh" icon="refresh" underline="never" type="success"></el-link>
                    </template>
                    <el-descriptions-item :label="$t('machine.hostname')">
                        {{ stats.hostname }}
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.runTime')">
                        {{ stats.uptime }}
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.totalTask')">
                        {{ stats.totalProcs }}
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.runningTask')">
                        {{ stats.runningProcs }}
                    </el-descriptions-item>
                    <el-descriptions-item :label="$t('machine.load')"> {{ stats.load1 }} {{ stats.load5 }} {{ stats.load10 }} </el-descriptions-item>
                </el-descriptions>
            </el-col>

            <el-col :lg="6" :md="6">
                <ECharts height="200" :option="state.memOption" />
            </el-col>

            <el-col :lg="6" :md="6">
                <ECharts height="200" :option="state.cpuOption" />
            </el-col>
        </el-row>

        <el-row :gutter="20">
            <el-col :lg="8" :md="8">
                <span class="stats-section-title">{{ $t('machine.disk') }}</span>
                <el-table :data="stats.fSInfos" stripe max-height="250" class="w-full" border>
                    <el-table-column prop="mountPoint" :label="$t('machine.mountPoint')" min-width="100" show-overflow-tooltip> </el-table-column>
                    <el-table-column :label="$t('machine.available')" min-width="70" show-overflow-tooltip>
                        <template #default="scope">
                            {{ formatByteSize(scope.row.free) }}
                        </template>
                    </el-table-column>
                    <el-table-column prop="Used" :label="$t('machine.used')" min-width="70" show-overflow-tooltip>
                        <template #default="scope">
                            {{ formatByteSize(scope.row.used) }}
                        </template>
                    </el-table-column>
                </el-table>
            </el-col>

            <el-col :lg="16" :md="16">
                <span class="stats-section-title">{{ $t('machine.networkCard') }}</span>
                <el-table :data="netInter" stripe max-height="250" class="w-full" border>
                    <el-table-column prop="name" :label="$t('machine.networkCard')" min-width="120" show-overflow-tooltip></el-table-column>
                    <el-table-column prop="ipv4" label="IPv4" min-width="130" show-overflow-tooltip> </el-table-column>
                    <el-table-column prop="ipv6" label="IPv6" min-width="130" show-overflow-tooltip> </el-table-column>
                    <el-table-column prop="rx" :label="`${$t('machine.receive')}(rx)`" min-width="110" show-overflow-tooltip>
                        <template #default="scope">
                            {{ formatByteSize(scope.row.rx) }}
                        </template>
                    </el-table-column>
                    <el-table-column prop="tx" :label="`${$t('machine.send')}(tx)`" min-width="110" show-overflow-tooltip>
                        <template #default="scope">
                            {{ formatByteSize(scope.row.tx) }}
                        </template>
                    </el-table-column>
                </el-table>
            </el-col>
        </el-row>

        <el-divider />
        <div class="mb-2 flex items-center justify-between">
            <span class="stats-section-title">{{ $t('machine.metricTrend') }}</span>
            <el-radio-group v-model="state.trendRange" size="small" @change="loadTrend">
                <el-radio-button value="1h">{{ $t('machine.last1h') }}</el-radio-button>
                <el-radio-button value="24h">{{ $t('machine.last24h') }}</el-radio-button>
                <el-radio-button value="7d">{{ $t('machine.last7d') }}</el-radio-button>
            </el-radio-group>
        </div>
        <el-row :gutter="20">
            <el-col :lg="12" :md="12">
                <ECharts height="240" :option="state.trendOption" />
            </el-col>
            <el-col :lg="12" :md="12">
                <ECharts height="240" :option="state.netTrendOption" />
            </el-col>
        </el-row>
    </el-dialog>
</template>

<script lang="ts" setup>
import { toRefs, reactive, watch, nextTick } from 'vue';
import { formatByteSize } from '@/common/utils/format';
import { machineApi, metricApi } from './api';
import ECharts from '@/components/echarts/ECharts.vue';
import { ECOption } from '@/components/echarts/config';
import { useI18n } from 'vue-i18n';
import type { MachineStats, MachineNetIntfInfo, MachineMetric } from './types';

const { t } = useI18n();

const props = defineProps({
    title: {
        type: String,
    },
});

const emit = defineEmits(['cancel']);

const visible = defineModel<boolean>('visible', { default: false });
const machineCode = defineModel<string | null>('machineCode');

const state = reactive({
    stats: {} as MachineStats,
    netInter: [] as (MachineNetIntfInfo & { name: string })[],
    memOption: {} as ECOption,
    cpuOption: {} as ECOption,
    trendRange: '24h',
    trendOption: {} as ECOption,
    netTrendOption: {} as ECOption,
});

const { stats, netInter } = toRefs(state);

let statsSeq = 0;
let trendSeq = 0;

const setStats = async () => {
    if (!machineCode.value) {
        return;
    }
    const seq = ++statsSeq;
    try {
        const res = await machineApi.stats.request({ machineCode: machineCode.value });
        if (seq !== statsSeq) return;
        state.stats = res;
    } catch {
        // 失败已由统一请求层提示；保留上一次数据
    }
};

watch(
    [visible, machineCode],
    async ([val]) => {
        if (!val) {
            // 弹窗关闭后丢弃在途响应，避免迟到结果写入已关闭视图
            statsSeq++;
            trendSeq++;
            return;
        }
        if (!machineCode.value) return;
        await setStats();
        initCharts();
        void loadTrend();
    },
    { immediate: true }
);

const onRefresh = async () => {
    await setStats();
    initCharts();
    void loadTrend();
};

// 趋势时间范围（毫秒）
const RANGE_MS: Record<string, number> = { '1h': 3600_000, '24h': 86_400_000, '7d': 604_800_000 };

// 加载指标历史并渲染趋势图
const loadTrend = async () => {
    if (!machineCode.value) {
        return;
    }
    const seq = ++trendSeq;
    const end = Date.now();
    const start = end - (RANGE_MS[state.trendRange] ?? RANGE_MS['24h']);
    try {
        const list = (await metricApi.range.request({ machineCode: machineCode.value, start, end })) || [];
        if (seq !== trendSeq) return;
        renderTrend(list);
    } catch {
        // 失败已由统一请求层提示；保留上一次趋势图
    }
};

const renderTrend = (list: MachineMetric[]) => {
    const times = list.map((m) => new Date(m.collectTime).toLocaleTimeString());

    // 响应经 json-bigint(storeAsString) 解析后，长小数会回传成字符串（TS 的 number 声明不可信），
    // 直接调 .toFixed 会抛错并让整张趋势图静默空白，故所有数值先收敛为 number
    const num = (v: unknown) => {
        const n = Number(v);
        return Number.isFinite(n) ? n : 0;
    };

    state.trendOption = {
        title: { text: t('machine.usageTrend'), textStyle: { fontSize: 15 } },
        tooltip: { trigger: 'axis', valueFormatter: (v) => `${Number(v).toFixed(1)}%` },
        // 标题默认居中置顶，图例若用百分比 top 会压到标题行；改用像素把图例放到标题下方并同步下移 grid，
        // 且与标题/绘图区各留足间距，避免三者贴在一起
        legend: { top: 44 },
        grid: { left: 40, right: 20, bottom: 30, top: 74 },
        xAxis: { type: 'category', data: times },
        yAxis: { type: 'value', max: 100 },
        series: [
            { name: 'CPU', type: 'line', smooth: true, showSymbol: false, data: list.map((m) => Number(num(m.cpuUsage).toFixed(1))) },
            { name: t('machine.memory'), type: 'line', smooth: true, showSymbol: false, data: list.map((m) => Number(num(m.memUsage).toFixed(1))) },
            { name: t('machine.disk'), type: 'line', smooth: true, showSymbol: false, data: list.map((m) => Number(num(m.diskUsage).toFixed(1))) },
        ],
    };

    // 网络速率：相邻点累计字节差分 / 间隔秒 -> KB/s
    const rx: number[] = [];
    const tx: number[] = [];
    for (let i = 0; i < list.length; i++) {
        if (i === 0) {
            rx.push(0);
            tx.push(0);
            continue;
        }
        const dt = (new Date(list[i].collectTime).getTime() - new Date(list[i - 1].collectTime).getTime()) / 1000;
        if (dt <= 0) {
            rx.push(0);
            tx.push(0);
            continue;
        }
        rx.push(Number((Math.max(0, num(list[i].netRx) - num(list[i - 1].netRx)) / dt / 1024).toFixed(1)));
        tx.push(Number((Math.max(0, num(list[i].netTx) - num(list[i - 1].netTx)) / dt / 1024).toFixed(1)));
    }

    state.netTrendOption = {
        title: { text: t('machine.netRate'), textStyle: { fontSize: 15 } },
        tooltip: { trigger: 'axis', valueFormatter: (v) => `${Number(v).toFixed(1)} KB/s` },
        // 同 trendOption：图例像素定位避开居中标题行并留足间距
        legend: { top: 44 },
        grid: { left: 55, right: 20, bottom: 30, top: 74 },
        xAxis: { type: 'category', data: times },
        yAxis: { type: 'value' },
        series: [
            { name: t('machine.receive'), type: 'line', smooth: true, showSymbol: false, data: rx },
            { name: t('machine.send'), type: 'line', smooth: true, showSymbol: false, data: tx },
        ],
    };
};

/** 内存/CPU 饼图共用：环形样式与图例定位同源，仅标题、名称与数值格式化不同 */
const createPieOption = (name: string, data: { name: string; value: number }[], valueFormatter: (value: unknown) => string): ECOption => ({
    title: {
        text: name,
        textStyle: { fontSize: 15 },
    },
    tooltip: {
        trigger: 'item',
        valueFormatter,
    },
    legend: {
        top: '15%',
        orient: 'vertical',
        left: 'left',
        textStyle: { fontSize: 12 },
    },
    series: [
        {
            name,
            type: 'pie',
            radius: ['30%', '60%'], // 饼图内圈和外圈大小
            center: ['60%', '50%'], // 饼图位置，0: 左右；1: 上下
            avoidLabelOverlap: false,
            label: {
                show: false,
                position: 'center',
            },
            emphasis: {
                label: {
                    show: true,
                    fontSize: '15',
                    fontWeight: 'bold',
                },
            },
            labelLine: {
                show: false,
            },
            data,
        },
    ],
});

const initMemStats = () => {
    const mem = state.stats?.memInfo;
    if (!mem) {
        state.memOption = {};
        return;
    }
    const data = [
        { name: t('machine.available'), value: mem.available },
        {
            name: t('machine.used'),
            value: mem.total - mem.available,
        },
    ];
    state.memOption = createPieOption(t('machine.memory'), data, (val) => formatByteSize(Number(val)));
};

const initCpuStats = () => {
    const cpu = state.stats?.cpu;
    if (!cpu) {
        state.cpuOption = {};
        return;
    }
    const data = [
        { name: 'Idle', value: cpu.idle },
        {
            name: 'Iowait',
            value: cpu.iowait,
        },
        {
            name: 'System',
            value: cpu.system,
        },
        {
            name: 'User',
            value: cpu.user,
        },
    ];
    state.cpuOption = createPieOption(t('machine.cpuUsageRate'), data, (value) => `${Number(value)}%`);
};

const initCharts = () => {
    nextTick(() => {
        initMemStats();
        initCpuStats();
    });
    parseNetInter();
};

const parseNetInter = () => {
    const netInter = state.stats?.netIntf ?? {};
    state.netInter = Object.entries(netInter).map(([name, info]) => ({ ...info, name }));
};

const cancel = () => {
    visible.value = false;
    emit('cancel');
};
</script>
<style scoped>
.stats-section-title {
    font-size: var(--font-size-lg);
    font-weight: 700;
}
</style>
