<template>
    <el-form-item :label="$t('db.tableAcl.roles')">
        <el-select v-model="modelValue" multiple filterable clearable class="w-full" :placeholder="$t('db.tableAcl.allAccounts')">
            <el-option v-for="role in roles" :key="role.id" :label="`${role.name} [${role.code}]`" :value="role.id" />
        </el-select>
        <div class="text-xs text-muted-foreground mt-1">{{ $t('db.tableAcl.rolesTip') }}</div>
    </el-form-item>
</template>
<script lang="ts" setup>
/** 访问控制规则弹窗的角色多选字段（表级 / 列级两个面板共用） */
import type { SysRole } from '@/views/system/types';

const modelValue = defineModel<number[]>({ default: () => [] });

defineProps<{
    roles: SysRole[];
}>();
</script>
