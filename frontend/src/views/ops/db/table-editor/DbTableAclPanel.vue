<template>
    <div class="flex flex-col gap-2">
        <div class="flex items-start justify-between gap-2">
            <div class="text-xs text-muted-foreground">{{ $t('db.tableAcl.tip') }}</div>
            <!-- 新增走弹窗：表单常驻会让空态也顶着四个输入框，看起来像没配完的表单 -->
            <el-button type="primary" plain size="small" icon="Plus" @click="openCreate">{{ $t('common.add') }}</el-button>
        </div>

        <el-table v-loading="loading" :data="rules" size="small" border max-height="300" :empty-text="$t('db.tableAcl.empty')">
            <el-table-column prop="tableName" :label="$t('db.table')" min-width="160" show-overflow-tooltip />
            <el-table-column :label="$t('db.tableAcl.effect')" width="110">
                <template #default="scope">
                    <el-tag :type="scope.row.effect === 2 ? 'success' : 'danger'" size="small">
                        {{ scope.row.effect === 2 ? $t('db.tableAcl.effectAllow') : $t('db.tableAcl.effectDeny') }}
                    </el-tag>
                </template>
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
            :title="form.id ? $t('db.tableAcl.editTitle') : $t('db.tableAcl.createTitle')"
            width="520px"
            append-to-body
        >
            <el-form :model="form" label-width="96px">
                <el-form-item :label="$t('db.table')" required>
                    <el-input v-model="form.tableName" :placeholder="$t('db.tableAcl.tablePlaceholder')" clearable />
                </el-form-item>
                <el-form-item :label="$t('db.tableAcl.effect')">
                    <el-radio-group v-model="form.effect">
                        <el-radio :value="1">{{ $t('db.tableAcl.effectDeny') }}</el-radio>
                        <el-radio :value="2">{{ $t('db.tableAcl.effectAllow') }}</el-radio>
                    </el-radio-group>
                    <!-- 白名单是全局模式：配了任意一条 allow，该库其余表对所有账号不可见，必须当场讲清 -->
                    <div v-if="form.effect === 2" class="text-xs text-warning-readable mt-1">{{ $t('db.tableAcl.whitelistTip') }}</div>
                </el-form-item>
                <AclRoleFormItem v-model="form.roleIds" :roles="roles" />
                <el-form-item :label="$t('db.comment')">
                    <el-input v-model="form.remark" :placeholder="$t('db.tableAcl.remarkPlaceholder')" clearable />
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
import { dbTableAclApi } from '../api';
import type { DbTableAcl, DbTableAclSaveForm } from '../types';
import AclRoleFormItem from './AclRoleFormItem.vue';
import { useAclCrud } from './useAclCrud';
import { useAclRoles } from './useAclRoles';

const props = defineProps<{ dbCode: string; dbName: string }>();

interface TableAclForm {
    id?: number;
    tableName: string;
    effect: number;
    roleIds: number[];
    remark: string;
}

const { roles, roleNames } = useAclRoles();

const { rules, loading, saving, removingId, formVisible, form, openCreate, edit, remove, save } = useAclCrud<
    DbTableAcl,
    TableAclForm,
    DbTableAclSaveForm
>({
    dbCode: () => props.dbCode,
    dbName: () => props.dbName,
    list: (dbCode) => dbTableAclApi.list.request({ dbCode }),
    save: (payload) => dbTableAclApi.save.request(payload),
    update: (payload) => dbTableAclApi.update.request(payload),
    remove: (id) => dbTableAclApi.remove.request({ id }),
    createForm: () => ({
        id: undefined,
        tableName: '',
        // 默认「禁止」：白名单是全局模式切换，不能是新建规则时的默认值
        effect: 1,
        roleIds: [],
        remark: '',
    }),
    toForm: (row) => ({
        id: row.id,
        tableName: row.tableName,
        effect: row.effect === 2 ? 2 : 1,
        roleIds: [...(row.roleIds ?? [])],
        remark: row.remark ?? '',
    }),
    toPayload: (form, dbCode) => ({
        id: form.id,
        dbCode,
        tableName: form.tableName.trim(),
        effect: form.effect,
        roleIds: form.roleIds,
        remark: form.remark,
    }),
    validate: (form) => (form.tableName.trim() ? null : 'db.tableAcl.tableRequired'),
    // 删错等于把这张表的保护摘掉，必须确认并说清删的是哪张表
    deleteConfirm: (row) => ({ key: 'db.tableAcl.deleteConfirm', params: { table: row.tableName } }),
});
</script>
