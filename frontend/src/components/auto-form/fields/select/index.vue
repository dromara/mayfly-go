<template>
    <ASelect
        v-model="value"
        :placeholder="placeholder"
        :multiple="item.multiple"
        :loading="state.loading"
        :disabled="disabled"
        filterable
        clearable
        class="w-full"
        v-bind="item.props"
    >
        <!--
            选中态也带图标：只给选项行加图标时，收起的下拉仍是一行裸文字，认不出当前选的是哪个引擎。
            仅单选且确有图标时接管 #label（多选的值以 tag 形态渲染，交给 EP 默认实现）。
        -->
        <template v-if="!item.multiple && hasIconOptions" #label="{ label, value: selected }">
            <span class="inline-flex items-center gap-1">
                <SvgIcon v-if="iconOf(selected)" :name="iconOf(selected)!" :color="colorOf(selected)" :size="14" />
                {{ label }}
            </span>
        </template>
        <AOption
            v-for="option in resolvedOptions"
            :key="`${option.value}`"
            :label="optionLabel(option)"
            :value="option.value"
            :disabled="option.disabled || isOptionDisabled(option.value)"
        >
            <!-- 无图标的选项保持 EP 原样渲染（不套 span）：全量包裹会让长文本由 span 撑开而丢掉省略号 -->
            <span v-if="option.icon" class="inline-flex items-center gap-1.5 min-w-0">
                <SvgIcon :name="option.icon" :color="option.iconColor" :size="14" />
                {{ optionLabel(option) }}
            </span>
            <template v-else>{{ optionLabel(option) }}</template>
        </AOption>
    </ASelect>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import SvgIcon from '@/components/svg-icon/index.vue';
import { ASelect, AOption } from '../../ui/adapter';
import { useFieldControl, type FieldControlProps } from '../useFieldControl';
import type { AutoFormSelectOption } from '../../types';

const props = defineProps<FieldControlProps>();

const modelValue = defineModel<any>();

const { type, value, disabled, placeholder, enumValues, selectOptions, isOptionDisabled, optionLabel, state, watchOptionsLoader } = useFieldControl(
    props,
    modelValue
);

/** 统一选项来源：select / multiEnum 走 options 加载结果，enum 类型走 enums 解析 */
const resolvedOptions = computed<AutoFormSelectOption[]>(() =>
    type.value === 'select' || type.value === 'multiEnum' ? selectOptions.value : enumValues.value
);

/** 是否存在声明了图标的选项：一个都没有时保留 EP 默认 label 渲染，不改变既有形状 */
const hasIconOptions = computed(() => resolvedOptions.value.some((o) => !!o.icon));

const optionOf = (selected: unknown): AutoFormSelectOption | undefined =>
    resolvedOptions.value.find((o) => String(o.value) === String(selected));

const iconOf = (selected: unknown): string | undefined => optionOf(selected)?.icon;

const colorOf = (selected: unknown): string | undefined => optionOf(selected)?.iconColor;

// 启动异步选项加载（select 类型支持异步 options 函数，enum 类型无 options 时 watchEffect 自动跳过）
watchOptionsLoader();
</script>
