import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import { Msg } from '@/hooks/useI18n';
import { useEventListener } from '@vueuse/core';
import type { editor, IRange } from 'monaco-editor';
import { ref } from 'vue';
import { uploadSqlFile } from '../../api';
import {
    captureAnchor,
    readEditorMaterials,
    resolveEscapeTarget,
    writeback,
    type DraftAnchor,
    type EditorMaterials,
} from '../../sql-ai/draftEditor';
import { DRAFT_INTENTS, canRunWithoutPrompt, defaultDraftIntent, findDraftIntent } from '../../sql-ai/draftIntents';
import type { DraftIntentId } from '../../sql-ai/types';

interface AssistantState {
    barIntent: DraftIntentId;
    barRunOnOpen: boolean;
    barVisible: boolean;
    detailVisible: boolean;
}

export interface SqlEditorAssistantDeps {
    dbCode: string;
    dbName: string;
    dbType: string;
    t: (key: string) => string;
    aiEnabled: { readonly value: boolean };
    getEditor: () => editor.IStandaloneCodeEditor | null;
    getKey: () => string;
    draft: { cancel: () => void };
    state: AssistantState;
}

/** SQL 编辑器的 AI 助手交互：右键动作与快捷键、面板材料快照、草稿写回、选区替换与 SQL 文件上传 */
export function useSqlEditorAssistant(deps: SqlEditorAssistantDeps) {
    const { dbCode, dbName, dbType, t, aiEnabled, getKey, draft, state } = deps;
    const emptyMaterials = (): EditorMaterials => ({ selection: '', statement: '', hasSelection: false });
    const draftMaterials = ref<EditorMaterials>(emptyMaterials());
    let draftAnchor: DraftAnchor | null = null;
    let aiActionsRegistered = false;

    /**
     * 注册 AI 动作：右键菜单项 + ⌘K 打开面板（仅当模型已配置时）。
     *
     * 菜单项来自意图注册表，顺序由声明决定（新增意图不需要改本文件）。
     * 这里注册**全部**意图而不是按当前选区过滤：monaco 的菜单项在注册时定型，
     * 若按「此刻有没有选区」注册，用户在空白处右键后就再也看不到「按描述改写」；
     * 可用性改在点击时判定（openCommandBar 内）。
     *
     * 右键、工具条与快捷键打开的是同一个面板：意图只是面板的入参，
     * 面板固定在编辑器右上角，三条入口不必各学一套交互。
     */
    const registerAiActions = async () => {
        const editor = deps.getEditor();
        if (!editor || aiActionsRegistered || !aiEnabled.value) {
            return;
        }
        // 标记先置再等：编辑器就绪与探测返回可能同一轮里各调一次，等完再置会注册出两份同名动作
        aiActionsRegistered = true;
        // 键位常量属于 monaco 运行时，经装配入口动态取（本组件的静态图不拖 monaco）
        const setup = await import('@/components/monaco/setup').catch(() => null);
        if (!setup) {
            // chunk 加载失败（发版后旧页面）：恢复标记允许下次重试，不向上抛出未处理的 Promise rejection
            aiActionsRegistered = false;
            return;
        }
        const { KeyCode, KeyMod } = setup;
        for (const intent of [...DRAFT_INTENTS].sort((a, b) => a.order - b.order)) {
            editor.addAction({
                id: `sql-draft-action-${intent.id}-` + getKey(),
                label: t(intent.titleKey),
                precondition: undefined,
                keybindingContext: undefined,
                contextMenuGroupId: 'navigation',
                contextMenuOrder: 4 + intent.order / 100,
                run: async function () {
                    // 零输入就能成立的意图（优化/解释/改写）从右键进来也直接跑：
                    // 用户选中语句再点「解释」，已经把这句话说完了（能不能直接跑由 openCommandBar 按同一判据定）
                    openCommandBar(intent.id, true);
                },
            });
        }

        // 快捷键：⌘/Ctrl+K 打开助手面板（与 Cursor 的内联编辑同一键位预期）
        editor.addAction({
            id: 'sql-draft-bar-action-' + getKey(),
            label: t('db.draft.barEntry'),
            precondition: undefined,
            keybindingContext: undefined,
            keybindings: [KeyMod.chord(KeyMod.CtrlCmd | KeyCode.KeyK, 0)],
            run: async function () {
                openCommandBar();
            },
        });
    };

    /**
     * 打开 SQL 助手面板：在打开那一刻快照「选区 + 光标所在语句 + 模型版本」。
     *
     * 材料与写回锚点必须在同一时刻取：分开取会出现「材料是旧的、版本号是新的」这种自相矛盾的
     * 组合，写回时反而放行了过期结果。面板位置与选区无关（钉在编辑器右上角）。
     *
     * runOnOpen 只在「零输入可成立」时为 true：面板打开后自己回车一次就能出结果，
     * 描述类意图仍等用户写完（否则会出现一条没人想要的空描述请求）。
     */
    const openCommandBar = (intentId?: DraftIntentId, runOnOpen = false) => {
        // 双保险：入口本身按 aiEnabled 隐藏，这里再挡一次（快捷键/程序化调用也走同一守卫）
        const editor = deps.getEditor();
        if (!aiEnabled.value || !editor) {
            return;
        }
        const materials = readEditorMaterials(editor, dbType);
        const intent = findDraftIntent(intentId ?? defaultDraftIntent(materials));
        if (!intent) {
            return;
        }
        if (intent.requiresSelection && !materials.hasSelection && !materials.statement.trim()) {
            Msg.warning(t('db.draft.sqlRequired'));
            return;
        }
        draftAnchor = captureAnchor(editor);
        draftMaterials.value = materials;
        // 新一轮提问从干净状态开始：上一版结果挂着会让用户误以为它就是本次的答案
        draft.cancel();
        state.barIntent = intent.id;
        state.barRunOnOpen = runOnOpen && canRunWithoutPrompt(intent, materials);
        state.barVisible = true;
    };

    /**
     * 工具条入口：点一下打开、再点一下收起（下拉面板的常规语义）。
     *
     * 收起只改可见态：面板的 watch(visible) 负责中断在途请求，不在两处各写一遍作废逻辑。
     */
    const onToggleSqlAssistant = () => {
        if (state.barVisible) {
            state.barVisible = false;
            return;
        }
        openCommandBar();
    };

    /**
     * Esc 关闭浮层：挂在 window 捕获阶段，与焦点在哪无关。
     *
     * 为什么不绑在浮层根节点上：用户点回编辑器后焦点就离开了浮层，此时 Esc 什么也不会发生，
     * 而浮层还挂在屏幕上——用户感知就是「Esc 不灵活」。捕获阶段也早于 monaco 与 EP 自己的处理，
     * 保证一次按键只被一处消费。
     *
     * 让位规则（模态 > 查找条 > 助手面板）写在 resolveEscapeTarget 里，便于表驱动单测钉住。
     */
    const onGlobalEscape = (event: KeyboardEvent) => {
        if (event.key !== 'Escape') {
            return;
        }
        const owner = resolveEscapeTarget({
            // 提单抽屉等模态弹层叠在编辑器上时，Esc 归弹层（全站已有 useEscapeClosesDrawer 接缝）。
            // 必须用 computed display 而不是 offsetParent：.el-overlay 是 position:fixed，
            // 而 fixed 元素的 offsetParent 恒为 null，用它做可见性判据会把模态误判成「没开」
            modalOpen: [...document.querySelectorAll<HTMLElement>('.el-overlay')].some((el) => getComputedStyle(el).display !== 'none'),
            findWidgetOpen: !!document.querySelector('.find-widget.visible'),
            barVisible: state.barVisible,
        });
        if (owner === 'bar') {
            event.preventDefault();
            // 只改可见态：面板的 watch(visible) 负责中断在途请求，不在两处各写一遍作废逻辑
            state.barVisible = false;
        }
    };
    useEventListener(window, 'keydown', onGlobalEscape, true);

    /**
     * 把草稿写回编辑器。
     *
     * 写回前校验锚点：期间内容有改动时**不写入**并明确提示，而不是按旧坐标插到错误位置
     * （与 formatSql 的「内容变了就丢弃」同一判据）。
     */
    const applyDraftText = (text: string) => {
        const failure = writeback(deps.getEditor(), draftAnchor, text);
        if (failure === 'stale') {
            Msg.error(t('db.draft.staleContent'));
            return;
        }
        if (failure === 'disposed') {
            Msg.error(t('db.draft.editorUnavailable'));
            return;
        }
        // 两个视图一起收：内容已变，挂着的旧结论与旧锚点再点一次就是写错位置
        state.barVisible = false;
        state.detailVisible = false;
        Msg.success(t('db.draft.applied'));
    };

    /**
     * 替换选中的内容
     */
    const replaceSelection = (str: string, selection: IRange) => {
        const editorIns = deps.getEditor();
        const model = editorIns?.getModel();
        if (!editorIns || !model) {
            return;
        }
        if (!selection) {
            model.setValue(str);
            return;
        }
        // 用编辑器编辑操作局部替换选区：保留撤销栈与其余内容，避免 setValue 全量重写文档
        editorIns.executeEdits('db-sql-editor', [{ range: selection, text: str }]);
        editorIns.focus();
    };

    // 自定义SQL文件上传处理
    const handleSqlFileUpload = (options: { file: File }) => {
        const { file } = options;

        const { uploadId, abort } = uploadSqlFile(
            file,
            {
                dbCode,
                dbName,
            },
            {
                onSuccess: () => {
                    Msg.success('db.scriptFileUploadSuccess', { filename: file.name });
                },
                onError: (error) => {
                    Msg.error('db.scriptFileUploadFailed', { filename: file.name, error: error.message });
                },
            }
        );

        return { abort };
    };

    // 获取sql文件上传执行url（库名/库·schema 可能含特殊字符，查询值需编码）
    const getUploadSqlFileUrl = () => {
        return `${config.baseApiUrl}/dbs/${dbCode}/exec-sql-file?db=${encodeURIComponent(dbName)}&${joinClientParams()}`;
    };

    return {
        draftMaterials,
        registerAiActions,
        openCommandBar,
        onToggleSqlAssistant,
        applyDraftText,
        replaceSelection,
        handleSqlFileUpload,
        getUploadSqlFileUrl,
    };
}
