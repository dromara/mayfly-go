<template>
    <div class="tag-tree-check w-full!" :class="{ 'tag-tree-check--fill': props.fill, 'flex h-full min-h-0 flex-col': props.fill }">
        <el-input v-model="filterTag" @input="onFilterValChanged" clearable :placeholder="$t('tag.keywordFilterPlaceholder')" size="small" />
        <div class="tag-tree-box mt-0.5 overflow-y-auto border border-[var(--el-border-color)] bg-white/22" :class="heightClass" :style="boxStyle">
            <!-- inline-block 使树在内容宽于容器时可以横向溢出（min-w-full 保证至少撑满），但它同时让树进入盒子的行内格式化上下文：
                 默认的 baseline 对齐下，树顶部位置 = 行盒基线 - 树自身基线，而树的基线取自「最后一行」；
                 展开/折叠会改变最后一行，基线随之跳变，整棵树就会在容器里上下抖一下（实测折叠 +2px / 展开 0px）。
                 align-top 把树顶钉在行盒顶部，位置与行数无关，抖动从根上消失 -->
            <el-tree
                v-bind="$attrs"
                ref="tagTreeRef"
                :data="state.tags"
                :default-expanded-keys="checkedTags"
                :default-checked-keys="checkedTags"
                multiple
                :render-after-expand="true"
                show-checkbox
                check-strictly
                :node-key="$props.nodeKey"
                class="inline-block min-w-full align-top bg-transparent!"
                :props="
                    {
                        label: 'codePath',
                        children: 'children',
                        disabled: 'disabled',
                    } as Record<string, string>
                "
                @check="tagTreeNodeCheck"
                :filter-node-method="filterNode"
            >
                <template #default="{ data }">
                    <span>
                        <SvgIcon
                            :name="EnumValue.getEnumByValue(TagResourceTypeEnum, data.type)?.extra.icon"
                            :color="EnumValue.getEnumByValue(TagResourceTypeEnum, data.type)?.extra.iconColor"
                        />

                        <span class="text-sm! ml-1">
                            {{ data.name }}
                            <el-tag v-if="data.children?.length" size="small">{{ data.children.length }} </el-tag>
                        </span>
                    </span>
                </template>
            </el-tree>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref, reactive, onBeforeUnmount, onMounted, watch, nextTick, type PropType } from 'vue';
import { tagApi } from '../tag/api';
import type { TagTreeNode } from '../tag/types';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { matchTagTreeNode } from '@/views/ops/tag/codePath';

interface TagTreeData {
    codePath: string;
    name: string;
    type: number;
    children?: TagTreeData[] | null;
    disabled?: boolean;
}

interface TreeNode {
    parent: TreeNode | null;
    checked: boolean;
    data: TagTreeData;
    childNodes: TreeNode[];
}

/** el-tree 组件实例方法（仅包含本组件使用的） */
interface TreeInstance {
    getCheckedNodes: () => TagTreeData[];
    getNode: (key: string) => TreeNode | undefined;
    filter: (val: string) => void;
    getCheckedKeys: (leafOnly?: boolean) => string[];
    setChecked: (node: TreeNode, checked: boolean, deep: boolean) => void;
}

// 透传属性全部交给内部 el-tree（$attrs），根 div 不再重复挂一份
defineOptions({ inheritAttrs: false });

const props = defineProps({
    /** 高度模式：'fixed'=固定高度（height），'max'=最大高度（max-height，内容少时自适应） */
    heightMode: {
        type: String as PropType<'fixed' | 'max'>,
        default: 'max',
    },
    /** 高度值：fixed 模式下为固定高度，max 模式下为最大高度上限 */
    height: {
        type: [String, Number],
        default: '45vh',
    },
    /** 填满宿主分配的高度（用于 AutoFormDrawer fillBody 契约） */
    fill: {
        type: Boolean,
        default: false,
    },
    /** max 模式下的最小高度（内容少时盒子不低于此高度） */
    minHeight: {
        type: [String, Number],
        default: 120,
    },
    tagType: {
        type: [Number, String, Array] as PropType<number | string | (number | string)[]>,
        default: TagResourceTypeEnum.Tag.value,
    },
    nodeKey: {
        type: String,
        default: 'codePath',
    },
});

const checkedTags = defineModel<string[]>('modelValue', {
    default: () => [],
});

/** 归一化高度为 CSS 值 */
const heightCss = computed(() => (typeof props.height === 'number' ? `${props.height}px` : String(props.height)));
const minHeightCss = computed(() => (typeof props.minHeight === 'number' ? `${props.minHeight}px` : String(props.minHeight)));

/** 高度模式对应的 CSS 类名 */
const heightClass = computed(() => ({
    'tag-tree-box--fixed': props.heightMode === 'fixed',
    'tag-tree-box--max': props.heightMode === 'max',
}));

/** 盒子样式（高度值通过 CSS 变量传入，避免内联 !important） */
const boxStyle = computed(() => ({
    '--tree-box-height': heightCss.value,
    '--tree-box-min-height': minHeightCss.value,
}));

const tagTreeRef = ref<TreeInstance | null>(null);
const filterTag = ref('');

const state = reactive({
    tags: [] as TagTreeNode[],
});

onMounted(() => {
    void search();
});

// tagType 可能是异步算出来的（如「可治理资源类型」由 policy-schema 下发），而子组件的 onMounted 早于父组件拿到数据：
// 只挂一次就会出现「首次打开缺节点、重开抽屉才对」的竞态（机器节点曾被这个竞态关在门外）。
// 按拼接后的字符串比对，避免父组件每次重渲染都多打一次请求
watch(
    () => (Array.isArray(props.tagType) ? props.tagType.join(',') : String(props.tagType)),
    (next, previous) => {
        if (next !== previous) {
            void search();
        }
    }
);

let searchSeq = 0;
let disableTimer: ReturnType<typeof setTimeout> | null = null;

const search = async () => {
    const seq = ++searchSeq;
    let tagType: string | number | Array<number | string> = props.tagType;
    if (Array.isArray(props.tagType)) {
        tagType = props.tagType.join(',');
    }

    try {
        const tags = await tagApi.getTagTrees.request({ type: tagType });
        if (seq !== searchSeq) {
            return;
        }
        state.tags = tags ?? [];
    } catch {
        // 失败由统一请求层 toast；清空旧树避免展示与当前类型范围不符的节点
        if (seq === searchSeq) {
            state.tags = [];
        }
        return;
    }

    if (disableTimer) {
        clearTimeout(disableTimer);
    }
    disableTimer = setTimeout(() => {
        disableTimer = null;
        refreshDisabledState();
    }, 200);
};

onBeforeUnmount(() => {
    if (disableTimer) {
        clearTimeout(disableTimer);
        disableTimer = null;
    }
});

const filterNode = (value: unknown, data: unknown) => matchTagTreeNode(value, data as TagTreeData);

const onFilterValChanged = (val: string) => {
    tagTreeRef.value?.filter(val);
};

const tagTreeNodeCheck = (data: TagTreeData) => {
    const node = tagTreeRef.value?.getNode(data.codePath);
    if (!node) return;

    if (node.checked) {
        // 如果选中了子节点，则需要将父节点全部取消选中，并禁用父节点
        unCheckParentNodes(node.parent);
        disableParentNodes(node.parent);
    } else {
        // 如果取消了选中，则需要根据条件恢复父节点的选中状态
        disableParentNodes(node.parent, false);
    }

    // 更新绑定的值
    checkedTags.value = tagTreeRef.value?.getCheckedKeys(false) ?? [];
};

// 外部回填/修改选中值（如抽屉异步拉详情后回填）时 el-tree 会重放勾选，但父节点禁用态不会自动重算；
// 必须按最新勾选同步，否则回填后的父节点仍可被勾选且不会取消其子节点
watch(checkedTags, async () => {
    await nextTick();
    refreshDisabledState();
});

const unCheckParentNodes = (node: TreeNode | null) => {
    if (!node) {
        return;
    }
    tagTreeRef.value?.setChecked(node, false, false);
    unCheckParentNodes(node.parent);
};

const resetDisabledNodes = (nodes?: TagTreeNode[] | null) => {
    for (const node of nodes ?? []) {
        node.disabled = false;
        if (node.children?.length) {
            resetDisabledNodes(node.children);
        }
    }
};

/** 按当前勾选状态重算父节点禁用态：被选中节点的祖先链不可再选，其余节点恢复可选 */
const refreshDisabledState = () => {
    const tree = tagTreeRef.value;
    if (!tree) {
        return;
    }
    resetDisabledNodes(state.tags);
    const checkedNodes = tree.getCheckedNodes() ?? [];
    for (const checkNodeData of checkedNodes) {
        disableParentNodes(tree.getNode(checkNodeData.codePath)?.parent ?? null);
    }
};

/**
 * 禁用该节点以及所有父节点
 * @param node 节点
 * @param disable 是否禁用
 */
const disableParentNodes = (node: TreeNode | null, disable = true) => {
    if (!node) {
        return;
    }
    if (!disable) {
        // 恢复为非禁用状态时，若同层级存在一个选中状态或者禁用状态，则继续禁用 不恢复非禁用状态。
        for (let oneLevelNodes of node.childNodes) {
            if (oneLevelNodes.checked || oneLevelNodes.data.disabled) {
                return;
            }
        }
    }
    node.data.disabled = disable;
    disableParentNodes(node.parent, disable);
};
</script>
<style scoped>
.tag-tree-check .tag-tree-box--fixed {
  height: var(--tree-box-height);
}
.tag-tree-check.tag-tree-check--fill .tag-tree-box {
  flex: 1;
  height: auto;
  min-height: 0;
}
.tag-tree-check .tag-tree-box--max {
  min-height: var(--tree-box-min-height);
  max-height: var(--tree-box-height);
}
</style>
