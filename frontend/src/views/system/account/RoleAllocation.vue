<template>
    <div>
        <el-dialog
            @open="searchAccountRoles()"
            :title="account == null ? '' : $t('system.account.allocateRoleTitle', { name: account.username })"
            v-model="dialogVisible"
            :before-close="onCancel"
            :destroy-on-close="true"
            width="55%"
        >
            <el-tabs style="min-height: 540px" v-model="state.tabName" @tab-change="onTabChange">
                <el-tab-pane :label="$t('system.account.allocated')" :name="relatedTabName">
                    <data-table
                        ref="relateDataTableRef"
                        :pageable="false"
                        :page-api="accountApi.roles"
                        v-model:query-form="releateQuery"
                        :columns="relatedColumns"
                        :tool-button="false"
                        lazy
                        :card="false"
                    >
                        <template #tableHeader>
                            <el-button @click="onShowResources" icon="view" type="primary" link>{{ $t('system.account.menuAndPermission') }}</el-button>
                        </template>

                        <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
                    </data-table>
                </el-tab-pane>

                <el-tab-pane :label="$t('system.account.undistributed')" :name="unRelatedTabName">
                    <data-table
                        ref="unRelateDataTableRef"
                        :page-api="roleApi.list"
                        :search-items="unRelatedSearchItems"
                        v-model:query-form="unRelatedQuery"
                        :columns="unRelatedColumns"
                        :search-col="3"
                        lazy
                        :card="false"
                    >
                        <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
                    </data-table>
                </el-tab-pane>
            </el-tabs>

            <el-dialog :title="showResourceDialog.title" v-model="showResourceDialog.visible" width="400px">
                <el-tree
                    class="h-[50vh] overflow-auto"
                    :data="showResourceDialog.resources"
                    node-key="id"
                    :props="showResourceDialog.defaultProps"
                    :expand-on-click-node="true"
                >
                    <template #default="{ node, data }">
                        <span class="custom-tree-node">
                            <SvgIcon :name="getMenuIcon(data)" class="mb-0.5 mr-0.5" />

                            <span v-if="data.type == ResourceTypeEnum.Menu.value">{{ $t(node.label) }}</span>
                            <span v-if="data.type == ResourceTypeEnum.Permission.value" class="text-success-readable">{{ $t(node.label) }}</span>
                        </span>
                    </template>
                </el-tree>
            </el-dialog>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { Msg } from '@/hooks/useI18n';
import { reactive, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { accountApi, roleApi } from '../api';
import { ResourceTypeEnum, RoleStatusEnum } from '../enums';
import { getMenuIcon } from '../resource/index';
import type { Account, AccountRoleVO, SysResource, SysRole } from '../types';

const { t } = useI18n();

const props = defineProps({
    account: Object as () => Account | null,
});

//父级只用 cancel 关闭弹窗并刷新（val-change 从不触发，故不声明）
const emit = defineEmits<{ cancel: [] }>();

const relatedColumns = [
    TableColumn.new('roleName', 'system.role.roleName'),
    TableColumn.new('code', 'system.role.roleCode'),
    TableColumn.new('status', 'system.account.roleStatus').typeTag(RoleStatusEnum),
    TableColumn.new('creator', 'system.account.assigner'),
    TableColumn.new('createTime', 'system.account.allocateTime').isTime(),
    TableColumn.new('action', 'common.operation')
        .setActions<AccountRoleVO>([
            {
                key: 'remove',
                label: 'system.account.remove',
                type: 'danger',
                icon: 'delete',
                perm: 'account:saveRoles',
                onClick: (row) => onRelateRole(-1, row.roleId),
            },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
];

const unRelatedSearchItems = [SearchItem.input('name', 'system.role.roleName'), SearchItem.input('code', 'system.role.roleCode')];
const unRelatedColumns = [
    TableColumn.new('name', 'system.role.roleName'),
    TableColumn.new('code', 'system.role.roleCode'),
    TableColumn.new('status', 'system.account.roleStatus').typeTag(RoleStatusEnum),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('action', 'common.operation')
        .setActions<SysRole>([
            {
                key: 'allocation',
                label: 'system.account.allocation',
                type: 'success',
                icon: 'CirclePlus',
                perm: 'account:saveRoles',
                disabled: (row) => row.code?.indexOf('COMMON') == 0 || row.status == RoleStatusEnum.Disable.value,
                onClick: (row) => onRelateRole(1, row.id),
            },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
];

const relateDataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('relateDataTableRef');
const unRelateDataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('unRelateDataTableRef');

// 已分配与未分配tab名
const relatedTabName = 'related';
const unRelatedTabName = 'unRelated';

const state = reactive({
    tabName: relatedTabName,
    // 该账号拥有的角色id
    unRelatedQuery: {
        pageNum: 1,
        pageSize: 7,
        name: null,
        code: null,
        notIds: '',
    },
    releateQuery: {
        id: 0, //账号id
        pageNum: 1,
        pageSize: 1000,
    },
    showResourceDialog: {
        title: '',
        visible: false,
        resources: [] as SysResource[],
        defaultProps: {
            children: 'children',
            label: 'name',
        },
    },
});

let relatedRoleIds: number[] = []; // 用户已关联的角色ids

const { releateQuery, unRelatedQuery, showResourceDialog } = toRefs(state);

const dialogVisible = defineModel<boolean>('visible', { default: false });

const searchAccountRoles = async () => {
    state.releateQuery.id = props.account?.id || 0;
    try {
        await relateDataTableRef.value?.search();
    } catch {
        // 失败提示已由请求层统一 toast
    }
    relatedRoleIds = (relateDataTableRef.value?.getData() ?? []).map((x) => Number(x.roleId));
};

const searchUnRelateRoles = () => {
    state.unRelatedQuery.notIds = relatedRoleIds.join(',');
    void unRelateDataTableRef.value?.search();
};

const onTabChange = () => {
    if (state.tabName == unRelatedTabName) {
        searchUnRelateRoles();
        return;
    }

    void searchAccountRoles();
};

const onRelateRole = async (relateType: number, roleId: number) => {
    if (!props.account) {
        return;
    }
    try {
        await accountApi.saveRole.request({
            id: props.account.id,
            roleId,
            relateType,
        });
        Msg.operateSuccess();
        if (state.tabName == relatedTabName) {
            void searchAccountRoles();
        } else {
            relatedRoleIds.push(roleId);
            searchUnRelateRoles();
        }
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onShowResources = async () => {
    const showResourceDialog = state.showResourceDialog;
    showResourceDialog.title = t('system.account.userMenuTitle', { name: props.account?.username });
    showResourceDialog.resources = [];
    try {
        showResourceDialog.resources = (await accountApi.resources.request({
            id: props.account?.id,
        })) ?? [];
        showResourceDialog.visible = true;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

/**
 * 取消
 */
const onCancel = () => {
    state.unRelatedQuery.pageNum = 1;
    state.unRelatedQuery.name = null;
    state.unRelatedQuery.code = null;
    state.tabName = relatedTabName;
    dialogVisible.value = false;
    emit('cancel');
};
</script>
