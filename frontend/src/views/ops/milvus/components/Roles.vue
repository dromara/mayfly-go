<template>
    <div class="component-container gap-[8px]">
        <data-table :data="list" :pageable="false" :columns="columns" :card="false">
            <template #tableHeader>
                <el-button v-auth="perms.dataSave" size="small" icon="plus" type="primary" @click="handleCreate">{{ $t('milvus.createRole') }}</el-button>
                <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
            </template>
        </data-table>
    </div>

    <!-- 创建角色弹窗 -->
    <el-dialog v-model="createDialog.visible" :title="$t('milvus.createRole')" width="500px" :close-on-click-modal="false">
        <auto-form ref="createFormRef" v-model="createForm" :items="createItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="createLoading" @click="createDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitCreate" :loading="createLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>

    <!-- 授权弹窗 -->
    <RolesGrantPrivilege ref="grantPrivilegeRef" :milvus-code="milvusCode" @privilege-saved="loadList" />
</template>

<script setup lang="ts">
import { Msg } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { onMounted, ref, watch } from 'vue';
import { milvusApi, perms } from '../api';
import RolesGrantPrivilege from './RolesGrantPrivilege.vue';
import { useMilvusCreateDialog } from './composables/useMilvusCreateDialog';

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

/** 角色行（listRoles 返回字符串，映射成带 privileges 占位的行对象） */
interface RoleRow {
    roleName: string;
    privileges: unknown[];
}

const list = ref<RoleRow[]>([]);

// 声明式列：操作列由 setActions 统一渲染并同源算宽（不再手写 width=250），行类型绑 RoleRow
const columns = [
    TableColumn.new('roleName', 'milvus.roleName'),
    TableColumn.new('action', 'common.operation').setActions<RoleRow>([
        {
            key: 'grant',
            perm: perms.dataSave,
            label: 'milvus.grantPrivilege',
            disabled: (row) => row.roleName === 'public' || row.roleName === 'admin',
            onClick: (row) => handleGrantPrivilege(row),
        },
        {
            key: 'delete',
            perm: perms.dataDel,
            label: 'common.delete',
            type: 'danger',
            confirm: { title: 'milvus.confirmDeleteRole', params: (row) => ({ name: row.roleName }) },
            onClick: (row) => dropRole(row),
        },
    ], { size: 'small' }),
];
const loading = ref(false);

/** 建角色表单声明 */
const createItems: AutoFormItem[] = [{ prop: 'roleName', label: 'milvus.roleName', required: true, placeholder: 'milvus.roleNamePlaceholder' }];

const grantPrivilegeRef = ref<InstanceType<typeof RolesGrantPrivilege>>();

let loadSeq = 0;
const loadList = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const res = await milvusApi.listRoles(props.milvusCode);
        if (seq !== loadSeq) return;
        list.value = (res || []).map((a: string) => ({ roleName: a, privileges: [] }));
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const { createDialog, createFormRef, createLoading, createForm, handleCreate, submitCreate } = useMilvusCreateDialog({
    initialForm: () => ({ roleName: '' }),
    submit: (form) => milvusApi.createRole(props.milvusCode, form),
    reload: () => loadList(),
});

const handleGrantPrivilege = (row: { roleName: string }) => {
    const pending = grantPrivilegeRef.value?.handleGrantPrivilege(row);
    void pending?.catch(() => undefined);
};

const deletingRoles = new Set<string>();
const dropRole = async (row: RoleRow) => {
    if (deletingRoles.has(row.roleName)) return;
    deletingRoles.add(row.roleName);
    try {
        await milvusApi.dropRole(props.milvusCode, row.roleName);
        Msg.success('milvus.deletedSuccess');
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        deletingRoles.delete(row.roleName);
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

