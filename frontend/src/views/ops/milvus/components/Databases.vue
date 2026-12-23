<template>
    <div class="component-container gap-[8px]">
        <data-table :data="dbs" :pageable="false" :columns="columns" :card="false">
            <template #tableHeader>
                <el-button v-auth="perms.dataSave" size="small" type="primary" @click="handleCreate" icon="plus">{{ $t('milvus.createDatabase') }}</el-button>
                <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
            </template>
            <template #name="{ data }">
                <el-link type="primary" underline="never" @click="handleUse(data)">{{ data.name }}</el-link>
            </template>
        </data-table>
    </div>

    <el-dialog v-model="createDialog.visible" :title="$t('milvus.createDatabase')" width="500px" :close-on-click-modal="false">
        <auto-form ref="createFormRef" v-model="createForm" :items="createItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="createLoading" @click="createDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitCreate" :loading="createLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>

    <el-dialog v-model="configDialog.visible" :title="$t('milvus.databaseProperties')" width="500px" :close-on-click-modal="false">
        <auto-form ref="configFormRef" v-model="configForm" :items="configItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="configLoading" @click="configDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" v-auth="perms.dataSave" @click="submitConfig" :loading="configLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { Msg } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { storeToRefs } from 'pinia';
import { onMounted, ref, useTemplateRef, watch } from 'vue';
import { milvusApi, perms, timezones } from '../api';
import type { IDatabase } from '../types';
import { useMilvusCreateDialog } from './composables/useMilvusCreateDialog';

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');
const { dbs } = storeToRefs(milvusStore);

const emits = defineEmits(['use']);

// 声明式列：name 列走插槽（el-link 切库），操作列由 setActions 统一渲染并同源算宽（不再手写 width=200）
const columns = [
    TableColumn.new('name', 'milvus.dbName').isSlot('name').setSortable(),
    TableColumn.new('create_time', 'common.createTime').setSortable(),
    TableColumn.new('action', 'common.operation').setActions<IDatabase>([
        { key: 'config', label: 'milvus.config', type: 'warning', perm: perms.dataSave, onClick: (row) => handleConfig(row) },
        {
            perm: perms.dataDel,
            key: 'delete',
            label: 'common.delete',
            type: 'danger',
            confirm: { title: 'milvus.confirmDeleteDatabase', params: (row) => ({ name: row.name }) },
            onClick: (row) => dropDatabase(row),
        },
    ], { size: 'small' }),
];

const loading = ref(false);

/** 建库表单声明 */
const createItems: AutoFormItem[] = [
    { prop: 'name', label: 'milvus.databaseName', required: true, placeholder: 'milvus.databaseNamePlaceholder' },
    {
        prop: 'timezone',
        label: 'milvus.timezone',
        type: 'select',
        required: true,
        options: timezones,
        props: { filterable: true, clearable: true },
        placeholder: 'milvus.timezonePlaceholder',
    },
];

const configDialog = ref({
    visible: false,
    currentDb: '',
});
const configFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('configFormRef');
const configLoading = ref(false);
const configForm = ref({
    timezone: '',
});

/** 库属性表单声明 */
const configItems: AutoFormItem[] = [
    {
        prop: 'timezone',
        label: 'milvus.timezone',
        type: 'select',
        required: true,
        options: timezones,
        props: { filterable: true },
        placeholder: 'milvus.timezonePlaceholder',
    },
];

let loadSeq = 0;
const loadList = async () => {
    if (!props.milvusCode) return;
    const seq = ++loadSeq;
    loading.value = true;
    try {
        await milvusStore.refreshDbs(props.milvusCode);
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const { createDialog, createFormRef, createLoading, createForm, handleCreate, submitCreate } = useMilvusCreateDialog({
    initialForm: () => ({ name: '', timezone: 'Asia/Shanghai' }),
    submit: (form) => {
        // 构建 properties 对象：必须取创建表单自己的 timezone，不能误用数据库属性弹窗的 configForm 状态
        const properties: Record<string, string> = {};
        if (form.timezone) {
            properties.timezone = form.timezone;
        }
        return milvusApi.createDatabase(props.milvusCode, { ...form, properties });
    },
    reload: () => loadList(),
});

const dropDatabase = async (row: IDatabase) => {
    if (deletingDbs.has(row.name)) return;
    deletingDbs.add(row.name);
    try {
        await milvusApi.dropDatabase(props.milvusCode, row.name);
        Msg.success('milvus.deletedSuccess');
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        deletingDbs.delete(row.name);
    }
};

const deletingDbs = new Set<string>();
let configOpening = false;

const handleConfig = async (row: IDatabase) => {
    if (configOpening) return;
    configOpening = true;
    try {
        const res = await milvusApi.describeDatabase(props.milvusCode, row.name);
        configDialog.value.currentDb = row.name;
        // 解析 properties，获取 timezone
        configForm.value.timezone = res?.Properties?.timezone || '';
        configDialog.value.visible = true;
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        configOpening = false;
    }
};

const submitConfig = async () => {
    if (configLoading.value || !configFormRef.value) return;
    const valid = await Promise.resolve(configFormRef.value.validate())
        .then(() => true)
        .catch(() => false);
    if (!valid) return;
    configLoading.value = true;
    try {
        // 构建 properties 对象
        const properties: Record<string, string> = {};
        if (configForm.value.timezone) {
            properties.timezone = configForm.value.timezone;
        }
        await milvusApi.alterDatabase(props.milvusCode, configDialog.value.currentDb, { properties, name: configDialog.value.currentDb });
        Msg.success('milvus.savedSuccess');
        configDialog.value.visible = false;
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        configLoading.value = false;
    }
};

const handleUse = (row: IDatabase) => {
    // setSelectedDb 在切库时会清空旧库的集合与选中集合；同库点击保持现有选择
    milvusStore.setSelectedDb(row.name);
    milvusApi.useDatabase(props.milvusCode, row.name);
    emits('use', row.name);
};

watch([() => props.milvusCode, () => milvusStore.authCertName], () => {
    // 先清空旧实例/旧凭证的数据，再按新值加载（原顺序会先发请求再清空，且清空会重置选中库）
    milvusStore.clear();
    void loadList();
});
onMounted(() => {
    void loadList();
});
</script>

