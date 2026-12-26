<template>
    <div class="w-full flex flex-col gap-1">
        <el-input
            v-model="inputValue"
            type="textarea"
            :rows="4"
            :placeholder="$t('resource.tlsMaterialPlaceholder')"
            class="w-full"
        />
        <div class="flex items-center gap-2">
            <SecretStateBar :configured="configured" :cleared="cleared" :filled="!!modelValue" @clear="onClear" @undo="onUndoClear" />
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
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

/** 输入新值即视为替换旧值：自动撤销「待清空」状态，避免清空后被禁用无法直接重新输入 */
const inputValue = computed({
    get: () => modelValue.value,
    set: (val: string) => {
        modelValue.value = val;
        if (val && cleared.value) {
            cleared.value = false;
        }
    },
});
</script>
