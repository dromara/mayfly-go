<template>
    <div class="kafka-op h-full">
        <el-tabs v-model="activeTab" class="h-full flex flex-col" @tab-click="handleTabClick" v-loading="loading">
            <el-tab-pane :label="$t('mq.kafka.nodeManage')" name="node" lazy>
                <node-manage v-show="activeTab === 'node'" :kafka-code="kafkaCode" />
            </el-tab-pane>
            <el-tab-pane :label="$t('mq.kafka.topicManage')" name="topic" lazy>
                <topic-manage
                    v-show="activeTab === 'topic'"
                    :kafka-code="kafkaCode"
                    :topics="topics"
                    :loading="loading"
                    @produce="handleProduceMessage"
                    @consume="handleConsumeMessage"
                    @refresh="loadData"
                />
            </el-tab-pane>
            <el-tab-pane :label="$t('mq.kafka.produceMessage')" name="produce" lazy>
                <produce-message v-show="activeTab === 'produce'" :kafka-code="kafkaCode" :default-topic="selectedTopic" :topics="topicNames" />
            </el-tab-pane>
            <el-tab-pane :label="$t('mq.kafka.consumeMessage')" name="consume" lazy>
                <consume-message v-show="activeTab === 'consume'" :kafka-code="kafkaCode" :default-topic="selectedTopic" :topics="topicNames" :groups="groups" />
            </el-tab-pane>
            <el-tab-pane :label="$t('mq.kafka.consumerGroup')" name="group" lazy>
                <consumer-group v-show="activeTab === 'group'" :kafka-code="kafkaCode" :groups="groups" :loading="loading" @refresh="loadData" />
            </el-tab-pane>
        </el-tabs>
    </div>
</template>

<script lang="ts" setup>
import { computed, defineAsyncComponent, ref } from 'vue';
import { mqApi } from '../../api';
import type { KafkaGroup, KafkaTopicView } from '../../types';

const NodeManage = defineAsyncComponent(() => import('../component/NodeManage.vue'));
const TopicManage = defineAsyncComponent(() => import('../component/TopicManage.vue'));
const ProduceMessage = defineAsyncComponent(() => import('../component/ProduceMessage.vue'));
const ConsumeMessage = defineAsyncComponent(() => import('../component/ConsumeMessage.vue'));
const ConsumerGroup = defineAsyncComponent(() => import('../component/ConsumerGroup.vue'));

const props = defineProps<{
    kafkaCode?: string;
    tabKey?: string;
}>();

const activeTab = ref('node');
const kafkaCode = ref<string>(props.kafkaCode || '');
const selectedTopic = ref<string>('');
const loading = ref(false);
const topics = ref<KafkaTopicView[]>([]);
const groups = ref<KafkaGroup[]>([]);

// 计算属性：提取 topic 名称列表
const topicNames = computed(() => topics.value.map((item) => item.name));

const initKafka = (params: Record<string, unknown>) => {
    kafkaCode.value = (params.code as string) || '';
    selectedTopic.value = '';
    void loadData();
};

let loadSeq = 0;
const loadData = async () => {
    if (!kafkaCode.value) return;
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const code = kafkaCode.value;
        const [topicsRes, groupsRes] = await Promise.all([
            mqApi.kafkaTopicList.request({ code }),
            mqApi.kafkaGetGroups.request({ code }),
        ]);
        if (seq !== loadSeq) return;
        // 转换 topics 数据格式
        topics.value = (topicsRes || []).map(
            (topic) =>
                ({
                    name: topic.topic,
                    partitionCount: topic.partition_count || 0,
                    replicationFactor: topic.replication_factor || 0,
                    partitions: topic.partitions || [],
                    isInternal: topic.IsInternal,
                    status: topic.Err ? `Error: ${topic.Err}` : 'HEALTHY',
                }) as KafkaTopicView
        );
        groups.value = groupsRes || [];
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        if (seq === loadSeq) {
            loading.value = false;
        }
    }
};

const handleTabClick = (tab: { props: { name: string } }) => {
    // 切换 tab 时清空选中的 topic
    if (tab.props.name !== 'produce' && tab.props.name !== 'consume') {
        selectedTopic.value = '';
    }
};

const handleProduceMessage = (topic: string) => {
    selectedTopic.value = topic;
    activeTab.value = 'produce';
};

const handleConsumeMessage = (topic: string) => {
    selectedTopic.value = topic;
    activeTab.value = 'consume';
};

defineExpose({
    initKafka,
    onRefresh: () => {
        initKafka({ code: kafkaCode.value });
    },
    onClose: () => {
        loadSeq++;
        kafkaCode.value = '';
        selectedTopic.value = '';
        topics.value = [];
        groups.value = [];
        loading.value = false;
    },
});
</script>

<style scoped>
.kafka-op :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.kafka-op :deep(.el-tab-pane) {
  height: 100%;
  min-height: 0;
}
</style>
