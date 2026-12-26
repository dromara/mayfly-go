<template>
    <div class="flex flex-col gap-2">
        <div class="flex items-start justify-between gap-2">
            <div class="text-xs text-muted-foreground">{{ $t('db.columnAcl.tip') }}</div>
            <!-- 与表保护页签保持同一交互：列表 + 新增弹窗，不常驻表单 -->
            <el-button type="primary" plain size="small" icon="Plus" @click="openCreate">{{ $t('common.add') }}</el-button>
        </div>

        <el-table v-loading="loading" :data="rules" size="small" border max-height="300" :empty-text="$t('db.columnAcl.empty')">
            <el-table-column :label="$t('db.columnAcl.target')" min-width="200" show-overflow-tooltip>
                <template #default="scope">{{ scope.row.tableName }}.{{ scope.row.columnName }}</template>
            </el-table-column>
            <el-table-column :label="$t('db.tableAcl.roles')" min-width="200">
                <template #default="scope">
                    <span v-if="!scope.row.roleIds?.length" class="text-warning-readable">{{ $t('db.tableAcl.allAccounts') }}</span>
                    <span v-else>{{ roleNames(scope.row.roleIds) }}</span>
                </template>
            </el-table-column>
            <el-table-column prop="remark" :label="$t('db.comment')" min-width="140" show-overflow-tooltip />
            <el-table-column :label="$t('common.operation')" width="120" fixed="right">
                <template #default="scope">
                    <el-button link type="primary" @click="edit(scope.row)">{{ $t('common.edit') }}</el-button>
                    <el-button link type="danger" :loading="removingId === scope.row.id" @click="remove(scope.row)">{{ $t('common.delete') }}</el-button>
                </template>
            </el-table-column>
        </el-table>

        <el-dialog
            v-model="formVisible"
            :title="form.id ? $t('db.columnAcl.editTitle') : $t('db.columnAcl.createTitle')"
            width="520px"
            append-to-body
        >
            <el-form :model="form" label-width="96px">
                <el-form-item :label="$t('db.table')" required>
                    <el-input v-model="form.tableName" :placeholder="$t('db.tableAcl.tablePlaceholder')" clearable />
                </el-form-item>
                <el-form-item :label="$t('db.columnAcl.column')" required>
                    <el-input v-model="form.columnName" :placeholder="$t('db.columnAcl.columnPlaceholder')" clearable />
                </el-form-item>
                <AclRoleFormItem v-model="form.roleIds" :roles="roles" />
                <el-form-item :label="$t('db.comment')">
                    <el-input v-model="form.remark" :placeholder="$t('db.columnAcl.remarkPlaceholder')" clearable />
                </el-form-item>
            </el-form>
            <template #footer>
                <el-button @click="formVisible = false">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="saving" @click="save">{{ $t('common.save') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { dbColumnAclApi } from '../api';
import type { DbColumnAcl, DbColumnAclSaveForm } from '../types';
import AclRoleFormItem from './AclRoleFormItem.vue';
import { useAclCrud } from './useAclCrud';
import { useAclRoles } from './useAclRoles';

const props = defineProps<{ dbCode: string; dbName: string }>();

interface ColumnAclForm {
    id?: number;
    tableName: string;
    columnName: string;
    roleIds: number[];
    remark: string;
}

const { roles, roleNames } = useAclRoles();

const { rules, loading, saving, removingId, formVisible, form, openCreate, edit, remove, save } = useAclCrud<
    DbColumnAcl,
    ColumnAclForm,
    DbColumnAclSaveForm
>({
    dbCode: () => props.dbCode,
    dbName: () => props.dbName,
    list: (dbCode) => dbColumnAclApi.list.request({ dbCode }),
    save: (payload) => dbColumnAclApi.save.request(payload),
    update: (payload) => dbColumnAclApi.update.request(payload),
    remove: (id) => dbColumnAclApi.remove.request({ id }),
    createForm: () => ({
        id: undefined,
        tableName: '',
        columnName: '',
        roleIds: [],
        remark: '',
    }),
    toForm: (row) => ({
        id: row.id,
        tableName: row.tableName,
        columnName: row.columnName,
        roleIds: [...(row.roleIds ?? [])],
        remark: row.remark ?? '',
    }),
    toPayload: (form, dbCode) => ({
        id: form.id,
        dbCode,
        tableName: form.tableName.trim(),
        columnName: form.columnName.trim(),
        roleIds: form.roleIds,
        remark: form.remark,
    }),
    validate: (form) => (form.tableName.trim() && form.columnName.trim() ? null : 'db.columnAcl.required'),
    // 删错等于把这一列的保护摘掉，确认框里带表.列名
    deleteConfirm: (row) => ({ key: 'db.columnAcl.deleteConfirm', params: { target: `${row.tableName}.${row.columnName}` } }),
});
</script>
