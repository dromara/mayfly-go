<template>
    <el-dropdown trigger="click" size="small" @command="onCommand">
        <!--
            未筛选态只有一个漏斗图标；一旦生效就把「当前类型」写在控件上（图标 + 名称 + ▾）。
            窄侧栏里筛选态必须是自解释的可见值，而不是一个看不出差别的小图标。
        -->
        <button
            v-if="!selected"
            type="button"
            class="tree-type-trigger"
            :aria-label="$t('tag.treeTypeFilterTip')"
            :title="$t('tag.treeTypeFilterTip')"
        >
            <SvgIcon name="Filter" class="text-xs" />
        </button>
        <button v-else type="button" class="tree-type-chip" :title="$t('tag.treeTypeFilterTip')">
            <SvgIcon v-if="selected.icon" :name="selected.icon.name" :color="selected.icon.color" class="text-xs" />
            <span class="ml-0.5">{{ $t(selected.labelKey) }}</span>
            <SvgIcon name="ArrowDown" class="text-2xs ml-0.5 opacity-70" />
        </button>

        <template #dropdown>
            <el-dropdown-menu>
                <el-dropdown-item :command="ALL_TYPES" :class="{ 'is-current': isAllTypes(modelValue) }">
                    <span class="tree-type-item">
                        {{ $t('tag.allResource') }}
                        <SvgIcon v-if="isAllTypes(modelValue)" name="Select" class="tree-type-check ml-auto" />
                    </span>
                </el-dropdown-item>
                <el-dropdown-item
                    v-for="option in options"
                    :key="option.type"
                    :command="option.type"
                    :disabled="!option.count"
                    :class="{ 'is-current': option.type === modelValue }"
                >
                    <span class="tree-type-item">
                        <SvgIcon :name="option.icon.name" :color="option.icon.color" class="shrink-0" />
                        <span class="tree-type-name">{{ $t(option.labelKey) }}</span>
                        <span class="tree-type-count">{{ option.count }}</span>
                        <!-- 勾位恒定占位：未选中行也用隐形占位占宽，保证各类型行的数字右边缘对齐成一列 -->
                        <SvgIcon name="Select" class="tree-type-check" :class="{ invisible: option.type !== modelValue }" />
                    </span>
                </el-dropdown-item>
            </el-dropdown-menu>
        </template>
    </el-dropdown>
</template>

<script lang="ts" setup>
/**
 * 资源树「按类型筛选」控件
 *
 * 类型层级已从树里移除（标签下直接平铺资源），这里补回的是同一维度的**筛选**能力，
 * 对齐同类产品的做法（JumpServer 资产 tab、云资源中心的类型 facet）：类型是视图轴，不是树层级。
 *
 * 选项与值空间来自 `model/typeAxis`（与统一列表的类型切换条同一模块、同一规范值 type）：
 * 新增一类资产只要注册自己的 ResourceConfig 与 Contributor，这里自动多一项，无需改动本组件。
 * 树侧筛选仍按根 kind 比对，那层换算在 typeAxis.kindOfType 里，不在组件内现推。
 */
import { computed, onMounted, watch } from 'vue';

import SvgIcon from '@/components/svg-icon/index.vue';
import { getCachedResourceTypes, loadResourceTypes } from '../model/useResourceTypes';
import { useTypeCounts } from '../model/typeCounts';
import { ALL_TYPES, buildTypeAxis, isAllTypes, shouldResetTypeSelection, visibleTypeItems } from '../model/typeAxis';

const modelValue = defineModel<number>('modelValue', { default: 0 });

// 全局作用域（不限标签）的计数：树面板展示的是整棵树上可达的资源
const { load: loadCounts, countOf, ready: countsReady } = useTypeCounts('');

/**
 * 可筛选的类型 = 可展示、声明了根贡献者、且有资源的那些。
 * 无根贡献者的类型在树里不占一层，选了也筛不出东西；0 计数的类型不占位（计数未取到前不过滤）。
 */
const options = computed(() =>
    visibleTypeItems(
        buildTypeAxis(getCachedResourceTypes())
            .filter((entry) => entry.kind)
            .map((entry) => ({ ...entry, count: countOf(entry.key) })),
        countsReady.value
    )
);

/**
 * 选中类型已不在下拉可见项里（如全局计数归零被隐藏）时回落「所有资源」：
 * 否则树是空的、控件上却看不到生效中的筛选（列表与树共享选中态，两边一起退出）。
 * 可见项直接复用 options，与「哪些项可见」同源；计数未就绪/清单未加载时传 null 不判定。
 */
const selectedGone = computed(() =>
    shouldResetTypeSelection(
        modelValue.value,
        countsReady.value && getCachedResourceTypes().length ? options.value.map((entry) => entry.type) : null
    )
);
watch(
    selectedGone,
    (gone) => {
        if (gone) {
            modelValue.value = ALL_TYPES;
        }
    },
    { immediate: true }
);

// 类型清单由本组件按需加载：冷启动直接进「我的资源」时缓存可能为空，必须由消费方自取。
// loadResourceTypes 命中缓存直接返回，重复挂载不会多发请求。
onMounted(() => {
    void loadResourceTypes().catch(() => undefined);
    void loadCounts().catch(() => undefined);
});

const selected = computed(() => options.value.find((entry) => entry.type === modelValue.value));

const onCommand = (type: number) => {
    modelValue.value = type;
};
</script>

<style scoped>
/* 与查找入口同一套视觉：小尺寸、贴右上角、半透明避免与节点内容争视觉权重 */
.tree-type-trigger {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  color: var(--el-text-color-secondary);
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  opacity: 0.7;
  transition:
    opacity 0.15s var(--ease-out-quart),
    color 0.15s var(--ease-out-quart),
    border-color 0.15s var(--ease-out-quart);
}

.tree-type-trigger:hover {
  color: var(--app-color-primary-readable);
  border-color: var(--el-color-primary-light-5);
  opacity: 1;
}

/* 生效态胶囊：主色描边 + 主色文字，一眼看出「现在只看某一类」 */
.tree-type-chip {
  display: flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  font-size: var(--font-size-xs);
  /* 主色胶囊文字吃可读档（浅蓝底 #409eff 不达 AA） */
  color: var(--app-color-primary-readable);
  background: var(--el-color-primary-light-9);
  border: 1px solid var(--el-color-primary-light-5);
  border-radius: 10px;
}

.tree-type-item {
  display: flex;
  align-items: center;
  gap: 4px;
  /* 撑满菜单项：数字才能用 margin-left:auto 推到最右，而不是紧跟在类型名后面 */
  flex: 1;
  min-width: 0;
}

/* 长类型名截断，不把右侧计数/勾挤出菜单 */
.tree-type-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 计数靠右成一列（tabular-nums 等宽）：扫读时数字位置固定，比跟着长短不一的名称走舒服 */
.tree-type-count {
    margin-left: auto;
    padding-left: 8px;
    flex: none;
    font-size: var(--font-size-2xs, 10px);
    font-weight: 600;
    color: var(--app-text-meta);
    font-variant-numeric: tabular-nums;
}

/* 当前生效项打勾并着主色：重开菜单时必须能一眼看出「现在筛的是哪个」 */
.tree-type-check {
  flex: none;
  color: var(--app-color-primary-readable);
}

:deep(.el-dropdown-menu__item.is-current) {
  color: var(--app-color-primary-readable);
  font-weight: 600;
}
</style>
