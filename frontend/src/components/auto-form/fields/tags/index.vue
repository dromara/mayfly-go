<template>
    <!-- 声明了候选项的 tags：可创建的多选下拉（预设值可选可发现，自定义值仍可输入，值语义同为字符串数组）；
         无候选项保持自由标签输入器，不给既有消费方改变形态 -->
    <ASelect
        v-if="hasOptions"
        v-model="value"
        multiple
        filterable
        allow-create
        default-first-option
        :reserve-keyword="false"
        :placeholder="placeholder"
        :disabled="disabled"
        class="w-full"
        v-bind="item.props"
    >
        <AOption v-for="opt in item.options ?? []" :key="`${opt.value}`" :label="optionLabel(opt)" :value="opt.value" />
    </ASelect>
    <AInputTag v-else v-model="value" :placeholder="placeholder" :disabled="disabled" v-bind="item.props" />
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { AInputTag, ASelect, AOption } from '../../ui/adapter';
import { useFieldControl, type FieldControlProps } from '../useFieldControl';

const props = defineProps<FieldControlProps>();

const modelValue = defineModel<any>();

const { value, disabled, placeholder, optionLabel } = useFieldControl(props, modelValue);

const hasOptions = computed(() => Array.isArray(props.item.options) && props.item.options.length > 0);
</script>
