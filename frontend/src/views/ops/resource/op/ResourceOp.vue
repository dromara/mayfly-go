<template>
    <div class="h-full" :class="{ 'resource-op-fullscreen': isFullscreen }">
        <el-splitter @resize="onResizeOpPanel">
            <el-splitter-panel size="24%" max="40%">
                <el-card class="h-full flex" body-class="p-0 flex flex-col w-full">
                    <!-- 定位上下文：查找入口与查找条 absolute 浮在树右上角，不给树留任何一行的空间 -->
                    <div class="relative min-h-0 flex-1">
                        <!-- 悬浮工具行：类型筛选（查找条展开时让位，顶部一次只留一个浮层控件） -->
                        <div v-show="!findVisible" class="tree-view-tools">
                            <TreeTypeFilter v-model="typeFilter" />
                        </div>
                        <TreeFindBar
                            ref="findBarRef"
                            :visible="findVisible"
                            :query="filterText"
                            :total="matchTotal"
                            :no="matchNo"
                            :count-ready="countReady"
                            :scope-label-key="typeFilterLabelKey"
                            @update:query="onFindQueryChange"
                            @expand="openFind"
                            @collapse="closeFind"
                            @step="stepMatch"
                        />
                        <TreeContainer
                            ref="treeContainerRef"
                            :load-root="loadRoot"
                            :filter-text="filterText"
                            :node-filter="nodeFilter"
                            :resolve-locate="resolveLocateIdentity"
                            @node-click="onTreeNodeClick"
                        />
                    </div>
                </el-card>
            </el-splitter-panel>

            <el-splitter-panel>
                <el-card class="h-full" body-class="h-full p-0 flex flex-col flex-1">
                    <!--
                        标签栏：当存在带 tabKey 的组件时显示。
                        行容器不滚动、内层 .resource-op-tabs-strip 才滚动：箭头与总览必须「固定不随内容滑走」，
                        同时补齐与内层共享页签条同口径的 ARIA（role=tablist/tab + roving tabindex）与键盘切换。
                        内层不显原生横向滚动条（与 UnifiedTabBar 同口径）：它会压在页签底边上，看着像文字被裁。
                    -->
                    <div v-if="resourceTabs.length > 0" class="flex items-center shrink-0 border-b border-(--el-border-color-light)">
                        <div
                            ref="tabStripRef"
                            role="tablist"
                            class="resource-op-tabs-strip flex items-center gap-1 px-1.5 py-1 min-w-0 overflow-x-auto min-h-9 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
                            @wheel="onTabWheel"
                            @keydown="onTabKeydown"
                        >
                            <div
                                v-for="tab in resourceTabs"
                                :key="tab.key"
                                role="tab"
                                :tabindex="activeResourceOpTabKey === tab.key ? 0 : -1"
                                :aria-selected="activeResourceOpTabKey === tab.key"
                                class="group flex items-center gap-1 px-2.5 py-1 rounded cursor-pointer text-sm whitespace-nowrap shrink-0 transition-colors duration-200 ease-out"
                                :class="[
                                    activeResourceOpTabKey === tab.key
                                        ? 'text-(--app-color-primary-readable) bg-(--el-color-primary-light-9) border border-(--el-color-primary-light-5)'
                                        : 'text-(--el-text-color-regular) bg-(--el-fill-color-blank) border border-(--el-border-color-lighter) hover:bg-(--el-fill-color) hover:text-(--el-text-color-primary) hover:border-(--el-border-color)',
                                ]"
                                @click="activateTab(tab.key)"
                                @contextmenu.prevent="onTabContextmenu($event, tab)"
                            >
                                <!-- 自定义 tab 组件 -->
                                <component v-if="tab.tabComponent" :is="tab.tabComponent" v-bind="{ ...tab.tabComponentProps, tabName: $t(tab.name) }" />
                                <!-- 默认 tab 显示：icon + name -->
                                <template v-else>
                                    <SvgIcon
                                        v-if="tab.tabComponentProps?.icon"
                                        :name="tab.tabComponentProps.icon.name"
                                        :color="tab.tabComponentProps.icon.color"
                                        class="text-sm shrink-0"
                                    />
                                    <span class="max-w-40 overflow-hidden text-ellipsis" :title="$t(tab.name)">{{ $t(tab.name) }}</span>
                                </template>
                                <!-- 激活的tab：始终显示所有按钮 -->
                                <span v-if="activeResourceOpTabKey === tab.key" class="inline-flex items-center gap-0.5 ml-1 shrink-0">
                                    <span
                                        class="tab-op"
                                        @click.stop="refreshTab(tab.key)"
                                    >
                                        <SvgIcon name="RefreshRight" class="text-(--el-text-color-secondary) hover:text-(--el-text-color-primary)" />
                                    </span>
                                    <span
                                        class="tab-op"
                                        @click.stop="closeTab(tab.key)"
                                    >
                                        <SvgIcon name="Close" class="text-(--el-text-color-secondary) hover:text-(--el-text-color-primary) text-xs" />
                                    </span>
                                    <span
                                        class="tab-op"
                                        @click.stop="toggleFullscreen"
                                    >
                                        <SvgIcon
                                            v-if="!isFullscreen"
                                            name="FullScreen"
                                            class="text-(--el-text-color-secondary) hover:text-(--el-text-color-primary)"
                                        />
                                        <SvgIcon v-else name="crop" class="text-(--el-text-color-secondary) hover:text-(--el-text-color-primary)" />
                                    </span>
                                </span>
                                <!-- 非激活的tab：悬浮时只显示关闭按钮 -->
                                <span
                                    v-else
                                    class="inline-flex items-center gap-0.5 h-4.5 max-w-0 overflow-hidden opacity-0 shrink-0 transition-[max-width,margin-left,opacity] duration-300 ease-out group-hover:max-w-5 group-hover:ml-1 group-hover:opacity-100"
                                >
                                    <span
                                        class="tab-op"
                                        @click.stop="closeTab(tab.key)"
                                    >
                                        <SvgIcon name="Close" class="text-(--el-text-color-secondary) hover:text-(--el-text-color-primary) text-xs" />
                                    </span>
                                </span>
                            </div>
                        </div>

                        <!-- 溢出导航：仅在横向确实可滚时出现；到头置灰而非隐藏，不让整条随滚动左右跳 -->
                        <div v-if="tabsOverflowing" class="flex items-center gap-0.5 pr-1.5 shrink-0">
                            <button
                                type="button"
                                class="w-4.5 h-4.5 flex items-center justify-center rounded shrink-0 appearance-none border-none bg-transparent p-0 transition-colors duration-200 ease-out"
                                :class="
                                    tabsAtStart ? 'text-(--el-text-color-disabled)' : 'text-(--el-text-color-secondary) cursor-pointer hover:bg-(--el-fill-color) hover:text-(--el-text-color-primary)'
                                "
                                :disabled="tabsAtStart"
                                :title="$t('components.tabs.scrollPrevious')"
                                :aria-label="$t('components.tabs.scrollPrevious')"
                                @click="tabScrollStep(-1)"
                            >
                                <SvgIcon name="ArrowLeft" />
                            </button>
                            <button
                                type="button"
                                class="w-4.5 h-4.5 flex items-center justify-center rounded shrink-0 appearance-none border-none bg-transparent p-0 transition-colors duration-200 ease-out"
                                :class="
                                    tabsAtEnd ? 'text-(--el-text-color-disabled)' : 'text-(--el-text-color-secondary) cursor-pointer hover:bg-(--el-fill-color) hover:text-(--el-text-color-primary)'
                                "
                                :disabled="tabsAtEnd"
                                :title="$t('components.tabs.scrollNext')"
                                :aria-label="$t('components.tabs.scrollNext')"
                                @click="tabScrollStep(1)"
                            >
                                <SvgIcon name="ArrowRight" />
                            </button>
                            <TabOverflowMenu :items="resourceTabItems" :model-value="activeResourceOpTabKey" @activate="activateTab" @close="closeTab" />
                        </div>
                    </div>
                    <div class="resource-tab-content">
                        <!-- 未打开任何资源时的引导空态：除告知下一步点哪里，还把选中节点的常驻动作直接摆出来 -->
                        <ResourceOpEmpty
                            v-if="!resourceTabs.length"
                            :actions="nodeActions"
                            :scope-label="actionView?.label ?? ''"
                            @run="runNodeAction"
                        />
                        <!--
                            所有打开的 tab 常驻挂载，v-show 切换：关闭 tab 即卸载实例（终端连接释放、内存回收）。
                            不能用 keep-alive + 动态 :is：KeepAlive 缓存仅随 include/exclude、max LRU、自身卸载淘汰，
                            已关闭的 tab 会永久残留缓存（连接不释放、内存无界增长）；而 max 又会静默淘汰活跃终端
                        -->
                        <template v-for="tab in resourceTabs" :key="tab.key">
                            <!--
                                v-show 必须挂在本包装层，不能挂回 <component> 上：挂在组件上的指令要靠 fallthrough
                                透传到「组件根元素」，而 tab 组件顶层允许有第二个元素根（如 RedisDataOp 根 div 之外的
                                WorkTicketSubmit），此时 Vue 找不到唯一的根，指令被挂到 Fragment 上静默失效——该 tab
                                永远可见、盖住其它 tab（实测症状：激活 DB tab 仍显示 Redis 界面）。顶层注释不算根，
                                不影响透传。main.ts 置空了 warnHandler，连 Vue 那条 dev 告警都看不到，只能靠结构规避。

                                包装层是普通元素，v-show 恒生效，容器因此对 tab 组件的根结构零约束（同
                                components/tabs/Tabs.vue 的 .mf-tabs__pane 做法）；ref 仍留在 <component> 上取组件实例。
                                本不变式由 __tests__/dynamicComponentDirective.test.ts 钉住。
                            -->
                            <div v-show="tab.key === activeResourceOpTabKey" class="h-full">
                                <!--
                                    错误边界按 tab.key 建立：某个页签组件渲染抛错时只塌自己那一格，
                                    否则一个子组件抛错会把整个工作区（含其它已开页签与左侧树）白屏掉；
                                    重试按 key 重建该页签，不影响其它 tab。边界必须在包装 div 内侧，
                                    不能拿它当 v-show 宿主（见上方多根节点说明）。
                                -->
                                <ErrorBoundary :key="tab.key" :fallback-title="$t('resource.tabLoadFailed')">
                                    <component
                                        :ref="(el: any) => (el ? registerComponentInstance(tab.key, el) : unregisterComponentInstance(tab.key))"
                                        :is="tab.component"
                                        v-bind="tab.componentProps"
                                    />
                                </ErrorBoundary>
                            </div>
                        </template>
                    </div>
                </el-card>
            </el-splitter-panel>
        </el-splitter>

        <Contextmenu :dropdown="tabDropdown" :items="tabContextmenuItems" ref="tabContextmenuRef" />
    </div>
</template>

<script lang="ts" setup>
import { computed, nextTick, onActivated, onDeactivated, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue';

import { useAutoOpenResource } from '@/store/autoOpenResource';
import { Contextmenu } from '@/components/contextmenu';
import SvgIcon from '@/components/svg-icon/index.vue';
import ErrorBoundary from '@/components/error-boundary/ErrorBoundary.vue';
import { TabOverflowMenu, useTabStripScroll } from '@/components/tabs';
import { storeToRefs } from 'pinia';
import TreeContainer from '../tree/TreeContainer.vue';
import TreeFindBar from '../tree/TreeFindBar.vue';
import ResourceOpEmpty from './ResourceOpEmpty.vue';
import TreeTypeFilter from './TreeTypeFilter.vue';
import { nextMatchIndex } from '../tree';
import { resolveLocateIdentity } from './locateResource';
import type { LocateIdentity } from '../tree';
import type { AutoOpenTarget } from '@/store/autoOpenResource';
import { createTypeFilter } from '../tagResources';
import { buildTypeAxis, kindOfType, typeLabelKeyOf } from '../model/typeAxis';
import { treeUsableType, useTypeSelection } from '../model/typeSelection';
import { getCachedResourceTypes } from '../model/useResourceTypes';
import type { TreeNode } from '../tree/types';
import type { NodeActionHost } from '../tree';
import { getResourceTypes } from '../resourceRegistry';
import { loadResourceTags } from '../tagResources';
import { ensureAllResourceModules } from '../resourceModules';
import {
    activeResourceOpTabKey,
    allResourceOpTabs,
    getComponentInstance,
    registerComponentInstance,
    unregisterComponentInstance,
    ResourceOpTab,
} from './resourceOp';
import { useResourceOpTabs } from './useResourceOpTabs';

const autoOpenResourceStore = useAutoOpenResource();
const { autoOpenResource } = storeToRefs(autoOpenResourceStore);

const treeContainerRef = useTemplateRef<{
    nodeActions: NodeActionHost;
    locate: (key: string) => Promise<void>;
    locateIdentity: (identity: LocateIdentity) => Promise<void>;
    refresh: (key?: string) => void;
    getNode: (key: string) => TreeNode | undefined;
    matchedKeys: string[];
    appliedQuery: string;
}>('treeContainerRef');
const tabContextmenuRef = useTemplateRef<InstanceType<typeof Contextmenu>>('tabContextmenuRef');
const findBarRef = useTemplateRef<{ focusInput: () => void }>('findBarRef');

// 页签管理（激活/刷新/关闭/批量关闭/右键菜单/节点映射持久化）收在 useResourceOpTabs
const {
    resourceTabs,
    resourceTabItems,
    tabDropdown,
    tabContextmenuItems,
    activateTab,
    refreshTab,
    closeTab,
    rememberNodeKey,
} = useResourceOpTabs({
    locateNode: (nodeKey) => {
        void treeContainerRef.value?.locate(nodeKey as string);
    },
});

// ---------------------------------- 页签条溢出导航 ----------------------------------

const tabStripRef = useTemplateRef<HTMLElement>('tabStripRef');

/**
 * 与内层共享页签条同一套滚动实现（溢出判定 / 滚轮转横向 / 激活项滚入视野）。
 *
 * 页签条必须具备完整的键盘导航与可见滚动手段，否则页签一多就只剩「看不见也切不过去」。
 */
const {
    overflowing: tabsOverflowing,
    atStart: tabsAtStart,
    atEnd: tabsAtEnd,
    scrollStep: tabScrollStep,
    onWheel: onTabWheel,
} = useTabStripScroll({
    strip: tabStripRef,
    activeSelector: '[role="tab"][aria-selected="true"]',
    deps: [() => activeResourceOpTabKey.value, () => resourceTabs.value.length],
});

/**
 * 页签条键盘导航：←/→ 循环、Home/End 首尾、Ctrl/Cmd+PageUp|PageDown 相邻切换，焦点跟随到目标。
 *
 * 与 UnifiedTabBar 同口径；不用 Ctrl+Tab 是因为浏览器会吞掉它。
 */
const onTabKeydown = (event: KeyboardEvent) => {
    const tabs = resourceTabs.value;
    if (!tabs.length || !(event.target as HTMLElement).closest('[role="tab"]')) {
        return;
    }
    const isPageSwitch = (event.ctrlKey || event.metaKey) && (event.key === 'PageDown' || event.key === 'PageUp');
    if (!isPageSwitch && !['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
        return;
    }
    event.preventDefault();
    const total = tabs.length;
    const current = tabs.findIndex((tab) => tab.key === activeResourceOpTabKey.value);
    let next = current;
    if (isPageSwitch) {
        // 边界不循环：PageDown 到底就停住，不绕回第一个页签
        next = Math.min(Math.max(current + (event.key === 'PageDown' ? 1 : -1), 0), total - 1);
    } else if (event.key === 'Home') {
        next = 0;
    } else if (event.key === 'End') {
        next = total - 1;
    } else {
        next = event.key === 'ArrowLeft' ? (current - 1 + total) % total : (current + 1) % total;
    }
    activateTab(tabs[next].key);
    nextTick(() => tabStripRef.value?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus());
};

// 右侧面板全屏相关（Escape 与查找条的优先级一并在下方 onKeydown 里裁决）
const isFullscreen = ref(false);

const toggleFullscreen = () => {
    isFullscreen.value = !isFullscreen.value;
};

onUnmounted(() => {
    // ResourceOp 卸载后内部 tab 组件实例已销毁，清除引用避免后续拿到失效实例
    allResourceOpTabs.forEach((tab) => (tab.componentInstance = undefined));
});

// ---------------------------------- 资源树查找 ----------------------------------

// 过滤文本经容器内部 300ms 防抖后生效
const filterText = ref('');

// 查找条展开态：由页面持有，键盘入口（⌘F）与 Escape 的优先级在此统一裁决
const findVisible = ref(false);

// 当前跳转位序（-1 表示还没按过 Enter 跳转）；命中集由树容器给出，口径与引擎过滤后的可见行一致
const matchCursor = ref(-1);

const matchKeys = computed(() => treeContainerRef.value?.matchedKeys ?? []);
const matchTotal = computed(() => matchKeys.value.length);
// 计数只在引擎真的按当前词过滤之后呈现：防抖窗口里报旧值（或空词时的 0）等于撒谎
const countReady = computed(() => (treeContainerRef.value?.appliedQuery ?? '') === filterText.value);
// 位序钳在总数内：搜索态下折叠大子树会释放节点（releaseOnCollapse）使命中集收缩，旧位序会显示成 6/3
const matchNo = computed(() => (matchCursor.value < 0 ? 0 : Math.min(matchCursor.value + 1, matchTotal.value)));

// 命中集收缩（收起分支、大子树折叠释放）时把指针夹回集合内：否则会出现「计数 1/3 而指针指着看不见的行」
watch(matchTotal, (total) => {
    if (matchCursor.value >= total) {
        matchCursor.value = total > 0 ? total - 1 : -1;
    }
});

// 换词即作废上一轮的跳转位序：旧下标对新命中集没有意义
const onFindQueryChange = (value: string) => {
    filterText.value = value;
    matchCursor.value = -1;
};

const openFind = () => {
    findVisible.value = true;
};

// 收起即清空过滤：留着过滤态收起，树会被看不到的规则筛着，用户只看到「树怎么少了几个节点」
const closeFind = () => {
    findVisible.value = false;
    onFindQueryChange('');
};

// ---------------------------------- 按资源类型筛选 ----------------------------------

// 生效的资源类型码（0 = 不筛选）；类型层级已从树里移除，这里把同一维度作为视图轴补回。
// 与统一列表的类型切换条共享同一份工作上下文（值空间都是 type），kind 只在交给树谓词那一刻换算；
// 无根贡献者的类型在树上无从筛选，这里按「不筛选」处理，不留一个看着生效其实不起作用的过滤条件
const sharedType = useTypeSelection();
const typeFilter = computed({
    get: () => treeUsableType(sharedType.value),
    // 写回共享源：这里选类型，统一列表那边也跟着变
    set: (value: number) => {
        sharedType.value = value;
    },
});

// 谓词工厂在 tagResources.createTypeFilter（纯函数 + 可单测）：换类型即换函数引用，容器据此重过滤
const nodeFilter = computed(() => {
    const kind = kindOfType(typeFilter.value);
    return kind ? createTypeFilter(kind, (key) => treeContainerRef.value?.getNode(key)) : undefined;
});

// 查找条展开时入口 chip 让位，生效类型改由查找条上这枚标签呈现（不留看不见的过滤规则）
const typeFilterLabelKey = computed(() => typeLabelKeyOf(buildTypeAxis(getCachedResourceTypes()), typeFilter.value));

// 在命中集内循环跳转（delta：1 下一个 / -1 上一个）：位序算式在 filter/nextMatchIndex（可单测）
const stepMatch = (delta: number) => {
    const keys = matchKeys.value;
    const next = nextMatchIndex(matchCursor.value, keys.length, delta);
    if (next < 0) {
        return;
    }
    matchCursor.value = next;
    // locate 自带展开祖先链 + 居中滚动
    treeContainerRef.value?.locate(keys[next]);
};

/**
 * 文本类控件与自带键位的面板不接管快捷键：
 * 那些控件里的 ⌘F/Esc 属于它自己（Monaco 有自带查找面板、xterm/RDP 把 Esc 发给远端）。
 * - 原生表单控件与 contenteditable 由 HTML 语义判定（contenteditable 只排除显式写了 false 的）；
 * - 自带键盘语义的面板统一声明 `data-shortcut-local` 属性（公共层不认识具体面板/资源类型），
 *   由面板实现方在根元素上标注，新增面板无需改动本文件；
 * - `.monaco-editor` / `.xterm` 是第三方库自渲染的 DOM 类名（无法加业务属性），保留兜底。
 */
const KEY_TAKEOVER_EXCLUDE =
    'input, textarea, select, [contenteditable]:not([contenteditable="false"]), [data-shortcut-local], .monaco-editor, .xterm';

const isTextEntryTarget = (target: EventTarget | null) => !!(target as HTMLElement | null)?.closest?.(KEY_TAKEOVER_EXCLUDE);

/**
 * 页面级键盘接管：⌘/Ctrl+F 唤起查找，Escape 先收查找条再退出全屏。
 *
 * 一次按键只做一个动作：查找条展开时 Escape 就地收查找条（输入框内已 stopPropagation，
 * 焦点在别处时走本函数的 findVisible 优先分支）。
 */
const onKeydown = (e: KeyboardEvent) => {
    // 已被其它处理器消费（Monaco 等）的按键不再插手
    if (e.defaultPrevented) {
        return;
    }
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'f') {
        if (findVisible.value) {
            // 不拦默认行为会唤出浏览器「在页面中查找」浮层盖过面板查找；Shift/Alt 组合（如 Ctrl+Shift+F 全局搜索）已在上边放行
            e.preventDefault();
            if (!isTextEntryTarget(e.target)) {
                findBarRef.value?.focusInput();
            }
            return;
        }
        if (isTextEntryTarget(e.target)) {
            return;
        }
        e.preventDefault();
        openFind();
        return;
    }
    if (e.key !== 'Escape' || isTextEntryTarget(e.target)) {
        return;
    }
    if (findVisible.value) {
        closeFind();
        return;
    }
    if (isFullscreen.value) {
        isFullscreen.value = false;
    }
};

// keep-alive 页面 deactivated 后仍 mounted，监听必须随激活态挂/摘，否则在其它页面抢掉 ⌘F/Esc
onMounted(() => document.addEventListener('keydown', onKeydown));
onActivated(() => document.addEventListener('keydown', onKeydown));
onDeactivated(() => document.removeEventListener('keydown', onKeydown));
onUnmounted(() => document.removeEventListener('keydown', onKeydown));

// 根节点加载：标签骨架（该标签含哪些资源类型记在 params.resourceTypes），资源行由标签展开时按需取数。
// 资源模块入口按需加载：工作区树需要全量类型，先确保全部模块注册再按注册类型取标签树
const loadRoot = async () => {
    await ensureAllResourceModules();
    return loadResourceTags(getResourceTypes());
};

// ---------------------------------- autoOpen 定位 ----------------------------------

// autoOpen 待定位的资源标识（codePath + 可选子层），解析交由注入树容器的 resolveLocateIdentity 完成
let pendingLocate: AutoOpenTarget | null = null;

// 消费待定位 codePath：tree 就绪即发起定位
// 首次挂载由 onMounted 触发、keep-alive 缓存后再次进入由 onActivated 触发（此时不会再次 onMounted）
// 注意：仅在 DOM 已挂载/重新挂载时消费，避免在 deactivated 状态对脱离的 DOM 定位导致滚动失效
const consumePendingLocate = () => {
    if (!pendingLocate) {
        return;
    }
    treeContainerRef.value?.locateIdentity(pendingLocate);
    pendingLocate = null;
};

watch(
    () => autoOpenResource.value,
    (target: AutoOpenTarget) => {
        if (!target.codePath) {
            return;
        }
        pendingLocate = { codePath: target.codePath, path: target.path };
        // 捕获后立即清空 store，避免重复触发或返回页面时再次定位
        autoOpenResourceStore.setTarget({ codePath: '' });
    },
    { immediate: true }
);

onMounted(consumePendingLocate);
onActivated(consumePendingLocate);

// ---------------------------------- 节点点击 → tab 联动 ----------------------------------

/**
 * 当前选中节点只存 key：节点快照不能留，树数据是 shallowRef，刷新后旧对象即游离。
 * 动作本身需要活节点（命令从 params 取库/机器上下文），因此回查、转义、过滤与执行全部交给树侧的
 * 节点动作宿主（见 useNodeActions），本组件不参与「key → 节点」这条链。
 */
const currentNodeKey = ref('');

/** 选中节点的动作视图（作用对象文本 + 可用动作）：节点不在树上即为 null，动作与文案同时失效 */
const actionView = computed(() => treeContainerRef.value?.nodeActions.actionView(currentNodeKey.value) ?? null);

/** 选中节点可用的常驻动作（模块零感知：由各资源模块自行 registerNodeAction） */
const nodeActions = computed(() => actionView.value?.actions ?? []);

const runNodeAction = (commandId: string) => {
    treeContainerRef.value?.nodeActions.run(currentNodeKey.value, commandId);
};

const onTreeNodeClick = (node: TreeNode) => {
    currentNodeKey.value = node.key;
    // 节点点击激活了 tab（新建或切换）时，同步记录 tab -> 树节点映射，用于切回时定位
    const prevActiveKey = activeResourceOpTabKey.value;
    nextTick(() => {
        const nowActiveKey = activeResourceOpTabKey.value;
        if (nowActiveKey && nowActiveKey !== prevActiveKey) {
            rememberNodeKey(nowActiveKey, node.key);
        }
    });
};

// Tab 右键菜单处理
const onTabContextmenu = (event: MouseEvent, tab: ResourceOpTab) => {
    tabDropdown.value = { x: event.clientX, y: event.clientY };
    tabContextmenuRef.value?.openContextmenu({ tabKey: tab.key });
};

let resizeRAF = 0;
const onResizeOpPanel = () => {
    // 用 requestAnimationFrame 节流，Splitter 拖拽时高频触发 resize 事件
    if (resizeRAF) return;
    resizeRAF = requestAnimationFrame(() => {
        resizeRAF = 0;
        const key = activeResourceOpTabKey.value;
        if (key) {
            getComponentInstance(key)?.onResize?.();
        }
    });
};
</script>

<style scoped>
/* 页签尾巴上的微型操作钮（刷新/关闭/全屏/悬浮关闭）：四处同形，收敛成单一类避免逐处改样式 */
.tab-op {
    width: 16px;
    height: 16px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 4px;
    flex-shrink: 0;
    cursor: pointer;
    transition: background-color 200ms var(--ease-out-quart);
}
.tab-op:hover {
    background: var(--el-color-info-light-7);
}

.resource-tab-content {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    padding: 4px;
}

/* 引导空态样式随空态本体一起收在 ResourceOpEmpty.vue（scoped 不跨组件，两处各留一份必漂移） */

/* 悬浮工具行：贴在查找入口左侧（入口占 right:8 的 20px），与它同一套右上角视觉 */
.tree-view-tools {
    position: absolute;
    top: 2px;
    right: 32px;
    z-index: 1;
    display: flex;
    gap: 2px;
}

/* 水平分割面板 flex 最小尺寸修复：
 * 面板内 Monaco 等内容有较大的 intrinsic min-content，
 * flexbox 默认 min-width:auto 会阻止面板缩小到内容尺寸以下，
 * 导致分割线只能向左（面板缩小方向）不能向右（面板需进一步缩小方向）。
 * 设 min-width:0 覆盖自动最小尺寸，允许面板自由收缩。 */
:deep(.el-splitter__horizontal > .el-splitter-panel) {
    min-width: 0;
}
</style>

<style>
.resource-op-fullscreen {
    position: fixed;
    inset: 0;
    z-index: var(--z-fullscreen);
    background: var(--el-bg-color);
}
</style>
