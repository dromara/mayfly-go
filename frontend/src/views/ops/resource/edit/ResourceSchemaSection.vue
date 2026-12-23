<template>
    <auto-form ref="autoFormRef" v-model="form" :items="compiled.items" :cols="2" label-position="top">
        <template v-for="f in controlFields" :key="f.prop" #[f.prop]="slotProps">
            <component
                :is="controlComponent(f.field)"
                v-if="controlComponent(f.field)"
                v-model="slotProps.form[f.prop]"
                v-bind="controlProps(f, slotProps.form)"
            />
            <!-- 未注册的控件名降级为 AutoForm 原生控件，避免字段凭空消失 -->
            <AutoFormControl v-else :item="slotProps.item" :form="slotProps.form" v-model="slotProps.form[f.prop]" />
        </template>
    </auto-form>
</template>

<script lang="ts" setup>
import { computed, useTemplateRef } from 'vue';
import { AutoForm, AutoFormControl } from '@/components/auto-form';
import type { AutoFormInstance } from '@/components/auto-form/types';
import { compileResourceSchema, controlNameOf, needsSharedControl, type CompiledField } from '../model/schema';
import type { ResourceFormModel, ResourceSchemaField, ResourceTypeDesc } from '../types';
import { getResourceControl } from './controls';

/**
 * 类型配置分组（内置属性 + 自定义属性按 schema 自动渲染）
 *
 * 所有字段（端点属性/隧道/类型属性/secret/自定义属性/嵌套对象与列表）都来自 /resources/types 的 schema，
 * 特殊输入只经共享控件注册表（control 白名单）通用分发，本组件无任何资源类型或控件类型分支。
 */
const props = defineProps<{
    desc?: ResourceTypeDesc;
    secretsConfigured: string[];
}>();

const form = defineModel<ResourceFormModel>('form', { required: true });
const secretsClear = defineModel<string[]>('secretsClear', { default: () => [] });

const compiled = computed(() => {
    const result = compileResourceSchema(props.desc);
    // 敏感值必填是动态的：已配置且未显式清空时留空=沿用旧值，不应阻塞校验
    for (const f of result.fields) {
        if (f.source === 'secret' && f.field.rules?.required) {
            const keepOld = props.secretsConfigured.includes(f.key) && !secretsClear.value.includes(f.key);
            f.item.required = !keepOld;
        }
    }
    return result;
});

/** 需要共享控件插槽渲染的字段（secret / tlsMaterial / machineSelector / object / array） */
const controlFields = computed(() => compiled.value.fields.filter((f) => needsSharedControl(f.field)));

/** 按控件名从注册表取组件（未知控件返回 undefined，模板降级为原生控件） */
const controlComponent = (field: ResourceSchemaField) => getResourceControl(controlNameOf(field));

/**
 * 共享控件的附加属性：敏感字段传已配置/清空态，嵌套控件传字段定义。
 *
 * 敏感语义按「字段来源」判定而不是控件名：敏感属性可以配模块级控件（此时控件名不是
 * password/tlsMaterial），按名字判断会让这类控件拿不到「已配置 / 显式清空」状态。
 */
const controlProps = (f: CompiledField, currentForm?: ResourceFormModel): Record<string, unknown> => {
    const name = controlNameOf(f.field);
    if (f.source === 'secret') {
        return {
            configured: props.secretsConfigured.includes(f.key),
            cleared: secretsClear.value.includes(f.key),
            'onUpdate:cleared': (v: boolean) => setCleared(f.key, v),
        };
    }
    if (name === 'object' || name === 'array') {
        return { field: f.field, rawLabel: !!f.field.rawLabel, rootForm: currentForm ?? form.value };
    }
    return {};
};

const setCleared = (key: string, cleared: boolean) => {
    const next = secretsClear.value.filter((k) => k !== key);
    if (cleared) {
        next.push(key);
    }
    secretsClear.value = next;
};

const autoFormRef = useTemplateRef<AutoFormInstance>('autoFormRef');

/** 触发类型配置表单校验（供抽屉保存/测试连接前调用） */
const validate = async () => {
    await autoFormRef.value?.validate();
};

defineExpose({ compiled, validate });
</script>
