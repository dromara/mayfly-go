<template>
    <div class="component-container gap-[8px]">
        <el-space>
            <el-select size="small" v-model="selectedCollection" class="min-w-[200px]" filterable clearable :teleported="false">
                <el-option v-for="item in collections" :key="item" :label="item" :value="item" />
            </el-select>

            <el-button v-auth="perms.dataSave" type="primary" size="small" icon="plus" :disabled="!selectedCollection" @click="handleCreate">
                {{ $t('milvus.createPartition') }}
            </el-button>
            <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
        </el-space>

        <el-table :data="list" v-loading="loading">
            <el-table-column prop="id" label="id" />
            <el-table-column prop="name" :label="$t('milvus.partitionName')" />
            <el-table-column prop="createTime" :label="$t('common.createTime')" />
            <el-table-column :label="$t('common.operation')" width="200">
                <template #default="{ row }">
                    <el-button v-auth="perms.dataSave" size="small" type="warning" plain :loading="releasingName === row.name" @click="handleRelease(row)">
                        {{ $t('milvus.release') }}
                    </el-button>
                    <el-button v-auth="perms.dataDel" size="small" type="danger" :loading="droppingName === row.name" @click="handleDrop(row)">
                        {{ $t('common.delete') }}
                    </el-button>
                </template>
            </el-table-column>
        </el-table>
    </div>

    <el-dialog v-model="createDialog.visible" :title="$t('milvus.createPartition')" width="500px" :close-on-click-modal="false">
        <auto-form ref="createFormRef" v-model="createForm" :items="createItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="createLoading" @click="createDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitCreate" :loading="createLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { storeToRefs } from 'pinia';
import { onMounted, ref, watch } from 'vue';
import { milvusApi, perms } from '../api';
import type { IPartition } from '../types';
import { useMilvusCreateDialog } from './composables/useMilvusCreateDialog';

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');
const { collections, selectedCollection } = storeToRefs(milvusStore);

const list = ref<IPartition[]>([]);
const loading = ref(false);
const releasingName = ref('');
const droppingName = ref('');

/** 建分区表单声明 */
const createItems: AutoFormItem[] = [{ prop: 'name', label: 'milvus.partitionName', required: true, placeholder: 'milvus.partitionNamePlaceholder' }];

let loadSeq = 0;
const loadList = async () => {
    const seq = ++loadSeq;
    const collection = milvusStore.selectedCollection;
    if (!collection) {
        // 未选择 Collection 时不发请求（否则会拼出空 collection 路径）
        list.value = [];
        loading.value = false;
        return;
    }
    loading.value = true;
    try {
        const res = await milvusApi.listPartitions(props.milvusCode, collection);
        if (seq !== loadSeq) return;
        list.value = res || [];
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const { createDialog, createFormRef, createLoading, createForm, handleCreate, submitCreate } = useMilvusCreateDialog({
    initialForm: () => ({ name: '' }),
    submit: (form) => milvusApi.createPartition(props.milvusCode, milvusStore.selectedCollection, form),
    reload: () => loadList(),
});

const handleDrop = async (row: IPartition) => {
    if (droppingName.value || releasingName.value) return;
    if (!(await useI18nConfirm('milvus.confirmDeletePartition', { name: row.name }))) {
        return;
    }
    droppingName.value = row.name;
    try {
        await milvusApi.dropPartition(props.milvusCode, milvusStore.selectedCollection, row.name);
        Msg.success('milvus.deletedSuccess');
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        droppingName.value = '';
    }
};

const handleRelease = async (row: IPartition) => {
    if (droppingName.value || releasingName.value) return;
    releasingName.value = row.name;
    try {
        await milvusApi.releasePartition(props.milvusCode, milvusStore.selectedCollection, row.name);
        Msg.success('milvus.releasedSuccess');
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        releasingName.value = '';
    }
};

onMounted(() => {
    void loadList();
});

watch(selectedCollection, () => void loadList());

watch([() => props.milvusCode, () => milvusStore.authCertName], () => {
    // 先清空旧库/旧集合并重置选中集合（会触发 selectedCollection watch 清空列表），再按当前状态加载
    list.value = [];
    milvusStore.clear();
    void loadList();
});
</script>

