<template>
    <el-select v-model="localValue" multiple :placeholder="$t('alert.selectNotifyChannel')" style="width: 100%">
        <el-option v-for="ch in channels" :key="ch.id" :label="ch.name" :value="ch.id" />
    </el-select>
</template>

<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { Msg } from '@/hooks/useI18n';
import { channelApi } from '@/views/msg/api';

const props = defineProps<{
    modelValue: number[];
}>();

const emit = defineEmits<{
    (e: 'update:modelValue', value: number[]): void;
}>();

const localValue = computed({
    get: () => props.modelValue || [],
    set: (val) => emit('update:modelValue', val),
});

const channels = ref<{ id: number; name: string }[]>([]);

const loadChannels = async () => {
    try {
        // 该接口需要 msg:channel:base 权限，无权限时下拉恒为空；静默请求后统一由下方提示说明原因
        const res = await channelApi.simple.request(undefined, { silentError: true });
        channels.value = res ?? [];
    } catch {
        channels.value = [];
        Msg.warning('alert.channelLoadFailed');
    }
};

onMounted(() => {
    void loadChannels();
});
</script>
