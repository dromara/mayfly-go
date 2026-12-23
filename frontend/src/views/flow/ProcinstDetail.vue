<template>
    <el-drawer
        :append-to-body="false"
        :title="props.title"
        v-model="visible"
        :before-close="cancel"
        :size="FLOW_DRAWER.detail"
        body-class="p-2!"
        header-class="mb-2!"
        :destroy-on-close="true"
        :close-on-click-modal="!props.instTaskId"
    >
        <template #header>
            <DrawerHeader :header="title" :back="cancel" />
        </template>

        <el-tabs v-model="state.activeTab">
            <el-tab-pane :label="$t('common.basic')" name="basic">
                <div>
                    <el-divider content-position="left">{{ $t('flow.proc') }}</el-divider>
                    <el-descriptions :column="3" border label-width="110">
                        <el-descriptions-item :span="1" :label="$t('flow.procdefName')">{{ procinst.procdefName }}</el-descriptions-item>
                        <el-descriptions-item :span="1" :label="$t('flow.bizType')">
                            <enum-tag :enums="FlowBizType" :value="procinst.bizType"></enum-tag>
                        </el-descriptions-item>
                        <el-descriptions-item :span="1" :label="$t('flow.initiator')">
                            <AccountInfo :username="procinst.creator || ''" />
                        </el-descriptions-item>

                        <el-descriptions-item :span="1" :label="$t('flow.procinstStatus')">
                            <enum-tag :enums="ProcinstStatus" :value="procinst.status"></enum-tag>
                        </el-descriptions-item>
                        <el-descriptions-item :span="1" :label="$t('flow.bizStatus')">
                            <enum-tag :enums="ProcinstBizStatus" :value="procinst.bizStatus"></enum-tag>
                        </el-descriptions-item>
                        <el-descriptions-item :span="1" :label="$t('flow.startingTime')">{{ formatDate(procinst.createTime) }}</el-descriptions-item>

                        <el-descriptions-item v-if="procinst.duration" :span="1" :label="$t('flow.endTime')">{{ formatDate(procinst.endTime) }}</el-descriptions-item>
                        <el-descriptions-item v-if="procinst.duration" :span="1" :label="$t('flow.duration')">{{ formatTime(procinst.duration) }}</el-descriptions-item>

                        <el-descriptions-item v-if="procinst.plannedExecTime" :span="1" :label="$t('flow.plannedExecTime')">
                            {{ formatDate(procinst.plannedExecTime) }}
                        </el-descriptions-item>

                        <el-descriptions-item :span="3" :label="$t('common.remark')">
                            {{ procinst.remark }}
                        </el-descriptions-item>
                    </el-descriptions>

                    <!-- 定时执行：审批已通过但尚未到点（已完成+待处理），到点前可改期或取消回放 -->
                    <div v-if="canScheduleExec" class="mt-3 flex gap-2">
                        <el-button type="primary" link @click="openReschedule">{{ $t('flow.reschedule') }}</el-button>
                        <el-popconfirm :title="$t('flow.cancelExecConfirm')" width="200" @confirm="doCancelExec">
                            <template #reference>
                                <el-button type="warning" link>{{ $t('flow.cancelExec') }}</el-button>
                            </template>
                        </el-popconfirm>
                    </div>
                </div>
            </el-tab-pane>

            <!-- 执行结果（业务信息）与流程图此前内联在「基本」里，和「审批记录」同级的信息却藏在不同层，
                 现在各自成 tab；审批态默认落在业务信息，因为那才是审批人要判断的内容 -->
            <el-tab-pane :label="$t('flow.bizInfo')" name="bizInfo">
                <component v-if="procinst.bizType" :is="bizComponents[procinst.bizType]" :procinst="procinst"></component>
            </el-tab-pane>

            <el-tab-pane :label="$t('flow.approveNode')" name="approveNode">
                <!-- 画布在隐藏容器里量到的宽度是 0，因此只在页签激活时挂载 -->
                <div v-if="flowDef && state.activeTab === 'approveNode'" class="h-75">
                    <FlowDesign disabled center :data="flowDef" />
                </div>
                <div v-else-if="!flowDef" class="empty-tip">{{ $t('flow.noFlowDiagram') }}</div>
            </el-tab-pane>

            <el-tab-pane :label="$t('flow.approvalRecord')" name="approvalRecord">
                <el-timeline>
                    <el-timeline-item
                        v-for="task in procinst.procinstTasks"
                        :key="task.id"
                        :timestamp="formatDate(task.createTime)"
                        :type="getTaskStatusType(task.status)"
                        :icon="getTaskStatusIcon(task.status)"
                        size="large"
                        placement="top"
                    >
                        <el-card shadow="hover" class="hover:shadow-md transition-shadow">
                            <div>
                                <div class="flex justify-between">
                                    <div>
                                        <el-text tag="b" size="large">{{ task.nodeName }}</el-text> -
                                        <el-text tag="b" size="large" type="primary">{{ task.handler || '/' }}</el-text>
                                    </div>
                                    <enum-tag :enums="ProcinstTaskStatus" :value="task.status" />
                                </div>

                                <div class="mt-2">
                                    <el-text class="ml-5" tag="b">{{ task.remark }}</el-text>
                                </div>
                            </div>
                        </el-card>
                    </el-timeline-item>
                </el-timeline>
            </el-tab-pane>
        </el-tabs>

        <ProcinstRescheduleDialog v-model:visible="rescheduleVisible" :procinst-id="procinst.id" :current="procinst.plannedExecTime" @submitted="onExecChanged" />

        <template #footer v-if="props.instTaskId">
            <!-- 审批动作常驻底部：不随页签切换而消失，否则「填意见」和「点确定」分处两个页签 -->
            <div class="approve-footer">
                <auto-form v-model="form" :items="approveItems" label-position="top" />
                <div class="approve-actions">
                    <el-button @click="cancel()">{{ $t('common.cancel') }}</el-button>
                    <el-button type="primary" :loading="saveBtnLoading" @click="btnOk">{{ $t('common.confirm') }}</el-button>
                </div>
            </div>
        </template>
    </el-drawer>
</template>

<script lang="ts" setup>
import { formatDate, formatTime } from '@/common/utils/format';
import DrawerHeader from '@/components/drawer-header/DrawerHeader.vue';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { Msg } from '@/hooks/useI18n';
import AccountInfo from '@/views/system/account/components/AccountInfo.vue';
import { defineAsyncComponent, reactive, ref, shallowReactive, toRefs, watch, computed } from 'vue';
import { procinstApi, procinstTaskApi } from './api';
import FlowDesign from './components/flowdesign/FlowDesign.vue';
import ProcinstRescheduleDialog from './components/ProcinstRescheduleDialog.vue';
import { FlowBizType, ProcinstBizStatus, ProcinstStatus, ProcinstTaskStatus } from './enums';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import type { Procinst, ProcinstTask, HisProcinstOp, FlowDef } from './types';
import { FLOW_DRAWER } from '@/views/flow/drawerSize';

const DbSqlExecBiz = defineAsyncComponent(() => import('./flowbiz/dbms/DbSqlExecBiz.vue'));
const RedisRunCmdBiz = defineAsyncComponent(() => import('./flowbiz/redis/RedisRunCmdBiz.vue'));
const AgentRemediationBiz = defineAsyncComponent(() => import('./flowbiz/agentops/AgentRemediationBiz.vue'));
const DbExportBiz = defineAsyncComponent(() => import('./flowbiz/dbms/DbExportBiz.vue'));

const props = defineProps({
    procinstId: {
        type: Number,
    },
    // 流程实例任务id（存在则展示审批相关信息）
    instTaskId: {
        type: Number,
    },
    title: {
        type: String,
    },
});

const visible = defineModel<boolean>('visible', { default: false });

// 本组件常驻复用（列表页只挂一份），构造期 props.instTaskId 还没赋值，所以默认页签必须每次打开重设：
// 审批态先落在业务信息（那才是要判断的内容），纯查看详情从基本信息看起
watch(visible, (opened) => {
    if (opened) state.activeTab = props.instTaskId ? 'bizInfo' : 'basic';
});

//定义事件
const emit = defineEmits(['cancel', 'val-change']);

// 业务组件
const bizComponents = shallowReactive<Record<string, unknown>>({
    db_sql_exec_flow: DbSqlExecBiz,
    redis_run_cmd_flow: RedisRunCmdBiz,
    agent_remediation_flow: AgentRemediationBiz,
    db_export_flow: DbExportBiz,
});

const state = reactive({
    // 初值只是占位：真正落在哪个页签由打开时的 instTaskId 决定（见下方 watch）
    activeTab: 'basic',
    procinst: {} as Procinst,
    flowDef: null as FlowDef | null,
    form: {
        status: ProcinstTaskStatus.Pass.value as number,
        remark: '',
    },
    saveBtnLoading: false,
});

const { procinst, flowDef, form, saveBtnLoading } = toRefs(state);

// 定时执行：仅「已批准、待执行」（流程已完成 + 业务待处理）可改期/取消，与列表页同一判定
const rescheduleVisible = ref(false);
const canScheduleExec = computed(() => procinst.value.status === ProcinstStatus.Completed.value && procinst.value.bizStatus === ProcinstBizStatus.Wait.value);

const openReschedule = () => {
    rescheduleVisible.value = true;
};

// 改期/取消后重取详情（同 id 不会重触发 watch）并通知父级刷新列表
async function reloadProcinst() {
    if (!props.procinstId) {
        return;
    }
    try {
        state.procinst = await procinstApi.detail.request({ id: props.procinstId });
    } catch {
        // 失败提示由请求层统一 toast
    }
}

const onExecChanged = async () => {
    await reloadProcinst();
    emit('val-change');
};

const doCancelExec = async () => {
    try {
        await procinstApi.cancelExec.request({ id: procinst.value.id });
        Msg.operateSuccess();
        await onExecChanged();
    } catch {
        // 失败提示由请求层统一 toast
    }
};

/** 审批表单声明 */
const approveItems: AutoFormItem[] = [
    // 枚举选项需用 type:'enum'（'select' 只读 options，会给 enums 导致下拉无选项）
    { prop: 'status', label: 'flow.approveResult', type: 'enum', required: true, enums: ProcinstTaskStatus },
    { prop: 'remark', label: 'common.remark', type: 'textarea', props: { clearable: true }, placeholder: 'common.remark' },
];

// 详情与操作历史均按 id 拉取：快速切换实例时只允许最新一次结果落到画布
let detailSeq = 0;

const parseFlowDef = (raw: string | null | undefined): FlowDef | null => {
    if (!raw) {
        return null;
    }
    try {
        return JSON.parse(raw) as FlowDef;
    } catch {
        return null;
    }
};

watch(
    () => props.procinstId,
    async (newValue: number | undefined) => {
        const seq = ++detailSeq;
        state.form.status = ProcinstTaskStatus.Pass.value;
        state.form.remark = '';
        state.procinst = {} as Procinst;
        state.flowDef = null;

        if (!newValue) {
            return;
        }

        try {
            const detail = await procinstApi.detail.request({ id: newValue });
            if (seq !== detailSeq) {
                return;
            }
            state.procinst = detail;

            const res = await procinstApi.hisOp.request({ id: newValue });
            if (seq !== detailSeq) {
                return;
            }

            const flowdef = parseFlowDef(state.procinst.flowDef);
            if (!flowdef) {
                return;
            }
            const hisOps = Array.isArray(res) ? res : [];
            const nodeKey2Ops = hisOps.reduce(
                (acc: Record<string, HisProcinstOp[]>, item: HisProcinstOp) => {
                    const key = item.nodeKey;
                    if (!acc[key]) {
                        acc[key] = [];
                    }
                    acc[key].push(item);
                    return acc;
                },
                {} as Record<string, HisProcinstOp[]>
            );

            const nodeKey2Tasks = state.procinst.procinstTasks?.reduce(
                (acc: Record<string, ProcinstTask[]>, item: ProcinstTask) => {
                    const key = item.nodeKey;
                    if (!acc[key]) {
                        acc[key] = [];
                    }
                    acc[key].push(item);
                    return acc;
                },
                {} as Record<string, ProcinstTask[]>
            );

            for (const node of flowdef.nodes ?? []) {
                const key = node.key;
                const ops = nodeKey2Ops[key];
                const tasks = nodeKey2Tasks?.[key];
                // 待办节点尚无操作历史，但可能需要展示当前任务，任一存在即挂载
                if (!ops && !tasks) {
                    continue;
                }
                node.extra = { ...(node.extra ?? {}) };
                if (ops) {
                    node.extra.opLog = ops[0];
                }
                if (tasks) {
                    node.extra.tasks = tasks;
                }
            }

            state.flowDef = flowdef;
        } catch {
            // 失败提示由请求层统一 toast；保持空态避免旧实例信息残留在新实例上
        }
    }
);

const btnOk = async () => {
    const status = state.form.status;
    let api = procinstTaskApi.passTask;
    if (status === ProcinstTaskStatus.Back.value) {
        api = procinstTaskApi.backTask;
    } else if (status === ProcinstTaskStatus.Reject.value) {
        api = procinstTaskApi.rejectTask;
    }

    try {
        state.saveBtnLoading = true;
        await api.request({ id: props.instTaskId, remark: state.form.remark });
        Msg.operateSuccess();
        cancel();
        emit('val-change');
    } catch {
        // 失败保持抽屉打开，提示由请求层统一 toast
    } finally {
        state.saveBtnLoading = false;
    }
};

const cancel = () => {
    visible.value = false;
    emit('cancel');
};

const getTaskStatusIcon = (status: number) => {
    if (status === ProcinstTaskStatus.Pass.value) {
        return 'Check';
    } else if (status === ProcinstTaskStatus.Back.value) {
        return 'Close';
    } else if (status === ProcinstTaskStatus.Reject.value) {
        return 'Close';
    }
    return 'SemiSelect';
};

const getTaskStatusType = (status: number) => {
    if (status === ProcinstTaskStatus.Pass.value) {
        return 'success';
    } else if (status === ProcinstTaskStatus.Back.value) {
        return 'warning';
    } else if (status === ProcinstTaskStatus.Reject.value) {
        return 'danger';
    }
    return 'primary';
};
</script>
<style scoped>
/* 审批区常驻底部：表单占满宽度、按钮右对齐，避免抽屉 footer 的默认居中把按钮挤到表单上方 */
.approve-footer {
  text-align: left;
}

.approve-footer .approve-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 8px;
}

.empty-tip {
  font-size: var(--font-size-xs);
  color: var(--el-text-color-secondary);
}
</style>
