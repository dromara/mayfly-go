<template>
    <div>
        <el-dialog
            @open="getScripts()"
            :title="title"
            v-model="dialogVisible"
            :destroy-on-close="true"
            :show-close="true"
            :before-close="handleClose"
            width="60%"
        >
            <data-table
                ref="dataTableRef"
                :page-api="machineApi.scripts"
                :before-query-fn="checkScriptType"
                :lazy="true"
                :search-items="state.searchItems"
                v-model:query-form="query"
                :columns="columns"
                :show-selection="true"
                v-model:selection-data="selectionData"
                :card="false"
            >
                <template #tableHeader>
                    <el-button v-auth="'machine:script:save'" type="primary" @click="editScript(null)" icon="plus" plain>{{ $t('common.create') }}</el-button>
                    <el-button
                        v-auth="'machine:script:del'"
                        :disabled="selectionData.length < 1"
                        type="danger"
                        @click="deleteRow(selectionData)"
                        icon="delete"
                        plain
                        >{{ $t('common.delete') }}</el-button
                    >
                </template>

                <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
            </data-table>
        </el-dialog>

        <auto-form-dialog
            :title="$t('machine.scriptParam')"
            width="400px"
            v-model:visible="scriptParamsDialog.visible"
            :schema="scriptParamsDialog.schema ?? undefined"
            :data="scriptParamsDialog.params || null"
            @confirm="hasParamsRun"
        />

        <el-dialog :title="$t('machine.execResult')" v-model="resultDialog.visible" width="50%">
            <div style="white-space: pre-line; padding: 10px">
                <el-input v-model="resultDialog.result" :rows="20" type="textarea" />
            </div>
        </el-dialog>

        <el-dialog
            v-if="terminalDialog.visible"
            :title="$t('machine.terminal')"
            v-model="terminalDialog.visible"
            width="80%"
            :close-on-click-modal="false"
            :modal="false"
            @close="closeTerminal"
            body-class="h-[65vh]"
            draggable
            append-to-body
        >
            <TerminalBody
                ref="terminal"
                :cmd="terminalDialog.cmd"
                :socket-url="getMachineTerminalSocketUrl(props.authCertCode ?? '')"
                :machine-code="machineCode ?? undefined"
                :auth-cert-code="props.authCertCode"
                :file-id="0"
                :variant="'ssh'"
            />
        </el-dialog>

        <script-edit
            v-model:visible="editDialog.visible"
            v-model:data="editDialog.data"
            :title="editDialog.title"
            v-model:machineCode="editDialog.machineCode"
            :isCommon="state.query.type == ScriptTypeEnum.Public.value"
            @submitSuccess="submitSuccess"
        />
    </div>
</template>

<script lang="ts" setup>
import { AutoFormDialog } from '@/components/auto-form';
import { isJsonFormSchema, type AutoFormJsonSchema } from '@/components/auto-form/json';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem, OptionsApi } from '@/components/data-table/SearchForm';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import { defineAsyncComponent, nextTick, onMounted, reactive, ref, toRefs, watch } from 'vue';
import { getMachineTerminalSocketUrl, machineApi } from './api';
import { COMMON_SCRIPT_MACHINE_CODE, COMMON_SCRIPT_PATH_TOKEN, ScriptResultEnum, ScriptTypeEnum } from './enums';
import type { MachineScriptVO } from './types';

const ScriptEdit = defineAsyncComponent(() => import('./ScriptEdit.vue'));
const TerminalBody = defineAsyncComponent(() => import('@/components/terminal/TerminalBody.vue'));

const props = defineProps({
    authCertCode: { type: String },
    title: { type: String },
});

const dialogVisible = defineModel<boolean>('visible', { default: false });
const machineCode = defineModel<string | null>('machineCode');

const emit = defineEmits(['cancel']);

const dataTableRef = ref<InstanceType<typeof DataTable> | null>(null);

const state = reactive({
    selectionData: [],
    searchItems: [
        SearchItem.select('type', 'common.type').withEnum(ScriptTypeEnum),
        SearchItem.select('category', 'machine.category').withOptionsApi(
            OptionsApi.new(machineApi.scriptCategorys, {}).withConvertFn((res: string[] | null) => {
                // 无脚本时接口返回 null，直接 map 会抛错
                return (res ?? []).map((x: string) => {
                    return {
                        label: x,
                        value: x,
                    };
                });
            })
        ),
    ],
    columns: [
        TableColumn.new('name', 'common.name'),
        TableColumn.new('description', 'common.remark'),
        TableColumn.new('type', 'common.type').typeTag(ScriptResultEnum),
        TableColumn.new('category', 'machine.category'),
        TableColumn.new('action', 'common.operation')
            .setActions<MachineScriptVO>([
                {
                    key: 'execute',
                    label: 'machine.execute',
                    type: 'primary',
                    icon: 'video-play',
                    perm: 'machine:script:run',
                    show: (row) => row.id != null,
                    onClick: (row) => runScript(row),
                },
                { key: 'detail', label: 'common.detail', type: 'primary', icon: 'tickets', onClick: (row) => editScript(row) },
            ])
            .alignCenter(),
    ],
    query: {
        machineCode: null as string | null,
        type: ScriptTypeEnum.Private.value as number,
        pageNum: 1,
        pageSize: 6,
    },
    editDialog: {
        visible: false,
        data: null as MachineScriptVO | null,
        title: '',
        machineCode: undefined as string | undefined,
    },
    scriptParamsDialog: {
        script: null as MachineScriptVO | null,
        visible: false,
        params: {} as Record<string, unknown>,
        /** 脚本入参表单定义（v1 JSON Schema） */
        schema: null as AutoFormJsonSchema | null,
    },
    resultDialog: {
        visible: false,
        result: '',
    },
    terminalDialog: {
        visible: false,
        cmd: '',
    },
});

const { columns, selectionData, query, editDialog, scriptParamsDialog, resultDialog, terminalDialog } = toRefs(state);

const getScripts = () => {
    void dataTableRef.value?.search();
};

const checkScriptType = (query: Record<string, unknown>) => {
    if (!query.type) {
        query.machineCode = machineCode.value;
        query.type = ScriptTypeEnum.Private.value;
    } else {
        query.machineCode = query.type == ScriptTypeEnum.Private.value ? machineCode.value : COMMON_SCRIPT_PATH_TOKEN;
    }

    return query;
};

const runScript = async (script: MachineScriptVO) => {
    // 每次执行前清掉上一次的参数，避免无参脚本带上一个脚本遗留的参数
    state.scriptParamsDialog.params = {};
    state.scriptParamsDialog.schema = null;
    // 如果存在参数定义，则弹窗输入参数后执行
    if (script.params) {
        try {
            const parsed: unknown = JSON.parse(script.params);
            state.scriptParamsDialog.schema = isJsonFormSchema(parsed) && parsed.fields.length > 0 ? parsed : null;
        } catch {
            state.scriptParamsDialog.schema = null;
        }
        if (state.scriptParamsDialog.schema) {
            state.scriptParamsDialog.visible = true;
            state.scriptParamsDialog.script = script;
            return;
        }
    }

    try {
        await run(script);
    } catch {
        // 请求层已提示失败
    }
};

// 有参数的脚本执行函数（form 为 AutoFormDialog confirm 事件回传的表单数据）
const hasParamsRun = async (form: Record<string, unknown>) => {
    state.scriptParamsDialog.params = form;
    if (state.scriptParamsDialog.script) {
        await run(state.scriptParamsDialog.script);
    }
    state.scriptParamsDialog.visible = false;
    state.scriptParamsDialog.script = null;
};

const run = async (script: MachineScriptVO) => {
    const noResult = script.type == ScriptResultEnum.NoResult.value;
    // 如果脚本类型为有结果类型，则显示结果信息
    if (script.type == ScriptResultEnum.Result.value || noResult) {
        const res = await machineApi.runScript.request({
            acCode: props.authCertCode ?? '',
            scriptId: script.id ?? 0,
            params: JSON.stringify(state.scriptParamsDialog.params),
        });

        if (noResult) {
            Msg.success('machine.execCompleted');
            return;
        }
        state.resultDialog.result = res;
        state.resultDialog.visible = true;
        return;
    }

    if (script.type == ScriptResultEnum.RealTime.value) {
        let cmd = script.script ?? '';
        if (state.scriptParamsDialog.params) {
            cmd = templateResolve(cmd, state.scriptParamsDialog.params);
        }
        state.terminalDialog.cmd = cmd;
        state.terminalDialog.visible = true;
        return;
    }
};

/**
 * 解析 {{.param}} 形式模板字符串
 */
function templateResolve(template: string, param: Record<string, unknown>) {
    return template.replace(/\{\{\.(\w+)\}\}/g, (_word, key: string) => {
        const value = param[key];
        return value == null ? '' : String(value);
    });
}

const closeTerminal = () => {
    state.terminalDialog.visible = false;
};

const editScript = (data: MachineScriptVO | null) => {
    state.editDialog.machineCode = machineCode.value ?? undefined;
    state.editDialog.data = data;
    if (data) {
        state.editDialog.title = useI18nEditTitle('machine.script');
    } else {
        state.editDialog.title = useI18nCreateTitle('machine.script');
    }
    state.editDialog.visible = true;
};

const submitSuccess = () => {
    getScripts();
};

const deleteRow = async (rows: MachineScriptVO[]) => {
    if (!(await useI18nDeleteConfirm(rows.map((x: MachineScriptVO) => x.name).join('、')))) {
        return;
    }
    try {
        await machineApi.deleteScript.request({
            scriptId: rows.map((x: MachineScriptVO) => x.id).join(','),
        });
        Msg.deleteSuccess();
        getScripts();
    } catch {
        // 请求层已提示失败，保留当前列表
    }
};

/**
 * 关闭取消按钮触发的事件
 */
const handleClose = () => {
    dialogVisible.value = false;
    machineCode.value = null;
    emit('cancel');
    state.query.type = ScriptTypeEnum.Private.value;
    state.scriptParamsDialog.schema = null;
};

onMounted(() => {
    void nextTick(getScripts);
});
</script>
