<template>
    <el-dialog
        v-model="visible"
        width="90%"
        :title="`${name} - SQL`"
        :close-on-click-modal="false"
        :destroy-on-close="true"
        body-class="h-[65vh]"
        append-to-body
    >
        <!-- 库名候选由本浮层取：DbSqlExecLog 只负责按 dbCode 查记录与渲染筛选，不自己摸依赖 -->
        <DbSqlExecLog :db-code="dbCode" :dbs="dbs" />
    </el-dialog>
</template>

<script lang="ts" setup>
import DbSqlExecLog from '../pages/DbSqlExecLog.vue';
import type { DbRecordOpParams } from './dbManage';
import { useDbNamesOnOpen } from './useDbNamesOnOpen';

/**
 * 库记录的「SQL 执行记录」浮层。
 *
 * 旧形态是「数据库列表页」的行内按钮，该页随统一资源建模下线后这个审计视图就没有入口了
 * （记录本身一直在 t_db_sql_exec）。现在挂到资源树的库记录节点，与库管理/编辑同一层级。
 */
const visible = defineModel<boolean>('visible', { default: false });

const props = defineProps<DbRecordOpParams>();

const { dbs } = useDbNamesOnOpen(props, visible);
</script>
