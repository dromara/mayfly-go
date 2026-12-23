<template>
    <div class="component-container gap-[8px]">
        <data-table :data="list" :pageable="false" :columns="columns" :card="false">
            <template #tableHeader>
                <el-button v-auth="perms.dataSave" size="small" icon="plus" type="primary" @click="handleCreate">{{ $t('milvus.createUser') }}</el-button>
                <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
            </template>
        </data-table>
    </div>

    <el-dialog v-model="createDialog.visible" :title="$t('milvus.createUser')" width="500px" :close-on-click-modal="false">
        <auto-form ref="createFormRef" v-model="createForm" :items="createItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="createLoading" @click="createDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitCreate" :loading="createLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>

    <el-dialog v-model="passwordDialog.visible" :title="$t('login.changePassword')" width="500px" :close-on-click-modal="false">
        <auto-form ref="passwordFormRef" v-model="passwordForm" :items="passwordItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="passwordLoading" @click="passwordDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" @click="submitPassword" :loading="passwordLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>

    <el-dialog v-model="roleDialog.visible" :title="$t('milvus.editRole')" width="700px" :close-on-click-modal="false">
        <div class="mb-2.5">
            <div class="mb-2 font-bold">{{ $t('milvus.selectedRoles') }}</div>
            <el-checkbox-group v-model="roleDialog.selectedRoles">
                <el-checkbox
                    v-for="role in allRoles"
                    :key="role"
                    :value="role"
                    :label="role"
                    :disabled="!canDel && roleDialog.originalRoles.includes(role)"
                />
            </el-checkbox-group>
        </div>
        <template #footer>
            <el-button :disabled="roleLoading" @click="roleDialog.visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" v-auth="perms.dataSave" @click="submitRoles" :loading="roleLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { Msg } from '@/hooks/useI18n';
import { hasPerm } from '@/components/auth/auth';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue';
import { milvusApi, perms } from '../api';
import type { IUser } from '../types';
import { useMilvusCreateDialog } from './composables/useMilvusCreateDialog';

const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

const list = ref<IUser[]>([]);

// 授权/改密需要 milvus:data:save，撤销已授权限（revokeRole）需要 milvus:data:del
const canDel = computed(() => hasPerm(perms.dataDel));

// 声明式列：操作列由 setActions 统一渲染并同源算宽（不再手写 width=350），行类型绑 IUser
const columns = [
    TableColumn.new('name', 'common.username'),
    TableColumn.new('action', 'common.operation').setActions<IUser>([
        { key: 'editRole', label: 'milvus.editRole', perm: perms.dataSave, onClick: (row) => handleEditRoles(row) },
        { key: 'changePassword', label: 'login.changePassword', perm: perms.dataSave, onClick: (row) => handleChangePassword(row) },
        {
            perm: perms.dataDel,
            key: 'delete',
            label: 'common.delete',
            type: 'danger',
            confirm: { title: 'milvus.confirmDeleteUser', params: (row) => ({ name: row.name }) },
            onClick: (row) => deleteUser(row),
        },
    ], { size: 'small' }),
];
const loading = ref(false);

/** 建用户表单声明 */
const createItems: AutoFormItem[] = [
    { prop: 'username', label: 'common.username', required: true, placeholder: 'common.username' },
    {
        prop: 'password',
        label: 'common.password',
        type: 'password',
        required: true,
        placeholder: 'common.password',
        props: { 'show-password': true, minlength: 6, maxlength: 72 },
    },
];

const passwordDialog = ref({
    visible: false,
    currentUser: '',
});
const passwordFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('passwordFormRef');
const passwordLoading = ref(false);
const passwordForm = ref({
    oldPassword: '',
    newPassword: '',
});

/** 修改密码表单声明 */
const passwordItems: AutoFormItem[] = [
    { prop: 'oldPassword', label: 'login.oldPassword', type: 'password', required: true, props: { 'show-password': true } },
    { prop: 'newPassword', label: 'login.newPassword', type: 'password', required: true, props: { 'show-password': true } },
];

const roleDialog = ref({
    visible: false,
    currentUser: '',
    originalRoles: [] as string[],
    selectedRoles: [] as string[],
});
const roleLoading = ref(false);
const allRoles = ref<string[]>([]);

let loadSeq = 0;
const loadList = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const [usersRes, rolesRes] = await Promise.all([milvusApi.listUsers(props.milvusCode), milvusApi.listRoles(props.milvusCode)]);
        if (seq !== loadSeq) return;
        const users = usersRes || [];
        // 根据name排序
        users.sort((a, b) => a.name.localeCompare(b.name));
        list.value = users;
        allRoles.value = rolesRes || [];
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听调用产生未处理 Promise 拒绝，列表保持空态
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

const { createDialog, createFormRef, createLoading, createForm, handleCreate, submitCreate } = useMilvusCreateDialog({
    initialForm: () => ({ username: '', password: '' }),
    submit: (form) => milvusApi.createUser(props.milvusCode, form),
    reload: () => loadList(),
});

const handleChangePassword = (row: IUser) => {
    passwordForm.value = { oldPassword: '', newPassword: '' };
    passwordDialog.value.currentUser = row.name;
    passwordDialog.value.visible = true;
};

const submitPassword = async () => {
    if (passwordLoading.value || !passwordFormRef.value) return;

    const valid = await Promise.resolve(passwordFormRef.value.validate()).then(() => true).catch(() => false);
    if (!valid) return;

    passwordLoading.value = true;
    try {
        await milvusApi.updatePassword(props.milvusCode, passwordDialog.value.currentUser, passwordForm.value);
        Msg.success('milvus.savedSuccess');
        passwordDialog.value.visible = false;
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        passwordLoading.value = false;
    }
};

const deleteUser = async (row: IUser) => {
    try {
        await milvusApi.deleteUser(props.milvusCode, row.name);
        Msg.success('milvus.deletedSuccess');
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const handleEditRoles = (row: IUser) => {
    roleDialog.value.currentUser = row.name;
    roleDialog.value.originalRoles = [...(row.roles || [])];
    roleDialog.value.selectedRoles = [...(row.roles || [])];
    roleDialog.value.visible = true;
};

const submitRoles = async () => {
    if (roleLoading.value) return;
    const { selectedRoles, originalRoles, currentUser } = roleDialog.value;
    // 找出需要新增的角色（在selectedRoles中但不在originalRoles中）
    const rolesToAdd = selectedRoles.filter((role) => !originalRoles.includes(role));
    // 找出需要移除的角色（在originalRoles中但不在selectedRoles中）
    const rolesToRemove = originalRoles.filter((role) => !selectedRoles.includes(role));
    // 撤销角色后端要求 milvus:data:del，无此码时不允许提交撤销
    if (rolesToRemove.length > 0 && !canDel.value) {
        Msg.warning('layout.noAccess.title');
        return;
    }
    roleLoading.value = true;
    try {
        // 执行授权操作
        for (const role of rolesToAdd) {
            await milvusApi.grantRole(props.milvusCode, currentUser, role);
        }

        // 执行撤销操作
        for (const role of rolesToRemove) {
            await milvusApi.revokeRole(props.milvusCode, currentUser, role);
        }

        Msg.success('milvus.savedSuccess');
        roleDialog.value.visible = false;
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast；部分变更已生效时刷新列表保持展示一致
        await loadList();
    } finally {
        roleLoading.value = false;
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

