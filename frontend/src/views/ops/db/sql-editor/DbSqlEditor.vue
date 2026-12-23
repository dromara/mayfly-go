<template>
    <div class="db-sql-editor h-full flex flex-col">
        <SqlEditorToolbar
            :token="token"
            :upload-url="getUploadSqlFileUrl()"
            :upload-fn="handleSqlFileUpload"
            :atomic="state.atomic"
            :ai-enabled="aiEnabled"
            @update:atomic="(value: boolean) => (state.atomic = value)"
            @run="onRunSql()"
            @run-all="onRunAllSql()"
            @format="onFormatSql()"
            @review="onReviewSql()"
            @precheck="onPrecheckDdl()"
            @save="saveSql()"
            @open-sql-assistant="onToggleSqlAssistant()"
        />

        <!-- 详情面板：日常生成走右上角的 SQL 助手面板，这里只承担「把一次生成的完整依据摊开」，
             与面板共用同一份草稿状态与材料快照（两处看到的结果必定同一版） -->
        <SqlDraftDialog
            v-model="state.detailVisible"
            v-model:intent="state.barIntent"
            :db-name="dbName"
            :draft="draft"
            :materials="draftMaterials"
            @apply="applyDraftText"
        />

        <DdlPrecheckDialog
            v-model="state.precheckVisible"
            :db-code="dbCode"
            :db-name="dbName"
            :sql="state.precheckSql"
        />

        <el-splitter ref="splitterRef" class="flex-1 min-h-0" layout="vertical" @resize-end="syncEditorPanelSize">
            <el-splitter-panel :size="state.editorSize" max="80%">
                <!-- 浮层容器：SQL 助手面板钉在编辑器右上角（工具条入口正下方），
                     必须与编辑器共用一个 relative 容器；高度扣除 mt-1(4px) + 组件边框(2px)，
                     使内容恰好填满面板，避免溢出滚动条 -->
                <div class="relative h-full">
                    <MonacoEditor
                        ref="monacoEditorRef"
                        class="mt-1"
                        v-model="state.sql"
                        language="sql"
                        height="calc(100% - 6px)"
                        :id="'MonacoTextarea-' + getKey()"
                        :options="editorOptions"
                        @ready="initMonacoEditor"
                    />

                    <!-- 自然语言 → SQL 草稿：产物是文本，执行仍走原有闸口（本组件不提供任何 AI 执行入口） -->
                    <SqlAiBar
                        v-if="aiEnabled"
                        v-model="state.barVisible"
                        v-model:intent="state.barIntent"
                        :db-code="dbCode"
                        :db-name="dbName"
                        :draft="draft"
                        :materials="draftMaterials"
                        :run-on-open="state.barRunOnOpen"
                        :inline-draft="state.inlineDraft"
                        @update:inline-draft="onInlineDraftChange"
                        @apply="applyDraftText"
                        @detail="state.detailVisible = true"
                    />
                </div>
            </el-splitter-panel>

            <el-splitter-panel>
                <SqlExecResultTabs
                    :exec-res-tabs="state.execResTabs"
                    :active-tab="state.activeTab"
                    :db-code="dbCode"
                    :db="dbName"
                    :table-data-empty-text="state.tableDataEmptyText"
                    @tab-remove="onRemoveTab"
                    @tab-change="active"
                    @submit-update-fields="submitUpdateFields"
                    @cancel-update-fields="cancelUpdateFields"
                    @change-updated-field="changeUpdatedField"
                    @data-delete="onDeleteData"
                    @submit-ticket="(sql: string) => submitTicket(sql)"
                />
            </el-splitter-panel>
        </el-splitter>

        <!-- 非查询语句执行前确认框：填备注 + 查看执行计划 -->
        <SqlRunRemarkDialog ref="remarkDialogRef" />

        <!-- 被策略拦下的语句直接带进提单表单，省掉切页面、重选库、重贴 SQL -->
        <WorkTicketSubmit ref="ticketRef" :biz-type="FlowBizType.DbSqlExec.value" hidden />
    </div>
</template>

<script lang="ts" setup>
import { getToken } from '@/common/utils/storage';
import { ElMessageBox } from 'element-plus';
import { defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue';

// 纯类型导入（编译期擦除）：monaco 运行时经 setup 动态取用，见 initMonacoEditor 的注释
import type { editor } from 'monaco-editor';

import { dbApi } from '../api';
import SqlRunRemarkDialog from './SqlRunRemarkDialog.vue';
import { openSqlPlan } from './sqlPlanService';
import { DbInst } from '../db';

import type { MonacoEditorExpose } from '@/components/monaco/types';
import type { TicketPrefill } from '@/views/flow/types';
import { Msg } from '@/hooks/useI18n';
import { useDebounceFn, useEventListener } from '@vueuse/core';
import { useI18n } from 'vue-i18n';

import { FlowBizType } from '@/views/flow/enums';
import SqlEditorToolbar from './SqlEditorToolbar.vue';
import SqlExecResultTabs from './SqlExecResultTabs.vue';
import DdlPrecheckDialog from './DdlPrecheckDialog.vue';
import WorkTicketSubmit from '@/views/flow/components/WorkTicketSubmit.vue';
import { formatSql } from './utils/formatSql';
import SqlDraftDialog from '../sql-ai/SqlDraftDialog.vue';
import SqlAiBar from '../sql-ai/SqlAiBar.vue';
import { useSqlDraft } from '../sql-ai/useSqlDraft';
import { useSqlAiEnabled } from '../sql-ai/useSqlAiEnabled';
import type { DraftIntentId } from '../sql-ai/types';
import { useSqlExec, type ExecResTab, type ExecResTabState } from './composables/useSqlExec';
import { useSqlEditorAssistant } from './composables/useSqlEditorAssistant';
import { registerQueryExportActions, useQueryExport } from './composables/useQueryExport';

// 编辑器主体约 967KB(gzip)，本组件所在 tab 只在点开 SQL 编辑器时才挂载，故保持动态引入
// （main.ts 已在首屏空闲时预取，实际不会出现等待）
const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const emits = defineEmits<{
    /** 脚本保存成功，回传所属库（t_db.code），父级据此刷新该库下的脚本树节点 */
    saveSqlSuccess: [dbCode: string, dbName: string];
    /** 编辑器初始化完成，上报 model URI，父级据此登记到补全作用域使多编辑器共存时按模型路由 */
    editorReady: [modelUri: string];
    /** 未保存内容变化：父级据此在页签标签上打点，并在关闭前确认 */
    dirtyChange: [dirty: boolean];
}>();

const { t } = useI18n();

/**
 * 编辑器构建选项。
 *
 * inlineSuggest 必须显式开启：monaco 独立版默认关闭它，此时即便注册了 InlineCompletionsProvider、
 * 用户也打开了「注释补全」开关，`editor.action.inlineSuggest.trigger` 依旧什么都不做——
 * 真机表现为"开关能打开、永远不出建议"。没装 provider（开关关闭/未配置模型）时不会有任何可见变化。
 */
const editorOptions = { inlineSuggest: { enabled: true } };

/**
 * AI 可用性：未配置模型时编辑器里不出现任何 AI 入口（工具栏按钮、注释补全开关、右键动作）。
 * 判据来自全站共享的 /ai/status 探测（与 AI 助手同一份），不在本组件里另发请求。
 */
const { aiEnabled } = useSqlAiEnabled();

const props = defineProps({
    // 库的资源编码（t_db.code）：数据面身份，SQL/草稿/计划/工单都以它为键
    dbCode: {
        type: String,
        required: true,
    },
    dbName: {
        type: String,
        required: true,
    },
    // sql脚本名，若有则去加载该sql内容
    sqlName: {
        type: String,
    },
    // 实例类型（方言）：语句切割与草稿召回都按方言语义走，缺省时按默认词法
    dbType: {
        type: String,
        default: '',
    },
});

const token = getToken();
const monacoEditorRef = useTemplateRef<MonacoEditorExpose>('monacoEditorRef');

// 被策略拦下时用于预填提单表单：语句与库已确定，用户只需确认备注
const ticketRef = useTemplateRef<{ open: (prefill?: TicketPrefill) => void }>('ticketRef');

// 非查询语句执行前的确认框（备注 + 查看执行计划）；open 返回备注或 null（取消）
const remarkDialogRef = useTemplateRef<{ open: (code: string, db: string, sql: string) => Promise<string | null> }>('remarkDialogRef');
const askExecRemark = (sql: string) => remarkDialogRef.value?.open(props.dbCode, props.dbName, sql) ?? Promise.resolve('');

const submitTicket = (sql: string) => {
    // dbCode 既是库的数据面身份，也决定这张工单归哪个流程审批：带上它，业务表单挂载时
    // 才能自己上报资源，否则抽屉会停在「不存在审批节点」且确定按钮不可点
    ticketRef.value?.open({ bizForm: { dbCode: props.dbCode, dbName: props.dbName, sql } });
};

// 编辑器实例在 ready 前不存在（编辑器为按需加载），故可空；useSqlExec 的入参契约本就是 | null
let monacoEditor: editor.IStandaloneCodeEditor | null = null;

/** 空的编辑器材料：浮层未打开时的占位，与 readEditorMaterials 的返回形状一致 */
const state = reactive({
    editorSize: 50, // editor高度比例
    sql: '', // 当前编辑器的sql内容
    sqlName: '', // sql模板名称
    execResTabs: [] as ExecResTabState[],
    activeTab: 1,
    // 原子执行开关：整批语句共用后端一个事务，全成功才提交
    atomic: false,
    tableDataEmptyText: t('db.tableDataEmptyTextTips'),
    // DDL 预检框：sql 单独存一份，避免执行后再打开时拿到已变的编辑器内容
    precheckVisible: false,
    precheckSql: '',
    // 注释行补全：默认关闭，开启状态持久化（每次触发都会调用模型，必须显式选择）
    inlineDraft: getStoredInlineDraft(),
    // SQL 助手面板：材料与写回锚点在打开那一刻快照，异步返回后据此判断内容是否已被改动
    barVisible: false,
    barIntent: 'draft' as DraftIntentId,
    // 打开即生成：从右键菜单点了具体意图时置 true（用户已经表达完意图）
    barRunOnOpen: false,
    // 详情面板：与助手面板共用一份结果，只负责摊开校验明细与参考表依据
    detailVisible: false,
});

// 草稿状态只有一份：助手面板与详情面板共用同一个 handle，两处不会出现不同的结论
const draft = useSqlDraft(props.dbCode, props.dbName);

// 行内补全用到的 model uri 与 monaco 侧 provider 的解除函数（动态导入后填充）
let inlineDraftUri = '';
let inlineDraftRelease: (() => void) | null = null;

/** 读取注释补全开关（坏值一律按关闭处理：错误的默认值会静默产生模型费用） */
function getStoredInlineDraft(): boolean {
    try {
        return window.localStorage.getItem('db-sql-inline-draft') === '1';
    } catch {
        return false;
    }
}

/**
 * 把注释补全的启用态同步给 monaco provider（scope 尚未登记时为 no-op）。
 *
 * 判据是「用户开了开关 **且** 系统里配了可用模型」。开关状态来自 localStorage，
 * 管理员把模型停用后它仍然是开的——只按开关放行，provider 会在每个注释行触发时
 * 打一次注定失败的接口：界面表现是按 Tab 毫无反应，后端却在刷错误日志。
 */
const syncInlineDraftScope = async (enabled: boolean) => {
    if (!inlineDraftUri) {
        return;
    }
    try {
        const { setInlineDraftScope } = await import('../sql-ai/inlineDraft');
        setInlineDraftScope(inlineDraftUri, { dbCode: props.dbCode, dbName: props.dbName, enabled: enabled && aiEnabled.value });
    } catch (e: unknown) {
        // 动态 chunk 加载失败（发版后旧页面）不阻断编辑器使用，下次开关再重试
        if (import.meta.env.DEV) console.error('[db] load inline draft failed:', e);
    }
};

/** 注释补全开关变更：持久化并同步给 monaco provider 的 scope */
const onInlineDraftChange = async (value: boolean) => {
    state.inlineDraft = value;
    try {
        // 隐私模式下写入会失败：本次会话仍然生效，只是下次需要重新打开
        window.localStorage.setItem('db-sql-inline-draft', value ? '1' : '0');
    } catch {
        // 持久化失败不能挡住开关本身生效
    }
    await syncInlineDraftScope(value);
};

const {
    getNowDbInst,
    pushNewTab,
    onRunSql,
    onRunAllSql,
    getSql,
    changeUpdatedField,
    onDeleteData,
    submitUpdateFields,
    cancelUpdateFields,
    onRemoveTab,
    activeTab: active,
} = useSqlExec({
    dbCode: props.dbCode,
    dbName: props.dbName,
    state,
    atomic: () => state.atomic,
    // 需审批语句自动开抽屉（预填库+SQL），与结果区「提交工单」按钮同一入口
    onNeedApproval: submitTicket,
    // 非查询语句执行前弹自定义确认框（含查看执行计划），取代原生 prompt
    askExecRemark,
    get monacoEditor() {
        return monacoEditor ?? null;
    },
});

// 右键菜单「导出查询结果」：不先执行查询，按当前 SQL 导出全量（入口注册见 initMonacoEditor）
const { onExportQuery } = useQueryExport({ dbCode: props.dbCode, dbName: props.dbName, getSql });

// 探测结果可能在编辑器就绪之后才回来（登录后补探）：就绪事件里已尝试注册，这里补一次
watch(aiEnabled, (enabled: boolean) => {
    if (enabled) {
        void registerAiActions();
        return;
    }
    // 模型被停用：助手面板与详情面板立即收起，不让用户对着一个注定失败的入口继续按回车
    state.barVisible = false;
    state.detailVisible = false;
    // 两个方向都要重新收敛：模型被启用时补全要真的能用，被停用时 provider 要立刻停止发请求
    void syncInlineDraftScope(state.inlineDraft);
});

onBeforeUnmount(() => {
    // 编辑器销毁即注销 scope：多标签页共存时，残留的 uri→库 映射会把建议补到已关闭的库上
    inlineDraftRelease?.();
    inlineDraftRelease = null;
});

onMounted(async () => {
    // 第一个pane为sql editor
    syncEditorPanelSize(0, [-1]);
    // 默认新建一个结果集tab
    pushNewTab(1);
    state.sqlName = props.sqlName ?? '';
    if (props.sqlName) {
        try {
            const res = await dbApi.getSql.request({ dbCode: props.dbCode, type: 1, db: props.dbName, name: props.sqlName });
            state.sql = res.sql;
            // 刚载入的脚本没有本地改动，不能一上来就标成未保存
            savedSnapshot.value = res.sql;
        } catch {
            // 脚本加载失败由请求层 toast，编辑器保持空白可继续输入
        }
    }
    // 编辑器为按需加载，快捷键等初始化挂在其 @ready 上（见模板），此处不再用定时器猜就绪时机
    // 元数据分级：预热「表名清单」失败不影响编辑（请求层已 toast）；列补全敲到 tbl./别名. 时才经 loadColumns → c-metadata 取列
    // 结构新鲜度由事件驱动：SQL 执行（isDdlSql）与资源树节点重载（DbDataOp.reloadNode）均汇到 DbInst.invalidateSchema
    void getNowDbInst().loadTables(props.dbName).catch(() => undefined);
});

const splitterRef = useTemplateRef<{ $el: HTMLElement }>('splitterRef');

/**
 * 同步编辑器面板高度（首次挂载、窗口尺寸变化、拖动分隔条后）。
 *
 * 结果区不再跟着算像素高度：表格改为在页签面板里 flex 撑满剩余空间（见 SqlExecResultTabs），
 * 由布局给出高度。此前这里按「容器高 - 编辑器高 - 固定扣减」硬算，没算页签头与「表格/图表」切换行，
 * 结果表格比可用空间高出一截，而 `.el-tabs__content` 是 overflow:hidden，被裁掉的正好是表格底部——
 * 即 el-table-v2 的横向滚动条，表现为「列放不下却没有横向滚动条」。
 */
const syncEditorPanelSize = (index: number, sizes: number[]) => {
    if (!sizes || sizes.length === 0) {
        return;
    }

    // 基于splitter容器实际高度计算，兼容全屏模式
    const splitterEl = splitterRef.value?.$el || splitterRef.value;
    const containerHeight = splitterEl ? (splitterEl as HTMLElement).getBoundingClientRect().height : window.innerHeight - 220;
    const plitpaneHeight = containerHeight - 10;

    let editorHeight = sizes[0];
    if (editorHeight < 0 || editorHeight > plitpaneHeight - 43) {
        // 默认占50%
        editorHeight = plitpaneHeight / 2;
    }

    state.editorSize = editorHeight;
};

// 窗口尺寸变化时重算编辑器面板比例（setup 顶层注册，随组件作用域自动清理）
useEventListener(
    'resize',
    useDebounceFn(() => syncEditorPanelSize(0, [-1]), 200)
);

const getKey = () => {
    if (props.sqlName) {
        return `${props.dbCode}:${props.dbName}.${props.sqlName}`;
    }
    return props.dbCode + ':' + props.dbName;
};

const {
    draftMaterials,
    registerAiActions,
    openCommandBar,
    onToggleSqlAssistant,
    applyDraftText,
    replaceSelection,
    handleSqlFileUpload,
    getUploadSqlFileUrl,
} = useSqlEditorAssistant({
    dbCode: props.dbCode,
    dbName: props.dbName,
    dbType: props.dbType,
    t,
    aiEnabled,
    getEditor: () => monacoEditor,
    getKey,
    draft,
    state,
});

/**
 * 未保存基准内容。
 *
 * 只在两处更新：打开已保存脚本时的初始内容、保存成功后的内容。执行不算保存 ——
 * 跑过的 SQL 可能仍只存在于这个页签里，关掉就没了。
 */
const savedSnapshot = ref('');

// 只在真假切换时回传父级（watch 比较的是布尔值，天然去重），不让每次键入都穿一层事件
watch(
    () => state.sql !== savedSnapshot.value,
    (dirty) => emits('dirtyChange', dirty),
    { immediate: true }
);

const saveSql = async () => {
    const sql = monacoEditor?.getModel()?.getValue();
    if (!sql?.trim()) {
        Msg.error(t('db.sqlCannotEmpty'));
        return;
    }

    let sqlName = state.sqlName;
    if (!sqlName) {
        try {
            const input = await ElMessageBox.prompt(t('db.enterSqlScriptNameTips'), 'SQL Name', {
                confirmButtonText: t('common.confirm'),
                cancelButtonText: t('common.cancel'),
                inputPattern: /.+/,
                inputErrorMessage: t('db.enterSqlScriptNameTips'),
            });
            sqlName = input.value;
            state.sqlName = sqlName;
        } catch (e) {
            return;
        }
    }

    try {
        await dbApi.saveSql.request({ dbCode: props.dbCode, db: props.dbName, sql: sql, type: 1, name: sqlName });
        // 保存成功即把当前内容定为新的「已保存基准」，否则页签会一直挂着未保存点
        savedSnapshot.value = sql ?? '';
        Msg.saveSuccess();
        // 保存sql脚本成功事件
        emits('saveSqlSuccess', props.dbCode, props.dbName);
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

/**
 * 格式化sql
 */
const onFormatSql = async () => {
    const editorIns = monacoEditor;
    const selection = editorIns?.getSelection();
    const model = editorIns?.getModel();
    if (!editorIns || !selection || !model) {
        return;
    }

    const formatDialect = getNowDbInst().getDialect().getInfo().formatSqlDialect;
    // 有选中sql则格式化并替换选中sql, 否则格式化编辑器所有内容
    const read = () => (selection.isEmpty() ? model.getValue() : model.getValueInRange(selection));
    const source = read();

    const formatted = await formatSql(source, formatDialect);
    const currentSelection = editorIns.getSelection();
    // 格式化器按需加载，首次点击存在加载窗口：期间关掉查询 tab 会销毁 model（继续读写必抛错），
    // 用户改过内容或移动选区也不能再覆盖，这些情况都丢弃本次结果
    if (model.isDisposed() || read() !== source || !currentSelection || !currentSelection.equalsRange(selection)) {
        return;
    }
    if (currentSelection.isEmpty()) {
        model.setValue(formatted);
        return;
    }
    replaceSelection(formatted, currentSelection);
};

/**
 * 查看当前编辑器内容的执行计划（整段脚本交给后端按目标库方言切分，与执行同一口径）。
 */
const onReviewSql = () => {
    const sql = state.sql?.trim();
    if (!sql) {
        Msg.error(t('db.noSqlToRunMsg'));
        return;
    }
    // 执行计划走全局单例对话框（layout 挂载），多条可在框内逐条选中
    openSqlPlan(props.dbCode, props.dbName, sql);
};

/** DDL 预检：把当前编辑器整段脚本交给后端切分与判定，只读、不执行 */
const onPrecheckDdl = () => {
    const sql = state.sql?.trim();
    if (!sql) {
        Msg.error(t('db.noSqlToRunMsg'));
        return;
    }
    state.precheckSql = sql;
    state.precheckVisible = true;
};

const initMonacoEditor = async () => {
    const editorInstance = monacoEditorRef.value?.getEditor();
    if (!editorInstance) {
        return;
    }
    monacoEditor = editorInstance;

    // 上报 model URI：父级（DbDataOp）登记到补全作用域，使多编辑器共存时 provider 按模型路由
    const modelUri = monacoEditor.getModel()?.uri.toString();
    if (modelUri) {
        emits('editorReady', modelUri);
        // 行内注释补全：provider 按 model uri 路由到本编辑器的库上下文。
        // 动态导入是为了不在本组件的静态图里拖入 monaco（同 completion/lazy 的理由）；加载失败不阻断编辑器
        inlineDraftUri = modelUri;
        const inline = await import('../sql-ai/inlineDraft').catch(() => null);
        if (inline) {
            // 动态装配 ghost 所需贡献模块：异步但无需等待，首个触发时已完成
            void inline.ensureInlineDraftProvider();
            // 启用态的计算只有一处（syncInlineDraftScope），这里不重复写一遍与 aiEnabled 的合取
            await syncInlineDraftScope(state.inlineDraft);
            inlineDraftRelease = () => inline.removeInlineDraftScope(modelUri);
        }
    }

    // 快捷键常量属于 monaco 运行时。本函数由编辑器的 ready 事件触发，此刻编辑器 chunk 已在内存，
    // 动态导入不会多下一份，却能让本组件的静态图与 monaco 脱钩（否则 SQL 编辑器 tab 要等整份编辑器下载完才出现）
    const setup = await import('@/components/monaco/setup').catch(() => null);
    if (!setup) {
        return;
    }
    const { KeyCode, KeyMod } = setup;

    /** 注册编辑器动作：id/label/快捷键/菜单序号的公共字段在此收口，去掉各动作重复的 addAction 样板 */
    const addEditorAction = (id: string, label: string, keybinding: number, order: number, run: () => void | Promise<void>) => {
        monacoEditor?.addAction({
            id,
            label,
            precondition: undefined,
            keybindingContext: undefined,
            keybindings: [keybinding],
            contextMenuGroupId: 'navigation',
            contextMenuOrder: order,
            run,
        });
    };
    const runWithMsg = (handler: () => Promise<void>) => async () => {
        try {
            await handler();
        } catch (e: unknown) {
            e instanceof Error && e.message && Msg.error(e.message);
        }
    };

    // 注册快捷键：ctrl+R 运行 / ctrl+shift+R 新tab运行 / ctrl+shift+Enter 执行全部 / ctrl+shift+F 格式化 / ctrl+S 保存
    addEditorAction(`run-sql-action${getKey()}`, t('db.runSql'), KeyMod.chord(KeyMod.CtrlCmd | KeyCode.KeyR, 0), 1.5, runWithMsg(() => onRunSql()));
    addEditorAction(`run-sql-action-on-newtab${getKey()}`, t('db.newTabRunSql'), KeyMod.chord(KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.KeyR, 0), 1.6, runWithMsg(() => onRunSql(true)));
    addEditorAction(`run-all-sql-action${getKey()}`, t('db.runAllSql'), KeyMod.chord(KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.Enter, 0), 1.7, runWithMsg(() => onRunAllSql()));
    addEditorAction(`format-sql-action${getKey()}`, t('db.formatSql'), KeyMod.chord(KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.KeyF, 0), 2, runWithMsg(() => onFormatSql()));
    addEditorAction(`save-sql-action${getKey()}`, t('db.saveSql'), KeyMod.chord(KeyMod.CtrlCmd | KeyCode.KeyS, 0), 3, () => saveSql());

    void registerAiActions();
    registerQueryExportActions(monacoEditor, { t, getKey, onExport: onExportQuery });
};

defineExpose({
    active,
});
</script>

<style scoped>
/* 垂直分割面板 flex 最小尺寸修复：同 ResourceOp 水平分割的 min-width:0 修复，
 * 纵向 flex 对应 min-height:0，允许面板内容（Monaco/表格）不阻止面板收缩 */
:deep(.el-splitter__vertical > .el-splitter-panel) {
  min-height: 0;
}
</style>

<style>
.sql-file-exec {
  display: inline-flex;
  flex-direction: row;
  align-items: center;
  justify-content: center;
  vertical-align: middle;
  position: relative;
  text-decoration: none;
}

.editor-move-resize {
  cursor: n-resize;
  height: 3px;
  text-align: center;
}

.sql-exec-res .el-tabs__header {
  margin: 0 0 !important;
}
.sql-exec-res .el-tabs__item {
  font-size: var(--font-size-xs);
  height: 25px;
  margin: 0px;
  padding: 0 6px !important;
}

/*
 * monaco hover（如 find 挂件按钮 tooltip）会向上弹出 splitter 面板顶边，
 * 而 .el-splitter-panel 默认 overflow:auto 会把溢出部分裁剪掉（视觉上像被工具栏按钮遮挡）。
 * hover 显示期间解除裁剪，使 tooltip 能悬浮到上层不被裁剪；
 * :has() 仅显示期间精确匹配，且编辑器高度已恰好填满面板（无滚动条），切换不会引起布局抖动。
 */
.db-sql-editor .el-splitter-panel:has(.monaco-hover) {
  overflow: visible;
}
</style>
