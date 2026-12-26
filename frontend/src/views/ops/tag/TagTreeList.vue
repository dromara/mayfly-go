<template>
    <div class="tag-tree-list card p-2! h-full flex">
        <el-splitter>
            <el-splitter-panel size="24%" max="35%" class="flex flex-col flex-1">
                <div class="card p-1! mr-1! flex flex-row items-center justify-between overflow-hidden">
                    <el-input v-model="filterTag" clearable :placeholder="$t('tag.nameFilterPlaceholder')" class="mr-2" />
                    <el-button v-if="canCreateRootTag" v-auth="'tag:save'" type="primary" icon="plus" @click="onShowSaveTagDialog(null)"></el-button>
                    <div>
                        <el-tooltip placement="top">
                            <template #content>
                                {{ $t('tag.tagTips1') }}
                                <br />
                                {{ $t('tag.tagTips2') }}
                                <br />
                                {{ $t('tag.tagTips3') }}
                                <br />
                                {{ $t('tag.tagTips4') }}
                            </template>
                            <SvgIcon class="ml-1" name="question-filled" />
                        </el-tooltip>
                    </div>
                </div>
                <el-scrollbar class="tag-tree-data">
                    <!-- inline-block 使树可横向溢出滚动条，但默认 baseline 对齐会让树顶跟着「最后一行」的基线跳：
                         展开/折叠改变最后一行，整棵树就上下抖一下；align-top 把树顶钉在行盒顶部 -->
                    <el-tree
                        class="min-w-full inline-block align-top"
                        ref="tagTreeRef"
                        node-key="id"
                        highlight-current
                        :props="props"
                        :data="data"
                        @node-expand="onNodeExpand"
                        @node-collapse="onNodeCollapse"
                        @node-contextmenu="onNodeContextmenu"
                        @node-click="onTreeNodeClick"
                        :default-expanded-keys="defaultExpandedKeys"
                        :expand-on-click-node="false"
                        :filter-node-method="filterNode"
                    >
                        <template #default="{ data }">
                            <span class="custom-tree-node">
                                <SvgIcon
                                    :name="EnumValue.getEnumByValue(TagResourceTypeEnum, data.type)?.extra.icon"
                                    :color="EnumValue.getEnumByValue(TagResourceTypeEnum, data.type)?.extra.iconColor"
                                />

                                <span class="ml-1">
                                    {{ data.name }}
                                    <el-tag v-if="data.children?.length && data.id !== ALL_NODE_ID" size="small">{{ data.children.length }}</el-tag>
                                </span>
                            </span>
                        </template>
                    </el-tree>
                </el-scrollbar>
            </el-splitter-panel>

            <el-splitter-panel>
                <div class="ml-2 h-full">
                    <!-- 统一资源列表（跨类型混排，不按类型拆页签；新增时在表单内选择资源类型） -->
                    <ResourceListPage v-if="currentTag" ref="resourceListRef" @changed="onResourcesChanged" />
                </div>
            </el-splitter-panel>
        </el-splitter>

        <!-- 标签保存表单（AutoFormDialog：items 声明 + 内置校验与确认按钮） -->
        <auto-form-dialog
            v-model:visible="saveTabDialog.visible"
            :title="saveTabDialog.title"
            :data="saveTabDialog.form"
            :items="tagFormItems"
            width="500px"
            :confirm-api="onSaveTag"
            @submitted="onTagSaved"
            @cancel="onCancelSaveTag"
        />

        <contextmenu :dropdown="state.contextmenu.dropdown" :items="state.contextmenu.items" ref="contextmenuRef" />
    </div>
</template>

<script lang="ts" setup>
import { TagResourceTypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { hasPerm, isAdmin } from '@/components/auth/auth';
import { matchTagTreeNode } from './codePath';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu/index';
import { AutoFormDialog, type AutoFormItem } from '@/components/auto-form';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import { ResourceListPage } from '@/views/ops/resource/ui';
import { computed, nextTick, onMounted, reactive, ref, toRefs, useTemplateRef, watch } from 'vue';
import type { TagTreeNode } from './types';
import { useI18n } from 'vue-i18n';
import { tagApi } from './api';

/** 资源列表暴露的检索入口（由列表页 defineExpose({ search }) 约定） */
interface ResourceSearcher {
    search: (tagPath?: string) => void;
}

const { t } = useI18n();

/** 树侧节点即标签树 VO（含 children）；不再另定义一层 loosely-typed 形状，以免赋值时需断言 */
type TreeNodeData = TagTreeNode;

interface TreeNode {
    data: TreeNodeData;
    childNodes: TreeNode[];
    expanded: boolean;
}

const tagTreeRef = useTemplateRef<{ setCurrentKey: (key: number) => void; filter: (val: string) => void }>('tagTreeRef');
const resourceListRef = useTemplateRef<ResourceSearcher>('resourceListRef');
const filterTag = ref('');
const contextmenuRef = ref();

/** 标签保存表单声明（AutoFormDialog 渲染 + 校验唯一数据源） */
const tagFormItems: AutoFormItem[] = [
    { prop: 'name', label: 'common.name', required: true },
    { prop: 'remark', label: 'common.remark' },
];

/** 「全部资源」合成根节点 id（非标签记录） */
const ALL_NODE_ID = -1;

/** 「全部资源」合成根：不对应任何标签记录，标识字段取空值，列表按全部标签可达口径查询；name 随语言切换 */
const allNode = computed<TreeNodeData>(() => ({
    id: ALL_NODE_ID,
    code: '',
    codePath: '',
    namePath: '',
    name: t('tag.allResource'),
    remark: '',
    type: TagResourceTypeEnum.Tag.value,
    children: [],
}));

/** 根标签仅管理员可创建（与后端 SaveTag 的 AdminId 校验同口径，避免普通账号点击才报错） */
const canCreateRootTag = computed(() => isAdmin() && hasPerm('tag:save'));

const contextmenuAdd = new ContextmenuItem('addTag', 'tag.createSubTag')
    .withIcon('circle-plus')
    .withPermission('tag:save')
    .withHideFunc((data: unknown) => {
        const d = data as TreeNodeData;
        // 「所有资源」为前端合成根节点（非标签记录，无 codePath），根层级新建走页面「+」按钮
        if (d.id === ALL_NODE_ID) {
            return true;
        }

        // 非标签类型不可添加子标签；首个子节点已存在且不是标签时也不可
        // （不能写成 d.children?.[0].type：子节点为空数组时 [0] 为 undefined，求值会报错导致整个右键菜单不弹出）
        const firstChild = d.children?.[0];
        return d.type != TagResourceTypeEnum.Tag.value || (!!firstChild && firstChild.type != TagResourceTypeEnum.Tag.value);
    })
    .withOnClick((data: unknown) => onShowSaveTagDialog(data as TreeNodeData));

const contextmenuEdit = new ContextmenuItem('edit', 'common.edit')
    .withIcon('edit')
    .withPermission('tag:save')
    .withHideFunc((data: unknown) => {
        const d = data as TreeNodeData;
        // 「全部资源」合成根不是标签记录，不可编辑
        return d.id === ALL_NODE_ID || d.type != TagResourceTypeEnum.Tag.value;
    })
    .withOnClick((data: unknown) => onShowEditTagDialog(data as TreeNodeData));

const contextmenuDel = new ContextmenuItem('delete', 'common.delete')
    .withIcon('delete')
    .withPermission('tag:del')
    .withHideFunc((data: unknown) => {
        const d = data as TreeNodeData;
        // 存在子标签或为合成根节点，则不允许删除
        return d.id === ALL_NODE_ID || (d.children?.length ?? 0) > 0 || d.type != TagResourceTypeEnum.Tag.value;
    })
    .withOnClick((data: unknown) => onDeleteTag(data as TreeNodeData));

const state = reactive({
    data: [] as TreeNodeData[],
    saveTabDialog: {
        title: '',
        visible: false,
        form: { id: 0, parentCodePath: '', name: '', remark: '' },
    },
    // 展开的节点
    defaultExpandedKeys: [] as number[],
    contextmenu: {
        dropdown: {
            x: 0,
            y: 0,
        },
        items: [contextmenuEdit, contextmenuAdd, contextmenuDel],
    },
    currentTag: null as TreeNodeData | null,
});

const { data, saveTabDialog, currentTag, defaultExpandedKeys } = toRefs(state);

const props = {
    label: 'name',
    children: 'children',
};

onMounted(async () => {
    try {
        await search();
        tagTreeRef.value?.setCurrentKey(ALL_NODE_ID);
        void onTreeNodeClick(allNode.value);
    } catch {
        // 失败提示已由请求层统一 toast
    }
});

watch(filterTag, (val) => {
    tagTreeRef.value?.filter(val);
});

// 语言切换时刷新合成根名称：树数据与当前选中若仍是合成根，同步替换为新对象，避免保留旧语言文案
watch(allNode, (node) => {
    if (state.data[0]?.id === ALL_NODE_ID) {
        state.data = [node, ...state.data.slice(1)];
    }
    if (state.currentTag?.id === ALL_NODE_ID) {
        state.currentTag = node;
    }
});

// 选中标签变化时，统一列表按该标签路径（及其子树）收敛
watch(
    () => state.currentTag,
    async (val: TreeNodeData | null) => {
        if (!val) {
            return;
        }
        await nextTick();
        resourceListRef.value?.search(val.codePath ?? '');
    }
);

// 资源增删改后重拉标签树刷新数量角标；树数据整体替换会丢当前高亮，按当前标签 id 还原
const onResourcesChanged = async () => {
    const currentId = state.currentTag?.id;
    try {
        await search();
    } catch {
        return;
    }
    if (currentId !== undefined) {
        await nextTick();
        tagTreeRef.value?.setCurrentKey(currentId);
    }
};

const filterNode = (value: string, data: TreeNodeData) => matchTagTreeNode(value, data);

const search = async () => {
    const res = (await tagApi.getTagTrees.request()) ?? [];
    state.data = [allNode.value, ...res];
};

const getDetail = async (id: number) => {
    const tags = await tagApi.listByQuery.request({ id });
    return tags?.[0] ?? null;
};

// 树节点右击事件
const onNodeContextmenu = (event: MouseEvent, data: TreeNodeData) => {
    const { clientX, clientY } = event;
    state.contextmenu.dropdown.x = clientX;
    state.contextmenu.dropdown.y = clientY;
    contextmenuRef.value?.openContextmenu(data);
};

let detailReqSeq = 0;
const onTreeNodeClick = async (data: TreeNodeData) => {
    // 关闭可能存在的右击菜单
    contextmenuRef.value?.closeContextmenu();

    if (data.id === ALL_NODE_ID) {
        state.currentTag = allNode.value;
        return;
    }

    const seq = ++detailReqSeq;
    try {
        const detail = await getDetail(data.id);
        if (seq === detailReqSeq) {
            state.currentTag = detail;
        }
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onShowSaveTagDialog = (data: TreeNodeData | null) => {
    // 每次打开都重置表单，避免残留上次编辑的 id/name/remark
    state.saveTabDialog.form = { id: 0, parentCodePath: data ? data.codePath : '', name: '', remark: '' };
    if (data) {
        state.saveTabDialog.title = t('tag.createSubTagTitle', { namePath: data.namePath });
    } else {
        state.saveTabDialog.title = useI18nCreateTitle('tag.rootTag');
    }
    state.saveTabDialog.visible = true;
};

const onShowEditTagDialog = (data: TreeNodeData) => {
    // 先重置表单，避免残留上次编辑/新增的字段（如 parentCodePath）
    state.saveTabDialog.form = { id: 0, parentCodePath: '', name: '', remark: '' };
    state.saveTabDialog.form.id = data.id;
    state.saveTabDialog.form.name = data.name;
    state.saveTabDialog.form.remark = data.remark ?? '';
    state.saveTabDialog.title = useI18nEditTitle(data.namePath ?? '');
    state.saveTabDialog.visible = true;
};

// confirmApi 提交动作；成功提示与关闭弹窗由组件内置逻辑处理
const onSaveTag = async (form: { id?: number; parentCodePath?: string; name?: string; remark?: string }) => {
    await tagApi.saveTagTree.request(form);
};

// 保存成功后刷新树；若当前选中的标签被编辑则刷新其详情（列表随之刷新）
const onTagSaved = async () => {
    const savedId = state.saveTabDialog.form.id;
    const currentId = state.currentTag?.id;
    onCancelSaveTag();
    try {
        await search();
        if (savedId && savedId === currentId) {
            const detail = await getDetail(savedId);
            if (state.currentTag?.id === savedId) {
                state.currentTag = detail;
            }
        }
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onCancelSaveTag = () => {
    state.saveTabDialog.visible = false;
    state.saveTabDialog.form = { id: 0, parentCodePath: '', name: '', remark: '' };
};

const onDeleteTag = async (data: TreeNodeData) => {
    if (!(await useI18nDeleteConfirm(data.namePath))) {
        return;
    }
    try {
        await tagApi.delTagTree.request({ id: data.id });
        Msg.deleteSuccess();
        await search();
        // 删除的是当前选中标签时，清空右侧面板，否则还原树高亮
        if (state.currentTag?.id === data.id) {
            state.currentTag = null;
        } else if (state.currentTag) {
            await nextTick();
            tagTreeRef.value?.setCurrentKey(state.currentTag.id);
        }
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

// 节点被展开时触发的事件
const onNodeExpand = (data: TreeNodeData, node: TreeNode) => {
    const id = node.data.id;
    if (!state.defaultExpandedKeys.includes(id)) {
        state.defaultExpandedKeys.push(id);
    }
};

// 关闭节点
const onNodeCollapse = (data: TreeNodeData, node: TreeNode) => {
    removeDefaultExpandId(node.data.id);

    let childNodes = node.childNodes;
    for (let cn of childNodes) {
        if (cn.expanded) {
            removeDefaultExpandId(cn.data.id);
        }
        // 递归删除展开的子节点节点id
        onNodeCollapse(data, cn);
    }
};

const removeDefaultExpandId = (id: number) => {
    let index = state.defaultExpandedKeys.indexOf(id);
    if (index > -1) {
        state.defaultExpandedKeys.splice(index, 1);
    }
};
</script>
