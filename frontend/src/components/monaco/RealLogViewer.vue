<template>
    <div class="h-full">
        <monaco-editor
            ref="editorRef"
            :height="props.height"
            class="editor"
            language="text"
            v-model="modelValue"
            :options="{
                readOnly: true,
            }"
            :can-change-mode="false"
        />
    </div>
</template>

<script lang="ts" setup>
import { onBeforeUnmount, ref, useTemplateRef, watch } from 'vue';
import { useWebSocket } from '@vueuse/core';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';

const props = withDefaults(
    defineProps<{
        height?: string;
        wsUrl?: string;
    }>(),
    { height: '100%', wsUrl: '' }
);

const websocketUrl = ref(props.wsUrl);

// 空地址不建立连接，避免无意义的握手报错；地址变化时由下面的 watch 显式开/关连接
const { data, open, close } = useWebSocket(websocketUrl, { immediate: false, autoConnect: false });
watch(
    websocketUrl,
    (url) => {
        if (url) open();
        else close();
    },
    { immediate: true }
);

const editorRef = useTemplateRef<InstanceType<typeof MonacoEditor>>('editorRef');

const modelValue = defineModel<string>('modelValue', {
    type: String,
    default: '',
});

let revealTimer: ReturnType<typeof setTimeout> | null = null;
watch(data, (value) => {
    // useWebSocket 在未连接/关闭瞬间会给出 null/undefined
    if (!value) return;
    // eslint-disable-next-line no-control-regex
    modelValue.value = modelValue.value + value.replace(/\x1B\[[0-?]*[ -/]*[@-~]/g, '');
    if (revealTimer) clearTimeout(revealTimer);
    revealTimer = setTimeout(() => {
        revealTimer = null;
        revealLastLine();
    }, 200);
});

onBeforeUnmount(() => {
    if (revealTimer) {
        clearTimeout(revealTimer);
        revealTimer = null;
    }
});

const reload = (wsUrl: string) => {
    modelValue.value = '';
    if (websocketUrl.value === wsUrl) {
        // 同一地址重复 reload 不会触发 watch，需要显式重连
        if (wsUrl) open();
        else close();
    } else {
        websocketUrl.value = wsUrl;
    }
    revealLastLine();
};

const revealLastLine = () => {
    const editor = editorRef.value?.getEditor();
    const lineCount = editor?.getModel()?.getLineCount();
    editor?.revealLine(lineCount || 0);
};

defineExpose({
    reload,
});
</script>
<style scoped>
.editor {
  font-size: var(--font-size-xs);
  font-weight: 600;
}
</style>
