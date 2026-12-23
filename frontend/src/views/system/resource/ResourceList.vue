<template>
    <div class="card p-2! system-resource-list h-full flex">
        <el-splitter>
            <el-splitter-panel size="30%" max="35%" min="25%" class="flex flex-col flex-1">
                <div class="card p-1! mr-1 flex flex-row items-center justify-between overflow-hidden">
                    <el-input v-model="filterResource" clearable :placeholder="$t('system.menu.filterPlaceholder')" class="mr-2" />
                    <el-button v-auth="perms.addResource" type="primary" icon="plus" @click="onAddResource(false)"></el-button>

                    <div class="ml-1">
                        <el-tooltip placement="top">
                            <template #content> {{ $t('system.menu.opTips') }} </template>
                            <SvgIcon name="question-filled" />
                        </el-tooltip>
                    </div>
                </div>
                <el-scrollbar>
                    <!-- inline-block 使树可横向溢出滚动条，但默认 baseline 对齐会让树顶位置跟着「最后一行」的基线跳：
                         展开/折叠改变最后一行，整棵树就上下抖一下；align-top 把树顶钉在行盒顶部，与行数无关 -->
                    <el-tree
                        class="inline-block min-w-full align-top"
                        ref="resourceTreeRef"
                        :indent="24"
                        node-key="id"
                        :props="props"
                        :data="data"
                        highlight-current
                        @node-expand="handleNodeExpand"
                        @node-collapse="handleNodeCollapse"
                        @node-contextmenu="nodeContextmenu"
                        @node-click="onTreeNodeClick"
                        :default-expanded-keys="defaultExpandedKeys"
                        :expand-on-click-node="false"
                        :draggable="canSort"
                        :allow-drop="allowDrop"
                        @node-drop="handleDrop"
                        :filter-node-method="filterNode"
                    >
                        <template #default="{ data }">
                            <span class="custom-tree-node">
                                <SvgIcon :name="getMenuIcon(data)" class="mb-0.5!" />

                                <span class="text-sm" v-if="data.type === menuTypeValue">
                                    <span class="text-primary">【</span>
                                    <span v-if="data.status == 1">{{ $t(data.name) }}</span>
                                    <span v-if="data.status == -1" class="text-warning">{{ $t(data.name) }}</span>
                                    <span class="text-primary">】</span>
                                    <el-tag v-if="data.children !== null" size="small">
                                        {{ data.children.length }}
                                    </el-tag>
                                </span>

                                <span class="text-sm" v-if="data.type === permissionTypeValue">
                                    <span class="text-primary">【</span>
                                    <span :class="data.status == 1 ? 'text-success' : 'text-[var(--el-color-danger)]'">
                                        {{ $t(data.name) }}
                                    </span>
                                    <span class="text-primary">】</span>
                                </span>
                            </span>
                        </template>
                    </el-tree>
                </el-scrollbar>
            </el-splitter-panel>

            <el-splitter-panel class="flex min-h-0 flex-1 flex-col">
                <div class="ml-2 flex min-h-0 flex-1 flex-col">
                    <el-tabs v-model="state.activeTabName" @tab-click="onTabClick" v-if="currentResource" class="min-h-0 flex-1">
                        <el-tab-pane :label="$t('common.detail')" :name="ResourceDetail">
                            <el-descriptions :title="$t('system.menu.info')" :column="2" border label-width="90">
                                <el-descriptions-item :label="$t('common.type')">
                                    <enum-tag :enums="ResourceTypeEnum" :value="currentResource?.type" />
                                </el-descriptions-item>
                                <el-descriptions-item :label="$t('common.name')">{{ currentResource.name }}</el-descriptions-item>
                                <el-descriptions-item :label="`code[${$t('system.menu.menu')} path]`">{{ currentResource.code }}</el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.icon')">
                                    <SvgIcon :name="currentMeta.icon" />
                                </el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.routerName')">
                                    {{ currentMeta.routeName }}
                                </el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.isCache')">
                                    {{ currentMeta.isKeepAlive ? $t('system.menu.yes') : $t('system.menu.no') }}
                                </el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.isHide')">
                                    {{ currentMeta.isHide ? $t('system.menu.yes') : $t('system.menu.no') }}
                                </el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.tagIsDelete')">
                                    {{ currentMeta.isAffix ? $t('system.menu.yes') : $t('system.menu.no') }}
                                </el-descriptions-item>
                                <el-descriptions-item v-if="currentResource.type == menuTypeValue" :label="$t('system.menu.externalLink')">
                                    {{ currentMeta.linkType ? $t('system.menu.yes') : $t('system.menu.no') }}
                                </el-descriptions-item>
                                <el-descriptions-item
                                    v-if="currentResource.type == menuTypeValue && currentMeta.linkType > 0"
                                    :label="$t('system.menu.externalLink')"
                                >
                                    {{ currentMeta.link }}
                                </el-descriptions-item>

                                <el-descriptions-item :label="$t('common.creator')">{{ currentResource.creator }}</el-descriptions-item>
                                <el-descriptions-item :label="$t('common.createTime')">{{ formatDate(currentResource.createTime) }} </el-descriptions-item>
                                <el-descriptions-item :label="$t('common.modifier')">{{ currentResource.modifier }}</el-descriptions-item>
                                <el-descriptions-item :label="$t('common.updateTime')">{{ formatDate(currentResource.updateTime) }} </el-descriptions-item>
                            </el-descriptions>
                        </el-tab-pane>

                        <el-tab-pane :label="$t('system.menu.assignedRole')" :name="ResourceRoles">
                            <div class="min-h-0 flex-1">
                                <el-table v-loading="state.rolesLoading" :data="state.roles" height="100%">
                                <el-table-column prop="roleCode" :label="$t('system.role.roleCode')"></el-table-column>
                                <el-table-column prop="roleName" :label="$t('system.role.roleName')"></el-table-column>
                                <el-table-column prop="roleStatus" :label="$t('system.account.roleStatus')">
                                    <template #default="scope">
                                        <enum-tag :enums="RoleStatusEnum" :value="scope.row.roleStatus"></enum-tag>
                                    </template>
                                </el-table-column>
                                <el-table-column prop="assigner" :label="$t('system.role.assigner')"></el-table-column>
                                <el-table-column prop="allocateTime" :label="$t('system.role.allocateTime')" min-width="150">
                                    <template #default="scope">
                                        {{ formatDate(scope.row.allocateTime) }}
                                    </template>
                                </el-table-column>
                                </el-table>
                            </div>
                        </el-tab-pane>
                    </el-tabs>
                </div>
            </el-splitter-panel>
        </el-splitter>

        <ResourceEdit
            :title="dialogForm.title"
            v-model:visible="dialogForm.visible"
            v-model:data="dialogForm.data"
            :typeDisabled="dialogForm.typeDisabled"
            @val-change="onValChange"
        />

        <contextmenu :dropdown="state.contextmenu.dropdown" :items="state.contextmenu.items" ref="contextmenuRef" />
    </div>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { isPrefixSubsequence } from '@/common/utils/string';
import { Contextmenu, ContextmenuItem } from '@/components/contextmenu';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { hasPerm } from '@/components/auth/auth';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { defineAsyncComponent, computed, onMounted, reactive, ref, toRefs, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { resourceApi } from '../api';
import { ResourceTypeEnum, RoleStatusEnum } from '../enums';
import type { ResourceMeta, SysResource, SysRole } from '../types';
import { getMenuIcon } from './index';

const ResourceEdit = defineAsyncComponent(() => import('./ResourceEdit.vue'));

const { t } = useI18n();

const menuTypeValue = ResourceTypeEnum.Menu.value;
const permissionTypeValue = ResourceTypeEnum.Permission.value;

const perms = {
    addResource: 'resource:add',
    delResource: 'resource:delete',
    updateResource: 'resource:update',
    changeStatus: 'resource:changeStatus',
};

const props = {
    label: 'name',
    children: 'children',
};

const contextmenuRef = ref();
const filterResource = ref('');
const resourceTreeRef = ref<{ filter: (value: string) => void } | null>(null);

const ResourceDetail = 'resourceDetail';
const ResourceRoles = 'resourceRoles';

const contextmenuAdd = new ContextmenuItem('add', 'system.menu.addSubResource')
    .withIcon('circle-plus')
    .withPermission(perms.addResource)
    .withOnClick((data: unknown) => onAddResource(data as SysResource));

const contextmenuEdit = new ContextmenuItem('edit', 'common.edit')
    .withIcon('edit')
    .withPermission(perms.updateResource)
    .withOnClick((data: unknown) => onEditResource(data as SysResource));

const contextmenuEnable = new ContextmenuItem('enable', 'system.menu.enable')
    .withIcon('circle-check')
    .withPermission(perms.changeStatus)
    .withHideFunc((data: unknown) => (data as SysResource).status === 1)
    .withOnClick((data: unknown) => onChangeStatus(data as SysResource, 1));

const contextmenuDisable = new ContextmenuItem('disable', 'system.menu.disable')
    .withIcon('circle-close')
    .withPermission(perms.changeStatus)
    .withHideFunc((data: unknown) => (data as SysResource).status === -1)
    .withOnClick((data: unknown) => onChangeStatus(data as SysResource, -1));

const contextmenuDel = new ContextmenuItem('delete', 'common.delete')
    .withIcon('delete')
    .withPermission(perms.delResource)
    .withOnClick((data: unknown) => onDeleteMenu(data as SysResource));

const state = reactive({
    contextmenu: {
        dropdown: {
            x: 0,
            y: 0,
        },
        items: [contextmenuAdd, contextmenuEdit, contextmenuEnable, contextmenuDisable, contextmenuDel],
    },
    //弹出框对象
    dialogForm: {
        title: '',
        visible: false,
        data: { pid: 0, type: 1 },
        // 资源类型选择是否选
        typeDisabled: true,
    },
    data: [] as SysResource[],
    rolesLoading: false,
    roles: [] as SysRole[], // 资源关联的角色列表
    // 展开的节点
    defaultExpandedKeys: [] as number[],
    activeTabName: ResourceDetail,
    currentResource: null as SysResource | null,
});

const { currentResource, dialogForm, data, defaultExpandedKeys } = toRefs(state);

// 拖拽排序接口 POST /sys/resources/sort 的权限码是单段 "resource"，无此码时禁用拖拽
const canSort = computed(() => hasPerm('resource'));

const emptyMeta: ResourceMeta = {
    routeName: '',
    icon: '',
    isKeepAlive: false,
    isHide: false,
    isAffix: false,
    linkType: 0,
};

/** 当前选中资源的 meta（已解析为对象，未解析时返回空 meta） */
const currentMeta = computed<ResourceMeta>(() => {
    const meta = state.currentResource?.meta;
    return typeof meta === 'object' && meta !== null ? meta : emptyMeta;
});

onMounted(() => {
    void search();
});

watch(filterResource, (val) => {
    resourceTreeRef.value?.filter(val);
});

const filterNode = (value: string, data: SysResource) => {
    return !value || isPrefixSubsequence(value, t(data.name));
};

/** 解析资源 meta（空串视为无元数据；非法 JSON 不弹错，降级返回 null） */
const parseResourceMeta = (meta: SysResource['meta']): ResourceMeta | null => {
    if (typeof meta !== 'string') {
        return meta;
    }
    if (!meta) {
        return null;
    }
    try {
        const parsed: unknown = JSON.parse(meta);
        return typeof parsed === 'object' && parsed !== null ? (parsed as ResourceMeta) : null;
    } catch {
        return null;
    }
};

const search = async () => {
    try {
        const res = await resourceApi.list.request(null);
        state.data = res ?? [];
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

// 树节点右击事件
const nodeContextmenu = (event: MouseEvent, data: SysResource) => {
    const { clientX, clientY } = event;
    state.contextmenu.dropdown.x = clientX;
    state.contextmenu.dropdown.y = clientY;
    contextmenuRef.value?.openContextmenu(data);
};

let detailReqSeq = 0;
const onTreeNodeClick = async (data: SysResource) => {
    state.activeTabName = ResourceDetail;
    // 关闭可能存在的右击菜单
    contextmenuRef.value?.closeContextmenu();

    const seq = ++detailReqSeq;
    try {
        const info = await resourceApi.detail.request({ id: data.id });
        if (seq !== detailReqSeq) {
            return;
        }
        info.meta = parseResourceMeta(info.meta);
        state.currentResource = info;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onTabClick = async (activeTab: { paneName?: string | number }) => {
    if (activeTab.paneName === ResourceRoles && state.currentResource) {
        try {
            state.rolesLoading = true;
            state.roles = (await resourceApi.roles.request({ id: state.currentResource.id })) ?? [];
        } catch {
            // 失败提示已由请求层统一 toast
        } finally {
            state.rolesLoading = false;
        }
    }
};

const onDeleteMenu = async (data: SysResource) => {
    if (!(await useI18nDeleteConfirm(data.name))) {
        return;
    }
    try {
        await resourceApi.del.request({
            id: data.id,
        });
        Msg.deleteSuccess();
        void search();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onAddResource = (data: SysResource | false) => {
    let dialog = state.dialogForm;
    dialog.data = { pid: 0, type: 1 };
    dialog.typeDisabled = false;

    // 添加顶级菜单情况
    if (!data) {
        dialog.data.type = menuTypeValue;
        dialog.title = t('system.menu.addTopMenu');
        dialog.visible = true;
        return;
    }

    // 父节点为权限类型，子节点也只允许添加权限类型
    if (data.type === permissionTypeValue) {
        dialog.typeDisabled = true;
        dialog.data.type = permissionTypeValue;
    }

    // 添加子菜单，把当前菜单id作为新增菜单pid
    dialog.data.pid = data.id;
    dialog.title = t('system.menu.addChildrenMenuTitle', { parentName: t(data.name) });
    dialog.visible = true;
};

const onEditResource = async (data: SysResource) => {
    try {
        const res = await resourceApi.detail.request({
            id: data.id,
        });
        // meta 为 '' 表示无元数据（权限/按钮类资源），置为 null 让 ResourceEdit 走默认值回填
        res.meta = parseResourceMeta(res.meta);

        state.dialogForm.data = res;
        state.dialogForm.typeDisabled = true;
        state.dialogForm.title = t('system.menu.updateMenu', { name: t(data.name) });
        state.dialogForm.visible = true;
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

const onValChange = () => {
    void search();
    state.dialogForm.visible = false;
};

const onChangeStatus = async (data: SysResource, status: number) => {
    try {
        await resourceApi.changeStatus.request({
            id: data.id,
            status: status,
        });
        void search();
        Msg.success((status === 1 ? t('system.menu.enable') : t('system.menu.disable')) + ' ' + t('system.menu.success'));
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

// 节点被展开时触发的事件
const handleNodeExpand = (_data: SysResource, node: { data: SysResource }) => {
    const id = node.data.id;
    if (!state.defaultExpandedKeys.includes(id)) {
        state.defaultExpandedKeys.push(id);
    }
};

interface ResourceTreeNode {
    data: SysResource;
    childNodes: ResourceTreeNode[];
    expanded: boolean;
}

// 关闭节点
const handleNodeCollapse = (data: SysResource, node: ResourceTreeNode) => {
    removeDefaultExpandId(node.data.id);

    let childNodes = node.childNodes;
    for (let cn of childNodes) {
        if (cn.data.type == permissionTypeValue) {
            return;
        }
        if (cn.expanded) {
            removeDefaultExpandId(cn.data.id);
        }
        // 递归删除展开的子节点节点id
        handleNodeCollapse(data, cn);
    }
};

const allowDrop = (draggingNode: ResourceTreeNode, dropNode: ResourceTreeNode, type: string) => {
    if (!canSort.value) {
        return false;
    }
    // 如果是插入至目标节点
    if (type === 'inner') {
        // 只有目标节点下没有子节点才允许移动
        if (!dropNode.data.children || dropNode.data.children?.length == 0) {
            // 只有权限节点可移动至菜单节点下 或者移动菜单
            return (
                (draggingNode.data.type == permissionTypeValue && dropNode.data.type == menuTypeValue) ||
                (draggingNode.data.type == permissionTypeValue && dropNode.data.type == permissionTypeValue) ||
                (draggingNode.data.type == menuTypeValue && dropNode.data.type == menuTypeValue)
            );
        }
        return false;
    }
    return draggingNode.data.type === dropNode.data.type;
};

const handleDrop = async (draggingNode: ResourceTreeNode, dropNode: ResourceTreeNode, dropType: string) => {
    if (!canSort.value) {
        return;
    }
    const draggingData = draggingNode.data;
    const dropData = dropNode.data;
    if (draggingData.pid !== dropData.pid) {
        draggingData.pid = dropData.pid;
    }
    if (dropType === 'inner') {
        draggingData.weight = 1;
        draggingData.pid = dropData.id;
    }
    if (dropType === 'before') {
        draggingData.weight = dropData.weight - 1;
    }
    if (dropType === 'after') {
        draggingData.weight = dropData.weight + 1;
    }

    try {
        await resourceApi.sort.request([
            {
                id: draggingData.id,
                name: draggingData.name,
                pid: draggingData.pid,
                weight: draggingData.weight,
            },
        ]);
    } catch {
        // 排序失败：重新拉取树，避免本地拖拽结果与服务端不一致
        void search();
    }
};

const removeDefaultExpandId = (id: number) => {
    let index = state.defaultExpandedKeys.indexOf(id);
    if (index > -1) {
        state.defaultExpandedKeys.splice(index, 1);
    }
};
</script>
<style>
.system-resource-list .el-tree-node__content {
  height: 35px;
  line-height: 35px;
}

.system-resource-list .el-tabs {
  display: flex;
  flex-direction: column;
}
.system-resource-list .el-tabs__content {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.system-resource-list .el-tab-pane {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: auto;
}
</style>
