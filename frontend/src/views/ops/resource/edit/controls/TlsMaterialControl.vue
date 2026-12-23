<template>
    <div class="w-full flex flex-col gap-1">
        <el-input
            v-model="modelValue"
            type="textarea"
            :rows="4"
            :disabled="cleared"
            :placeholder="$t('resource.tlsMaterialPlaceholder')"
            class="w-full"
        />
        <div class="flex items-center gap-2">
            <SecretStateBar :configured="configured" :cleared="cleared" :filled="!!modelValue" @clear="onClear" @undo="onUndoClear" />
        </div>
    </div>
</template>

<script lang="ts" setup>
import SecretStateBar from './SecretStateBar.vue';
import { useSecretControl } from './useSecretControl';

/**
 * TLS 证书材料共享控件（AttrDef.Control = tlsMaterial）
 *
 * 证书材料以 JSON 文本提交到 secret_attrs.tlsMaterial；留空表示保持库中旧值。
 */
defineProps<{ configured?: boolean }>();
const modelValue = defineModel<string>('modelValue', { default: '' });
const cleared = defineModel<boolean>('cleared', { default: false });

const { onClear, onUndoClear } = useSecretControl(modelValue, cleared);
</script>
