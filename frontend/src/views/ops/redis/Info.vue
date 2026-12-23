<template>
    <el-dialog
        :title="title || $t('redis.redisInfoTitle')"
        v-model="visible"
        :show-close="true"
        width="1000px"
        body-class="h-[65vh] overflow-y-auto overflow-x-hidden"
    >
        <div v-loading="loading" class="min-h-[240px]">
            <el-row :gutter="20">
                <el-col :lg="16" :md="16">
                    <el-descriptions class="redis-info info-server" :title="$t('redis.redisInfoTitle')" :column="3" size="small" border label-width="130">
                        <el-descriptions-item :label="$t('redis.version')">{{ info.Server?.redis_version }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.port')">{{ info.Server?.tcp_port }}</el-descriptions-item>
                        <el-descriptions-item label="PID">{{ info.Server?.process_id }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.mode')">{{ info.Server?.redis_mode }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.os')">{{ info.Server?.os }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.uptimeDays')">{{ info.Server?.uptime_in_days }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.execPath')">{{ info.Server?.executable }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.confFile')">{{ info.Server?.config_file }}</el-descriptions-item>
                    </el-descriptions>
                </el-col>
                <el-col :lg="8" :md="8" class="redis-info">
                    <ECharts height="150" width="360" :option="state.memOption" />
                </el-col>
            </el-row>

            <el-row :gutter="20">
                <el-col :lg="12" :md="12">
                    <el-descriptions class="redis-info info-cluster" :title="$t('redis.node')" :column="3" size="small" border label-width="140">
                        <el-descriptions-item :label="$t('redis.clusterEnable')">{{ info.Cluster?.cluster_enabled }}</el-descriptions-item>
                        <el-descriptions-item label="DB">{{ info.Cluster?.databases }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.nodeCount')">{{ info.Cluster?.nodecount }}</el-descriptions-item>
                    </el-descriptions>
                </el-col>

                <el-col :lg="12" :md="12">
                    <el-descriptions class="redis-info info-client" :title="$t('redis.clientConn')" :column="3" size="small" border label-width="200">
                        <el-descriptions-item :label="$t('redis.connectedNum')">{{ info.Clients?.connected_clients }}</el-descriptions-item>
                        <el-descriptions-item :label="$t('redis.blockedClientNum')">{{ info.Clients?.blocked_clients }}</el-descriptions-item>
                    </el-descriptions>
                </el-col>
            </el-row>

            <el-descriptions class="redis-info info-memory" title="CPU" :column="2" size="small" border label-width="200">
                <el-descriptions-item :label="$t('redis.sysCpu')">{{ info.CPU?.used_cpu_sys }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.userCpu')">{{ info.CPU?.used_cpu_user }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.sysChildCpu')">{{ info.CPU?.used_cpu_sys_children }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.userChildCpu')">{{ info.CPU?.used_cpu_user_children }}</el-descriptions-item>
            </el-descriptions>

            <el-row :gutter="20" class="redis-info">
                <el-col :lg="24" :md="24">
                    <span class="text-sm font-bold">{{ $t('redis.keyCount') }}</span>
                    <el-table :data="state.keyspaceRows" stripe max-height="250" class="w-full" border>
                        <el-table-column prop="db" label="DB" min-width="100" show-overflow-tooltip> </el-table-column>
                        <el-table-column prop="keys" label="keys" min-width="70" show-overflow-tooltip> </el-table-column>
                        <el-table-column prop="expires" label="expires" min-width="70" show-overflow-tooltip> </el-table-column>
                        <el-table-column prop="avg_ttl" label="avg_ttl" min-width="70" show-overflow-tooltip> </el-table-column>
                    </el-table>
                </el-col>
            </el-row>

            <el-descriptions class="redis-info info-state" :title="$t('redis.countInfo')" :column="3" size="small" border label-width="230">
                <el-descriptions-item :label="$t('redis.totalCmdProcess')">{{ info.Stats?.total_commands_processed }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.curQps')">{{ info.Stats?.instantaneous_ops_per_sec }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.expiredKeys')">{{ info.Stats?.expired_keys }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.netInputBytes')">{{ info.Stats?.total_net_input_bytes }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.netOutputBytes')">{{ info.Stats?.total_net_output_bytes }}</el-descriptions-item>
            </el-descriptions>

            <el-descriptions class="redis-info info-persistence" :title="$t('redis.persistence')" :column="3" size="small" border label-width="180">
                <el-descriptions-item :label="$t('redis.aofEnable')">{{ info.Persistence?.aof_enabled ?? '-' }}</el-descriptions-item>
                <el-descriptions-item :label="$t('redis.loadingPersistence')">{{ info.Persistence?.loading ?? '-' }}</el-descriptions-item>
            </el-descriptions>
        </div>
    </el-dialog>
</template>

<script lang="ts" setup>
import { reactive, watch, nextTick, ref } from 'vue';
import { formatByteSize } from '@/common/utils/format';
import ECharts from '@/components/echarts/ECharts.vue';
import { ECOption } from '@/components/echarts/config';
import { useI18n } from 'vue-i18n';
import { redisApi } from './api';

const { t } = useI18n();

/**
 * Redis 实例 INFO 弹窗（资源树实例节点「查看信息」入口）：打开时按实例 code/host 拉取全量 INFO 分段并渲染。
 * 由全局浮层通道以「挂载即可见」方式打开，visible watch 必须 immediate 才能触发首次取数
 */
const props = withDefaults(
    defineProps<{
        /** Redis 资源编码 */
        code: string;
        /** 实例地址：集群模式后端按 host 定位 master/从节点客户端 */
        host?: string;
        title?: string;
    }>(),
    { host: '', title: '' }
);

const visible = defineModel<boolean>('visible', { default: false });

/** INFO 各分段（Server/Clients/CPU/Stats/...）→ 段内字段 */
type InfoSections = Record<string, Record<string, unknown>>;

const info = ref<InfoSections>({});
const loading = ref(false);

/** keyspace 表格的行：db 号 + 该库的 keys/expires/avg_ttl */
interface KeyspaceRow {
    db: string;
    [field: string]: unknown;
}

/** 显式接口标注而非 {} as Record 断言，避免字段被推导成空对象类型 */
interface InfoState {
    memInfo: Record<string, unknown>;
    keyspaceRows: KeyspaceRow[];
    memOption: ECOption;
}

const state = reactive<InfoState>({
    memInfo: {},
    keyspaceRows: [],
    memOption: {},
});

/** 请求代际：重新打开/关闭时递增，旧回包到达后丢弃，避免旧实例信息闪现 */
let loadSeq = 0;
/** 内存图表的渲染代际：applyInfo 被新数据/清空覆盖后，旧的 nextTick 不能再画旧图 */
let chartSeq = 0;

const toFiniteNumber = (value: unknown): number => {
    const num = Number(value);
    return Number.isFinite(num) ? num : 0;
};

/** 将接口返回的 INFO 分段换算为内存饼图与 keyspace 表格行 */
const applyInfo = (sections: InfoSections) => {
    chartSeq++;
    const mem = sections['Memory'];
    state.memInfo = mem ?? {};
    if (mem) {
        const seq = chartSeq;
        nextTick(() => {
            if (seq === chartSeq) {
                initMemStats(mem);
            }
        });
    } else {
        state.memOption = {};
    }
    // keyspace 段形如 { db0: 'keys=5,expires=1,avg_ttl=0', ... }，拆成一行一个库
    const keyspace = sections['Keyspace'];
    state.keyspaceRows = keyspace
        ? Object.entries(keyspace).map(([db, raw]) => {
              const row: KeyspaceRow = { db };
              for (const pair of String(raw).split(',')) {
                  const [key, value] = pair.split('=');
                  if (key) {
                      row[key] = value ?? '';
                  }
              }
              return row;
          })
        : [];
};

const loadInfo = async () => {
    const seq = ++loadSeq;
    info.value = {};
    applyInfo({});
    if (!props.code) {
        loading.value = false;
        return;
    }
    loading.value = true;
    try {
        const res = await redisApi.redisInfo.request({ code: props.code, host: props.host || undefined });
        if (seq !== loadSeq) {
            return;
        }
        info.value = res || {};
        applyInfo(info.value);
    } catch {
        // 请求层已统一提示；保持空态
    } finally {
        if (seq === loadSeq) {
            loading.value = false;
        }
    }
};

watch(
    visible,
    (val) => {
        if (val) {
            // loadInfo 内部已吞掉请求异常，不会产生未处理拒绝
            void loadInfo();
            return;
        }
        // 关闭即作废在途请求，避免旧回包写进下一次打开
        loadSeq++;
        loading.value = false;
    },
    { immediate: true }
);

const initMemStats = (mem: Record<string, unknown>) => {
    const usedMemory = toFiniteNumber(mem.used_memory);
    const maxmemory = toFiniteNumber(mem.maxmemory);
    const totalSystem = toFiniteNumber(mem.total_system_memory);
    // maxmemory=0 表示未限制，饼图容量回落系统内存；两者都拿不到时只画已用部分
    const maxMem = maxmemory > 0 ? maxmemory : totalSystem > 0 ? totalSystem : 0;
    if (usedMemory <= 0 && maxMem <= 0) {
        state.memOption = {};
        return;
    }
    const available = maxMem > 0 ? Math.max(maxMem - usedMemory, 0) : 0;
    // ECharts 走 canvas 不感知 CSS 变量，读取当前主题文本色，保证暗色下标题/图例可读
    const textColor = getComputedStyle(document.documentElement).getPropertyValue('--el-text-color-primary').trim() || '#303133';
    const data = [
        { name: t('redis.availableMemory'), value: available },
        {
            name: t('redis.usedMemory'),
            value: usedMemory,
        },
    ];
    const option: ECOption = {
        title: {
            text: t('machine.memory'),
            textStyle: { fontSize: 14, color: textColor },
        },
        tooltip: {
            trigger: 'item',
            valueFormatter: (val) => formatByteSize(Number(val)),
        },
        legend: {
            top: '15%',
            orient: 'vertical',
            left: 'left',
            textStyle: { fontSize: 12, color: textColor },
        },
        series: [
            {
                name: t('machine.memory'),
                type: 'pie',
                radius: ['30%', '60%'], // 饼图内圈和外圈大小
                center: ['40%', '50%'], // 饼图位置，0: 左右；1: 上下
                avoidLabelOverlap: false,
                label: {
                    show: false,
                    position: 'center',
                },
                emphasis: {
                    label: {
                        fontSize: '15',
                        fontWeight: 'bold',
                    },
                },
                labelLine: {
                    show: false,
                },
                data: data,
            },
        ],
    };

    state.memOption = option;
};
</script>

<style scoped>
.redis-info {
  margin-top: 12px;
}
</style>
