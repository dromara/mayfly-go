<template>
    <div class="component-container gap-[8px]">
        <div class="card p-2!">
            <el-row justify="space-between">
                <el-col :span="16">
                    <el-row :gutter="5">
                        <el-col :span="6">
                            <el-input :placeholder="$t('docker.containerName')" v-model="params.name" plain clearable></el-input>
                        </el-col>
                        <el-col :span="6">
                            <EnumSelect v-model="params.state" :enums="ContainerStateEnum" :placeholder="$t('docker.status')" clearable />
                        </el-col>
                        <el-col :span="8">
                            <el-button @click="getContainers" type="primary" icon="refresh" circle plain></el-button>
                        </el-col>
                    </el-row>
                </el-col>

                <el-col :span="8">
                    <el-row justify="end">
                        <el-button @click="openContainerCreate" type="success" icon="plus" plain>{{ $t('docker.createContainer') }}</el-button>
                    </el-row>
                </el-col>
            </el-row>
        </div>

        <el-table :data="filterTableDatas" v-loading="state.loadingContainers">
            <el-table-column prop="name" :label="$t('docker.name')" :min-width="120" show-overflow-tooltip> </el-table-column>
            <el-table-column prop="imageName" :label="$t('docker.image')" :min-width="150" show-overflow-tooltip> </el-table-column>

            <el-table-column prop="state" :label="$t('common.status')" :min-width="110">
                <template #default="{ row }">
                    <el-dropdown @command="handleCommand">
                        <el-button :type="EnumValue.getEnumByValue(ContainerStateEnum, row.state)?.tag.type" plain size="small">
                            {{ $t(EnumValue.getLabelByValue(ContainerStateEnum, row.state)) || '-' }}
                            <SvgIcon class="ml-1" :name="EnumValue.getEnumByValue(ContainerStateEnum, row.state)?.extra.icon" />
                        </el-button>

                        <template #dropdown>
                            <el-dropdown-menu>
                                <el-dropdown-item :command="{ type: 'restart', row }">
                                    {{ $t('docker.restart') }}
                                </el-dropdown-item>

                                <el-dropdown-item :disabled="row.state == ContainerStateEnum.Stop.value" :command="{ type: 'stop', row }">
                                    {{ $t('docker.stop') }}
                                </el-dropdown-item>
                            </el-dropdown-menu>
                        </template>
                    </el-dropdown>
                </template>
            </el-table-column>

            <el-table-column prop="stats" :label="$t('docker.stats')" :min-width="130">
                <template #default="{ row }">
                    <SvgIcon v-if="getLoadingState(row.containerId)" class="is-loading" name="loading" color="var(--el-color-primary)" />

                    <span v-else-if="row.stats">
                        <el-row>
                            <el-text size="small" class="font11">
                                {{ $t('docker.cpu') }}:
                                <span>{{ Number(row.stats.cpuPercent).toFixed(2) }}%</span>
                            </el-text>
                        </el-row>

                        <el-row>
                            <el-text size="small" class="font11">
                                {{ $t('docker.memory') }}:
                                <span>{{ Number(row.stats.memoryPercent).toFixed(2) }}%</span>
                            </el-text>

                            <el-popover placement="right" :width="300" trigger="hover">
                                <template #reference>
                                    <SvgIcon class="mt5 ml5" color="var(--el-color-primary)" name="MoreFilled" />
                                </template>

                                <el-row>
                                    <el-col :span="12">
                                        <el-statistic :title="$t('docker.cpuUsage')" :value="row.stats.cpuTotalUsage" :formatter="formatCpuValue" :precision="2">
                                        </el-statistic>
                                    </el-col>
                                    <el-col :span="12">
                                        <el-statistic :title="$t('docker.cpuTotal')" :value="row.stats.systemUsage" :formatter="formatCpuValue" :precision="2">
                                        </el-statistic>
                                    </el-col>
                                </el-row>

                                <el-row>
                                    <el-col :span="12">
                                        <el-statistic :title="$t('docker.memUsage')" :value="row.stats.memoryUsage" :formatter="formatByteSize" :precision="2">
                                        </el-statistic>
                                    </el-col>
                                    <el-col :span="12">
                                        <el-statistic :title="$t('docker.memLimit')" :value="row.stats.memoryLimit" :formatter="formatByteSize" :precision="2">
                                        </el-statistic>
                                    </el-col>
                                </el-row>
                            </el-popover>
                        </el-row>
                    </span>

                    <span v-else>-</span>
                </template>
            </el-table-column>

            <el-table-column prop="networks" :label="$t('docker.ip')" :min-width="110">
                <template #default="scope">
                    <el-tag v-for="network in scope.row.networks" :key="network" type="primary">{{ network || '-' }}</el-tag>
                </template>
            </el-table-column>

            <el-table-column prop="ports" :label="$t('machine.port')" :min-width="160">
                <template #default="scope">
                    <el-tag v-for="port in scope.row.ports" :key="port" type="primary">{{ port }}</el-tag>
                </template>
            </el-table-column>

            <el-table-column prop="createTime" :label="$t('common.createTime')" width="160">
                <template #default="scope">
                    {{ formatDate(scope.row.createTime) }}
                </template>
            </el-table-column>

            <el-table-column prop="status" :label="$t('docker.uptime')" :min-width="120"> </el-table-column>

            <el-table-column :label="$t('common.operation')" :min-width="180">
                <template #default="{ row }">
                    <el-row>
                        <el-button @click="openTerminal(row)" :disabled="row.state != ContainerStateEnum.Running.value" type="primary" link plain>
                            SSH
                        </el-button>

                        <el-button @click="openLog(row)" type="success" link plain>{{ $t('docker.log') }}</el-button>

                        <el-dropdown @command="handleCommand">
                            <el-button type="primary" link plain class="ml-3"> {{ $t('common.more') }} <SvgIcon name="arrow-down" :size="12" /> </el-button>

                            <template #dropdown>
                                <el-dropdown-menu>
                                    <el-dropdown-item :command="{ type: 'remove', row }">
                                        {{ $t('common.delete') }}
                                    </el-dropdown-item>
                                </el-dropdown-menu>
                            </template>
                        </el-dropdown>
                    </el-row>
                </template>
            </el-table-column>
        </el-table>
    </div>

    <el-dialog
        v-if="terminalDialog.visible"
        :title="terminalDialog.title"
        v-model="terminalDialog.visible"
        width="80%"
        body-class="h-[65vh]"
        :close-on-click-modal="false"
        :modal="false"
        @close="closeTerminal"
        draggable
        append-to-body
    >
        <TerminalBody ref="terminal" :socket-url="getDockerExecSocketUrl(props.code, terminalDialog.containerId)" />
    </el-dialog>

    <ContainerLog v-model:visible="logDialog.visible" :code="props.code" :container-id="logDialog.containerId" :title="logDialog.title" />

    <ContainerCreate v-model:visible="containerCreateDialog.visible" :code="props.code" @success="getContainers" />
</template>

<script lang="ts" setup>
import EnumValue from '@/common/Enum';
import { formatByteSize, formatDate } from '@/common/utils/format';
import { fuzzyMatchField } from '@/common/utils/string';
import EnumSelect from '@/components/enum-select/EnumSelect.vue';
import SvgIcon from '@/components/svg-icon/index.vue';
import TerminalBody from '@/components/terminal/TerminalBody.vue';
import { useDataState } from '@/hooks/useDataState';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { computed, defineAsyncComponent, onMounted, reactive, toRefs, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { dockerApi, getDockerExecSocketUrl } from '../api';
import { ContainerStateEnum } from '../enums';
import type { ContainerListItem } from '../types';

const ContainerLog = defineAsyncComponent(() => import('./ContainerLog.vue'));
const ContainerCreate = defineAsyncComponent(() => import('./ContainerCreate.vue'));

const props = defineProps({
    code: {
        type: String,
        default: '',
    },
});

const state = reactive({
    params: {
        code: props.code,
        name: '',
        state: null,
    },
    loadingContainers: false,
    containers: [] as ContainerListItem[],
    terminalDialog: {
        visible: false,
        title: '',
        containerId: '',
    },
    logDialog: {
        visible: false,
        title: '',
        containerId: '',
    },
    containerCreateDialog: {
        visible: false,
        title: '',
        containerId: '',
    },
});

const { params, terminalDialog, logDialog, containerCreateDialog } = toRefs(state);
const { t } = useI18n();

// 容器状态加载状态，key -> containerId, value -> loading
const { setState: setLoadingState, getState: getLoadingState } = useDataState<string, boolean>();

onMounted(() => {
    void getContainers();
});

watch(
    () => props.code,
    () => {
        void getContainers();
    }
);

const filterTableDatas = computed(() => {
    let tables: ContainerListItem[] = state.containers;
    const nameSearch = state.params.name;
    const stateSearch = state.params.state;

    if (stateSearch) {
        tables = tables.filter((table) => {
            return table.state === stateSearch;
        });
    }

    if (nameSearch) {
        tables = fuzzyMatchField(nameSearch, tables, (table) => table.name);
    }

    return tables;
});

let containersSeq = 0;
const getContainers = async () => {
    if (!props.code) {
        return;
    }
    const seq = ++containersSeq;
    state.params.code = props.code;
    state.loadingContainers = true;
    try {
        const res = await dockerApi.containers.request(state.params);
        if (seq !== containersSeq) return;
        state.containers = res ?? [];
        void setContainersStats(state.containers.slice(), { ...state.params }, seq);
    } catch {
        // 失败提示由请求层统一弹出：这里兜住拒绝，避免成为未处理异常
    } finally {
        if (seq === containersSeq) {
            state.loadingContainers = false;
        }
    }
};

/** 统计为二次拉取：按本次获取到的容器快照回填，竞态时旧响应不覆盖新列表 */
const setContainersStats = async (containers: ContainerListItem[], params: typeof state.params, seq: number) => {
    if (containers.length === 0) {
        return;
    }
    const running = containers.filter((container) => container.state === ContainerStateEnum.Running.value);
    running.forEach((container) => setLoadingState(container.containerId, true));
    try {
        const res = await dockerApi.containersStats.request(params);
        if (seq !== containersSeq) return;
        containers.forEach((container) => {
            const stats = res?.find((stat) => stat.containerId === container.containerId);
            if (stats) {
                container.stats = stats;
            }
        });
    } catch {
        // 失败提示由请求层统一弹出
    } finally {
        if (seq === containersSeq) {
            running.forEach((container) => setLoadingState(container.containerId, false));
        }
    }
};

const containerRestart = async (param: Pick<ContainerListItem, 'containerId' | 'name'>) => {
    try {
        await dockerApi.containerRestart.request({ code: props.code, containerId: param.containerId });
        Msg.operateSuccess();
        void getContainers();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const containerStop = async (param: Pick<ContainerListItem, 'containerId' | 'name'>) => {
    if (!(await useI18nConfirm('docker.stopContainerConfirm', { name: param.name }))) {
        return;
    }
    try {
        await dockerApi.containerStop.request({ code: props.code, containerId: param.containerId });
        Msg.operateSuccess();
        void getContainers();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const containerRemove = async (param: Pick<ContainerListItem, 'containerId' | 'name'>) => {
    if (!(await useI18nConfirm('docker.removeContainerConfirm', { name: param.name }))) {
        return;
    }
    try {
        await dockerApi.containerRemove.request({ code: props.code, containerId: param.containerId });
        Msg.deleteSuccess();
        void getContainers();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const openTerminal = (row: ContainerListItem) => {
    state.terminalDialog.containerId = row.containerId;
    state.terminalDialog.title = `${t('docker.terminal')} - ${row.name}`;
    state.terminalDialog.visible = true;
};

const closeTerminal = () => {
    state.terminalDialog.visible = false;
};

const openLog = (row: ContainerListItem) => {
    state.logDialog.containerId = row.containerId;
    state.logDialog.title = `${t('docker.log')} - ${row.name}`;
    state.logDialog.visible = true;
};

const handleCommand = (commond: { type: string; row: ContainerListItem }) => {
    const row = commond.row;
    const type = commond.type;
    switch (type) {
        case 'restart': {
            void containerRestart({ containerId: row.containerId, name: row.name });
            return;
        }
        case 'stop': {
            void containerStop({ containerId: row.containerId, name: row.name });
            return;
        }
        case 'remove': {
            void containerRemove({ containerId: row.containerId, name: row.name });
            return;
        }
    }
};

const openContainerCreate = () => {
    state.containerCreateDialog.visible = true;
};

function formatCpuValue(t: number) {
    const num = 1000;
    if (t < num) return t + ' ns';
    if (t < Math.pow(num, 2)) return Number((t / num).toFixed(2)) + ' μs';
    if (t < Math.pow(num, 3)) return Number((t / Math.pow(num, 2)).toFixed(2)) + ' ms';
    return Number((t / Math.pow(num, 3)).toFixed(2)) + ' s';
}
</script>

