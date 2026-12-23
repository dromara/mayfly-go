<template>
    <auto-form-drawer
        ref="drawerRef"
        v-model:visible="visible"
        :title="drawerTitle"
        size="900px"
        append-to-body
        fill-body
        v-model:active-tab="activeTab"
        :tabs="drawerTabs"
        :data="defaultFormData"
        @opened="onOpened"
    >
        <!-- 头部右侧：状态信息 + 编辑态操作（发布 / zip 导入导出） -->
        <template #header-extra>
            <div class="flex items-center gap-2">
                <el-tag size="small" type="info">{{ internalForm?.code || '-' }}</el-tag>
                <el-tag v-if="skill" size="small">v{{ skill.version }}</el-tag>
                <el-tag size="small" :type="formStatus === 'published' ? 'success' : 'warning'">
                    {{ formStatus === 'published' ? $t('ai.integration.statusPublished') : $t('ai.integration.statusDraft') }}
                </el-tag>
                <template v-if="isEdit">
                    <el-button v-if="formStatus === 'published'" size="small" plain @click="togglePublish(false)">{{
                        $t('ai.integration.unpublish')
                    }}</el-button>
                    <el-button v-else size="small" type="success" plain @click="togglePublish(true)">{{ $t('ai.integration.publish') }}</el-button>
                    <el-button size="small" plain @click="triggerImport">{{ $t('ai.integration.importZip') }}</el-button>
                    <el-button size="small" plain @click="handleExport">{{ $t('ai.integration.exportZip') }}</el-button>
                </template>
            </div>
            <input ref="zipInputRef" type="file" accept=".zip" class="hidden" @change="handleImportFile" />
        </template>

        <!-- 元数据 instructions 字段（编辑态元数据加载中上遮罩，防止加载完成前编辑被覆盖） -->
        <template #instructions="{ form }">
            <div v-loading="loading" class="w-full">
                <MonacoEditor v-model="form.instructions" language="markdown" height="320px" />
            </div>
        </template>

        <!-- 资源文件 Tab（左文件树 / 右编辑器） -->
        <template #resourcePanel>
            <div class="resource-panel flex h-full min-h-0 gap-[12px]">
                <!-- 左侧文件树 -->
                <div class="tree-side flex w-[260px] shrink-0 flex-col overflow-hidden rounded-[var(--el-border-radius-base)] border border-[var(--el-border-color-light)]">
                    <div class="tree-header flex items-center justify-between border-b border-[var(--el-border-color-lighter)] bg-[var(--el-fill-color-light)] px-[10px] py-[6px]">
                        <span class="tree-title flex items-center gap-[4px] text-sm font-semibold">
                            {{ $t('ai.integration.resources') }}
                            <el-badge v-if="resourceCount > 0" :value="resourceCount" type="info" class="count-badge" />
                        </span>
                        <el-button size="small" text type="primary" @click="openNewFile">
                            <el-icon><Plus /></el-icon>
                            {{ $t('ai.integration.addResource') }}
                        </el-button>
                    </div>
                    <!-- 内联新增路径输入（Enter 确认 / Esc 取消，无按钮） -->
                    <div v-if="newFileOpen" class="new-file-row flex items-center gap-[2px] border-b border-[var(--el-border-color-lighter)] px-[8px] py-[4px]">
                        <el-input
                            ref="newFileInputRef"
                            v-model="newFilePath"
                            size="small"
                            :placeholder="$t('ai.integration.newResourcePlaceholder')"
                            @keydown.enter.prevent="handleCreateFile"
                            @keydown.esc.stop="closeNewFile"
                        />
                    </div>
                    <el-tree
                        v-if="treeData.length"
                        ref="treeRef"
                        :data="treeData"
                        node-key="path"
                        :props="{ key: 'path', label: 'name', children: 'children' }"
                        :current-node-key="activeFilePath ?? undefined"
                        :default-expanded-keys="[...expandedItems]"
                        :expand-on-click-node="false"
                        highlight-current
                        @node-click="handleNodeClick"
                        class="resource-tree flex-1 overflow-auto"
                    >
                        <template #default="{ data }">
                            <div class="tree-node group flex min-w-0 flex-1 items-center gap-[4px] pr-[4px]">
                                <el-icon :size="14" :color="data.isDir ? 'var(--el-color-primary)' : fileTypeColor(data.name)">
                                    <Folder v-if="data.isDir" />
                                    <Document v-else />
                                </el-icon>
                                <span class="node-name flex-1 truncate text-xs">{{ data.name }}</span>
                                <el-icon v-if="!data.isDir" class="node-delete hidden cursor-pointer text-[var(--el-color-danger)] group-hover:inline-flex" :size="12" @click.stop="handleDeleteFile(data.path)">
                                    <Delete />
                                </el-icon>
                            </div>
                        </template>
                    </el-tree>
                    <div v-else class="tree-empty flex flex-1 items-center justify-center text-xs text-muted-foreground">{{ $t('ai.integration.noResources') }}</div>
                </div>

                <!-- 右侧编辑区 -->
                <div class="editor-side flex min-w-0 flex-1 flex-col overflow-hidden rounded-[var(--el-border-radius-base)] border border-[var(--el-border-color-light)]">
                    <template v-if="activeFilePath">
                        <div class="editor-header flex items-center gap-[8px] border-b border-[var(--el-border-color-lighter)] bg-[var(--el-fill-color-light)] px-[10px] py-[6px]">
                            <span class="file-path flex-1 truncate text-xs font-semibold">{{ activeFilePath }}</span>
                            <el-tag v-if="isDirty && isEdit" size="small" type="warning">{{ $t('ai.integration.unsaved') }}</el-tag>
                            <el-button v-if="isDirty && isEdit" size="small" type="primary" @click="handleSaveFileContent">{{ $t('common.save') }}</el-button>
                        </div>
                        <MonacoEditor
                            :model-value="fileContent"
                            :language="languageFromPath(activeFilePath)"
                            height="100%"
                            @update:model-value="handleContentChange"
                        />
                    </template>
                    <div v-else class="editor-empty flex flex-1 items-center justify-center text-xs text-muted-foreground">{{ $t('ai.integration.noResources') }}</div>
                </div>
            </div>
        </template>

        <template #footer>
            <el-button @click="visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" :loading="saving" @click="handleSubmit">{{ $t('common.save') }}</el-button>
        </template>
    </auto-form-drawer>
</template>

<script lang="ts" setup>
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Plus, Folder, Document, Delete } from '@element-plus/icons-vue';
import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import { downloadFile } from '@/common/utils/file';
import { Msg, useI18nConfirm, useI18nFormValidate } from '@/hooks/useI18n';
import { AutoFormDrawer, defineFormItems, type AutoFormTab } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import { pluginApi } from './api';
import { buildTree, languageFromPath, fileTypeColor, parentDirs } from './utils';
import type { Skill, SkillResource, LocalResource } from './types';
import type { TreeNode } from './types';

const { t } = useI18n();

const props = defineProps<{
    modelValue: boolean;
    /** 编辑态传入技能 id，新建态为 null */
    skillId: string | null;
}>();

const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'saved'): void;
}>();

const visible = defineModel<boolean>({ default: false });

const isEdit = computed(() => !!props.skillId);
const drawerTitle = computed(() => (isEdit.value ? t('ai.integration.editSkill') : t('ai.integration.newSkill')));

// 新建态创建成功后的技能 id：资源批量落库部分失败时保留，重试不再重复建技能
const createdSkillId = ref<string | null>(null);

// ── 元数据 ────────────────────────────────────────────────
const loading = ref(false);
const saving = ref(false);
const skill = ref<Skill | null>(null);
const formStatus = ref('draft');
const drawerRef = useTemplateRef<{ validate: (...args: unknown[]) => Promise<unknown> }>('drawerRef');
const treeRef = useTemplateRef<{ setCurrentKey: (key?: string | null) => void }>('treeRef');
/** 详情/资源请求序号：抽屉关闭重开或重复加载时作废旧响应，避免旧数据覆盖新表单 */
let detailSeq = 0;
let resourceSeq = 0;

/** 技能元数据表单（资源文件由资源页签单独落库，不在表单字段里） */
interface SkillForm {
    code: string;
    description: string;
    allowedTools: string;
    instructions: string;
}

/** 表单声明（instructions 为 custom 插槽，description 字段承载原 field-tip 提示） */
const formItems = computed(() =>
    defineFormItems<SkillForm>([
        {
            prop: 'code',
            label: 'ai.integration.skillCode',
            required: true,
            placeholder: 'e.g. code-review',
            description: 'ai.integration.skillCodeHint',
            disabled: () => isEdit.value,
            rules: [
                { required: true, message: () => t('common.pleaseInput', { label: t('ai.integration.skillCode') }), trigger: 'blur' },
                { pattern: /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/, message: () => t('ai.integration.skillCodePattern'), trigger: 'blur' },
            ],
        },
        { prop: 'description', label: 'ai.integration.skillDescription', type: 'textarea', props: { rows: 2 } },
        { prop: 'allowedTools', label: 'ai.integration.skillAllowedTools', placeholder: 'ai.integration.skillAllowedToolsPlaceholder' },
        {
            prop: 'instructions',
            label: 'ai.integration.skillInstructions',
            type: 'custom',
            required: true,
            description: 'ai.integration.skillInstructionsHint',
            rules: [{ required: true, message: () => t('common.pleaseInput', { label: t('ai.integration.skillInstructions') }), trigger: 'blur' }],
        },
    ])
);

/** 页签布局：basic 元数据表单 / resources 资源文件管理（resourcePanel 为 custom 插槽） */
const drawerTabs = computed<AutoFormTab[]>(() => [
    { name: 'basic', label: 'ai.integration.tabBasic', items: formItems.value },
    { name: 'resources', label: 'ai.integration.tabResources', fill: true, items: [{ prop: 'resourcePanel', type: 'custom', fill: true }] },
]);

/** 回填数据恒为空默认值：编辑态元数据经 @opened 异步加载后填充 */
const defaultFormData: SkillForm = { code: '', description: '', allowedTools: '', instructions: '' };

// 宿主抽屉的内部表单在 @opened 接管（header-extra 状态展示、异步回填与提交均基于它）
const { form: internalForm, openedWith, requireForm } = useAutoFormModel<SkillForm>();

const onOpened = openedWith(async (form) => {
    // 每次打开递增序号：关闭后重新打开时，旧请求的响应必须作废
    const seq = ++detailSeq;
    resetAll(form);
    const sid = props.skillId;
    if (!sid) return;
    loading.value = true;
    try {
        const [s, ins] = await Promise.all([pluginApi.getSkill.request({ id: sid }), pluginApi.getInstructions.request({ id: sid })]);
        if (seq !== detailSeq || props.skillId !== sid) return;
        skill.value = s;
        formStatus.value = s.status;
        Object.assign(form, {
            code: s.code,
            description: s.description || '',
            allowedTools: s.allowedTools || '',
            instructions: ins?.content || '',
        });
    } catch (e) {
        // 加载失败必须留痕：只有 try/finally 时这是一个未捕获 rejection，
        // 界面停在「空表单 + loading 已结束」，用户会以为这个技能本来就没内容
        console.error('[ai] load skill detail failed:', e);
    } finally {
        if (seq === detailSeq) loading.value = false;
    }
});

// 抽屉关闭：作废在途的详情/资源请求，复位 loading（防止关后残留遮罩态）
watch(visible, (open) => {
    if (open) return;
    detailSeq++;
    resourceSeq++;
    loading.value = false;
});

// ── 资源状态（编辑态 DB / 新建态本地暂存） ──────
const resources = ref<SkillResource[]>([]);
const localResources = ref<LocalResource[]>([]);
const resourcesLoaded = ref(false);
const activeTab = ref('basic');
const resourceCount = computed(() => (isEdit.value ? resources.value.length : localResources.value.length));
const treeData = computed<TreeNode[]>(() => buildTree(isEdit.value ? resources.value : localResources.value));

// ── 树 / 编辑区状态 ───────────────────────────────────────
const expandedItems = ref(new Set<string>());
const activeFilePath = ref<string | null>(null);
const fileContent = ref('');
const isDirty = ref(false);

// ── 新建文件 ──────────────────────────────────────────────
const newFileOpen = ref(false);
const newFilePath = ref('');
const newFileInputRef = ref();
const zipInputRef = ref();

const openNewFile = () => {
    newFileOpen.value = true;
    newFilePath.value = '';
    nextTick(() => newFileInputRef.value?.focus());
};

const closeNewFile = () => {
    newFileOpen.value = false;
    newFilePath.value = '';
};

const resetAll = (form: SkillForm) => {
    resourceSeq++;
    skill.value = null;
    formStatus.value = 'draft';
    createdSkillId.value = null;
    Object.assign(form, defaultFormData);
    resources.value = [];
    localResources.value = [];
    resourcesLoaded.value = false;
    expandedItems.value = new Set();
    activeFilePath.value = null;
    fileContent.value = '';
    isDirty.value = false;
    activeTab.value = 'basic';
    closeNewFile();
};

// 资源 Tab 首次激活时懒加载（编辑态）
watch(activeTab, (tab) => {
    if (tab !== 'resources') return;
    if (isEdit.value && !resourcesLoaded.value) {
        resourcesLoaded.value = true;
        void loadResources();
    }
});

const loadResources = async () => {
    const sid = props.skillId;
    if (!sid) return;
    const seq = ++resourceSeq;
    try {
        const list = await pluginApi.listResources.request({ id: sid });
        if (seq !== resourceSeq || props.skillId !== sid) return;
        resources.value = Array.isArray(list) ? list : [];
    } catch (e) {
        // 失败（请求层已 toast）：保留旧列表（若有），并允许切回资源页签时重试
        console.error('[ai] load skill resources failed:', e);
        if (seq === resourceSeq) resourcesLoaded.value = false;
    }
};

// ── 文件选择 / 编辑 / 保存 ─────────────────────────────────
const handleNodeClick = async (data: TreeNode) => {
    if (data.isDir) return;
    // 点击当前文件直接返回：重新赋值会用存储内容覆盖掉刚编辑未保存的内容
    if (activeFilePath.value === data.path) return;
    if (isDirty.value && !(await useI18nConfirm('ai.integration.discardUnsavedConfirm'))) {
        // 取消切换：恢复树高亮节点（el-tree 点击时已先行切换 currentKey）
        nextTick(() => treeRef.value?.setCurrentKey(activeFilePath.value));
        return;
    }
    activeFilePath.value = data.path;
    isDirty.value = false;
    const all = isEdit.value ? resources.value : localResources.value;
    // SkillResource 与 LocalResource 都必有 content，不再写 `'content' in res` 这种恒真窄化
    // （它不表达任何约束，只会误导读者以为存在无 content 的类型）
    fileContent.value = all.find((r) => r.path === data.path)?.content ?? '';
};

// 用户编辑：编辑态标 dirty 等手动保存；新建态实时写回本地暂存（程序赋值不走此函数）
const handleContentChange = (v: string | null | undefined) => {
    const val = v ?? '';
    // MonacoEditor 双向绑定在程序 setValue（打开/切换文件）时会把同值回写：与当前已加载内容
    // 一致的更新不是用户编辑，若误标脏会让刚打开/刚创建的文件直接显示「未保存」
    if (val === fileContent.value) {
        return;
    }
    fileContent.value = val;
    if (isEdit.value) {
        isDirty.value = true;
    } else if (activeFilePath.value) {
        const idx = localResources.value.findIndex((r) => r.path === activeFilePath.value);
        if (idx >= 0) localResources.value[idx].content = val;
    }
};

const handleSaveFileContent = async () => {
    const sid = props.skillId;
    const path = activeFilePath.value;
    const content = fileContent.value;
    if (!sid || !path || !isDirty.value) return;
    try {
        await pluginApi.upsertResource.request({
            id: sid,
            path,
            content,
            size: new Blob([content]).size,
        });
        // 保存期间已切换文件或继续编辑：不能把新状态误清为「已保存」
        if (activeFilePath.value === path && fileContent.value === content) {
            isDirty.value = false;
        }
        Msg.success('common.saveSuccess');
    } catch {
        // 失败原因请求层已 toast，保持 isDirty 以便重试
    }
};

// ── 新建文件 ──────────────────────────────────────────────
let creatingFile = false;
const handleCreateFile = async () => {
    const path = newFilePath.value.trim();
    if (!path || creatingFile) return;
    const all = isEdit.value ? resources.value : localResources.value;
    // 路径冲突：同名文件/目录、作为已有目录前缀、或父路径本身是已存在的文件（会让树结构错乱）
    if (all.some((r) => r.path === path || r.path.startsWith(`${path}/`) || path.startsWith(`${r.path}/`))) {
        Msg.error('ai.integration.resourcePathConflict');
        return;
    }
    if (isDirty.value && !(await useI18nConfirm('ai.integration.discardUnsavedConfirm'))) return;
    creatingFile = true;
    try {
        if (isEdit.value && props.skillId) {
            await pluginApi.upsertResource.request({ id: props.skillId, path, content: '', size: 0 });
            await loadResources();
        } else {
            localResources.value.push({ _tempId: `t_${Date.now()}`, path, content: '' });
        }
    } catch {
        return; // 落库失败不进树/不激活编辑器（请求层已 toast）
    } finally {
        creatingFile = false;
    }
    // Set 原地 add 不触发 ref 更新，必须整体替换才能让 default-expanded-keys 生效
    const dirs = parentDirs(path);
    if (dirs.length > 0) {
        expandedItems.value = new Set([...expandedItems.value, ...dirs]);
    }
    activeFilePath.value = path;
    fileContent.value = '';
    isDirty.value = false;
    closeNewFile();
};

// ── 删除文件 ──────────────────────────────────────────────
const handleDeleteFile = async (path: string) => {
    if (!(await useI18nConfirm('ai.integration.deleteResourceConfirm', { name: path }))) {
        return;
    }
    try {
        if (isEdit.value && props.skillId) {
            await pluginApi.deleteResource.request({ id: props.skillId, path });
            await loadResources();
        } else {
            localResources.value = localResources.value.filter((r) => r.path !== path);
        }
    } catch (e) {
        // 删除失败（请求层已 toast）：保留当前编辑器状态与文件树
        console.error('[ai] delete resource failed:', e);
        return;
    }
    if (activeFilePath.value === path) {
        activeFilePath.value = null;
        fileContent.value = '';
        isDirty.value = false;
    }
};

// ── zip 导入导出（编辑态，导入为覆盖语义） ──────────────────
const triggerImport = () => zipInputRef.value?.click();

const handleImportFile = async (e: Event) => {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    const sid = props.skillId;
    if (!file || !sid) return;
    const fd = new FormData();
    fd.append('file', file);
    loading.value = true;
    try {
        const imported = await pluginApi.importSkillZip.request(fd);
        // 导入期间抽屉已关闭/技能已切换：只提示成功并刷新列表，不往已销毁的表单回填
        if (props.skillId !== sid) return;
        if (imported && visible.value) {
            skill.value = imported;
            formStatus.value = imported.status;
            const form = requireForm();
            Object.assign(form, { code: imported.code, description: imported.description || '' });
            const ins = await pluginApi.getInstructions.request({ id: imported.id });
            if (props.skillId !== sid) return;
            form.instructions = ins?.content || '';
        }
        // 覆盖导入后旧文件树/选中文件与编辑器内容全部失效，整体复位
        expandedItems.value = new Set();
        activeFilePath.value = null;
        fileContent.value = '';
        isDirty.value = false;
        await loadResources();
        resourcesLoaded.value = true;
        Msg.success('ai.integration.importSuccess');
        emit('saved');
    } catch {
        // 导入失败（请求层已 toast），仅复位 loading
    } finally {
        loading.value = false;
    }
};

const handleExport = () => {
    if (!props.skillId) return;
    downloadFile(`${config.baseApiUrl}/ai/plugin/skills/${props.skillId}/export?${joinClientParams()}`);
};

// ── 发布 / 转草稿 ─────────────────────────────────────────
const togglePublish = async (publish: boolean) => {
    const sid = props.skillId;
    if (!sid) return;
    try {
        if (publish) await pluginApi.publishSkill.request({ id: sid });
        else await pluginApi.unpublishSkill.request({ id: sid });
        if (props.skillId !== sid) return;
        formStatus.value = publish ? 'published' : 'draft';
        // 发布/撤回可能递增版本号：静默拉取最新实体同步版本徽章，失败保留本地状态
        const latest = await pluginApi.getSkill.request({ id: sid }).catch(() => null);
        if (latest && props.skillId === sid) {
            skill.value = latest;
            formStatus.value = latest.status;
        }
        Msg.success('common.operateSuccess');
    } catch {
        // 失败（请求层已 toast），状态保持不变
    }
};

// ── 提交（新建态创建后批量 upsert 暂存资源；资源部分失败保留 createdSkillId，重试不重复建技能） ──
const handleSubmit = async () => {
    // 校验失败内部已 toast（catch 吞掉 reject，避免落入下方资源落库失败提示分支）
    const valid = await useI18nFormValidate(drawerRef).catch(() => false);
    if (valid === false) return;
    const form = requireForm();
    const editId = props.skillId;
    saving.value = true;
    try {
        let skillId = editId || createdSkillId.value;
        if (!skillId) {
            const created = await pluginApi.createSkill.request({ ...form });
            createdSkillId.value = created.id;
            skillId = created.id;
        } else if (editId || createdSkillId.value) {
            // 重试（createdSkillId 已存在）时同样回写元数据：用户可能已在失败后修改过描述/指令
            await pluginApi.updateSkill.request({ ...form, id: skillId });
        }
        if (!editId) {
            const targetId = skillId;
            await Promise.all(
                localResources.value.map((res) =>
                    pluginApi.upsertResource.request({
                        id: targetId,
                        path: res.path,
                        content: res.content,
                        size: new Blob([res.content]).size,
                    })
                )
            );
        }
        Msg.success('common.saveSuccess');
        visible.value = false;
        emit('saved');
    } catch (e) {
        // 资源批量落库部分失败：技能已创建（createdSkillId 已暂存），提示用户重试而非重复建技能
        if (createdSkillId.value && !editId) {
            Msg.error('ai.integration.createPartialFailed');
            // 技能实体已落库：刷新列表，避免用户关闭抽屉后看不到已创建的草稿技能
            emit('saved');
        } else {
            console.error('[ai] save skill failed:', e);
        }
    } finally {
        saving.value = false;
    }
};
</script>

<style scoped>
.resource-panel :deep(.el-tree-node__content) {
  height: 26px;
}
</style>
