<template>
    <!-- 普通字段与填充字段分行渲染。
         填充字段（fill）要吃掉剩余高度，若与普通字段同处一个栅格行：
         该行被拉满抽屉高度后，多行 flex 容器的 align-content（默认 stretch）
         会把富余高度均摊到每一行，普通字段之间就会凭空多出几十像素的缝隙
         （缝隙 = 行内边距 + 均摊高度，随视口变高而变大）。
         填充字段单独成行后，只有它那一行吸收富余高度，其余字段保持紧凑间距。 -->
    <ARow v-if="normalItems.length" :gutter="16">
        <AutoFormFieldCol
            v-for="item in normalItems"
            :key="item.prop ?? item.label ?? ''"
            :item="item"
            :form="form"
            :default-span="defaultSpan"
            :readonly="readonly"
        >
            <template v-for="(_, name) in $slots" :key="name" #[name]="slotProps">
                <slot :name="name" v-bind="slotProps ?? {}" />
            </template>
        </AutoFormFieldCol>
    </ARow>
    <ARow v-if="fillItems.length" :gutter="16" class="is-fill-row">
        <AutoFormFieldCol
            v-for="item in fillItems"
            :key="item.prop ?? item.label ?? ''"
            :item="item"
            :form="form"
            :default-span="defaultSpan"
            :readonly="readonly"
        >
            <template v-for="(_, name) in $slots" :key="name" #[name]="slotProps">
                <slot :name="name" v-bind="slotProps ?? {}" />
            </template>
        </AutoFormFieldCol>
    </ARow>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { ARow } from './ui/adapter';
import AutoFormFieldCol from './AutoFormFieldCol.vue';
import type { AutoFormData, AutoFormItem } from './types';

/**
 * 字段行列表（group 分组内层与平铺布局共用的渲染单元）
 *
 * 收敛 AutoFormFields 中 group 分支与平铺分支重复的「ARow + FieldCol 循环 + 插 槽转发」，
 * 保证栅格 gutter 与字段渲染单一出处；插槽继续向上透传给 FieldCol 的 custom 具名插槽。
 */
const props = defineProps<{
    items: AutoFormItem[];
    /** 表单数据对象（共享引用） */
    form: AutoFormData;
    /** 每个字段默认栅格跨度（由 AutoFormFields 按 cols 均分） */
    defaultSpan: number;
    /** 只读 */
    readonly?: boolean;
}>();

/** 普通字段：与填充字段分属不同栅格行（见模板注释） */
const normalItems = computed(() => props.items.filter((item) => !item.fill));

/** 填充字段：独占一行，由 fill-body 高度链分配剩余高度 */
const fillItems = computed(() => props.items.filter((item) => item.fill));
</script>
