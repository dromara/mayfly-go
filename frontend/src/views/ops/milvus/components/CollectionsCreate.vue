<template>
    <div class="create-collection-drawer">
        <auto-form-drawer
            :ref="setFormRef"
            v-model:visible="visible"
            :title="ctx.drawerTitle.value"
            :items="collectionItems"
            size="80%"
            fill-body
            @opened="ctx.initForm"
            @cancel="ctx.handleClose"
        >
            <template #schema>
                <div class="schema-container flex h-full min-h-0 gap-[10px]">
                    <!-- 左侧：字段列表 -->
                    <SchemaFieldEditor />

                    <!-- 右侧：字段属性配置 -->
                    <FieldConfigPanel />
                </div>
            </template>

            <template #footer>
                <div class="drawer-footer">
                    <el-button :disabled="ctx.loading.value" @click="ctx.handleClose">{{ $t('common.cancel') }}</el-button>
                    <el-button type="primary" @click="ctx.handleSubmit" :loading="ctx.loading.value">{{ $t('common.confirm') }}</el-button>
                    <el-button type="primary" @click="ctx.handlePreview" :loading="ctx.loading.value">{{ $t('milvus.jsonPreview') }}</el-button>
                </div>
            </template>
        </auto-form-drawer>
    </div>
</template>

<script setup lang="ts">
import FieldConfigPanel from './collection/FieldConfigPanel.vue';
import SchemaFieldEditor from './collection/SchemaFieldEditor.vue';
import { AutoFormDrawer, type AutoFormItem } from '@/components/auto-form';
import { ConsistencyLevels } from './collection/constants';
import type { ApiCollection } from './collection/types';
import { provideCollectionForm, useCollectionForm } from './composables/useCollectionForm';
import type { FormInstance } from 'element-plus';

const props = defineProps<{
    milvusCode: string;
    mode?: 'create' | 'edit' | 'copy';
    editData?: ApiCollection | null;
}>();

const emits = defineEmits(['success']);

const visible = defineModel<boolean>('visible', { default: false });

const ctx = useCollectionForm({
    milvusCode: props.milvusCode,
    get mode() {
        return props.mode;
    },
    get editData() {
        return props.editData;
    },
    visible,
    onSuccess: () => emits('success'),
});

provideCollectionForm(ctx);

// AutoFormDrawer 实例绑定到 composable 的 formRef（其暴露的 validate 与 FormInstance 方法兼容）
const setFormRef = (el: unknown) => {
    ctx.formRef.value = el as FormInstance | undefined;
};

/** 建 collection 表单声明（Schema 字段编辑区为 custom 插槽） */
const collectionItems: AutoFormItem[] = [
    { prop: 'basicDivider', label: 'common.basic', type: 'divider' },
    { prop: 'name', label: 'common.name', required: true, span: 10, placeholder: 'milvus.collectionNamePlaceholder' },
    { prop: 'shardsNum', label: 'milvus.shardsNum', type: 'number', min: 1, max: 64, span: 6 },
    {
        prop: 'consistency_level',
        label: 'milvus.consistencyLevel',
        type: 'select',
        span: 8,
        // 与提交时的一致性级别枚举映射同源（Strong=0, Session=1, Bounded=2, Eventually=3）
        options: ConsistencyLevels.map((level) => ({ label: level, value: level })),
    },
    { prop: 'description', label: 'milvus.description', type: 'textarea', props: { rows: 2 }, placeholder: 'milvus.descriptionPlaceholder' },
    { prop: 'schemaDivider', label: 'Schema', type: 'divider' },
    { prop: 'schema', type: 'custom', fill: true },
];
</script>

<style scoped>
.drawer-footer {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
}
</style>
