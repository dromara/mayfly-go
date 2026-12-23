<template>
    <div>
        <el-descriptions :column="3" border label-width="90">
            <!-- 资源信息可能取不到：工单候选人不必是该实例的可见用户，实例也可能早已被删除 -->
            <template v-if="db">
                <el-descriptions-item :span="3" :label="$t('common.tag')"><TagCodePath :path="db.codePaths" /></el-descriptions-item>
                <el-descriptions-item :span="1" :label="$t('common.name')">{{ db.name }}</el-descriptions-item>
                <el-descriptions-item :span="1" label="Host">
                    <SvgIcon :name="getDbDialect(db.type).getInfo().icon" :size="20" />
                    {{ `${db.host}:${db.port}` }}
                </el-descriptions-item>
            </template>
            <el-descriptions-item v-else :span="2" :label="$t('common.name')">
                <el-text type="warning">{{ $t('flow.resourceUnavailable') }}</el-text>
            </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('tag.db')">{{ dbName }}</el-descriptions-item>

            <el-descriptions-item :label="$t('flow.runSql')">
                <monaco-editor height="300px" language="sql" v-model="sql" :options="{ readOnly: true }" />
            </el-descriptions-item>
        </el-descriptions>

        <!-- 预估影响：提交人提单时抓的计划快照，审批人无需连库即可看预计影响行数/是否全表扫描 -->
        <div v-if="plans && plans.length > 0">
            <el-divider content-position="left">{{ $t('flow.impactAtApproval') }}</el-divider>
            <SqlPlanList :plans="plans" />
        </div>

        <div v-if="runRes && runRes.length > 0">
            <el-divider content-position="left">{{ $t('flow.handleResult') }}</el-divider>
            <el-table :data="runRes" :max-height="400">
                <el-table-column prop="sql" label="SQL" show-overflow-tooltip />

                <el-table-column prop="res" :label="$t('flow.runResult')" :min-width="30" show-overflow-tooltip>
                    <template #default="scope">
                        <el-popover placement="top" width="50%" trigger="hover">
                            <template #reference>
                                <el-link icon="view" :type="scope.row.errorMsg ? 'danger' : 'success'" underline="never"> </el-link>
                            </template>

                            <el-text v-if="scope.row.errorMsg">{{ scope.row.errorMsg }}</el-text>
                            <el-table max-height="600px" v-else :data="scope.row.res" size="small">
                                <el-table-column
                                    :width="DbInst.flexColumnWidth(col.name, scope.row.res)"
                                    v-for="col in scope.row.columns"
                                    :key="col.name"
                                    :label="col.name"
                                    :prop="col.name"
                                    show-overflow-tooltip
                                />
                            </el-table>
                        </el-popover>
                    </template>
                </el-table-column>

                <!-- <el-table-column prop="errorMsg" label="错误信息" :min-width="60" show-overflow-tooltip /> -->
            </el-table>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { toRefs, reactive, watch, onMounted } from 'vue';
import { dbApi } from '@/views/ops/db/api';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import SqlPlanList from '@/views/ops/db/sql-editor/SqlPlanList.vue';
import type { SqlExplainPlan } from '@/views/ops/db/types';
import { getDbDialect } from '@/views/ops/db/dialect';
import { tagApi } from '@/views/ops/tag/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { TagCodePath } from '@/views/ops/component/ui';
import SvgIcon from '@/components/svg-icon/index.vue';
import { DbInst } from '@/views/ops/db/db';

const props = defineProps({
    procinst: {
        type: [Object],
        default: () => ({}),
    },
});

const state = reactive({
    // sqlExec: {
    //     sql: '',
    // } as any,
    // 取不到资源信息时必须保持为 null，面板才能落到「不可用」提示而不是渲染 undefined
    db: null as any,
    dbName: '',
    sql: '',
    // 提交时快照的逐条执行计划（旧工单无此字段则为空，面板自然隐藏）
    plans: [] as SqlExplainPlan[],
    runRes: [] as any[],
});

const { db, dbName, sql, plans, runRes } = toRefs(state);

const parseJson = (raw: unknown): any => {
    if (typeof raw !== 'string' || !raw.trim()) {
        return null;
    }
    try {
        return JSON.parse(raw);
    } catch {
        return null;
    }
};

// 工单切换/重载并发时，只允许最新一次解析结果回写面板
let loadSeq = 0;

const parseBizForm = async (bizFormStr?: string | null, bizHandleRes?: string | null) => {
    const seq = ++loadSeq;
    const handleRes = parseJson(bizHandleRes ?? props.procinst?.bizHandleRes);
    state.runRes = Array.isArray(handleRes) ? handleRes : [];

    const bizForm = parseJson(bizFormStr) ?? {};
    state.sql = typeof bizForm.sql === 'string' ? bizForm.sql : '';
    state.dbName = typeof bizForm.dbName === 'string' ? bizForm.dbName : '';
    state.plans = Array.isArray(bizForm.plans) ? bizForm.plans : [];
    state.db = null;

    const dbCode = typeof bizForm.dbCode === 'string' ? bizForm.dbCode : '';
    const dbRes = dbCode ? await dbApi.dbs.request({ code: dbCode }).catch(() => null) : null;
    if (seq !== loadSeq) {
        return;
    }
    state.db = dbRes?.list?.[0] ?? null;
    if (!state.db) {
        // 取不到就不查标签路径了：原来这里直接读 state.db.code，会抛 TypeError 把面板打断
        return;
    }

    tagApi.listByQuery
        .request({ type: TagResourceTypeEnum.Db.value, codes: state.db.code })
        .then((tags) => {
            if (seq !== loadSeq || !state.db) {
                return;
            }
            state.db.codePaths = (tags ?? []).map((item: any) => item.codePath);
        })
        .catch(() => {
            // 标签路径只是补充信息，失败不阻断面板
        });
};

onMounted(() => {
    parseBizForm(props.procinst?.bizForm ?? '', props.procinst?.bizHandleRes ?? '');
});

watch(
    () => [props.procinst?.bizForm, props.procinst?.bizHandleRes],
    ([bizForm, bizHandleRes]) => {
        parseBizForm((bizForm as string) ?? '', (bizHandleRes as string) ?? '');
    }
);
</script>
