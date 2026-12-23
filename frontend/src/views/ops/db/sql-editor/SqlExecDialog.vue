<template>
    <div>
        <el-dialog title="SQL" v-model="dialogVisible" :show-close="false" width="600px" :close-on-click-modal="false">
            <monaco-editor height="300px" class="codesql" language="sql" v-model="sqlValue" />
            <el-input @keyup.enter="runSql" ref="remarkInputRef" v-model="remark" :placeholder="i18n.global.t('common.remark')" class="mt-1" />

            <template #footer>
                <div class="flex items-center justify-between">
                    <!-- 执行前就地看计划：本弹框处于无 appContext 的独立 render 树，只调 openSqlPlan 唤起主树的全局计划框 -->
                    <el-button link type="primary" @click="viewPlan">{{ i18n.global.t('db.viewPlan') }}</el-button>
                    <span class="dialog-footer">
                        <el-button @click="cancel">{{ i18n.global.t('common.cancel') }}</el-button>
                        <el-button @click="runSql" type="primary" :loading="btnLoading">{{ i18n.global.t('db.run') }}</el-button>
                    </span>
                </div>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { dbApi } from '@/views/ops/db/api';
import { ElButton, ElDialog, ElInput, type InputInstance } from 'element-plus';
import { onMounted, reactive, ref, toRefs, defineAsyncComponent } from 'vue';

import { Msg } from '@/hooks/useI18n';
import { i18n } from '@/i18n';
import { DbInst } from '../db';
import { formatSql } from './utils/formatSql';
import { classifySqlExecRes } from './utils/classifySqlExecRes';
import { openTicket } from '@/views/flow/ticketService';
import { openSqlPlan } from './sqlPlanService';
import { FlowBizType } from '@/views/flow/enums';
import type { SqlExecProps } from './SqlExecBox';

/**
 * 编辑器主体约 3.9M，而本弹窗只在用户真正执行 SQL 时出现。
 * SqlExecBox 由 db.ts（DbInst）静态引入，若此处静态引入编辑器，
 * 整份编辑器就会顺着「db 模块入口 → db.ts」回流到表数据页、资源树、实例列表等所有 DB 页面。
 */
const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const props = withDefaults(defineProps<SqlExecProps>(), {});

const remarkInputRef = ref<InputInstance>();
const state = reactive({
    dialogVisible: false,
    sqlValue: '',
    remark: '',
    btnLoading: false,
});

const { dialogVisible, sqlValue, remark, btnLoading } = toRefs(state);

let runSuccess: boolean = false;

/** 查看当前待执行 SQL 的执行计划（经全局单例对话框，避开本 render 树的全局组件/i18n 缺失） */
const viewPlan = () => openSqlPlan(props.dbCode, props.db, state.sqlValue);

onMounted(async () => {
    await open();
});

/**
 * 执行sql
 */
const runSql = async () => {
    // 同步锁：备注输入框回车可在 loading 期间再次触发，不拦住会重复执行同一批 SQL
    if (state.btnLoading) {
        return;
    }
    if (!state.sqlValue.trim()) {
        Msg.warning('db.noSqlToRunMsg');
        return;
    }
    try {
        state.btnLoading = true;
        runSuccess = true;

        const res = await dbApi.sqlExec.request({
            dbCode: props.dbCode,
            db: props.db,
            remark: state.remark,
            sql: state.sqlValue.trim(),
            atomic: props.atomic === true,
        });

        const outcome = classifySqlExecRes(res);

        // 被触发策略要求审批的语句没有执行：不是失败，直接带进提单表单（库的 dbCode 即数据面身份）。
        // 语句未执行，不能走成功
        // 回调——调用方会误按「已执行」刷新数据；确认框同步让位给提单抽屉
        if (outcome.needApprovalSql) {
            runSuccess = false;
            openTicket({
                bizType: FlowBizType.DbSqlExec.value,
                bizForm: { dbCode: props.dbCode, dbName: props.db, sql: outcome.needApprovalSql },
                remark: state.remark,
            });
            cancel();
            return;
        }

        for (const re of outcome.errors) {
            Msg.error(`${re.sql} ==>: ${re.errorMsg}`);
        }
        if (outcome.errors.length) {
            // 失败详情已在上面逐条提示，保留确认框供修改 SQL 重试
            runSuccess = false;
            return;
        }

        Msg.success('db.execSuccess');
    } catch {
        runSuccess = false;
    } finally {
        if (runSuccess) {
            // 本弹框的调用方传入的都是表编辑器/改名生成的结构 SQL，而部分方言的改注释语句是
            // `EXECUTE sp_addextendedproperty` 这类首关键字判不出的写法，故执行成功一律失效该库本地元数据缓存；
            // 用户在框内改成别的语句时，多失效一次只是让补全重拉一遍元数据，不影响正确性
            DbInst.invalidateSchema(props.dbCode, props.db);
            if (props.runSuccessCallback) {
                props.runSuccessCallback();
            }
            cancel();
        }
        state.btnLoading = false;
    }
};

const cancel = () => {
    state.dialogVisible = false;
    props.cancelCallback && props.cancelCallback();
    setTimeout(() => {
        state.sqlValue = '';
        state.remark = '';
        runSuccess = false;
    }, 200);
};

const open = async () => {
    // 先出弹窗再填内容：格式化器与编辑器都是按需加载的，弱网下也不至于点击无反馈
    state.dialogVisible = true;
    // 先填原始 sql，避免格式化器加载期间是个空编辑器（用户此刻点执行也不至于执行空语句）
    const raw = props.sql;
    state.sqlValue = raw;
    const formatted = await formatSql(raw, props.formatDialect);
    // 格式化器加载期间用户可能已改动编辑器内容，此时不覆盖用户输入
    if (state.sqlValue === raw) {
        state.sqlValue = formatted;
    }
    setTimeout(() => {
        remarkInputRef.value?.focus();
    }, 200);
};

defineExpose({ open });
</script>
<style>
.codesql {
  font-size: var(--font-size-xs);
  font-weight: 600;
}
</style>
