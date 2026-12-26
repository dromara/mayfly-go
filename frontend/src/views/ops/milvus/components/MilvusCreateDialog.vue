<template>
    <el-dialog v-model="visible" :title="title" width="500px" :close-on-click-modal="false">
        <auto-form ref="formRef" v-model="form" :items="items" label-width="auto" />
        <template #footer>
            <el-button :disabled="loading" @click="visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="onConfirm" :loading="loading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts" generic="T extends Record<string, any>">
import { useTemplateRef } from 'vue';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';

/**
 * Milvus 列表页创建弹窗（数据库 / 分区 / 资源组 / 用户 / 角色 五处共用同一模板）。
 *
 * 只负责弹窗壳、表单渲染与校验；提交 loading、成功提示与刷新由 useMilvusCreateDialog 持有。
 */
const props = defineProps<{
    /** 弹窗标题（i18n key） */
    title: string;
    /** 表单声明 */
    items: AutoFormItem[];
    /** 提交中：禁用取消并显示确认按钮 loading */
    loading?: boolean;
}>();

const emit = defineEmits<{
    /** 表单校验通过后点击确认 */
    confirm: [];
}>();

/** 弹窗显隐 */
const visible = defineModel<boolean>('visible', { default: false });
/** 表单数据（与调用方双向绑定） */
const form = defineModel<T>('form', { required: true });

const formRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('formRef');

const onConfirm = async () => {
    // 防重：校验是异步的，连点确认会在 loading 置位前重复进入
    if (props.loading || !formRef.value) {
        return;
    }
    try {
        await formRef.value.validate();
    } catch {
        return;
    }
    emit('confirm');
};
</script>
