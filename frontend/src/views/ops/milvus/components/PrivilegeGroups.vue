<template>
    <div class="component-container gap-[8px]">
        <!-- 工具栏（批量操作，基于选中行）+ 表格 -->
        <data-table
            :data="privilegeGroups"
            :pageable="false"
            :columns="columns"
            :card="false"
            :show-selection="true"
            v-model:selection-data="selectedGroups"
            v-loading="loading"
            border
            stripe
        >
            <template #tableHeader>
                <el-button v-auth="perms.dataSave" size="small" type="primary" icon="plus" @click="handleCreate">{{ $t('milvus.addPrivilegeGroup') }}</el-button>
                <el-button v-auth="perms.dataSave" size="small" icon="edit" :disabled="!canEditSelected" @click="handleEdit">{{ $t('milvus.editPrivilegeGroup') }}</el-button>
                <el-button
                    v-auth="perms.dataDel"
                    size="small"
                    type="danger"
                    icon="delete"
                    :disabled="!canDeleteSelected || deleting"
                    :loading="deleting"
                    @click="handleDelete"
                    plain
                >{{
                    $t('milvus.deletePrivilegeGroup')
                }}</el-button>
            </template>
            <template #privileges="{ data }">
                <el-tag v-for="p in data.Privileges" :key="p" type="success" class="mr5 mb5" effect="dark" round>{{ p }}</el-tag>
            </template>
        </data-table>

        <!-- 编辑弹窗 -->
        <PrivilegeGroupEdit v-model:visible="editDialogVisible" :milvus-code="milvusCode" :privilege-group="editingGroup" @saved="loadList" />
    </div>
</template>

<script setup lang="ts">
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { computed, onMounted, ref, watch } from 'vue';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { milvusApi, perms } from '../api';
import type { IPrivilegeGroup } from '../types';
import PrivilegeGroupEdit from './PrivilegeGroupEdit.vue';

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

const BUILTIN_PRIVILEGE_GROUPS = [
    'ClusterReadOnly',
    'ClusterReadWrite',
    'ClusterAdmin',
    'DatabaseReadOnly',
    'DatabaseReadWrite',
    'DatabaseAdmin',
    'CollectionReadOnly',
    'CollectionReadWrite',
    'CollectionAdmin',
];

const privilegeGroups = ref<IPrivilegeGroup[]>([]);
const selectedGroups = ref<IPrivilegeGroup[]>([]);
const loading = ref(false);
const deleting = ref(false);

// 声明式列：privileges 走插槽（tag 列表）；选中列由 DataTable 的 show-selection 接管
const columns = [
    TableColumn.new('GroupName', 'milvus.privilegeGroupName'),
    // privileges 多 tag 换行：换行态回填量不到，用 setSlotText 量真实权限文本给出离线估算下限
    TableColumn.new('Privileges', 'milvus.privileges')
        .isSlot('privileges')
        .noShowOverflowTooltip()
        .setSlotText((row: IPrivilegeGroup) => (row.Privileges ?? []).join(' ')),
];
const editDialogVisible = ref(false);
const editingGroup = ref<IPrivilegeGroup | null>(null);

const isBuiltinGroup = (name: string) => {
    return BUILTIN_PRIVILEGE_GROUPS.includes(name);
};

const canEditSelected = computed(() => {
    return selectedGroups.value.length === 1 && !isBuiltinGroup(selectedGroups.value[0].GroupName);
});

const canDeleteSelected = computed(() => {
    return selectedGroups.value.length > 0 && selectedGroups.value.every((g) => !isBuiltinGroup(g.GroupName));
});

let loadSeq = 0;
const loadList = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const res = await milvusApi.getPrivilegeGroups(props.milvusCode);
        if (seq !== loadSeq) return;
        privilegeGroups.value = res || [];
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const handleCreate = () => {
    editingGroup.value = null;
    editDialogVisible.value = true;
};

const handleEdit = () => {
    if (selectedGroups.value.length === 1) {
        editingGroup.value = selectedGroups.value[0];
        editDialogVisible.value = true;
    }
};

const handleDelete = async () => {
    if (deleting.value) return;
    const names = selectedGroups.value.map((g) => g.GroupName).join(', ');
    if (!(await useI18nConfirm('milvus.confirmDeletePrivilegeGroup', { name: names }))) {
        return;
    }
    deleting.value = true;
    try {
        for (const group of selectedGroups.value) {
            await milvusApi.dropPrivilegeGroup(props.milvusCode, group.GroupName);
        }
        Msg.success('milvus.privilegeGroupDeleteSuccess');
    } catch {
        // 失败提示已由请求层统一 toast；部分删除已生效时也刷新列表保持展示一致
    } finally {
        deleting.value = false;
        selectedGroups.value = [];
        await loadList();
    }
};

onMounted(() => {
    void loadList();
});

// 同一实例切换授权凭证后面板需重新加载（不能只看 milvusCode）
watch(
    [() => props.milvusCode, () => milvusStore.authCertCode],
    () => {
        privilegeGroups.value = [];
        selectedGroups.value = [];
        void loadList();
    }
);
</script>

