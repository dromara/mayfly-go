<template>
    <Base :resource-type="resourceType" :refresh-nonce="refreshNonce" :summary="tileSummary" @loaded="(total: number) => (machineTotal = total)">
        <!-- 统一资源 VO（host/port/variant/status/remark）+ 服务端健康总览（在线/CPU/内存/磁盘水位） -->
        <template #item="{ resource }">
            <div class="resource-item-card">
                <div class="flex items-center justify-between gap-2">
                    <div class="flex items-center gap-1.5 font-medium text-sm text-[var(--el-text-color-primary)] flex-1 min-w-0">
                        <SvgIcon :name="ResourceTypeEnum.Machine.extra.icon" :size="16" />
                        <span class="overflow-hidden text-ellipsis whitespace-nowrap">{{ resource.name || resource.code }}</span>
                    </div>
                    <!--
                        不同时摆两个标签：「已停用」是可操作的配置状态（来自 t_resource.status），优先显示；
                        启用中的机器显示服务端判定的运行结论（离线 / P0..P3 / 未判定 / 正常）。
                    -->
                    <el-tag v-if="resource.status === -1" size="small" type="danger">{{ $t('common.disable') }}</el-tag>
                    <el-tag v-else-if="healthOf(resource.code)" size="small" :type="healthTagType(healthOf(resource.code)!)" effect="light">
                        {{ healthText(healthOf(resource.code)!) }}
                    </el-tag>
                    <!-- 健康接口只覆盖启用中的 SSH 机器：RDP/VNC 或取数失败时没有运行结论，回落到配置态而不是留空 -->
                    <el-tag v-else size="small" type="success">{{ $t('common.enable') }}</el-tag>
                </div>
                <div class="flex flex-col gap-1.5 text-xs text-[var(--el-text-color-secondary)]">
                    <div class="font-['Courier_New',monospace]">{{ addrTextOf(resource) }}</div>
                    <!-- 取数中先占一行，避免指标到达后卡片高度跳动 -->
                    <div v-if="loading" class="flex items-center gap-2 text-[var(--el-text-color-disabled)]">
                        <span>CPU --</span>
                        <span>{{ $t('machine.healthMem') }} --</span>
                        <span>{{ $t('machine.healthDisk') }} --</span>
                    </div>
                    <!--
                        离线机器不显示水位：健康接口对离线机器回传的是最后一次采集点，
                        把陈旧值当现状画出来会让运维误判「还在跑」。结论标签已说明离线。
                    -->
                    <div v-else-if="metrics(resource.code).length" class="flex items-center gap-2" :title="collectTip(resource.code)">
                        <span v-for="item in metrics(resource.code)" :key="item.key" :class="item.class">
                            {{ item.label }} {{ item.value }}%
                        </span>
                    </div>
                    <div v-if="resource.remark" class="overflow-hidden text-ellipsis whitespace-nowrap text-xs">{{ resource.remark }}</div>
                </div>
            </div>
        </template>
    </Base>
</template>

<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { ResourceTypeEnum } from '@/common/commonEnum';
import { addrTextOf } from '@/views/ops/resource/model/schema';
import SvgIcon from '@/components/svg-icon/index.vue';
import Base from './Base.vue';
import { metricApi } from '@/views/ops/machine/api';
import { HealthMetric, healthLabel, healthMapByCode, healthMetricStatus, healthPct, healthSummary, healthTagType } from '@/views/ops/machine/health';
import { formatDate } from '@/common/utils/format';
import type { MachineHealth } from '@/views/ops/machine/types';

/**
 * 首页「我的机器」面板：机器实时健康的主场。
 *
 * 运行态指标属于类型专属信息，不进跨类型混排的资源清单（那里 19/22 行会整列 '-'）；
 * 首页回答的是「我的资源现在怎么样」，故在此按机器聚合展示。取数用服务端一次性聚合接口
 * （已按登录账号的资源可达性过滤），不逐台调 stats；色阶与「健康总览」弹窗共用 health.ts 同一真源。
 */
const props = defineProps<{ resourceType: number; refreshNonce?: number }>();

const { t } = useI18n();

const healths = ref<Map<string, MachineHealth>>(new Map());
const loading = ref(true);
/** 机器总数由 Base 的 loaded 事件回传：摘要要按「实际有几台」判定，而不是「有几条健康记录」 */
const machineTotal = ref(0);

const healthList = computed(() => [...healths.value.values()]);

/** tile 上的一句话结论：不点开悬浮也能扫到「有没有机器不对」 */
const tileSummary = computed(() => healthSummary(healthList.value, machineTotal.value, t));

const healthOf = (code: string): MachineHealth | undefined => healths.value.get(code);

const healthText = (row: MachineHealth) => healthLabel(row, t);

interface MetricView {
    key: string;
    label: string;
    value: number;
    class: string;
}

/** 越线指标着色：红=命中告警规则，黄=未判定（不等于正常），无=未越线 */
const metrics = (code: string): MetricView[] => {
    const row = healthOf(code);
    if (!row || row.status !== 1) {
        return [];
    }
    const items: Array<[string, string, number]> = [
        [HealthMetric.Cpu, t('machine.healthCpu'), healthPct(row.cpuUsage)],
        [HealthMetric.Mem, t('machine.healthMem'), healthPct(row.memUsage)],
        [HealthMetric.Disk, t('machine.healthDisk'), healthPct(row.diskUsage)],
    ];
    return items.map(([key, label, value]) => {
        const status = healthMetricStatus(row, key);
        return {
            key,
            label,
            value,
            class: status === 'exception' ? 'color-danger' : status === 'warning' ? 'color-warning' : '',
        };
    });
};

const collectTip = (code: string): string | undefined => {
    const row = healthOf(code);
    return row?.collectTime ? t('machine.healthCollectedAt', { time: formatDate(row.collectTime) }) : undefined;
};

let healthReqSeq = 0;
const loadHealth = async () => {
    const seq = ++healthReqSeq;
    try {
        // 失败静默降级为「不显示指标」：面板主体是机器清单，健康是附加信息，不能因为它把清单也挡掉
        const list = await metricApi.healthOverview.request(undefined, { silentError: true });
        if (seq === healthReqSeq) {
            healths.value = healthMapByCode(list ?? []);
        }
    } catch {
        if (seq === healthReqSeq) {
            healths.value = new Map();
        }
    } finally {
        if (seq === healthReqSeq) {
            loading.value = false;
        }
    }
};

onMounted(() => {
    void loadHealth();
});

// 宿主刷新（顶栏刷新/新建资源等）时同步重取健康总览：与 Base 同口径，仅在 nonce 真正变化时触发
watch(
    () => props.refreshNonce,
    (nonce, prev) => {
        if (prev !== undefined && nonce !== prev) {
            loading.value = true;
            void loadHealth();
        }
    }
);
</script>
