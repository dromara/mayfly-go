<template>
    <el-tabs v-model="state.tabName" type="card" class="es-dashboard-tabs h-full flex flex-col">
        <el-tab-pane name="idxManage" :label="t('es.opIndex')">
            <div class="idx-manage-content h-full">
                <EsIndexManage :instCode="props.instCode" @viewData="onViewIndexData" />
            </div>
        </el-tab-pane>

        <el-tab-pane name="dataManage" :label="t('es.opDataManage')">
            <div class="idx-manage-content h-full">
                <EsIndexData ref="esIndexDataRef" :instCode="props.instCode" />
            </div>
        </el-tab-pane>

        <el-tab-pane name="nodesStats" v-loading="state.nodesStatsLoading" class="es-dashboard-pane h-full min-h-0 overflow-auto">
            <template #label>
                {{ t('es.dashboard.nodes') }}
                <el-button v-if="state.tabName === 'nodesStats'" icon="refresh" @click="fetchNodesStats" link type="primary" />
            </template>
            <el-descriptions class="nodes-num text-dense" :column="3" border>
                <el-descriptions-item label="total">
                    {{ state.nodesStats._nodes?.total }}
                </el-descriptions-item>
                <el-descriptions-item label="successful">
                    {{ state.nodesStats._nodes?.successful }}
                </el-descriptions-item>
                <el-descriptions-item label="failed">
                    {{ state.nodesStats._nodes?.failed }}
                </el-descriptions-item>
            </el-descriptions>

            <el-tabs>
                <el-tab-pane :label="node.name" v-for="node in state.nodesStats.nodes" :key="node.key">
                    <el-card class="mt-1">
                        <el-form label-width="100">
                            <el-form-item label="ID">
                                <el-tag size="small" type="primary">{{ node.key }}</el-tag>
                            </el-form-item>

                            <el-form-item label="IP">
                                <el-tag size="small" type="primary">{{ node.ip }}</el-tag>
                            </el-form-item>

                            <el-form-item label="TIME">
                                <el-tag size="small" type="primary">{{ dayjs(node.timestamp).format('YYYY-MM-DD HH:mm:ss') }}</el-tag>
                            </el-form-item>

                            <el-form-item label="Roles">
                                <el-space wrap>
                                    <el-tag v-for="r in node.roles" :key="r" type="success">{{ r }}</el-tag>
                                </el-space>
                            </el-form-item>

                            <el-form-item label="Docs">
                                <el-space>
                                    <el-tag type="warning">count: {{ node.indices.docs.count }}</el-tag>
                                    <el-tag type="info">deleted: {{ node.indices.docs.deleted }}</el-tag>
                                    <el-tag type="primary">{{ formatByteSize(node.indices.store.size_in_bytes) }}</el-tag>
                                </el-space>
                            </el-form-item>

                            <el-form-item :label="t('es.dashboard.sysMem')">
                                {{ formatByteSize(node.os.mem.used_in_bytes) }} / {{ formatByteSize(node.os.mem.total_in_bytes) }}
                                <el-progress
                                    striped
                                    striped-flow
                                    :duration="50"
                                    class="w-full"
                                    :percentage="percentOf(node.os.mem.used_percent)"
                                    :color="getPercentColor(node.os.mem.used_percent)"
                                />
                            </el-form-item>

                            <el-form-item :label="t('es.dashboard.jvmMem')">
                                {{ formatByteSize(node.jvm.mem.heap_used_in_bytes) }} / {{ formatByteSize(node.jvm.mem.heap_max_in_bytes) }}
                                <el-progress
                                    striped
                                    striped-flow
                                    :duration="50"
                                    class="w-full"
                                    :percentage="percentOf(node.jvm.mem.heap_used_percent)"
                                    :color="getPercentColor(node.jvm.mem.heap_used_percent)"
                                />
                            </el-form-item>

                            <el-form-item label="CPU">
                                <el-progress
                                    striped
                                    striped-flow
                                    :duration="50"
                                    class="w-full"
                                    :percentage="percentOf(node.os.cpu.percent)"
                                    :color="getPercentColor(node.os.cpu.percent)"
                                />
                            </el-form-item>

                            <el-form-item :label="t('es.dashboard.fileSystem')">
                                {{ formatByteSize(node.fs.total.total_in_bytes - node.fs.total.free_in_bytes) }} /
                                {{ formatByteSize(node.fs.total.total_in_bytes) }}
                                <el-progress
                                    striped
                                    striped-flow
                                    :duration="50"
                                    class="w-full"
                                    :percentage="diskUsedPercent(node)"
                                    :color="getPercentColor(diskUsedPercent(node))"
                                />
                            </el-form-item>
                        </el-form>
                    </el-card>
                </el-tab-pane>
            </el-tabs>
        </el-tab-pane>

        <el-tab-pane
            name="instInfo"
            v-loading="state.instInfoLoading"
            :label="t('es.dashboard.instInfo')"
            class="es-dashboard-pane h-full min-h-0 overflow-auto"
        >
            <el-card shadow="hover">
                <el-descriptions :column="1" border>
                    <el-descriptions-item label-align="left" align="right" :label="item.name" v-for="item in state.instInfo" :key="item.name">
                        {{ item.value }}
                    </el-descriptions-item>
                </el-descriptions>
            </el-card>
        </el-tab-pane>
        <el-tab-pane
            name="clusterHealth"
            v-loading="state.clusterHealthLoading"
            :label="t('es.dashboard.clusterHealth')"
            class="es-dashboard-pane h-full min-h-0 overflow-auto"
        >
            <el-card shadow="always">
                <el-descriptions :column="1" border>
                    <el-descriptions-item label-align="left" align="right" :label="item.name" v-for="item in state.clusterHealth" :key="item.name">
                        {{ item.value }}
                    </el-descriptions-item>
                </el-descriptions>
            </el-card>
        </el-tab-pane>

        <el-tab-pane
            name="analyze"
            v-loading="state.clusterStateLoading"
            :label="t('es.dashboard.analyze')"
            class="es-dashboard-pane es-dashboard-pane--analyze flex flex-col overflow-hidden"
        >
            <el-card class="h-full" body-class="flex min-h-0 flex-1 flex-col">
                <el-form :model="state.analyze" label-position="right" label-width="100" class="shrink-0">
                    <el-form-item :label="t('es.dashboard.idxName')" required prop="idxName">
                        <el-select v-model="state.analyze.idxName" filterable clearable :teleported="false" @change="onSelectIdxField">
                            <el-option v-for="idx in state.idxFields" :key="idx.name" :value="idx.name" :label="idx.name" />
                        </el-select>
                    </el-form-item>
                    <el-form-item :label="t('es.dashboard.field')" required prop="field">
                        <el-select v-model="state.analyze.field" filterable clearable :teleported="false">
                            <el-option v-for="field in state.analyze.fields" :key="field" :value="field" :label="field" />
                        </el-select>
                    </el-form-item>
                    <el-form-item :label="t('es.dashboard.text')" required prop="text">
                        <el-input type="textarea" :rows="5" v-model="state.analyze.text" />
                    </el-form-item>
                </el-form>
                <el-button class="shrink-0 self-start" @click="onAnalyze" :loading="state.analyze.loading">{{ t('es.dashboard.startAnalyze') }}</el-button>
                <div class="min-h-0 flex-1">
                    <el-table :data="state.analyze.tokens" height="100%" stripe size="small" v-loading="state.analyze.loading">
                    <el-table-column label="token" prop="token" />
                    <el-table-column label="position" prop="position" />
                    <el-table-column label="start_offset" prop="start_offset" />
                    <el-table-column label="end_offset" prop="end_offset" />
                    <el-table-column label="type" prop="type" />
                </el-table>
                </div>
            </el-card>
        </el-tab-pane>
    </el-tabs>
</template>

<script setup lang="ts">
import { formatByteSize } from '@/common/utils/format';
import { Msg } from '@/hooks/useI18n';
import { esApi } from '@/views/ops/es/api';
import type { EsAnalyzeRes, EsAnalyzeToken, EsClusterStateRes, EsIdxField, EsNameValue, EsNodeStats, EsNodesStatsRes } from '@/views/ops/es/types';
import dayjs from 'dayjs';
import { defineAsyncComponent, nextTick, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const EsIndexData = defineAsyncComponent(() => import('./EsIndexData.vue'));
const EsIndexManage = defineAsyncComponent(() => import('./EsIndexManage.vue'));

const { t } = useI18n();

interface Props {
    instCode: string;
}
const props = defineProps<Props>();

const esIndexDataRef = ref<{ selectIndex: (name: string) => Promise<void> } | null>(null);

// 数据管理页是按需加载的异步组件：从树节点点索引时，首次切页签后 ref 要等组件加载完成才可用。
// 只在 nextTick 后调一次 selectIndex 会在 ref 未就绪时静默丢失选中，页面落到自动选中的首索引上，
// 用户点的索引被首索引抢占。故记录待选索引，等 ref 真正就绪后再应用。
let pendingViewIdxName = '';

const applyPendingViewIndex = async () => {
    const comp = esIndexDataRef.value;
    const name = pendingViewIdxName;
    if (!comp || !name) {
        return;
    }
    pendingViewIdxName = '';
    try {
        await comp.selectIndex(name);
    } catch {
        // 请求失败已由请求层/代理层提示
    }
};

watch(esIndexDataRef, () => {
    void applyPendingViewIndex();
});

const onViewIndexData = async (idxName: string) => {
    state.tabName = 'dataManage';
    pendingViewIdxName = idxName;
    await nextTick();
    await applyPendingViewIndex();
};

defineExpose({ onViewIndexData });

const state = reactive({
    tabName: 'idxManage',
    instInfo: [] as EsNameValue[],
    clusterHealth: [] as EsNameValue[],
    nodesStats: { _nodes: { total: 0, successful: 0, failed: 0 }, nodes: [] as EsNodeStats[] },
    idxFields: [] as EsIdxField[],
    nodesStatsLoading: false,
    instInfoLoading: false,
    clusterHealthLoading: false,
    clusterStateLoading: false,
    analyze: {
        loading: false,
        idxName: '',
        fields: [] as string[],
        field: '',
        text: '',
        tokens: [] as EsAnalyzeToken[],
    },
});

onMounted(() => {
    void fetchNodesStats();
});

watch(
    () => state.tabName,
    async (val) => {
        switch (val) {
            case 'instInfo':
                return await fetchInstInfo();
            case 'clusterHealth':
                return await fetchClusterHealth();
            case 'nodesStats':
                return await fetchNodesStats();
            case 'analyze':
                await fetchClusterState();
                return;
        }
    }
);

const toNameValues = (res: Record<string, unknown> | undefined): EsNameValue[] =>
    Object.entries(flattenObject(res ?? {}))
        .map(([name, value]) => ({ name, value }))
        .sort((a, b) => a.name.localeCompare(b.name));

const fetchInstInfo = async () => {
    state.instInfoLoading = true;
    state.instInfo = [];
    try {
        const res = await esApi.proxyReq<Record<string, unknown>>('get', props.instCode, '/');
        state.instInfo = toNameValues(res);
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.instInfoLoading = false;
    }
};

function flattenObject(obj: Record<string, unknown>, parentKey = '', result: Record<string, unknown> = {}): Record<string, unknown> {
    for (const key in obj) {
        if (Object.prototype.hasOwnProperty.call(obj, key)) {
            const newKey = parentKey ? `${parentKey}.${key}` : key;
            if (typeof obj[key] === 'object' && obj[key] !== null && !Array.isArray(obj[key])) {
                flattenObject(obj[key] as Record<string, unknown>, newKey, result);
            } else {
                result[newKey] = obj[key];
            }
        }
    }
    return result;
}

const fetchClusterHealth = async () => {
    state.clusterHealthLoading = true;
    state.clusterHealth = [];
    try {
        const res = await esApi.proxyReq<Record<string, unknown>>('get', props.instCode, '/_cluster/health');
        state.clusterHealth = toNameValues(res);
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.clusterHealthLoading = false;
    }
};

const fetchNodesStats = async () => {
    state.nodesStatsLoading = true;
    try {
        const res = await esApi.proxyReq<EsNodesStatsRes>('get', props.instCode, '/_nodes/stats/os,jvm,indices,transport,fs');
        state.nodesStats._nodes = res?._nodes ?? state.nodesStats._nodes;
        const nodes: EsNodeStats[] = Object.entries(res?.nodes ?? {}).map(([key, node]) => ({ ...node, key }));
        state.nodesStats.nodes = nodes.sort((a, b) => a.name.localeCompare(b.name));
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.nodesStatsLoading = false;
    }
};

const fetchClusterState = async () => {
    state.clusterStateLoading = true;
    try {
        const res = await esApi.proxyReq<EsClusterStateRes>('get', props.instCode, '/_cluster/state');
        const idxFields: EsIdxField[] = [];
        const indices = res?.metadata?.indices || {};

        for (const k in indices) {
            // 过滤系统索引（点开头）
            if (k.startsWith('.')) {
                continue;
            }
            const mappings = indices[k]?.mappings;
            // ES 7+ 默认 typeless mapping 直接在 mappings.properties；旧版挂载在 _doc 下
            const properties = mappings?._doc?.properties ?? mappings?.properties ?? {};
            const fields: string[] = [];
            for (const fk in properties) {
                const f = properties[fk];
                // long字段类型不支持分析
                if (f.type === 'long' || f.type === 'date') {
                    continue;
                }

                // 添加字段
                fields.push(fk);

                // 如果有子字段，则添加子字段
                if (f.fields) {
                    for (const sfk in f.fields) {
                        fields.push(`${fk}.${sfk}`);
                    }
                }
            }

            idxFields.push({
                name: k,
                fields: fields.sort(),
            });
        }

        // 索引字段信息
        state.idxFields = idxFields.sort((a, b) => a.name.localeCompare(b.name));
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.clusterStateLoading = false;
    }
};

const percentOf = (value: number | undefined): number => {
    const num = Number(value);
    if (!Number.isFinite(num)) {
        return 0;
    }
    return Math.min(Math.max(Math.round(num), 0), 100);
};

/** 磁盘使用率：total 为 0 时不产生除零 NaN */
const diskUsedPercent = (node: EsNodeStats): number => {
    const total = Number(node.fs?.total?.total_in_bytes ?? 0);
    const free = Number(node.fs?.total?.free_in_bytes ?? 0);
    if (!Number.isFinite(total) || total <= 0) {
        return 0;
    }
    return percentOf(((total - free) * 100) / total);
};

const getPercentColor = (percent: number | undefined) => {
    const value = Number(percent);
    if (!Number.isFinite(value) || value < 60) {
        return 'var(--el-color-success)';
    } else if (value < 80) {
        return 'var(--el-color-warning)';
    } else {
        return 'var(--el-color-danger)';
    }
};

const onSelectIdxField = () => {
    state.analyze.fields = state.idxFields.find((item) => item.name === state.analyze.idxName)?.fields || [];
    state.analyze.field = '';
};

const onAnalyze = async () => {
    if (!state.analyze.idxName || !state.analyze.field || !state.analyze.text.trim()) {
        Msg.warning('es.dashboard.analyzeRequired');
        return;
    }
    if (state.analyze.loading) {
        return;
    }
    state.analyze.loading = true;
    try {
        const res = await esApi.proxyReq<EsAnalyzeRes>('post', props.instCode, `/${state.analyze.idxName}/_analyze`, {
            field: state.analyze.field,
            text: state.analyze.text,
        });
        state.analyze.tokens = res?.tokens || [];
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.analyze.loading = false;
    }
};
</script>

<style scoped>
.es-dashboard-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.es-dashboard-tabs :deep(.el-tab-pane) {
  flex: 1;
  min-height: 0;
}

</style>
