<template>
    <div class="component-container gap-[8px]">
        <data-table :data="list" :pageable="false" :columns="columns" :card="false">
            <template #tableHeader>
                <el-button v-auth="perms.dataSave" size="small" icon="plus" type="primary" @click="handleCreate">{{ $t('milvus.createResourceGroup') }}</el-button>
                <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
            </template>
        </data-table>
    </div>

    <el-dialog v-model="createDialog.visible" :title="$t('milvus.createResourceGroup')" width="500px" :close-on-click-modal="false">
        <auto-form ref="createFormRef" v-model="createForm" :items="createItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="createLoading" @click="createDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitCreate" :loading="createLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { Msg } from '@/hooks/useI18n';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { milvusApi, perms } from '../api';
import { useMilvusCreateDialog } from './composables/useMilvusCreateDialog';

const { t } = useI18n();
const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

/** 资源组行（listResourceGroups 返回字符串，映射成 { name } 行） */
interface ResourceGroupRow {
    name: string;
}

const list = ref<ResourceGroupRow[]>([]);

// 声明式列：操作列由 setActions 统一渲染并同源算宽（不再手写 width=250）
const columns = [
    TableColumn.new('name', 'milvus.resourceGroupName'),
    TableColumn.new('action', 'common.operation').setActions<ResourceGroupRow>([
        { key: 'detail', label: 'milvus.detail', onClick: (row) => handleDescribe(row) },
        {
            key: 'delete',
            perm: perms.dataDel,
            label: 'common.delete',
            type: 'danger',
            confirm: { title: 'milvus.confirmDeleteResourceGroup', params: (row) => ({ name: row.name }) },
            onClick: (row) => dropResourceGroup(row),
        },
    ], { size: 'small' }),
];
const loading = ref(false);

/** 建资源组表单声明 */
const createItems: AutoFormItem[] = [{ prop: 'name', label: 'milvus.resourceGroupName', required: true, placeholder: 'milvus.resourceGroupNamePlaceholder' }];

let loadSeq = 0;
const loadList = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const res = await milvusApi.listResourceGroups(props.milvusCode);
        if (seq !== loadSeq) return;
        list.value = (res || []).map((item: string) => ({ name: item }));
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const { createDialog, createFormRef, createLoading, createForm, handleCreate, submitCreate } = useMilvusCreateDialog({
    initialForm: () => ({ name: '' }),
    submit: (form) => milvusApi.createResourceGroup(props.milvusCode, form),
    reload: () => loadList(),
});

const describingNames = new Set<string>();
const handleDescribe = async (row: ResourceGroupRow) => {
    if (describingNames.has(row.name)) return;
    describingNames.add(row.name);
    try {
        const res = await milvusApi.describeResourceGroup(props.milvusCode, row.name);
        MonacoEditorBox({
            content: JSON.stringify(res, null, 2),
            title: t('milvus.resourceGroup'),
            language: 'json',
            showConfirmButton: false,
            canChangeLang: true,
            closeFn: () => {},
            useDrawer: true,
            drawerSize: '50%',
            options: {
                readOnly: true,
            },
        });
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        describingNames.delete(row.name);
    }
};

const deletingNames = new Set<string>();
const dropResourceGroup = async (row: ResourceGroupRow) => {
    if (deletingNames.has(row.name)) return;
    deletingNames.add(row.name);
    try {
        await milvusApi.dropResourceGroup(props.milvusCode, row.name);
        Msg.success('milvus.deletedSuccess');
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        deletingNames.delete(row.name);
    }
};

onMounted(() => {
    void loadList();
});
watch([() => props.milvusCode, () => milvusStore.authCertName], () => {
    // 仅清空本面板数据；不清空共享 store（否则切到 Collections 等页签时库/集合状态丢失）
    list.value = [];
    void loadList();
});
</script>

