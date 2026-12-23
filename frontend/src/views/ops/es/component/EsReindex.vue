<template>
    <el-drawer
        :append-to-body="false"
        :title="t('es.Reindex')"
        v-model="visible"
        size="40%"
        :destroy-on-close="false"
        :close-on-click-modal="false"
        :close-on-press-escape="false"
        class="es-reindex h-full"
    >
        <el-tabs v-model="tabActiveName">
            <el-tab-pane name="basic" :label="t('common.basic')">
                <auto-form ref="formRef" v-model="formData" :items="items" />
            </el-tab-pane>
            <el-tab-pane name="otherInst" :label="t('es.ReindexToOtherInst')">{{ t('common.developing') }}</el-tab-pane>
            <el-tab-pane name="task" :label="t('es.ReindexSyncTask')">{{ t('common.developing') }}</el-tab-pane>
        </el-tabs>

        <template #footer>
            <el-button @click="visible = false">{{ t('common.cancel') }}</el-button>
            <el-button type="primary" v-auth="'es:data:save'" :loading="loading" @click="confirm">{{ t('common.confirm') }}</el-button>
        </template>
    </el-drawer>
</template>

<script setup lang="ts">
import { Msg } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { hasPerm } from '@/components/auth/auth';
import { esApi } from '@/views/ops/es/api';
import { computed, ref, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const { t } = useI18n();
const visible = defineModel<boolean>('visible');

// 迁移走 POST /_reindex，后端要求 es:data:save
const canSave = computed(() => hasPerm('es:data:save'));

const formRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('formRef');
const loading = ref(false);

interface Props {
    instCode: string;
    idxName: string;
    idxNames: string[];
}
const props = defineProps<Props>();
const tabActiveName = ref('basic');

const formData = ref({
    targetIdxName: '',
    sync: false,
});

/** 表单声明（AutoFormItem[]；同步说明文案由 tooltip + description 承载） */
const items = computed<AutoFormItem[]>(() => [
    {
        prop: 'targetIdxName',
        label: 'es.ReindexTargetIdx',
        type: 'select',
        required: true,
        options: props.idxNames.map((idx) => ({ label: idx, value: idx, raw: true })),
    },
    { prop: 'sync', label: 'es.ReindexIsSync', type: 'switch', tooltip: 'es.ReindexSyncDescription', description: 'es.ReindexDescription' },
]);

watch(visible, (isVisible) => {
    if (!isVisible) {
        return;
    }
    formData.value = { targetIdxName: '', sync: false };
    tabActiveName.value = 'basic';
    loading.value = false;
});

const confirm = async () => {
    if (!canSave.value || loading.value) return;
    if (tabActiveName.value === 'basic') {
        await doBasicReindex();
    }
};

const doBasicReindex = async () => {
    if (!formRef.value || loading.value) return;
    const valid = await Promise.resolve(formRef.value.validate()).then(() => true).catch(() => false);
    if (!valid) return;
    let wfc = '';
    if (!formData.value.sync) {
        wfc = '?wait_for_completion=false';
    }
    const data = { source: { index: props.idxName }, dest: { index: formData.value.targetIdxName } };

    loading.value = true;
    try {
        await esApi.proxyReq('post', props.instCode, `/_reindex${wfc}`, data);
        Msg.operateSuccess();
        visible.value = false;
    } catch (error) {
        console.error('reindex failed:', error);
    } finally {
        loading.value = false;
    }
};
</script>
