<template>
    <el-drawer
        :append-to-body="false"
        :title="`${model.isAdd ? t('common.add') : t('common.edit')} ${model.idxName}`"
        v-model="visible"
        :destroy-on-close="false"
        :close-on-click-modal="false"
        :close-on-press-escape="false"
        size="50%"
    >
        <div class="es-edit-body">
            <div class="es-edit-id">
                <span class="es-edit-label">_id</span>
                <el-input v-model="model._id" :disabled="model._id !== ''" autocomplete="off" :placeholder="t('es.specifyIdAdd')" />
            </div>
            <div class="es-edit-editor">
                <monaco-editor v-model="model.doc" language="json" height="100%" :options="{ wordWrap: 'on', tabSize: 2 }" />
            </div>
        </div>
        <template #footer>
            <el-button size="small" @click="visible = false">{{ t('common.cancel') }}</el-button>
            <el-button size="small" v-auth="perms.saveData" @click="onSaveDoc" :loading="loading" type="primary">{{ t('common.confirm') }}</el-button>
        </template>
    </el-drawer>
</template>

<script setup lang="ts">
import { Msg } from '@/hooks/useI18n';
import { esApi } from '@/views/ops/es/api';
import { defineAsyncComponent, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const { t } = useI18n();

const perms = {
    saveData: 'es:data:save',
};

const visible = defineModel<boolean>('visible');
const loading = ref(false);

interface Params {
    isAdd: boolean;
    instCode: string;
    doc: string;
    idxName: string;
    _id: string;
}
const model = defineModel<Params>({ required: true });
const emit = defineEmits(['success']);

const getZeroValueByProperties = async () => {
    // 根据mapping字段赋值
    const mp = await esApi.proxyReq<Record<string, { mappings: { properties: Record<string, { type?: string }> } }>>(
        'get',
        model.value.instCode,
        `/${model.value.idxName}/_mappings`
    );
    const properties = mp?.[model.value.idxName]?.mappings?.properties ?? {};
    const data: Record<string, unknown> = {};

    for (const key in properties) {
        const item = properties[key];
        switch (item.type) {
            case 'object':
            case 'nested':
            case 'flattened':
                data[key] = {};
                break;
            case 'long':
            case 'short':
            case 'byte':
            case 'double':
            case 'float':
            case 'half_float':
            case 'scaled_float':
                data[key] = 0;
                break;
            case 'boolean':
                data[key] = false;
                break;
            default:
                data[key] = '';
                break;
        }
    }

    return data;
};

let loadSeq = 0;

watch(visible, async (newValue) => {
    if (!newValue) {
        // 关闭即作废在途模板请求，避免旧回包写进下一次打开
        loadSeq++;
        model.value._id = '';
        model.value.doc = '';
        loading.value = false;
        return;
    }
    if (model.value.doc) {
        return;
    }
    const seq = ++loadSeq;
    try {
        const template = await getZeroValueByProperties();
        if (seq !== loadSeq) {
            return;
        }
        model.value.doc = JSON.stringify(template, null, 2);
    } catch (error) {
        if (seq !== loadSeq) {
            return;
        }
        console.error('load mapping template failed:', error);
        model.value.doc = '{}';
    }
});

const onSaveDoc = async () => {
    if (loading.value) {
        return;
    }
    let parsed: unknown;
    try {
        parsed = JSON.parse(model.value.doc);
    } catch {
        Msg.error('es.docJsonError');
        return;
    }
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
        Msg.error('es.docJsonError');
        return;
    }

    // 如果数据中带有_id，则删除_id（不直接改动解析结果以外的引用）
    const data = { ...(parsed as Record<string, unknown>) };
    delete data._id;

    // 指定了 _id 用 PUT /_doc/{id}（幂等写入/覆盖）；未指定用 POST /_doc 由 ES 自动生成 id
    const docId = model.value._id;
    const path = docId ? `/${model.value.idxName}/_doc/${encodeURIComponent(docId)}` : `/${model.value.idxName}/_doc`;
    loading.value = true;
    try {
        await esApi.proxyReq(docId ? 'put' : 'post', model.value.instCode, path, data);
        Msg.saveSuccess();
        visible.value = false;
        emit('success');
    } catch (error) {
        // 失败详情已由 esApi.alertError 展示；保持抽屉打开便于修改后重试
        console.error('save document failed:', error);
    } finally {
        loading.value = false;
    }
};
</script>

<style scoped>
.es-edit-body {
  display: flex;
  flex-direction: column;
  height: 100%;
  padding: 12px 16px;
  gap: 12px;
}

.es-edit-id {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
}

.es-edit-label {
  width: 40px;
  text-align: right;
  font-size: var(--font-size-base);
  color: var(--el-text-color-regular);
  flex-shrink: 0;
}

.es-edit-editor {
  flex: 1;
  min-height: 0;
}
</style>
