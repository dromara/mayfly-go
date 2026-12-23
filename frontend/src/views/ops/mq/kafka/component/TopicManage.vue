<template>
    <div class="kafka-topic-manage h-full card p-1! flex flex-col gap-2">
        <div class="toolbar flex items-center justify-between mb-2">
            <div class="flex items-center">
                <el-input v-model="searchTopic" :placeholder="$t('mq.kafka.searchTopic')" clearable size="small" class="w-60" @clear="loadTopics" />
                <el-button @click="loadTopics" icon="refresh" :loading="loading" size="small" plain class="ml-2">
                    {{ $t('common.refresh') }}
                </el-button>
                <el-button @click="showCreateTopicDialog" type="primary" size="small" icon="plus" v-auth="'kafka:topic:create'">
                    {{ $t('mq.kafka.createTopic') }}
                </el-button>
                <el-button @click="openViewPartitions" type="primary" size="small" icon="data-line">
                    {{ $t('mq.kafka.partitions') }}
                </el-button>
            </div>
            <span class="text-sm text-muted-foreground">{{ $t('common.total') }} {{ filteredTopics.length }}</span>
        </div>

        <el-table :data="filteredTopics" stripe class="w-full" v-loading="loading" @row-contextmenu="handleRowContextmenu">
            <el-table-column prop="name" :label="$t('mq.kafka.topicName')" min-width="200">
                <template #default="{ row }">
                    <el-link type="primary" @click="viewTopicConfig(row)">{{ row.name }}</el-link>
                </template>
            </el-table-column>
            <el-table-column prop="partitionCount" :label="$t('mq.kafka.partitions')" min-width="100">
                <template #default="{ row }">
                    <el-link type="primary" @click="viewPartitions(row)">{{ row.partitionCount }}</el-link>
                </template>
            </el-table-column>
            <el-table-column prop="replicationFactor" :label="$t('mq.kafka.replicationFactor')" min-width="120" />
            <el-table-column prop="status" :label="$t('mq.kafka.topicStatus')" min-width="100">
                <template #default="{ row }">
                    <el-tag :type="row.status === 'HEALTHY' ? 'success' : 'danger'" size="small">{{ row.status }}</el-tag>
                </template>
            </el-table-column>
            <el-table-column prop="isInternal" :label="$t('mq.kafka.topicIsInternal')" min-width="100">
                <template #default="{ row }">
                    <el-tag :type="row.isInternal ? 'success' : 'danger'" size="small">{{ row.isInternal ? 'Y' : 'N' }}</el-tag>
                </template>
            </el-table-column>
            <el-table-column :label="$t('common.operation')" width="130" align="center">
                <template #default="{ row }">
                    <el-dropdown trigger="click" @command="handleTopicCommand($event, row)">
                        <el-button type="primary" size="small" link>
                            {{ $t('common.operation') }}
                        </el-button>
                        <template #dropdown>
                            <el-dropdown-menu>
                                <el-dropdown-item command="produce" icon="upload" v-auth="'kafka:topic:produce'">
                                    {{ $t('mq.kafka.produceMessage') }}
                                </el-dropdown-item>
                                <el-dropdown-item command="consume" icon="download" v-auth="'kafka:topic:consume'">
                                    {{ $t('mq.kafka.consumeMessage') }}
                                </el-dropdown-item>
                                <el-dropdown-item command="partitions" icon="data-line">
                                    {{ $t('mq.kafka.viewPartitions') }}
                                </el-dropdown-item>
                                <el-dropdown-item command="config" icon="setting">
                                    {{ $t('mq.kafka.viewConfig') }}
                                </el-dropdown-item>
                                <el-dropdown-item command="delete" icon="delete" v-auth="'kafka:topic:delete'" divided>
                                    {{ $t('common.delete') }}
                                </el-dropdown-item>
                            </el-dropdown-menu>
                        </template>
                    </el-dropdown>
                </template>
            </el-table-column>
        </el-table>

        <contextmenu :dropdown="contextmenu.dropdown" :items="contextmenu.items" ref="contextmenuRef" />

        <!-- 创建 Topic 对话框 -->
        <el-dialog :title="$t('mq.kafka.createTopic')" v-model="createTopicDialog.visible" width="600px" :close-on-click-modal="false">
            <auto-form ref="createTopicFormRef" v-model="createTopicDialog.form" :items="createTopicItems" label-width="auto" />
            <template #footer>
                <el-button @click="createTopicDialog.visible = false">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" @click="confirmCreateTopic" :loading="createTopicDialog.loading">
                    {{ $t('common.confirm') }}
                </el-button>
            </template>
        </el-dialog>

        <!-- 创建 partitions 对话框 -->
        <el-dialog :title="$t('mq.kafka.createPartitions')" v-model="createPartitionsDialog.visible" width="600px" :close-on-click-modal="false">
            <auto-form ref="createPartitionsFormRef" v-model="createPartitionsDialog.form" :items="createPartitionsItems" label-width="auto" />
            <template #footer>
                <el-button @click="createPartitionsDialog.visible = false">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" @click="confirmCreatePartitions" :loading="createPartitionsDialog.loading">
                    {{ $t('common.confirm') }}
                </el-button>
            </template>
        </el-dialog>

        <!-- Topic 配置对话框 -->
        <el-drawer
            :append-to-body="false"
            v-model="topicConfigDialog.visible"
            :before-close="cancelViewTopicConfig"
            :destroy-on-close="true"
            :close-on-click-modal="false"
            size="80%"
            :title="`${$t('mq.kafka.topicConfig')} [${topicConfigDialog.topic}] `"
        >
            <div class="toolbar">
                <div class="">
                    <el-input v-model="searchTopicConfig" :placeholder="$t('mq.kafka.configName')" clearable size="small" class="mb-2" />
                </div>
                <span class="text-sm text-muted-foreground">{{ $t('common.total') }} {{ filteredTopicConfigs.length }}</span>
            </div>

            <el-table :data="filteredTopicConfigs" stripe class="w-full" v-loading="loading">
                <el-table-column type="index" label="#" width="50" />
                <el-table-column prop="Key" :label="$t('mq.kafka.configName')" min-width="200" />
                <el-table-column prop="Value" :label="$t('mq.kafka.configValue')" min-width="300" />
                <el-table-column prop="Source" :label="$t('mq.kafka.configSource')" min-width="150" />
                <el-table-column prop="Sensitive" :label="$t('mq.kafka.configSensitive')" min-width="150" />
            </el-table>
        </el-drawer>
        <!--    Topic　分区信息    -->
        <el-drawer
            :append-to-body="false"
            v-model="topicPartitionsDialog.visible"
            :before-close="cancelViewTopicPartitions"
            :destroy-on-close="true"
            :close-on-click-modal="false"
            size="80%"
            :title="`${$t('mq.kafka.topicPartitions')} [${topicPartitionsDialog.topic}] `"
        >
            <div class="toolbar flex items-center justify-between mb-2">
                <div class="flex items-center">
                    <el-select
                        v-model="topicPartitionsDialog.topic"
                        :placeholder="$t('mq.kafka.selectTopicPlaceholder')"
                        clearable
                        size="small"
                        filterable
                        class="w-[150px]"
                        @change="loadTopicPartitions"
                    >
                        <el-option v-for="topic in topics" :key="topic.name" :label="topic.name" :value="topic.name" />
                    </el-select>

                    <el-button @click="showCreatePartitionsDialog" class="ml-3" type="primary" size="small" icon="plus" v-auth="'kafka:topic:create'">
                        {{ $t('mq.kafka.createPartitions') }}
                    </el-button>
                </div>
                <span class="text-sm text-muted-foreground">{{ $t('common.total') }} {{ topicPartitionsDialog.topicPartitions.length }}</span>
            </div>

            <el-table :data="topicPartitionsDialog.topicPartitions" class="w-full" v-loading="loading">
                <el-table-column type="index" label="ID" width="50" :index="topicPartitionsIndexMethod" />
                <el-table-column prop="leader" label="Leader" min-width="150" />
                <el-table-column prop="Health" label="Health" min-width="150">
                    <template #default="{ row }">
                        <el-tag :type="!row.err ? 'success' : 'danger'" size="small">{{ !row.err ? 'HEALTHY' : `Error: ${row.err}` }}</el-tag>
                    </template>
                </el-table-column>
                <el-table-column prop="LeaderEpoch" label="LeaderEpoch" min-width="150" />
                <el-table-column prop="OfflineReplicas" label="OfflineReplicas" min-width="150" />
                <el-table-column prop="replicas" label="replicas" min-width="150">
                    <template #default="{ row }">
                        <el-tag v-for="(replica, index) in row.replicas" :key="index">
                            {{ replica }}
                        </el-tag>
                    </template>
                </el-table-column>
                <el-table-column prop="isr" label="isr" min-width="150">
                    <template #default="{ row }">
                        <el-tag v-for="(isr, index) in row.isr" :key="index">
                            {{ isr }}
                        </el-tag>
                    </template>
                </el-table-column>
            </el-table>
        </el-drawer>
    </div>
</template>

<script lang="ts" setup>
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { computed, nextTick, onBeforeUnmount, reactive, ref, toRefs, useTemplateRef } from 'vue';
import { mqApi } from '../../api';
import type { KafkaConfigEntry, KafkaTopicPartition, KafkaTopicView } from '../../types';

const props = defineProps({
    kafkaCode: {
        type: String,
        required: true,
    },
    topics: {
        type: Array as () => KafkaTopicView[],
        default: () => [],
    },
    loading: {
        type: Boolean,
        default: false,
    },
});

const emits = defineEmits(['produce', 'consume', 'refresh']);

const searchTopic = ref('');
const searchTopicConfig = ref('');

const state = reactive({
    createTopicDialog: {
        visible: false,
        loading: false,
        form: {
            topic: '',
            numPartitions: 1,
            replicationFactor: 1,
        },
    },
    createPartitionsDialog: {
        visible: false,
        loading: false,
        form: {
            topic: '',
            numPartitions: 1,
        },
    },
    topicConfigDialog: {
        visible: false,
        topic: '',
        topicConfigs: [] as KafkaConfigEntry[],
    },
    topicPartitionsDialog: {
        visible: false,
        topic: '',
        topicPartitions: [] as KafkaTopicPartition[],
    },
    contextmenu: {
        dropdown: {
            x: 0,
            y: 0,
        },
        items: [
            new ContextmenuItem('produce', 'mq.kafka.produceMessage')
                .withIcon('upload')
                .withPermission('kafka:topic:produce')
                .withOnClick((data: KafkaTopicView) => handleProduceMessage(data)),
            new ContextmenuItem('consume', 'mq.kafka.consumeMessage')
                .withIcon('download')
                .withPermission('kafka:topic:consume')
                .withOnClick((data: KafkaTopicView) => handleConsumeMessage(data)),
            new ContextmenuItem('partitions', 'mq.kafka.viewPartitions').withIcon('data-line').withOnClick((data: KafkaTopicView) => viewPartitions(data)),
            new ContextmenuItem('config', 'mq.kafka.viewConfig').withIcon('setting').withOnClick((data: KafkaTopicView) => viewTopicConfig(data)),
            new ContextmenuItem('delete', 'common.delete')
                .withIcon('delete')
                .withPermission('kafka:topic:delete')
                .withOnClick((data: KafkaTopicView) => handleDeleteTopic(data)),
        ] as ContextmenuItem[],
    },
});

const { createTopicDialog, createPartitionsDialog, topicConfigDialog, topicPartitionsDialog, contextmenu } = toRefs(state);
const contextmenuRef = ref();

const topicPartitionsIndexMethod = (index: number) => {
    return index;
};

// 使用 computed 包装 props，保持模板中的响应性
const topics = computed(() => props.topics);
const loading = computed(() => props.loading);

const filteredTopicConfigs = computed(() => {
    if (!searchTopicConfig.value) {
        return state.topicConfigDialog.topicConfigs;
    }
    return state.topicConfigDialog.topicConfigs.filter((config) => config.Key.toLowerCase().includes(searchTopicConfig.value.toLowerCase()));
});
const createTopicFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('createTopicFormRef');
const createPartitionsFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('createPartitionsFormRef');
let loadPartitionsTimer: ReturnType<typeof setTimeout> | null = null;

onBeforeUnmount(() => {
    if (loadPartitionsTimer) {
        clearTimeout(loadPartitionsTimer);
        loadPartitionsTimer = null;
    }
});

/** 创建 Topic 表单声明（原 rules 键名与字段不匹配，此处同步修正为真实校验） */
const createTopicItems: AutoFormItem[] = [
    { prop: 'topic', label: 'mq.kafka.topicName', required: true, placeholder: 'mq.kafka.topicNamePlaceholder' },
    { prop: 'numPartitions', label: 'mq.kafka.partitions', type: 'number', min: 1, max: 100, required: true },
    { prop: 'replicationFactor', label: 'mq.kafka.replicationFactor', type: 'number', min: 1, max: 10, required: true },
];
const createPartitionsItems: AutoFormItem[] = [{ prop: 'numPartitions', label: 'mq.kafka.partitions', type: 'number', min: 1, max: 100, required: true }];

const filteredTopics = computed(() => {
    if (!searchTopic.value) {
        return props.topics;
    }
    return props.topics.filter((topic) => topic.name.toLowerCase().includes(searchTopic.value.toLowerCase()));
});

const loadTopics = () => {
    emits('refresh');
};

const loadTopicPartitions = (topicName?: string) => {
    // 根据选中的 topic 名称查找对应的 topic 数据并更新分区信息；清空选择时一并清空分区表
    if (!topicName) {
        state.topicPartitionsDialog.topicPartitions = [];
        return;
    }
    const selectedTopic = props.topics.find((t) => t.name === topicName);
    state.topicPartitionsDialog.topicPartitions = selectedTopic?.partitions ?? [];
};

const showCreateTopicDialog = () => {
    state.createTopicDialog.form = {
        topic: '',
        numPartitions: 1,
        replicationFactor: 1,
    };
    state.createTopicDialog.visible = true;
};
const showCreatePartitionsDialog = () => {
    if (!state.topicPartitionsDialog.topic) {
        Msg.warning('mq.kafka.selectTopicWarning');
        return;
    }

    state.createPartitionsDialog.form = {
        topic: state.topicPartitionsDialog.topic,
        numPartitions: 1,
    };
    state.createPartitionsDialog.visible = true;
};

const confirmCreateTopic = async () => {
    if (!createTopicFormRef.value || state.createTopicDialog.loading) return;
    const valid = await Promise.resolve(createTopicFormRef.value.validate())
        .then(() => true)
        .catch(() => false);
    if (!valid) return;
    state.createTopicDialog.loading = true;
    try {
        await mqApi.kafkaTopicCreate.request({
            code: props.kafkaCode,
            ...state.createTopicDialog.form,
        });
        Msg.saveSuccess();
        state.createTopicDialog.visible = false;
        emits('refresh');
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        state.createTopicDialog.loading = false;
    }
};
const confirmCreatePartitions = async () => {
    if (!createPartitionsFormRef.value || state.createPartitionsDialog.loading) return;
    const valid = await Promise.resolve(createPartitionsFormRef.value.validate())
        .then(() => true)
        .catch(() => false);
    if (!valid) return;
    state.createPartitionsDialog.loading = true;
    try {
        await mqApi.kafkaTopicCreatePartitions.request({
            code: props.kafkaCode,
            ...state.createPartitionsDialog.form,
        });
        Msg.saveSuccess();
        state.createPartitionsDialog.visible = false;
        emits('refresh');
        await nextTick();
        if (loadPartitionsTimer) clearTimeout(loadPartitionsTimer);
        const topicName = state.createPartitionsDialog.form.topic;
        loadPartitionsTimer = setTimeout(() => {
            loadPartitionsTimer = null;
            loadTopicPartitions(topicName);
        }, 200);
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        state.createPartitionsDialog.loading = false;
    }
};

let topicConfigSeq = 0;
const viewTopicConfig = async (topic: KafkaTopicView) => {
    const seq = ++topicConfigSeq;
    try {
        const res = await mqApi.kafkaTopicInfo.request({
            code: props.kafkaCode,
            topic: topic.name,
        });
        if (seq !== topicConfigSeq) return;
        state.topicConfigDialog.topic = topic.name;
        const configs = [...(res?.Configs ?? [])];
        configs.sort((a, b) => a.Key.localeCompare(b.Key));
        state.topicConfigDialog.topicConfigs = configs;
        state.topicConfigDialog.visible = true;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const cancelViewTopicConfig = () => {
    state.topicConfigDialog.visible = false;
    searchTopicConfig.value = '';
    state.topicConfigDialog.topicConfigs = [];
    state.topicConfigDialog.topic = '';
};
const cancelViewTopicPartitions = () => {
    state.topicPartitionsDialog.visible = false;
    state.topicPartitionsDialog.topicPartitions = [];
    state.topicPartitionsDialog.topic = '';
};

const handleDeleteTopic = async (topic: KafkaTopicView) => {
    if (!(await useI18nDeleteConfirm(topic.name))) {
        return;
    }
    try {
        await mqApi.kafkaTopicDelete.request({
            code: props.kafkaCode,
            topic: topic.name,
        });
        Msg.deleteSuccess();
        emits('refresh');
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const viewPartitions = (topic: KafkaTopicView) => {
    state.topicPartitionsDialog.topicPartitions = topic.partitions;
    state.topicPartitionsDialog.topic = topic.name;
    state.topicPartitionsDialog.visible = true;
};

const openViewPartitions = () => {
    state.topicPartitionsDialog.visible = true;
};

const handleProduceMessage = (topic: KafkaTopicView) => {
    emits('produce', topic.name);
};

const handleConsumeMessage = (topic: KafkaTopicView) => {
    emits('consume', topic.name);
};

const handleTopicCommand = (command: string, topic: KafkaTopicView) => {
    switch (command) {
        case 'produce':
            handleProduceMessage(topic);
            break;
        case 'consume':
            handleConsumeMessage(topic);
            break;
        case 'partitions':
            viewPartitions(topic);
            break;
        case 'config':
            viewTopicConfig(topic);
            break;
        case 'delete':
            handleDeleteTopic(topic);
            break;
    }
};

const handleRowContextmenu = (row: unknown, _column: unknown, event: MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    const { clientX, clientY } = event;
    state.contextmenu.dropdown.x = clientX;
    state.contextmenu.dropdown.y = clientY;
    contextmenuRef.value?.openContextmenu(row);
};
</script>

<style scoped>
.kafka-topic-manage :deep(.el-table) {
  flex: 1;
  min-height: 0;
}
.kafka-topic-manage .toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
