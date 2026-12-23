<template>
    <div class="kafka-produce-message h-full card p-1!">
        <auto-form ref="produceFormRef" v-model="form" :items="produceItems" label-width="auto" size="small">
            <template #topic>
                <el-select v-model="form.topic" filterable :placeholder="$t('mq.kafka.selectTopicPlaceholder')">
                    <el-option v-for="topic in topics" :key="topic" :label="topic" :value="topic" />
                </el-select>
            </template>
            <template #value>
                <monaco-editor v-model="form.value" language="json" height="200px" :can-change-mode="true" />
            </template>
            <template #headers>
                <div class="w-full">
                    <el-button @click="addHeader" type="primary" size="small" icon="plus">
                        {{ $t('mq.kafka.addHeader') }}
                    </el-button>
                    <div class="mt-2" v-if="form.headers && form.headers.length > 0">
                        <div v-for="(header, index) in form.headers" :key="index" class="flex items-center mb-2">
                            <el-input v-model="header.key" :placeholder="$t('mq.kafka.headerKey')" size="small" class="w-60 mr-2" />
                            <el-input v-model="header.value" :placeholder="$t('mq.kafka.headerValue')" size="small" class="w-80 mr-2" />
                            <el-button @click="removeHeader(index)" type="danger" size="small" icon="delete" />
                        </div>
                    </div>
                </div>
            </template>
        </auto-form>

        <div class="mt-2 flex gap-2">
            <el-button @click="resetForm" icon="refresh">{{ $t('common.reset') }}</el-button>
            <el-button @click="sendMessage" type="primary" icon="upload" :loading="sending">
                {{ $t('mq.kafka.sendMessage') }}
            </el-button>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { Msg } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { defineAsyncComponent, reactive, ref, toRefs, watch } from 'vue';
import { mqApi } from '../../api';

const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

interface Header {
    key: string;
    value: string;
}

const props = defineProps({
    kafkaCode: {
        type: String,
        required: true,
    },
    defaultTopic: {
        type: String,
        default: '',
    },
    topics: {
        type: Array as () => string[],
        default: () => [],
    },
});

const produceFormRef = ref();
const sending = ref(false);

const state = reactive({
    form: {
        topic: '',
        key: '',
        value: '',
        partition: 0,
        headers: [] as Header[],
        times: 1,
        compression: '',
    },
});

const { form } = toRefs(state);

/** 发送消息表单声明（topic/messageBody/headers 为 custom 插槽） */
const produceItems: AutoFormItem[] = [
    { prop: 'topic', label: 'mq.kafka.selectTopic', type: 'custom', required: true, span: 8 },
    { prop: 'key', label: 'mq.kafka.messageKey', placeholder: 'mq.kafka.messageKeyPlaceholder', span: 8 },
    { prop: 'partition', label: 'mq.kafka.partition', type: 'number', min: 0, max: 100, tooltip: 'mq.kafka.partitionPlaceholder', span: 8 },
    { prop: 'value', label: 'mq.kafka.messageBody', type: 'custom', required: true },
    { prop: 'headers', label: 'mq.kafka.messageHeaders', type: 'custom' },
    { prop: 'times', label: 'mq.kafka.sendTimes', type: 'number', min: 1, max: 100, span: 6 },
    {
        prop: 'compression',
        label: 'mq.kafka.compression',
        type: 'select',
        span: 6,
        placeholder: 'mq.kafka.compressionPlaceholder',
        props: { teleported: false },
        // 压缩算法是协议标识，不做 i18n 翻译（raw 避免撞到同名文案 key）
        options: [
            { label: 'none', value: '', raw: true },
            { label: 'gzip', value: 'gzip', raw: true },
            { label: 'lz4', value: 'lz4', raw: true },
            { label: 'zstd', value: 'zstd', raw: true },
            { label: 'snappy', value: 'snappy', raw: true },
        ],
    },
];

watch(
    () => props.defaultTopic,
    (newTopic) => {
        state.form.topic = newTopic || '';
    },
    { immediate: true }
);

const addHeader = () => {
    if (!state.form.headers) {
        state.form.headers = [];
    }
    state.form.headers.push({ key: '', value: '' });
};

const removeHeader = (index: number) => {
    state.form.headers.splice(index, 1);
};

const resetForm = () => {
    state.form = {
        topic: props.defaultTopic || '',
        key: '',
        value: '',
        partition: 0,
        headers: [] as Header[],
        times: 1,
        compression: '',
    };
};

const sendMessage = async () => {
    if (!produceFormRef.value || sending.value) return;
    const valid = await Promise.resolve(produceFormRef.value.validate())
        .then(() => true)
        .catch(() => false);
    if (!valid) return;

    sending.value = true;
    try {
        const param = {
            code: props.kafkaCode,
            topic: state.form.topic,
            key: state.form.key,
            value: state.form.value,
            partition: state.form.partition,
            headers: state.form.headers.filter((h: Header) => h.key || h.value),
            times: state.form.times,
            compression: state.form.compression,
        };

        await mqApi.kafkaTopicProduce.request(param);
        Msg.operateSuccess();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        sending.value = false;
    }
};
</script>

<style scoped>
.kafka-produce-message {
  /* 只允许纵向滚动：AutoForm 栅格的 el-row 带 gutter 负边距（左右各 -8px），
     而本容器 p-1 横向内边距不足 8px，overflow:auto 会多出一条横向滚动条 */
  overflow-y: auto;
  overflow-x: hidden;
}
</style>
