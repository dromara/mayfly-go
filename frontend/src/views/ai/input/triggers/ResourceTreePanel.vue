<template>
    <!-- 开合与动效由父层（TriggerOverlays）的 v-if + Transition 控制，本组件不再自套 -->
    <div ref="panelRef" :id="TRIGGER_LAYER_ID" class="trigger-menu resource-tree-panel" :style="menuStyle" @mousedown.prevent>
        <div :id="`${TRIGGER_LAYER_ID}-title`" class="resource-tree-panel__header">{{ t('ai.chat.resourceTreeTitle') }}</div>
        <TreeContainer
            ref="treeRef"
            class="resource-tree-panel__tree"
            :style="treeViewportStyle"
            :load-root="loadRoot"
            :filter-text="queryText"
            :show-actions="false"
            :interactive="false"
            :transform-node="decorateNode"
            event-scope="ai"
            @node-click="onNodeClick"
        >
            <template #empty>
                <div class="resource-tree-panel__empty">
                    <span>{{ t(noMatch ? 'ai.chat.resourceTreeNoMatch' : 'ai.chat.resourceTreeEmpty') }}</span>
                    <!-- 懒加载树只过滤已水合节点：未命中时必须说清边界并给出动作，
                         否则用户把「这台机器不存在」当成结论（实测搜 aliyun 就落在这一态） -->
                    <span v-if="noMatch" class="resource-tree-panel__empty-hint">{{ t('ai.chat.resourceTreeNoMatchHint') }}</span>
                </div>
            </template>
        </TreeContainer>
        <div class="resource-tree-panel__tip">{{ t('ai.chat.resourceTreeTip') }}</div>
        <!-- 游标落点与「未命中」对读屏必须可达：引擎行没有可用 id（撑不起 aria-activedescendant），
             所以走播报而不是一句空提示 -->
        <span class="sr-only" aria-live="polite">{{ announcement }}</span>
    </div>
</template>

<script lang="ts" setup>
/**
 * ResourceTreePanel - `@` 触发的资源引用树面板
 *
 * 复用 ops 资源树的贡献者数据链路（TreeContainer + Contributor），
 * 与 ops 资源管理树同源，引用层级对齐团队资源分配的授权粒度：
 * - 机器：tag 分组 → 机器节点 → 授权凭证叶子（选到凭证才算完整引用，
 *   使 MachineCommandExec 的 authCertName 参数不再缺失触发中断补全）
 * - 数据库：tag 分组 → 数据库配置节点 → 物理 database 叶子
 *   （选到库使 db 工具的 dbName 参数直接可取；库记录绑定的授权账号
 *   username/authCertName 一并透传进引用元数据）
 */
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { loadResourceTags } from '@/views/ops/resource/resource';
import TreeContainer from '@/views/ops/resource/tree/TreeContainer.vue';
import { isNodeSelectable } from '@/views/ops/resource/tree';
import { TRIGGER_LAYER_ID } from './types';
import type { TreeNode, TreeNodeData } from '@/views/ops/resource/tree/types';
// db 资源树物理库节点 kind：引用面板将库节点叶子化（不展开表/schema）
import { DbKind } from '@/views/ops/db/resource/helpers';
import { MachineAuthCertKind } from '@/views/ops/machine/resource';
import './menuBase.css';
import './glass.css';

/** 树叶子选中后上抛的引用数据（extra 随芯片下发后端） */
export interface ResourceTreeSelectPayload {
    resourceType: 'machine' | 'db';
    label: string;
    description?: string;
    extra: Record<string, string>;
}

const props = defineProps<{
    menuStyle?: Record<string, string>;
    /** 触发词后的查询文本，用于过滤树节点 */
    query?: string;
}>();

const emit = defineEmits<{
    (e: 'select', payload: ResourceTreeSelectPayload): void;
    (e: 'close'): void;
}>();

const { t } = useI18n();
const panelRef = ref<HTMLElement | null>(null);
const treeRef = ref<InstanceType<typeof TreeContainer> | null>(null);

// 查询文本过滤树节点（容器内部防抖；懒加载树只过滤已加载节点）
const queryText = computed(() => props.query || '');

/**
 * 供父组件用 floating-ui 定位（浮层参照元素必须是面板自身 DOM），并接住编辑器转发的方向键：
 * 候选行只有树容器知道（引擎实际渲染哪几行、哪些行可选），所以这里只做转发，不自持索引
 */
defineExpose({
    panelRef,
    moveCurrent: (delta: number) => !!treeRef.value?.moveCurrent(delta),
    confirmCurrent: () => treeRef.value?.confirmCurrent() ?? false,
});

/** 引擎会渲染的行数（未挂载前为 0，由树区 CSS 的 min-height 兜住首帧） */
const rowCount = computed(() => treeRef.value?.visibleRowCount ?? 0);

/**
 * 树视口高 = 行数 × 行高，上下限交给 CSS（min/max-height）夹：
 * 行高从容器读（与引擎 itemSize、滚动偏移同源），不在此处约定裸数字；
 * 上限必须留在 CSS：面板贴边被 size 中间件夹小时，靠 JS 夹会漏掉夹小后的可用高
 */
const treeViewportStyle = computed(() => ({ height: `${rowCount.value * (treeRef.value?.rowHeight ?? 0)}px` }));

/**
 * 「有词但未命中」：只认引擎防抖后真正生效的词（与 ops 资源页计数同一口径）。
 *
 * 防抖窗口内 query 已变、appliedQuery 未跟上的那一拍，行数还是旧值，
 * 此时就切文案会先闪一下「没有匹配」再变回结果列表
 */
const noMatch = computed(() => {
    const query = queryText.value;
    return !!query && (treeRef.value?.appliedQuery ?? '') === query && rowCount.value === 0;
});

/** 播报内容：游标行文本优先（方向键每按一次就是一次状态变化），其次才是未命中 */
const announcement = computed(() => (treeRef.value?.currentLabel as string | undefined) || (noMatch.value ? t('ai.chat.resourceTreeNoMatch') : ''));

/**
 * 引擎的树根由 el-tree-v2 自己渲染（role="tree"），我们从外部只能给它补可名：
 * 面板标题已是可见文本，用 aria-labelledby 指同一节点而不另录一份同义字符串
 */
onMounted(() => {
    panelRef.value?.querySelector('[role="tree"]')?.setAttribute('aria-labelledby', `${TRIGGER_LAYER_ID}-title`);
});

// 机器与数据库两类资源树（叶子分别为授权凭证 / 物理 database）
const loadRoot = () => loadResourceTags([TagResourceTypeEnum.Machine.value, TagResourceTypeEnum.DbInstance.value]);

/** 物理 database 节点叶子化：引用选到库，不展开表/schema */
const decorateNode = (node: TreeNodeData): TreeNodeData => {
    if (node.kind === DbKind) {
        return { ...node, hasChildren: false };
    }
    return node;
};

/**
 * 叶子 kind → 芯片载荷构造器（面板按 kind 查表，不写 if/else 兜底）。
 *
 * 此前实现是「machine 分支 + 其余全按 db 处理」，而注释写着「不再硬编码 kind 清单」——
 * 两者不符，且第三种可选叶子会被静默当成数据库，插进去的芯片定位信息全错。
 * 新增一类资源必须在此登记一行：面板确实需要知道如何把树节点 params 摊平成芯片定位信息，
 * 这是它的职责边界；但登记不全时必须失败可见，不能兜底成某一种。
 */
type LeafBuilder = (m: Record<string, any>) => ResourceTreeSelectPayload;

const LEAF_BUILDERS: Readonly<Record<string, LeafBuilder>> = {
    [MachineAuthCertKind]: (m) => {
        // 机器凭证叶子：params = {...machineVO, selectAuthCert}
        const cert = m.selectAuthCert || {};
        const username = String(cert.username || cert.name || '');
        return {
            resourceType: 'machine',
            label: `${m.name}(${username})`,
            description: `${username}@${m.ip}:${m.port}`,
            extra: {
                id: String(m.id ?? ''),
                code: String(m.code ?? ''),
                ip: String(m.ip ?? ''),
                port: String(m.port ?? ''),
                authCertName: String(cert.name ?? ''),
                username,
            },
        };
    },
    [DbKind]: (m) => {
        // 物理 database 叶子：label 对齐 ops 打开 tab 的 `配置名/库名` 形式；
        // extra 携带 dbId/dbName/账号 完整定位标识，db 工具参数直接可取不中断
        const dbName = String(m.db ?? '');
        return {
            resourceType: 'db',
            label: dbName ? `${m.name}/${dbName}` : String(m.name ?? ''),
            description: String(m.code ?? ''),
            extra: {
                id: String(m.id ?? ''),
                code: String(m.code ?? ''),
                db: dbName,
                authCertName: String(m.authCertName ?? ''),
                username: String(m.username ?? ''),
            },
        };
    },
};

/**
 * 可选叶子：由贡献者 selectable 声明单源判定（机器凭证/物理 database 均声明为选择目标），
 * 面板按 kind 查 LEAF_BUILDERS 拼载荷，不再写类型分支
 */
const onNodeClick = (node: TreeNode) => {
    if (!isNodeSelectable(node)) {
        return;
    }
    const build = LEAF_BUILDERS[node.kind ?? ''];
    if (!build) {
        // 未登记的 kind 明确拒绝：兜底成某一种资源会插入定位错误的芯片，比不插入更糟
        console.warn(`[ai] resource leaf kind not registered in ResourceTreePanel: ${node.kind}`);
        return;
    }
    const payload = build(node.params as Record<string, any>);
    // resourceType 只在 builder 里写一次，extra 里那份由本处统一注入（此前两处各写一遍）
    emit('select', { ...payload, extra: { ...payload.extra, resourceType: payload.resourceType } });
    emit('close');
};
</script>

<style scoped>
/* 浮层基线（position/z-index/底色/描边/圆角/阴影/高度上限口径）在 menuBase.css，
   与列表菜单共用一份定义，不再两处各写一遍（之前正是各写导致面板开合无动画） */
.resource-tree-panel {
  width: 300px;
  /* 比列表菜单的 280px 高一档，差异来源明确：本面板多标题行与底部提示行两段 chrome，
     且候选是三层结构（分组 → 资源 → 可引用叶子），280px 下展开一层就只剩 3 行可视 */
  --trigger-layer-max: 320px;
  /* 面板高由内容决定（不写定高）：树视口高 = 行数 × 行高（见 treeViewportStyle），
     这是虚拟滚动自测闭环的外部锚点——不能只靠 max-height（实测会停在首帧小值、只露两行），
     也不能把面板写死 320（树只有一两个分组时下方留 227px 空白，看着像没加载出来）。
     行数是数据派生量（容器自算的引擎渲染行序），不依赖实测 DOM 高，所以不会构成回环 */
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 6px 0 4px;
}
.resource-tree-panel__header {
  /* 行高/行数为变量时头尾两段不能被 flex 压扁，收缩全给树区 */
  flex-shrink: 0;
  padding: 2px 12px 6px;
  font-size: var(--font-size-xs);
  font-weight: 500;
  /* secondary 在浅底只有 3.08:1；标题靠字重与位置拉开层级，不靠压浅 */
  color: var(--app-text-meta);
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.resource-tree-panel__tree {
  /* 行高由容器 expose（与引擎 itemSize 同源），这里只定政策边界：
     下限 3 行（首帧未挂载与空态要有落脚处），上限 = 浮层上限减去头/尾/内边距（实测 66px） */
  flex: 1 1 auto;
  min-height: 78px;
  max-height: calc(var(--trigger-layer-max) - 66px);
  overflow: hidden;
  padding: 4px 6px;
}
.resource-tree-panel__tip {
  flex-shrink: 0;
  padding: 4px 12px 2px;
  font-size: var(--font-size-xs);
  /* placeholder 在浅底只有 2.30:1，而且 10px 已低到可读下限以下 */
  color: var(--app-text-meta);
  border-top: 1px solid var(--el-border-color-lighter);
}
.resource-tree-panel__empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}
.resource-tree-panel__empty-hint {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}
/* 选择场景的可点性必须可见：分组/资源行只负责展开收起（确实会响应点击，所以不是禁用态），
   但只有可引用的叶子才该给 pointer + hover 底色，否则整排都「看着能选」
   （可选判定与鼠标选中同源：TreeContainer 按 registry.isNodeSelectable 下发 tree-row--pickable） */
.resource-tree-panel__tree :deep(.tree-row) {
  cursor: default;
}
.resource-tree-panel__tree :deep(.tree-row--pickable) {
  cursor: pointer;
  border-radius: 4px;
}
.resource-tree-panel__tree :deep(.tree-row--pickable:hover) {
  background: var(--el-fill-color-light);
}
/* 空态不能只贴在树区顶部一小条（下方大片空白看着像渲染坏了）：
   树根节点是 inline-block（为了让长标签横向滚动时按内容撑宽），高度随内容收缩，
   官方 .el-tree__empty-block 的 height:100% 在 auto 高的父级上算不出确定值（百分比对 auto 取 auto）。
   这里先给树根补上确定高（父级 .virtual-tree 已是定高，不会形成高度回环），再让空态铺满居中；
   树有行时不走这条规则，虚拟列表仍按实测像素高渲染 */
.resource-tree-panel__tree :deep(.virtual-tree__inner) {
  height: 100%;
}
.resource-tree-panel__tree :deep(.el-tree__empty-block) {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 0;
}
</style>
