<template>
    <div class="w-full flex items-center gap-2">
        <el-input
            v-model="modelValue"
            type="password"
            show-password
            autocomplete="off"
            clearable
            :disabled="cleared"
            :placeholder="placeholderText"
            class="flex-1"
        />
        <SecretStateBar :configured="configured" :cleared="cleared" :filled="!!modelValue" @clear="onClear" @undo="onUndoClear" />
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import SecretStateBar from './SecretStateBar.vue';
import { useSecretControl } from './useSecretControl';

/**
 * 敏感属性共享控件：password 输入 + 已配置占位 + 显式清空/撤销
 *
 * 值语义：modelValue 为本次新输入明文（留空表示保持原值）；cleared 表示显式清空（提交 secretsClear）。
 */
const props = defineProps<{ configured?: boolean }>();
const modelValue = defineModel<string>('modelValue', { default: '' });
const cleared = defineModel<boolean>('cleared', { default: false });

const { t } = useI18n();
const { onClear, onUndoClear } = useSecretControl(modelValue, cleared);

const placeholderText = computed(() => {
    if (cleared.value) {
        return t('resource.secretClearedPlaceholder');
    }
    return props.configured ? t('resource.secretKeepPlaceholder') : t('common.pleaseInput', { label: '' });
});
</script>
