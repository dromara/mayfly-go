<template>
    <div>
        <!-- 必须挂 body：本抽屉常被宿主嵌在资源操作页的玻璃卡片（glass 主题下 .el-card 带 isolation: isolate）
             内部，不挂 body 时 z-index 被钳在卡片层叠上下文里，会被 layout 层 TagsView（isolation + z-index:4）整个盖住 -->
        <auto-form-drawer
            ref="drawerRef"
            v-model:visible="visible"
            :title="props.title"
            :items="items"
            :data="modelValue"
            :size="FLOW_DRAWER.detail"
            :confirm-api="btnOk"
            append-to-body
            @submitted="onSubmitted"
            @opened="onOpened"
            @cancel="onCancel"
        >
            <!-- 业务表单区（动态组件承载，自含校验）+ 审批节点展示 -->
            <template #body-extra="{ form }">
                <el-divider content-position="left">{{ $t('flow.bizInfo') }}</el-divider>
                <component
                    ref="bizFormRef"
                    v-if="form.bizType"
                    :is="bizComponents[form.bizType]"
                    v-model:bizForm="form.bizForm"
                    @changeResourceCode="changeResourceCode"
                >
                </component>

                <span v-if="flowProcdef || !form.procdefId">
                    <el-divider content-position="left">{{ $t('flow.approvalNode') }}</el-divider>

                    <FlowDesign height="300px" v-if="flowProcdef" :data="flowProcdef.flowDef" disabled center />

                    <el-result v-if="!form.procdefId" icon="error" :title="$t('flow.approvalNodeNotExist')" :sub-title="$t('flow.resourceNotExistFlow')">
                    </el-result>
                </span>
            </template>

            <template #footer>
                <el-button @click="onCancel()">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="drawerRef?.submitting" @click="drawerRef?.submit()" :disabled="!internalForm?.procdefId">{{
                    $t('common.confirm')
                }}</el-button>
            </template>
        </auto-form-drawer>
    </div>
</template>

<script lang="ts" setup>
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { Msg } from '@/hooks/useI18n';
import { computed, defineAsyncComponent, reactive, ref, shallowReactive, toRefs, useTemplateRef, watch } from 'vue';
import { procdefApi, procinstApi } from './api';
import FlowDesign from './components/flowdesign/FlowDesign.vue';
import { FlowBizType, ManualFlowBizType } from './enums';
import type { Procdef, ProcInstStartForm } from './types';
import RedisRunCmdFlowBizForm from './flowbiz/redis/RedisRunCmdFlowBizForm.vue';
import { FLOW_DRAWER } from '@/views/flow/drawerSize';

const DbSqlExecFlowBizForm = defineAsyncComponent(() => import('./flowbiz/dbms/DbSqlExecFlowBizForm.vue'));
const DbExportFlowBizForm = defineAsyncComponent(() => import('@/views/flow/flowbiz/dbms/DbExportFlowBizForm.vue'));

const props = defineProps({
    title: {
        type: String,
    },
});

const visible = defineModel<boolean>('visible', { default: false });

const modelValue = defineModel<ProcInstStartForm>('modelValue', {
    default: () => ({
        bizType: FlowBizType.DbSqlExec.value,
        procdefId: 0,
        status: null,
        remark: '',
        bizKey: '',
        bizForm: {},
    }),
});

// 提交成功后回传表单，父级据此刷新列表；关闭抽屉走 v-model:visible，没有独立的 cancel 事件
const emit = defineEmits<{ 'val-change': [form: ProcInstStartForm] }>();

const drawerRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown; submitting: boolean; submit: () => Promise<void> }>('drawerRef');
const bizFormRef = useTemplateRef<{ validateBizForm: () => Promise<void>; resetBizForm: () => void }>('bizFormRef');

// 业务组件
const bizComponents = shallowReactive<Record<string, unknown>>({
    db_sql_exec_flow: DbSqlExecFlowBizForm,
    db_export_flow: DbExportFlowBizForm,
    redis_run_cmd_flow: RedisRunCmdFlowBizForm,
});

/** 表单声明（defineFormItems<ProcInstStartForm>；业务表单由 bizComponents 动态组件承载，自含校验） */
const items = defineFormItems<ProcInstStartForm>([
    // 业务类型只开放人工可提单的两种：AI 提案工单由网关自动发起，手动造一张没有提案背书的单，
    // 批完 FlowBizHandle 找不到提案只能静默忽略（变更永不执行且无报错），不能让这种单存在
    { prop: 'bizType', label: 'flow.bizType', type: 'enum', enums: ManualFlowBizType, required: true, onChange: (_value, form) => changeBizType(form) },
    { prop: 'remark', label: 'common.remark', type: 'textarea', required: true },
    // 计划执行时间（可选）：留空则审批通过后立即执行；选了未来时间则到点才回放业务
    { prop: 'plannedExecTime', label: 'flow.plannedExecTime', type: 'datetime', placeholder: 'flow.plannedExecTimeTip', props: { format: 'YYYY-MM-DD HH:mm:ss', valueFormat: 'YYYY-MM-DD HH:mm:ss' } },
]);

const state = reactive({
    flowProcdef: null as Procdef | null,
});

const { flowProcdef } = toRefs(state);

// 宿主抽屉的内部表单在 @opened 接管（业务表单绑定、流程定义联动与提交均基于它）
const { form: internalForm, onOpened, requireForm } = useAutoFormModel<ProcInstStartForm>();

const submitForm = computed(requireForm);

const { execute: procinstStart } = procinstApi.start.useApi(submitForm);

// 竞态序号：资源切换 / 流程定义详情请求返回顺序不受控，只有最新一次可回写
let procdefLoadSeq = 0;

watch(
    () => internalForm.value?.procdefId,
    async (procdefId) => {
        if (!procdefId) {
            procdefLoadSeq++;
            state.flowProcdef = null;
            return;
        }
        if (state.flowProcdef?.id === procdefId) {
            return;
        }
        const seq = ++procdefLoadSeq;
        try {
            const detail = await procdefApi.detail.request({ id: procdefId });
            if (seq === procdefLoadSeq) {
                state.flowProcdef = detail ?? null;
            }
        } catch {
            if (seq === procdefLoadSeq) {
                state.flowProcdef = null;
            }
        }
    }
);

const changeResourceCode = async (resourceType: string, code: string) => {
    const seq = ++procdefLoadSeq;
    try {
        const procdef = await procdefApi.getByResource.request({ resourceType, resourceCode: code });
        if (seq !== procdefLoadSeq) {
            return;
        }
        state.flowProcdef = procdef ?? null;
        if (!internalForm.value) {
            return;
        }
        internalForm.value.procdefId = state.flowProcdef ? state.flowProcdef.id : 0;
    } catch {
        // 失败提示由请求层统一 toast；清空流程定义避免沿用上一次资源的结果
        if (seq === procdefLoadSeq) {
            state.flowProcdef = null;
            if (internalForm.value) {
                internalForm.value.procdefId = 0;
            }
        }
    }
};

const changeBizType = (form: ProcInstStartForm) => {
    // 重置流程定义ID，并使在途的资源/流程定义请求失效
    procdefLoadSeq++;
    form.procdefId = 0;
    state.flowProcdef = null;
    form.bizForm = {};
};

// confirmApi 提交动作：业务表单自含校验（失败抛错中止，组件保持抽屉打开）→ 发起流程；成功提示与关闭抽屉由组件内置逻辑处理
const btnOk = async () => {
    try {
        await bizFormRef.value?.validateBizForm();
    } catch {
        Msg.error('flow.procinstFormError');
        throw new Error('biz form invalid');
    }

    // 计划执行时间未设时归一为空串：model.JsonTime 将空串视为零值（= 批准后立即执行），与未传该字段同义
    if (internalForm.value && internalForm.value.plannedExecTime == null) {
        internalForm.value.plannedExecTime = '';
    }

    await procinstStart();
};

// 提交成功后通知父组件并重置抽屉状态（抽屉随即由组件关闭）
const onSubmitted = () => {
    emit('val-change', submitForm.value);
    resetState();
};

/** 重置抽屉状态（打开时 AutoFormDrawer 克隆回填 :data，无需延迟重置） */
const resetState = () => {
    state.flowProcdef = null;
    modelValue.value = {
        bizType: FlowBizType.DbSqlExec.value,
        procdefId: 0,
        status: null,
        remark: '',
        bizKey: '',
        bizForm: {},
    };
};

// 抽屉内置 @cancel 与自定义 #footer 的取消按钮均会进入此处：内置路径下 visible 已置 false，再赋一次为幂等
const onCancel = () => {
    visible.value = false;
    resetState();
};
</script>
