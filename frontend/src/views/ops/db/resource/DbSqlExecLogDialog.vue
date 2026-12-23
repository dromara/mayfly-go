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
import { ref, watch } from 'vue';
import DbSqlExecLog from '../pages/DbSqlExecLog.vue';
import { getDbNames } from '../core/dbCache';
import type { DbRecordOpParams } from './dbManage';

/**
 * 库记录的「SQL 执行记录」浮层。
 *
 * 旧形态是「数据库列表页」的行内按钮，该页随统一资源建模下线后这个审计视图就没有入口了
 * （记录本身一直在 t_db_sql_exec）。现在挂到资源树的库记录节点，与库管理/编辑同一层级。
 */
const visible = defineModel<boolean>('visible', { default: false });

const props = defineProps<DbRecordOpParams>();

const dbs = ref<string[]>([]);

// 请求序号：快速关/开时丢弃旧响应，避免旧候选覆盖重开后的取数
let namesSeq = 0;

// 每次打开重新取候选：库名列表可能因凭证/实例配置变化而不同，缓存会让筛选下拉漏项
watch(
    visible,
    async (val) => {
        const seq = ++namesSeq;
        if (!val) {
            dbs.value = [];
            return;
        }
        try {
            const names = (await getDbNames({ getDatabaseMode: props.getDatabaseMode, database: props.database, authCertName: props.authCertName })) ?? [];
            if (seq === namesSeq) {
                dbs.value = names;
            }
        } catch {
            // 取不到库名不影响按 dbCode 查记录，筛选下拉留空即可
            if (seq === namesSeq) {
                dbs.value = [];
            }
        }
    },
    { immediate: true }
);
</script>
