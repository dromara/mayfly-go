<template>
    <!-- 批量执行/分发的公共结果列：名称/地址/状态/耗时；
         各弹窗的特有列（展开输出、大小、错误原因、策略提示）经插槽注入到对应位置 -->
    <el-table :data="results" max-height="360" size="small" stripe>
        <slot name="leading" />
        <el-table-column prop="name" :label="$t('common.name')" min-width="110" show-overflow-tooltip />
        <el-table-column :label="$t('machine.ipAndPort')" min-width="130" show-overflow-tooltip>
            <template #default="{ row }">{{ `${row.ip}:${row.port}` }}</template>
        </el-table-column>
        <el-table-column :label="$t('common.status')" width="80" align="center">
            <template #default="{ row }">
                <slot name="status" :row="row">
                    <el-tag v-if="row.success" type="success" effect="plain">{{ $t('machine.batchSuccess') }}</el-tag>
                    <el-tag v-else type="danger" effect="plain">{{ $t('machine.batchFail') }}</el-tag>
                </slot>
            </template>
        </el-table-column>
        <slot name="between" />
        <el-table-column :label="$t('machine.execTime')" width="85">
            <template #default="{ row }">{{ `${row.costMs}ms` }}</template>
        </el-table-column>
        <slot name="trailing" />
    </el-table>
</template>
<script lang="ts" setup>
interface BatchResultRow {
    name?: string;
    ip?: string;
    port?: number;
    success?: boolean;
    costMs?: number;
}

defineProps<{
    results: BatchResultRow[];
}>();
</script>
