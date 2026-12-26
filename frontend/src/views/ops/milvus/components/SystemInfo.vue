<template>
    <div class="system-info-container" v-loading="loading">
        <!-- 核心指标卡片 -->
        <el-row :gutter="16" class="metrics-row">
            <el-col :xs="24" :sm="12" :md="8" :lg="6">
                <el-card shadow="never" class="metric-card">
                    <div class="metric-icon version">
                        <SvgIcon name="InfoFilled" :size="14" />
                    </div>
                    <div class="metric-content">
                        <div class="metric-label">{{ $t('milvus.versionInfo') }}</div>
                        <div class="metric-value" :title="version || $t('milvus.notFetched')">
                            {{ version || $t('milvus.notFetched') }}
                        </div>
                    </div>
                </el-card>
            </el-col>
            <el-col :xs="24" :sm="12" :md="8" :lg="6">
                <el-card shadow="never" class="metric-card" :class="{ 'is-healthy': healthStatus, 'is-unhealthy': healthStatus === false }">
                    <div class="metric-icon" :class="{ healthy: healthStatus === true, unhealthy: healthStatus === false }">
                        <SvgIcon name="FirstAidKit" :size="14" />
                    </div>
                    <div class="metric-content">
                        <div class="metric-label">{{ $t('milvus.healthStatus') }}</div>
                        <div class="metric-value">
                            <el-tag v-if="healthStatus !== null" :type="healthStatus ? 'success' : 'danger'" size="small">
                                {{ healthStatus ? $t('milvus.healthy') : $t('milvus.unhealthy') }}
                            </el-tag>
                            <span v-else class="text-gray">{{ $t('milvus.notChecked') }}</span>
                        </div>
                    </div>
                </el-card>
            </el-col>
            <el-col :xs="24" :sm="12" :md="8" :lg="6">
                <el-card shadow="never" class="metric-card">
                    <div class="metric-icon database">
                        <SvgIcon name="Collection" :size="14" />
                    </div>
                    <div class="metric-content">
                        <div class="metric-label">{{ $t('milvus.databaseCount') }}</div>
                        <div class="metric-value">{{ stats.databaseCount }}</div>
                    </div>
                </el-card>
            </el-col>
            <el-col :xs="24" :sm="12" :md="8" :lg="6">
                <el-card shadow="never" class="metric-card">
                    <div class="metric-icon collection">
                        <SvgIcon name="DocumentCopy" :size="14" />
                    </div>
                    <div class="metric-content">
                        <div class="metric-label">{{ $t('milvus.collectionCount') }}</div>
                        <div class="metric-value">{{ stats.collectionCount }}</div>
                    </div>
                </el-card>
            </el-col>
        </el-row>

        <!-- 健康状态详情 -->
        <el-card v-if="healthDetails.length > 0" shadow="never" class="health-detail-card">
            <template #header>
                <div class="card-header">
                    <span>
                        <SvgIcon name="Warning" :size="14" class="mr-1" />
                        {{ $t('milvus.healthDetail') }}
                    </span>
                    <el-tag v-if="healthStatus" type="success" size="small">{{ $t('milvus.allNormal') }}</el-tag>
                    <el-tag v-else type="danger" size="small">{{ healthDetails.length }} {{ $t('milvus.issuesFound') }}</el-tag>
                </div>
            </template>
            <el-timeline>
                <el-timeline-item
                    v-for="(item, index) in healthDetails"
                    :key="index"
                    :type="item.healthy ? 'success' : 'danger'"
                    :icon="item.healthy ? TimelineCheckIcon : TimelineCloseIcon"
                >
                    <div class="health-item">
                        <div class="health-item-name">{{ item.name || '-' }}</div>
                        <div v-if="item.message" class="health-item-message">{{ item.message }}</div>
                    </div>
                </el-timeline-item>
            </el-timeline>
        </el-card>

        <!-- 资源组信息 -->
        <el-card v-if="resourceGroups.length > 0" shadow="never" class="info-card">
            <template #header>
                <div class="card-header">
                    <span>
                        <SvgIcon name="Box" :size="14" class="mr-1" />
                        {{ $t('milvus.resourceGroup') }}
                    </span>
                    <el-tag size="small">{{ resourceGroups.length }} {{ $t('milvus.total') }}</el-tag>
                </div>
            </template>
            <el-collapse v-model="activeResourceGroups">
                <el-collapse-item v-for="rg in resourceGroups" :key="rg.Name || rg.name" :name="rg.Name || rg.name">
                    <template #title>
                        <div class="rg-collapse-title">
                            <span class="rg-name">{{ rg.Name || rg.name }}</span>
                            <el-tag size="small" type="info" class="rg-node-tag">
                                {{ $t('milvus.nodeCount') }}: {{ (rg.Nodes ?? rg.nodes)?.length || 0 }}
                            </el-tag>
                            <el-tag size="small" :type="getLoadedReplicaCount(rg) > 0 ? 'success' : 'info'" class="rg-replica-tag">
                                {{ $t('milvus.loadedCollections') }}: {{ getLoadedReplicaCount(rg) }}
                            </el-tag>
                        </div>
                    </template>

                    <el-descriptions :column="2" border size="small" label-width="100">
                        <el-descriptions-item :label="$t('milvus.capacity')">
                            <el-progress :percentage="getCapacityPercentage(rg)" :color="getCapacityColor(rg)" :stroke-width="8" class="w-[150px]" />
                            <span class="ml-2">{{ getCapacityPercentage(rg) }}%</span>
                        </el-descriptions-item>
                        <el-descriptions-item :label="$t('milvus.availableNodes')">
                            {{ rg.NumAvailableNode ?? rg.numAvailableNode ?? 0 }} / {{ rg.Capacity ?? rg.capacity ?? 0 }}
                        </el-descriptions-item>
                        <el-descriptions-item :label="$t('milvus.nodeConfig')" :span="2" v-if="rg.Config || rg.config">
                            <div class="config-info">
                                <el-tag size="small" class="mr-1">
                                    {{ $t('milvus.requestNodeNum') }}: {{ rg.Config?.Requests?.NodeNum ?? rg.config?.requests?.nodeNum ?? 0 }}
                                </el-tag>
                                <el-tag size="small">
                                    {{ $t('milvus.limitNodeNum') }}: {{ rg.Config?.Limits?.NodeNum ?? rg.config?.limits?.nodeNum ?? 1000000 }}
                                </el-tag>
                            </div>
                        </el-descriptions-item>
                    </el-descriptions>

                    <!-- 节点详情 -->
                    <div v-if="((rg.Nodes ?? rg.nodes)?.length ?? 0) > 0" class="rg-section">
                        <div class="rg-section-title">{{ $t('milvus.nodeDetails') }}</div>
                        <el-table :data="(rg.Nodes ?? rg.nodes) || []" size="small" border>
                            <el-table-column prop="NodeID" :label="$t('milvus.nodeId')" min-width="80" />
                            <el-table-column prop="Address" :label="$t('milvus.nodeAddress')" min-width="150" show-overflow-tooltip />
                            <el-table-column prop="HostName" :label="$t('milvus.nodeHostname')" min-width="120" show-overflow-tooltip />
                        </el-table>
                    </div>

                    <!-- 已加载 Collection -->
                    <div v-if="getLoadedReplicaCount(rg) > 0" class="rg-section">
                        <div class="rg-section-title">{{ $t('milvus.loadedCollections') }} ({{ getLoadedReplicaCount(rg) }})</div>
                        <div class="collection-tags">
                            <el-tag
                                v-for="(count, name) in rg.NumLoadedReplica ?? rg.numLoadedReplica ?? {}"
                                :key="name"
                                size="small"
                                type="success"
                                class="collection-tag"
                            >
                                {{ name }}: {{ count }} {{ $t('milvus.replica') }}
                            </el-tag>
                        </div>
                    </div>
                </el-collapse-item>
            </el-collapse>
        </el-card>

        <!-- 数据库列表 -->
        <el-card v-if="databases.length > 0" shadow="never" class="info-card">
            <template #header>
                <div class="card-header">
                    <span>
                        <SvgIcon name="Collection" :size="14" class="mr-1" />
                        {{ $t('milvus.databaseManagement') }}
                    </span>
                    <el-tag size="small">{{ databases.length }} {{ $t('milvus.total') }}</el-tag>
                </div>
            </template>
            <el-table :data="databases" stripe size="small" border>
                <el-table-column prop="name" :label="$t('milvus.dbName')" min-width="150" show-overflow-tooltip />
                <el-table-column prop="id" :label="$t('milvus.dbId')" min-width="100" align="center" />
                <el-table-column prop="create_time" :label="$t('milvus.createTime')" min-width="180" align="center" />
                <el-table-column :label="$t('milvus.properties')" min-width="200">
                    <template #default="{ row }">
                        <el-tag v-for="(value, key) in row.properties" :key="key" size="small" class="mr-1 mb-1"> {{ key }}: {{ value }} </el-tag>
                    </template>
                </el-table-column>
            </el-table>
        </el-card>

        <!-- 系统配置信息 -->
        <el-card v-if="systemConfig.length > 0" shadow="never" class="info-card">
            <template #header>
                <div class="card-header">
                    <span>
                        <SvgIcon name="Setting" :size="14" class="mr-1" />
                        {{ $t('milvus.systemConfig') }}
                    </span>
                </div>
            </template>
            <el-descriptions :column="2" border size="small">
                <el-descriptions-item v-for="(config, index) in systemConfig" :key="index" :label="config.name" label-align="left" align="right">
                    <span>{{ config.value }}</span>
                </el-descriptions-item>
            </el-descriptions>
        </el-card>
    </div>
</template>

<script setup lang="ts">
import SvgIcon from '@/components/svg-icon/index.vue';
import { computed, defineComponent, h, markRaw, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { milvusApi } from '../api';
import type { IDatabase, IResourceGroup, IMilvusHealthStatus, MilvusHealthDetail } from '../types';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';

const { t } = useI18n();

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

// 时间线节点图标以组件方式传入（传字符串需全局注册同名组件，未注册时不会渲染且控制台告警）
const TimelineCheckIcon = markRaw(defineComponent({ name: 'MilvusHealthyIcon', render: () => h(SvgIcon, { name: 'Check', size: 14 }) }));
const TimelineCloseIcon = markRaw(defineComponent({ name: 'MilvusUnhealthyIcon', render: () => h(SvgIcon, { name: 'Close', size: 14 }) }));

const loading = ref(false);
const version = ref('');
const healthStatus = ref<boolean | null>(null);
const healthDetails = ref<MilvusHealthDetail[]>([]);
const databases = ref<IDatabase[]>([]);
const resourceGroups = ref<IResourceGroup[]>([]);
const activeResourceGroups = ref<string[]>([]);
const stats = ref({
    databaseCount: 0,
    collectionCount: 0,
});

// 系统配置卡片只是已加载数据的派生展示，用 computed 避免手动同步时机遗漏
const systemConfig = computed(() => {
    const configs: { name: string; value: string }[] = [];
    if (version.value) {
        configs.push({ name: t('milvus.versionInfo'), value: version.value });
    }
    if (healthStatus.value !== null) {
        configs.push({ name: t('milvus.healthStatus'), value: healthStatus.value ? t('milvus.healthy') : t('milvus.unhealthy') });
    }
    configs.push({ name: t('milvus.databaseCount'), value: String(stats.value.databaseCount) });
    configs.push({ name: t('milvus.collectionCount'), value: String(stats.value.collectionCount) });
    configs.push({ name: t('milvus.resourceGroup'), value: String(resourceGroups.value.length) });
    return configs;
});

const fetchVersion = async (): Promise<string | undefined> => {
    try {
        const res = await milvusApi.getVersion(props.milvusCode);
        return res || t('milvus.unknown');
    } catch {
        // 失败提示已由请求层统一 toast
        return undefined;
    }
};

const parseHealth = (res: unknown): IMilvusHealthStatus | null => {
    if (typeof res === 'string') {
        try {
            const parsed = JSON.parse(res);
            return parsed && typeof parsed === 'object' ? (parsed as IMilvusHealthStatus) : null;
        } catch {
            return null;
        }
    }
    return res && typeof res === 'object' ? (res as IMilvusHealthStatus) : null;
};

const fetchHealth = async (): Promise<{ healthy: boolean; details: MilvusHealthDetail[] }> => {
    try {
        const res = await milvusApi.checkHealth(props.milvusCode);
        const data = parseHealth(res);
        if (!data) {
            return {
                healthy: false,
                details: [{ name: t('milvus.healthParseError'), message: String(res ?? ''), healthy: false }],
            };
        }
        const healthy = data.isHealthy ?? data.IsHealthy ?? false;
        const reasons = data.reasons || data.Reasons || [];
        const details: MilvusHealthDetail[] = Array.isArray(reasons)
            ? reasons.map((reason) => {
                  if (typeof reason === 'string') {
                      return { name: reason, healthy: false };
                  }
                  return {
                      name: reason.name || reason.Name || String(reason),
                      message: reason.message || reason.Message || '',
                      healthy: reason.healthy !== undefined ? reason.healthy : !reason.message,
                  };
              })
            : [];
        return { healthy, details };
    } catch (error: unknown) {
        // 失败提示已由请求层统一 toast；本地只把原因落到健康详情里展示
        const errMsg = error instanceof Error ? error.message : t('milvus.checkHealthFailed');
        return { healthy: false, details: [{ name: t('milvus.healthConnectionError'), message: errMsg, healthy: false }] };
    }
};

const fetchDatabases = async (): Promise<IDatabase[] | undefined> => {
    try {
        return (await milvusApi.listDatabases(props.milvusCode)) || [];
    } catch {
        // 失败提示已由请求层统一 toast
        return undefined;
    }
};

const fetchResourceGroups = async (): Promise<IResourceGroup[] | undefined> => {
    try {
        const names = await milvusApi.listResourceGroups(props.milvusCode);
        if (!Array.isArray(names)) return [];
        return Promise.all(
            names.map(async (name) => {
                try {
                    const detail = await milvusApi.describeResourceGroup(props.milvusCode, name);
                    return { ...detail, name };
                } catch {
                    // 单个资源组详情失败时保留名称占位，请求层已提示错误
                    return { name };
                }
            })
        );
    } catch {
        // 失败提示已由请求层统一 toast
        return undefined;
    }
};

// 统计所有数据库下的 Collection 总数（单库失败时跳过该库）
const fetchCollectionCount = async (dbNames: string[]): Promise<number> => {
    let total = 0;
    await Promise.all(
        dbNames.map(async (dbName) => {
            try {
                const res = await milvusApi.listCollections(props.milvusCode, dbName);
                total += (res || []).length;
            } catch {
                // 失败提示已由请求层统一 toast
            }
        })
    );
    return total;
};

// 切换实例/凭证的代际：丢弃过期响应，避免旧实例数据覆盖新实例展示
let loadSeq = 0;
const loadAll = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        // 版本、健康、库列表、资源组并行获取；库列表结果再用于统计 Collection 总数（不重复拉取库列表）
        const [ver, health, dbs, groups] = await Promise.all([
            fetchVersion(),
            fetchHealth(),
            fetchDatabases(),
            fetchResourceGroups(),
        ]);
        const databasesList = dbs ?? [];
        const dbNames = databasesList.map((db) => db.name || 'default');
        if (!dbNames.includes('default')) {
            dbNames.unshift('default');
        }
        const collectionCount = dbs === undefined ? 0 : await fetchCollectionCount(dbNames);
        if (seq !== loadSeq) return;
        if (ver !== undefined) version.value = ver;
        healthStatus.value = health.healthy;
        healthDetails.value = health.details;
        databases.value = databasesList;
        resourceGroups.value = groups ?? [];
        stats.value = { databaseCount: databasesList.length, collectionCount };
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const resetState = () => {
    version.value = '';
    healthStatus.value = null;
    healthDetails.value = [];
    databases.value = [];
    resourceGroups.value = [];
    activeResourceGroups.value = [];
    stats.value = { databaseCount: 0, collectionCount: 0 };
};

const getCapacityPercentage = (row: IResourceGroup) => {
    // 适配 Go SDK 返回的大驼峰字段名
    const capacity = Number(row.Capacity ?? row.capacity ?? 0);
    const numAvailableNode = Number(row.NumAvailableNode ?? row.numAvailableNode ?? row.availableNodes ?? 0);
    if (!Number.isFinite(capacity) || capacity <= 0 || !Number.isFinite(numAvailableNode)) return 0;
    const used = Math.round(((capacity - numAvailableNode) / capacity) * 100);
    return Math.min(100, Math.max(0, used));
};

const getCapacityColor = (row: IResourceGroup) => {
    const percentage = getCapacityPercentage(row);
    if (percentage < 50) return 'var(--el-color-success)';
    if (percentage < 80) return 'var(--el-color-warning)';
    return 'var(--el-color-danger)';
};

const getLoadedReplicaCount = (rg: IResourceGroup) => {
    const replicas = rg.NumLoadedReplica ?? rg.numLoadedReplica ?? {};
    return Object.keys(replicas).length;
};

onMounted(() => {
    void loadAll();
});

watch([() => props.milvusCode, () => milvusStore.authCertCode], () => {
    resetState();
    void loadAll();
});
</script>

<style scoped>
.system-info-container {
    height: 100%;
    overflow: auto;
    padding: 16px;
}

.operation-bar {
    margin-bottom: 16px;
    display: flex;
    gap: 8px;
}

.metrics-row {
    margin-bottom: 16px;
}

.metric-card {
    display: flex;
    align-items: center;
    padding: 16px;
}

/* 健康状态用整圈描边表达，不用单侧色条；颜色走可读语义色阶，暗色主题下才不是一层灰影 */
.metric-card.is-healthy {
    border: 1px solid var(--app-color-success-readable);
}

.metric-card.is-unhealthy {
    border: 1px solid var(--app-color-danger-readable);
}

.metric-icon {
    width: 48px;
    height: 48px;
    border-radius: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--font-size-2xl);
    margin-right: 16px;
    background-color: var(--el-fill-color-light);
    color: var(--el-text-color-regular);
}

.metric-icon.version {
    background-color: var(--el-color-primary-light-9);
    color: var(--app-color-primary-strong);
}

.metric-icon.healthy {
    background-color: var(--el-color-success-light-9);
    color: var(--app-color-success-readable);
}

.metric-icon.unhealthy {
    background-color: var(--el-color-danger-light-9);
    color: var(--app-color-danger-readable);
}

.metric-icon.database {
    background-color: var(--el-fill-color);
    color: var(--el-text-color-regular);
}

.metric-icon.collection {
    background-color: var(--el-color-warning-light-9);
    color: var(--app-color-warning-readable);
}

.metric-content {
    flex: 1;
    min-width: 0;
}

.metric-label {
    font-size: var(--font-size-xs);
    color: var(--app-text-meta);
    margin-bottom: 4px;
}

.metric-value {
    font-size: var(--font-size-xl);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}

.text-gray {
    color: var(--app-text-meta);
}

.info-card,
.health-detail-card {
    margin-bottom: 16px;
}

.card-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-weight: 600;
}

.health-item {
    padding: 4px 0;
}

.health-item-name {
    font-weight: 500;
    color: var(--el-text-color-primary);
}

.health-item-message {
    font-size: var(--font-size-xs);
    color: var(--app-text-meta);
    margin-top: 4px;
}

/* 资源组样式 */
.rg-collapse-title {
    display: flex;
    align-items: center;
    flex: 1;
    padding-right: 16px;
}

.rg-name {
    font-weight: 600;
    font-size: var(--font-size-base);
    margin-right: 16px;
    min-width: 150px;
}

.rg-node-tag,
.rg-replica-tag {
    margin-left: 8px;
}

.rg-section {
    margin-top: 16px;
}

.rg-section-title {
    font-size: var(--font-size-sm);
    font-weight: 600;
    color: var(--el-text-color-primary);
    margin-bottom: 8px;
}

.collection-tags {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
}

.collection-tag {
    margin: 0;
}

.config-info {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
}

.ml-2 {
    margin-left: 8px;
}

.mr-1 {
    margin-right: 4px;
}

.mb-1 {
    margin-bottom: 4px;
}

:deep(.el-card__header) {
    padding: 12px 16px;
    border-bottom: 1px solid var(--el-border-color-lighter);
}

:deep(.el-card__body) {
    padding: 16px;
}

:deep(.el-timeline-item__node) {
    display: flex;
    align-items: center;
    justify-content: center;
}
</style>
