<template>
    <div class="h-full">
        <data-table
            :search-items="searchItems"
            v-model:query-form="query"
            :show-selection="true"
            v-model:selection-data="selectionData"
            :columns="columns"
            :page-api="roleApi.list"
            ref="dataTableRef"
        >
            <template #tableHeader>
                <el-button v-auth="perms.addRole" type="primary" icon="plus" @click="editRole(false)">{{ $t('common.create') }}</el-button>
                <el-button v-auth="perms.delRole" :disabled="selectionData.length < 1" @click="deleteRole(selectionData)" type="danger" icon="delete">
                    {{ $t('common.delete') }}
                </el-button>
            </template>

            <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
        </data-table>

        <role-edit :title="roleEditDialog.title" v-model:visible="roleEditDialog.visible" :data="roleEditDialog.role" @val-change="roleEditChange" />
        <resource-edit
            v-model:visible="resourceDialog.visible"
            :role="resourceDialog.role"
            :resources="resourceDialog.resources"
            :defaultCheckedKeys="resourceDialog.defaultCheckedKeys"
            @cancel="cancelEditResources()"
        />

        <account-allocation v-model:visible="accountAllocationDialog.visible" :role="accountAllocationDialog.role" />

        <show-resource v-model:visible="showResourceDialog.visible" :title="showResourceDialog.title" v-model:resources="showResourceDialog.resources" />
    </div>
</template>

<script lang="ts" setup>
import { hasPerms } from '@/components/auth/auth';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import { defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { resourceApi, roleApi } from '../api';
import { filterEnabledResources } from '../resource';
import { RoleStatusEnum } from '../enums';
import type { SysRole } from '../types';
import type { SysResource } from '../types';

const RoleEdit = defineAsyncComponent(() => import('./RoleEdit.vue'));
const ShowResource = defineAsyncComponent(() => import('./ShowResource.vue'));
const ResourceEdit = defineAsyncComponent(() => import('./ResourceEdit.vue'));
const AccountAllocation = defineAsyncComponent(() => import('./AccountAllocation.vue'));

const { t } = useI18n();

const perms = {
    addRole: 'role:add',
    delRole: 'role:del',
    updateRole: 'role:update',
    saveRoleResource: 'role:saveResources',
    saveAccountRole: 'account:saveRoles',
};

const searchItems = [SearchItem.input('name', 'system.role.roleName')];
const columns = ref([
    TableColumn.new('name', 'system.role.roleName'),
    TableColumn.new('code', 'system.role.roleCode'),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('status', 'common.status').typeTag(RoleStatusEnum),
    TableColumn.new('creator', 'common.creator'),
    TableColumn.new('createTime', 'common.createTime').isTime(),
    TableColumn.new('modifier', 'common.modifier'),
    TableColumn.new('updateTime', 'common.updateTime').isTime(),
]);

const actionBtns = hasPerms([perms.updateRole, perms.saveRoleResource, perms.saveAccountRole]);
const actionColumn = TableColumn.new('action', 'common.operation')
    .setActions<SysRole>([
        { key: 'edit', label: 'common.edit', type: 'primary', perm: perms.updateRole, onClick: (row) => editRole(row) },
        { key: 'permissionDetail', label: 'system.role.permissionDetail', type: 'info', onClick: (row) => showResources(row) },
        { key: 'permissionAllocate', label: 'system.role.permissionAllocate', type: 'success', perm: perms.saveRoleResource, onClick: (row) => editResource(row) },
        {
            key: 'userManage',
            label: 'system.role.userManage',
            type: 'success',
            perm: perms.saveAccountRole,
            disabled: (row) => row.code?.indexOf('COMMON') == 0,
            onClick: (row) => showAccountAllocation(row),
        },
    ])
    .fixedRight()
    .noShowOverflowTooltip()
    .alignCenter();

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');
const state = reactive({
    query: {
        pageNum: 1,
        pageSize: 0,
        name: null,
    },
    selectionData: [] as SysRole[],
    resourceDialog: {
        visible: false,
        role: null as SysRole | null,
        resources: [] as SysResource[],
        defaultCheckedKeys: [] as number[],
    },
    roleEditDialog: {
        title: '',
        visible: false,
        role: false as SysRole | false,
    },
    showResourceDialog: {
        visible: false,
        resources: [] as SysResource[],
        title: '',
    },
    accountAllocationDialog: {
        visible: false,
        role: null as SysRole | null,
    },
});

const { query, selectionData, resourceDialog, roleEditDialog, showResourceDialog, accountAllocationDialog } = toRefs(state);

onMounted(() => {
    if (Object.keys(actionBtns).length > 0) {
        columns.value.push(actionColumn);
    }
});

const search = () => {
    void dataTableRef.value?.search();
};

const roleEditChange = () => {
    search();
};

const editRole = (data: SysRole | false) => {
    if (data) {
        state.roleEditDialog.title = useI18nEditTitle('common.role');
        state.roleEditDialog.role = data;
    } else {
        state.roleEditDialog.title = useI18nCreateTitle('common.role');
        state.roleEditDialog.role = false;
    }

    state.roleEditDialog.visible = true;
};

const deleteRole = async (data: SysRole[]) => {
    try {
        if (!(await useI18nDeleteConfirm(data.map((x: SysRole) => x.name).join('、')))) {
            return;
        }
        await roleApi.del.request({
            id: data.map((x: SysRole) => x.id).join(','),
        });
        Msg.deleteSuccess();
        search();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const showResources = async (row: SysRole) => {
    try {
        const resources = await roleApi.roleResources.request({
            id: row.id,
        });
        state.showResourceDialog.resources = resources ?? [];
        state.showResourceDialog.title = t('system.role.rolePermissionTitle', { name: row.name });
        state.showResourceDialog.visible = true;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const editResource = async (row: SysRole) => {
    try {
        let menus = await resourceApi.list.request(null);
        // 只把启用中的资源放进授权树：停用行（如历史迁移遗留的同名重复项）勾了也不生效，
        // 只会让管理员在同一功能的两行之间纠结；资源管理页仍展示全量以便重新启用
        menus = filterEnabledResources(menus);
        // 获取所有菜单列表
        state.resourceDialog.resources = menus;
        // 获取该角色拥有的菜单id
        let roles = await roleApi.roleResourceIds.request({
            id: row.id,
        });
        let hasIds = roles ? roles : [];
        let hasLeafIds: number[] = [];
        // 获取菜单的所有叶子节点
        let leafIds = getAllLeafIds(state.resourceDialog.resources);
        for (let id of leafIds) {
            // 判断角色拥有的菜单id中，是否含有该叶子节点，有则添加进入用户拥有的叶子节点
            if (hasIds.includes(id)) {
                hasLeafIds.push(id);
            }
        }
        state.resourceDialog.defaultCheckedKeys = hasLeafIds;
        // 显示
        state.resourceDialog.visible = true;
        state.resourceDialog.role = row;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const showAccountAllocation = (data: SysRole) => {
    state.accountAllocationDialog.role = data;
    state.accountAllocationDialog.visible = true;
};

/**
 * 获取所有菜单树的叶子节点
 * @param {Object} trees  菜单树列表
 */
const getAllLeafIds = (trees: SysResource[]): number[] => {
    let leafIds: number[] = [];
    for (let tree of trees) {
        setLeafIds(tree, leafIds);
    }
    return leafIds;
};

const setLeafIds = (tree: SysResource, ids: number[]) => {
    if (tree.children != null) {
        for (let t of tree.children) {
            setLeafIds(t, ids);
        }
    } else {
        ids.push(tree.id);
    }
};

let cancelResetTimer: ReturnType<typeof setTimeout> | undefined;

/**
 * 取消编辑资源权限树
 */
const cancelEditResources = () => {
    state.resourceDialog.visible = false;
    if (cancelResetTimer) {
        clearTimeout(cancelResetTimer);
    }
    cancelResetTimer = setTimeout(() => {
        cancelResetTimer = undefined;
        state.resourceDialog.role = null;
        state.resourceDialog.defaultCheckedKeys = [];
    }, 10);
};

onBeforeUnmount(() => {
    if (cancelResetTimer) {
        clearTimeout(cancelResetTimer);
        cancelResetTimer = undefined;
    }
});
</script>
