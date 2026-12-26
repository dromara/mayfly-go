<template>
    <div class="resource-list-page h-full flex flex-col min-h-0">
        <div v-if="!hasViewableTypes" class="flex-1 flex items-center justify-center text-sm text-(--el-text-color-secondary)">
            {{ $t('resource.noViewableType') }}
        </div>

        <template v-else>
            <!--
                类型切换条放在 DataTable 之外：它是决定「看哪一类」的视图轴，而切换类型会让
                DataTable 因列集变化整体重建（:key）。嵌在其插槽里会跟着被销毁重建，键盘焦点每切
                一次就丢；放在上面，轴的生命周期独立于它控制的视图。
            -->
            <TypeTabs v-model="activeType" :items="typeTabItems" class="mb-1" />

            <!--
                统一资源列表：跨类型混排（资源-资源树内维护），统一使用 DataTable。

                筛选区默认折叠（不传 show-search）：类型轴已由上方切换条常驻承载，关键字检索由工具条的
                简易搜索条（带字段切换）承担，子类型/属性这类多条件筛选收在展开箭头后面。页面也不自造
                「刷新」按钮：DataTable 工具条的搜索图标就是按当前条件重查，两个入口就是功能重复。
            -->
            <data-table
                ref="dataTableRef"
                :key="tableKey"
                :page-api="resourceApi.page"
                :columns="columns"
                :search-items="searchItems"
                :search-col="searchCol"
                v-model:query-form="query"
                v-model:selection-data="selection"
                :show-selection="canDeleteAny"
                :selectable="selectableRow"
                :before-query-fn="beforeQueryFn"
                :data-handler-fn="handleData"
                :lazy="true"
                scrollbar-always-on
            >
                <template #tableHeader>
                    <ResourceListToolbar
                        :can-create="canCreate"
                        :can-delete-any="canDeleteAny"
                        :batch-deleting="batchDeleting"
                        :selection-count="selection.length"
                        :inline-actions="inlineToolbarActions"
                        :groups="toolbarGroups"
                        :action-visible="actionVisible"
                        @create="openCreate"
                        @batch-delete="onBatchDelete"
                        @action="runAction"
                        @group-command="onGroupCommand"
                    />
                </template>

                <!-- 搜索：自定义属性筛选（属性键 + 属性值，仅选中单一类型时可用） -->
                <template #attrFilter>
                    <div class="flex items-center gap-2 w-full min-w-0">
                        <!-- 两个控件平分列宽（flex-1 min-w-0）：固定宽度在窄列下会被 flex 压扁，中文属性名成「归…」 -->
                        <el-select
                            v-model="query.attrKey"
                            clearable
                            class="flex-1 min-w-0 max-w-[190px]"
                            :placeholder="$t('resource.attrFilterKeyPlaceholder')"
                            data-testid="resource-attr-key"
                            @change="onAttrKeyChange"
                        >
                            <el-option v-for="f in searchableFields" :key="f.key" :label="fieldLabel(f)" :value="f.key" />
                        </el-select>
                        <!--
                            枚举属性给下拉、其余给文本输入，但两个控件都用 v-show 常驻而不是 v-if 替换：
                            切换属性字段时 DOM 节点不被销毁重建（实测 v-if 下值控件从 el-input 整体换成
                            el-select，肉眼就是「闪一下」），只切换显示。枚举属性选下拉项即查，文本属性回车即查。
                        -->
                        <el-select
                            v-show="attrFilterOptions.length"
                            v-model="query.attrValue"
                            clearable
                            class="flex-1 min-w-0 max-w-[190px]"
                            :placeholder="$t('resource.attrFilterValue')"
                            data-testid="resource-attr-value"
                            @change="onSearch"
                        >
                            <el-option v-for="o in attrFilterOptions" :key="o.value" :label="o.label" :value="o.value" />
                        </el-select>
                        <el-input
                            v-show="!attrFilterOptions.length"
                            v-model="query.attrValue"
                            clearable
                            class="flex-1 min-w-0 max-w-[190px]"
                            :placeholder="$t('resource.attrFilterValue')"
                            data-testid="resource-attr-value-input"
                            @keyup.enter="onSearch"
                            @clear="onSearch"
                        />
                    </div>
                </template>

                <!-- 名称：两行式合并列——主行「类型图标 + 名称」（图标就是行身份，悬浮出类型名），
                     次行「分组父路径」小字；资源分组末段就是资源本身，独立成列是重复信息 -->
                <template #name="{ data }">
                    <div class="min-w-0">
                        <div class="flex items-center min-w-0">
                            <!--
                                不单开「类型」列：跨类型混排时名称前的类型图标就是行身份（与筛定单一
                                类型时同形同位），再加一列就是把同一个信息写两遍并白占 112px。
                                图标不够认时悬浮出类型名，不靠多一列文字。
                            -->
                            <span :title="typeLabelOf(data.type)">
                                <TagCodePath
                                    :code="data.code"
                                    show-popover
                                    :icon="typeIconOf(data.type).name"
                                    :icon-color="typeIconOf(data.type).color"
                                />
                            </span>
                            <span class="ml-1 truncate" :title="data.name">{{ data.name }}</span>
                        </div>
                        <!-- 分组路径是次要信息：按列宽自动折叠（前置段收进「…」，末段仍放不下时自身出省略号），
                             不让长标签链反过来决定名称列宽，也不硬裁丢内容；悬浮可见完整路径 -->
                        <div v-if="parentPathsOf(data.code).length" class="mt-0.5 min-w-0 overflow-hidden text-(--app-text-meta)">
                            <TagCodePath :path="parentPathsOf(data.code)" size="xs" auto-fold />
                        </div>
                    </div>
                </template>

                <!-- 地址：引擎/协议图标打头（MySQL/PostgreSQL/Oracle/SSH 等吃方言注册表图标，
                     与实例列表同形），无图标库命中时退次要文字，后接纯 host:port -->
                <template #address="{ data }">
                    <!-- 必须是块级 flex 而不是 inline-flex：inline-flex 是原子内联盒，按内容宽撑开溢出 .cell，
                         .cell 的 text-overflow 穿不进去、内部 truncate 也压不到（靠 DataTable 的 max-width 兜底才收缩）；
                         块级 flex 直接占满单元格宽度，不依赖兜底也能把 truncate 压窄并显示省略号 -->
                    <span class="flex items-center gap-1.5 min-w-0">
                        <SvgIcon v-if="variantIcon(data)" :name="variantIcon(data)!" :size="15" class="shrink-0" />
                        <span v-else-if="data.variant" class="shrink-0 text-xs text-(--app-text-meta)">{{ data.variant }}</span>
                        <!-- 定宽后长路径会截断，title 保证 hover 仍能看到完整地址 -->
                        <span class="min-w-0 truncate" :title="addrText(data)">{{ addrText(data) }}</span>
                    </span>
                </template>

                <!-- 状态是 t_resource 公共列：全类型一致，无 save 权限时退只读 tag -->
                <template #status="{ data }">
                    <el-switch
                        v-if="canSaveType(data.type)"
                        :model-value="data.status === 1 ? 1 : -1"
                        :active-value="1"
                        :inactive-value="-1"
                        inline-prompt
                        :active-text="$t('common.enable')"
                        :inactive-text="$t('common.disable')"
                        class="app-status-switch"
                        @change="(val: string | number | boolean) => onStatusChange(data, val === 1 ? 1 : -1)"
                    />
                    <el-tag v-else size="small" :type="data.status === 1 ? 'success' : 'info'">
                        {{ data.status === 1 ? $t('common.enable') : $t('common.disable') }}
                    </el-tag>
                </template>

                <!-- schema 自定义列（仅选中单一类型时展示） -->
                <template v-for="f in listFields" :key="f.prop" #[`schema_${f.prop}`]="{ data }">
                    {{ formatSchemaCell(data, f) }}
                </template>

                <!-- 声明式运行态列（仅选中单一类型时展示） -->
                <template v-for="col in liveColumns" :key="col.key" #[`live_${col.key}`]="{ data }">
                    <template v-if="col.component">
                        <component
                            :is="col.component"
                            :row="data"
                            :value="liveValue(col.key, data.code)"
                            :loading="liveLoading"
                            :failed="!!liveData.failed[col.key]"
                        />
                    </template>
                    <el-tooltip v-else-if="liveData.failed[col.key]" :content="$t('resource.liveLoadFailed')" placement="top">
                        <span class="text-(--el-text-color-secondary)">-</span>
                    </el-tooltip>
                    <!-- 刷新中保留上一次读数并轻度淡化：运行态要连服务端取数（1~2s），若跟着列表刷新一起抹成 '-' 就是「闪一下」 -->
                    <span v-else :class="{ 'opacity-60': liveLoading }">{{ formatLiveValue(liveValue(col.key, data.code)) }}</span>
                </template>

                <!-- 资源分组列已并入名称列次行，不再单列 -->
            </data-table>
        </template>

        <!-- 只读详情抽屉（view-first：看走详情，改走编辑） -->
        <ResourceDetailDrawer v-model:visible="detailVisible" :code="detailCode" @edit="onDetailEdit" />

        <!-- 统一编辑抽屉（所有类型共用，schema 驱动；新增时在表单内选择资源类型） -->
        <ResourceEditDrawer
            v-model:visible="editVisible"
            :type="editType"
            :code="editCode"
            :tag-path="editTagPath"
            @submitted="onSubmitted"
        />

        <!-- 批量删除失败明细 -->
        <el-dialog v-model="batchFailVisible" :title="$t('resource.batchDeleteFailed')" width="640px" append-to-body>
            <div class="h-[280px]">
                <data-table
                    :data="batchFailures"
                    :columns="batchFailColumns"
                    :pageable="false"
                    :card="false"
                    :tool-button="false"
                    :search-items="[]"
                />
            </div>
            <template #footer>
                <el-button type="primary" @click="batchFailVisible = false">{{ $t('common.close') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { computed, nextTick, onActivated, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { hasPerm } from '@/components/auth/auth';
import DataTable from '@/components/data-table/DataTable.vue';
import { fromTableRows } from '@/components/data-table';
import { TagCodePath } from '@/views/ops/component/ui';
import SvgIcon from '@/components/svg-icon/index.vue';
import TypeTabs from './TypeTabs.vue';
import ResourceListToolbar from './ResourceListToolbar.vue';
import { ALL_TYPES, buildTypeAxis, shouldResetTypeSelection, typeLabelKeyOf, visibleTypeItems } from '../model/typeAxis';
import { useTypeCounts } from '../model/typeCounts';
import { useTypeSelection } from '../model/typeSelection';
import { layoutToolbarActions } from './toolbarGroups';
import { resourceApi } from '../api';
import ResourceDetailDrawer from './ResourceDetailDrawer.vue';
import ResourceEditDrawer from '../edit/ResourceEditDrawer.vue';
import {
    compileResourceSchema,
    addrTextOf,
    fieldLabelOf,
    fieldFilterOptions,
    formatFieldValue,
    resolveListValue,
    type CompiledField,
} from '../model/schema';
import { getResourceTypeDesc, resourceTypeIcon, useResourceTypes } from '../model/useResourceTypes';
import { variantIconOf } from '../model/variantIcon';
import { mergeLiveColumns, mergeRowActions, mergeToolbarActions } from './rowScope';
import type { ResourceVO } from '../types';
import { useResourceListActions } from './useResourceListActions';
import { useResourceListColumns } from './useResourceListColumns';
import { useResourceListCrud } from './useResourceListCrud';
import { useResourceListLive } from './useResourceListLive';

/**
 * 统一资源列表（资源-资源树内维护）
 *
 * 单一列表跨类型混排，不再按类型拆页签：类型在筛选条中选择（默认全部类型），
 * 新增资源时在表单内选择资源类型。公共列：名称（含资源类型图标 + 分组父路径次行）/ 地址 /
 * 状态 / （可选备注）/ 更新时间 / 操作；选中单一类型时追加该类型 schema 列、
 * 声明式运行态列（liveColumns）与扩展工具按钮（toolbarActions）。
 * 列表统一使用 DataTable 组件，类型差异只通过 ResourceConfig.list 声明式扩展，本组件内禁止出现具体类型分支。
 *
 * 编排逻辑已按职责拆到同目录 composable：
 * - useResourceListColumns：列/搜索项声明；
 * - useResourceListLive：运行态列取数与父路径缓存；
 * - useResourceListActions：行内/工具条动作装配与工作区跳转；
 * - useResourceListCrud：编辑/详情/启停/删除/批量删除。
 * 本文件只负责组合状态、查询参数与模板渲染。
 */
const emit = defineEmits<{
    /** 新增/删除等导致资源数量变化后通知宿主 */
    changed: [];
}>();

/**
 * 搜索区列数与控件宽度（仅在用户点开筛选表单时生效，表单本身默认折叠）：
 * 栅格轨道随视口等分，只调列数会两头都错 —— 列少了宽屏把输入框拉到 700px，列多了窄屏连
 * 「搜索/重置」那一格都放不下（按钮组实测需 ~180px）。所以定 5 列（关键字 1 + 子类型 1 +
 * 属性筛选 2 + 搜索按钮 1，恰好不被 SearchForm 的内层「展开」折掉），再用三层上限钉住实际观感：
 * 表单整行 ≤1680、单个控件 ≤260、属性成对控件各 ≤190；下限按「中文属性名与占位文案完整显示」实测取值。
 */
const searchCol = { xs: 1, sm: 3, md: 3, lg: 5, xl: 5 };

const { t } = useI18n();

/** 类型显示名：文案键取自类型轴（与切换条同源），轴上没有该类型时退回类型码而不是空白 */
const typeLabelOf = (type: number): string => {
    const key = typeLabelKeyOf(typeAxis.value, type);
    return key ? t(key) : String(type);
};
const { viewableTypes, load } = useResourceTypes();

const hasViewableTypes = computed(() => viewableTypes.value.length > 0);

const currentTagPath = ref('');

/**
 * 当前视图类型（0 = 全部类型），本页独立持有，与「我的资源」树面板互不影响。
 *
 * 刻意不放进搜索表单：类型决定「这张表有哪些列」（属性列、运行态列只在筛定单一类型后存在），
 * 属于视图选择而非筛选条件，点「重置」应该清掉关键字/属性条件，不该把人弹出当前类型视图。
 */
const activeType = useTypeSelection();

// 本标签下的类型计数（与资源树 chip 同源，取数与缓存见 model/typeCounts）
const { load: loadTypeCounts, countOf, ready: countsReady } = useTypeCounts(currentTagPath);

/** 当前选中的单类型（0 = 全部类型） */
const selectedType = computed(() => activeType.value);
const desc = computed(() => (selectedType.value ? getResourceTypeDesc(selectedType.value) : undefined));

/** 行首类型图标：类型不再成列，图标就是行身份（名称列单点取用，避免模板里重复两遍取源） */
const typeIconOf = (type: number): { name: string; color: string } => resourceTypeIcon(getResourceTypeDesc(type));

const compiled = computed(() => compileResourceSchema(desc.value));
const listFields = computed(() => compiled.value.listFields.filter((f) => f.source !== 'common'));
const searchableFields = computed(() => compiled.value.searchableFields.filter((f) => f.source !== 'common'));

const viewableTypeKeys = computed(() => viewableTypes.value.map((d) => d.type));

/** 类型轴（列表/树/属性页共用同一份推导），切换条与类型列都从它取 */
const typeAxis = computed(() => buildTypeAxis(viewableTypes.value));

/** 切换条项：计数按类型码取；没有资源的类型不显示（计数未取到时不过滤，避免首帧塌成只剩「全部」） */
const typeTabItems = computed(() =>
    visibleTypeItems(
        typeAxis.value.map((entry) => ({
            value: entry.type,
            label: t(entry.labelKey),
            icon: entry.icon,
            count: countOf(entry.key),
        })),
        countsReady.value
    )
);

/**
 * 选中类型已不在切换条可见项里（如计数归零被隐藏）时回落「全部类型」：
 * 否则页面是一张空列表、切换条上却看不到任何生效中的筛选。
 * 可见项直接复用 typeTabItems，与「哪些项可见」同源；计数未就绪/清单未加载时传 null 不判定。
 */
const activeTypeGone = computed(() =>
    shouldResetTypeSelection(activeType.value, countsReady.value && typeAxis.value.length ? typeTabItems.value.map((item) => item.value) : null)
);
watch(
    activeTypeGone,
    (gone) => {
        if (gone) {
            activeType.value = ALL_TYPES;
        }
    },
    { immediate: true }
);

/**
 * 类型差异的三层归属（见 manage/rowScope.ts）：
 *
 * - 行内运行期入口（SSH / 文件 / 库管理 / 数据操作）：跨类型也按「每行自己的类型」给，
 *   折进「更多」，保证每个资源行的常用入口始终可达。
 * - 运行态列与批量工具栏：属于「单一类型视图」的能力，跨类型混排页一律不渲染。
 *   公共清单是台账（22 行里可能只有 3 行是机器），把机器专属列铺上去会让其余行整列 '-'，
 *   把机器专属批量按钮挂上去等于在公共资源页出现一排异类动作。要看运行态就筛定该类型。
 */
const rowActions = computed(() => mergeRowActions(selectedType.value ? [selectedType.value] : viewableTypeKeys.value));
const liveColumns = computed(() => (selectedType.value ? mergeLiveColumns([selectedType.value]) : []));
const toolbarActions = computed(() => (selectedType.value ? mergeToolbarActions([selectedType.value]) : []));

// 分组算法在 manage/toolbarGroups（纯函数 + 可单测）：公共层零具体类型名，
// 动作自带 group 声明即成组，没带的留在工具条上
const toolbarLayout = computed(() => layoutToolbarActions(toolbarActions.value, actionVisible));
const inlineToolbarActions = computed(() => toolbarLayout.value.inline);
const toolbarGroups = computed(() => toolbarLayout.value.groups);

const canSaveType = (type: number): boolean => {
    const p = getResourceTypeDesc(type)?.perm?.save;
    return p ? hasPerm(p) : true;
};
const canDeleteType = (type: number): boolean => {
    const p = getResourceTypeDesc(type)?.perm?.delete;
    return p ? hasPerm(p) : true;
};
const canCreate = computed(() => viewableTypes.value.some((d) => canSaveType(d.type)));
const canDeleteAny = computed(() => viewableTypes.value.some((d) => canDeleteType(d.type)));
/** 批量选择只允许勾选当前账号有删除权限的类型行，避免勾完提交时整批被拒 */
const selectableRow = (row: Record<string, unknown>): boolean => canDeleteType(Number(row.type));

/** 变体（引擎/协议）图标：按「行的资源类型 + 子类型值」查解析注册表（与子类型下拉同一取源），未命中由模板退文字 */
const variantIcon = (row: ResourceVO): string | undefined => variantIconOf(row.type, row.variant);
/** DataTable 查询表单（分页参数由表格注入；标签路径单独保存，避免被表格 reset 清掉） */
const query = reactive<Record<string, any>>({
    keyword: '',
    variant: '',
    attrKey: '',
    attrValue: '',
});
const selection = ref<Record<string, unknown>[]>([]);

// DataTable 的行契约是无具体形状的索引对象，业务侧一律读 ResourceVO：行身份同一个引用，
// 桥接只在本页发生一次（不在每个消费点各写一份断言）
const selectedRows = computed(() => fromTableRows<ResourceVO>(selection.value));

const dataTableRef = ref<InstanceType<typeof DataTable>>();

/** 刷新当前列表（保留当前页与筛选条件）；类型计数由 resource:changed 事件驱动自动失效，无需在此强制重取 */
const reload = async () => {
    await dataTableRef.value?.search();
};

/** 搜索（回到第一页） */
const onSearch = async () => {
    query.pageNum = 1;
    await dataTableRef.value?.search();
};

const {
    editVisible,
    editType,
    editCode,
    editTagPath,
    detailVisible,
    detailCode,
    batchDeleting,
    batchFailVisible,
    batchFailures,
    batchFailColumns,
    openCreate,
    openEdit,
    openDetail,
    onDetailEdit,
    onSubmitted,
    onStatusChange,
    onDelete,
    onBatchDelete,
} = useResourceListCrud({
    selectedType,
    viewableTypes,
    currentTagPath,
    selectedRows,
    reload,
    emitChanged: () => emit('changed'),
});

const { actionVisible, runAction, actionItems } = useResourceListActions({
    selectedType,
    selectedRows,
    rowActions,
    canSaveType,
    canDeleteType,
    reload,
    openDetail,
    openEdit,
    onDelete,
});

const onGroupCommand = (key: string) => {
    const action = toolbarActions.value.find((a) => a.key === key);
    if (action) {
        void runAction(action);
    }
};

const { liveData, liveLoading, handleData, parentPathsOf } = useResourceListLive({
    liveColumns,
    clearSelection: () => {
        selection.value = [];
    },
});

const fieldLabel = (f: CompiledField): string => fieldLabelOf(f.field, f.key, t);

const formatSchemaCell = (row: ResourceVO, f: CompiledField): string => formatFieldValue(resolveListValue(row, f), f.field, t);

const formatLiveValue = (v: unknown): string => {
    if (v === undefined || v === null || v === '') {
        return '-';
    }
    if (typeof v === 'object') {
        try {
            return JSON.stringify(v);
        } catch {
            return String(v);
        }
    }
    return String(v);
};

const liveValue = (key: string, code: string): unknown => liveData.value.values[key]?.[code];

const addrText = (row: ResourceVO): string => addrTextOf(row);

const { columns, searchItems } = useResourceListColumns({
    t,
    desc,
    listFields,
    searchableFields,
    liveColumns,
    actionItems,
    variantIcon,
    addrText,
    formatSchemaCell,
    formatLiveValue,
    liveValue,
});

/** 类型筛选/元数据/schemaVersion 变化时重建 DataTable（列与搜索项在表格初始化时一次性拷贝） */
const tableKey = computed(() => `${selectedType.value}-${viewableTypes.value.length}-${String(desc.value?.schemaVersion ?? 'all')}`);

/** 查询参数收敛：过滤空值，固定标签路径与选中的单一类型 */
const beforeQueryFn = (params: Record<string, unknown>): Record<string, unknown> => {
    const out: Record<string, unknown> = {
        pageNum: params.pageNum,
        pageSize: params.pageSize,
    };
    if (selectedType.value) {
        out.type = selectedType.value;
    }
    if (currentTagPath.value) {
        out.tagPath = currentTagPath.value;
    }
    const keyword = String(params.keyword ?? '').trim();
    if (keyword) {
        out.keyword = keyword;
    }
    const variant = String(params.variant ?? '').trim();
    if (variant && selectedType.value) {
        out.variant = variant;
    }
    const attrKey = String(params.attrKey ?? '').trim();
    const attrValue = String(params.attrValue ?? '').trim();
    if (attrKey && attrValue && selectedType.value) {
        out.attrKey = attrKey;
        out.attrValue = attrValue;
    }
    return out;
};

/**
 * 当前筛选属性的候选：与编辑表单、列表单元格同源（schema 的 fieldFilterOptions），
 * 保证枚举属性在筛选条里选的是「运维」而提交的是内部值 `ops`。
 */
const attrFilterOptions = computed(() => {
    const field = searchableFields.value.find((f) => f.key === query.attrKey);
    return fieldFilterOptions(field?.field, t);
});

const onAttrKeyChange = () => {
    // 换字段先清旧值，避免把上一属性字段的值带到新字段
    const hadValue = !!query.attrValue;
    query.attrValue = '';
    if (query.attrKey) {
        // 选中字段时不查；旧筛选生效过则立即撤销
        if (hadValue) onSearch();
        return;
    }
    // 清空字段即撤销筛选：值一并清掉并立即重查
    onSearch();
};

/** 标签树页签检索入口：切换标签路径并回到第一页 */
const search = async (nextTagPath?: string) => {
    if (nextTagPath !== undefined) {
        currentTagPath.value = nextTagPath;
    }
    query.pageNum = 1;
    await nextTick();
    await dataTableRef.value?.search();
    await loadTypeCounts();
};

// 切换资源类型筛选时清空仅对该类型有意义的条件（列/搜索项随 tableKey 重建）
watch(
    activeType,
    () => {
        query.variant = '';
        query.attrKey = '';
        query.attrValue = '';
    }
);

onMounted(async () => {
    if (!hasViewableTypes.value) {
        await load(true).catch(() => undefined);
    }
});

// 页签缓存场景：在属性定义页改完 schema 再切回列表页不会重跑 onMounted。
// load() 命中有效缓存时直接返回，缓存已失效（属性增删改）才真正重拉，列与属性筛选项随之更新。
onActivated(async () => {
    await load().catch(() => undefined);
});

// DataTable 挂载/重建后由本页主动取数（lazy 模式不自动请求），保证宿主未调用 search 时也能展示
watch(
    [hasViewableTypes, tableKey],
    async () => {
        await nextTick();
        if (dataTableRef.value) {
            await search();
        }
    },
    { immediate: true, flush: 'post' }
);

defineExpose({ search, reload });
</script>

<style scoped>
.resource-list-page {
  padding: 4px;
}
</style>

<style>
/* 折叠态的简易搜索条：DataTable 写死当前字段宽 200px，而属性筛选是「字段 + 值」两个控件，
   200px 里两个下拉各剩 ~90px（中文属性名又变回「归…」）。这里不分字段统一给 260px：
   宽度恒定，切字段时控件不会左右跳位（跳位 + 节点重建就是「搜索项闪一下」），
   同时属性成对控件各得 ~126px，足以显示四字属性名。 */
.resource-list-page .simple-search-bar .el-form-item {
  width: 260px;
}

/* 展开后的筛选区宽度上限：表单整行 ≤1680（再宽只是右侧留白，控件不跟着变宽），单个控件 ≤260，
   属性成对控件各 ≤190（slot 内用 max-w-[190px]）；下限按实测能完整显示中文属性名与占位文案为准。 */
.resource-list-page .search-form .el-form {
  max-width: 1680px;
}
.resource-list-page .search-form .el-form-item__content > .el-input,
.resource-list-page .search-form .el-form-item__content > .el-select {
  max-width: 260px;
}
</style>
