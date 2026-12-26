<template>
    <div class="h-full">
        <!-- 列表统一走全局 data-table：搜索表单、列宽自适应、行内操作列、空态与分页都与其它列表页同源。
             不传 size/border：顶层列表页一律用全局默认尺寸与无边框行分隔（表头底边 + 行分隔线），
             size="small" 会把字号降到 12px、border 会加一层纵向分隔线，两者都是本页独有的形态 -->
        <data-table
            ref="dataTableRef"
            :page-api="accessPolicyApi.list"
            :search-items="searchItems"
            v-model:query-form="query"
            :columns="columns"
            :data-handler-fn="decoratePage"
        >
            <template #tableHeader>
                <el-button v-auth="'access:policy:save'" type="primary" icon="plus" @click="openCreate">{{ $t('tag.accessPolicy.add') }}</el-button>
                <el-button icon="compass" plain @click="explainVisible = true">{{ $t('tag.accessPolicy.explainEntry') }}</el-button>
                <el-button icon="refresh" plain @click="search">{{ $t('common.refresh') }}</el-button>
                <!-- 填表口径收成悬浮提示：工具条与搜索区同高，整句留在行内会被列宽截断（看着像控件坏了） -->
                <el-tooltip :content="$t('tag.accessPolicy.tip')" placement="top" :show-after="150">
                    <el-button icon="question-filled" circle :aria-label="$t('tag.accessPolicy.tip')" />
                </el-tooltip>
            </template>

            <!-- 作用域：与资源列表同一个展示组件（TagCodePath）——标签/资源图标 + 面包屑，
                 一条规则挂多个节点时首个内联展示、其余折叠进悬浮 popover（与数据同步的资源路径同形态）；
                 折叠图标在只勾了一个目录节点时看起来像名称被截断，额外用文本说清挂了几个节点 -->
            <template #scopeRefs="{ data }">
                <div class="scope-cell">
                    <tag-code-path :path="scopePathRefs(data)" :code="scopeCodeRefs(data)" auto-fold @loaded="onScopePathLoaded" />
                    <span v-if="(data.scopeRefs || []).length > 1" class="scope-count">
                        {{ $t('tag.accessPolicy.scopeNodeCount', { count: data.scopeRefs.length }) }}
                    </span>
                </div>
            </template>
            <template #subject="{ data }">{{ subjectLabel(data) }}</template>
            <template #effect="{ data }">
                <el-tag :type="data.effect === 'deny' ? 'danger' : 'success'" size="small">{{ effectLabel(data.effect) }}</el-tag>
            </template>
            <template #actions="{ data }">{{ actionsText(data.actions) }}</template>

            <!-- 搜索栏自定义项：作用域需要动态节点 + 回车创建；种类/资源类型需按运行时能力声明级联收窄 -->
            <template #scopeTypeFilter>
                <el-select v-model="query.scopeType" clearable :placeholder="$t('tag.accessPolicy.scopeType')" @change="onQueryScopeTypeChange">
                    <el-option v-for="item in scopeTypeFilterOptions" :key="item.value" :label="$t(item.label)" :value="item.value" />
                </el-select>
            </template>
            <template #scopeRefFilter>
                <!-- 筛选与配置同源：可选任意层级节点，按该节点引用精确筛选（想筛子树用关键字） -->
                <scope-tree-select v-model="scopeFilter" :tag-type="query.scopeType || dbNameResourceType" />
            </template>
            <template #kindFilter>
                <el-select v-model="query.objectKind" clearable :placeholder="$t('tag.accessPolicy.kind')" @change="search">
                    <el-option v-for="kind in queryKinds" :key="kind.key" :label="kindLabel(kind.key)" :value="kind.key" />
                </el-select>
            </template>

            <template #empty>
                <!-- 过滤无结果与真的没有策略是两回事：复用「还没有策略」会被误读成数据丢了 -->
                <el-empty :description="emptyText" :image-size="60" />
            </template>
        </data-table>

        <access-policy-edit v-model:visible="editDialog.visible" :kinds="kinds" :data="editDialog.data" @val-change="search" />
        <policy-explain-dialog v-model:visible="explainVisible" :kinds="kinds" :seed="explainSeed" />
    </div>
</template>

<script lang="ts" setup>
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { accessPolicyApi } from './api';
import { AccessPolicyStatusEnum } from './enums';
import ScopeTreeSelect from './ScopeTreeSelect.vue';
import { TagCodePath } from '@/views/ops/component/ui';
import {
    SUBJECT_TYPE_OPTIONS,
    clearAccessPolicyCaches,
    dbNameResourceType,
    ensureKindsLoaded,
    fetchSubjectOptions,
    kindLabelKey,
    scopeTypeOptionsFromKinds,
    subjectTypeLabelKey,
    actionLabelKey,
} from './shared';
import type { AccessExplainSeed, AccessKind, AccessPolicy } from './types';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import { hasPerm } from '@/components/auth/auth';

const AccessPolicyEdit = defineAsyncComponent(() => import('./AccessPolicyEdit.vue'));
const PolicyExplainDialog = defineAsyncComponent(() => import('./PolicyExplainDialog.vue'));

const { t, te } = useI18n();

// 授权策略走菜单「授权策略」下的专用权限码：access:policy 查看/试算/诊断、
// access:policy:save 保存/启停、access:policy:del 删除
const canSave = computed(() => hasPerm('access:policy:save'));
const canDelete = computed(() => hasPerm('access:policy:del'));

/** 对象种类展示名：未配译文的新种类回退显示原键（与编辑抽屉同一口径） */
function kindLabel(key: string) {
    const i18nKey = kindLabelKey(key);
    return te(i18nKey) ? t(i18nKey) : key;
}

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const kinds = ref<AccessKind[]>([]);
// 查询条件与后端 PolicyQuery 的 form tag 一一对应：不填即不过滤。
// 用普通对象字面量而不是 AccessPolicyQuery 接口：DataTable 的 queryForm 模型是宽松的
// Record 形状，接口类型没有隐式索引签名，直接绑定过不了模板类型检查。
const query = ref({
    pageNum: 1,
    pageSize: 0,
    scopeType: undefined as number | undefined,
    scopeRef: undefined as string | undefined,
    objectKind: undefined as string | undefined,
    effect: undefined as string | undefined,
    subjectType: undefined as string | undefined,
    status: undefined as number | undefined,
    keyword: undefined as string | undefined,
});
const subjectNameMap = ref(new Map<string, Map<number, string>>());

// 筛选栏的作用域仍是单节点（后端 PolicyQuery.scopeRef 按节点精确匹配整条规则），
// 而选择器对外统一是数组：这里桥一下，并保留「选中即重查」的行为。
const scopeFilter = computed({
    get: () => (query.value.scopeRef ? [query.value.scopeRef] : []),
    set: (refs: string[]) => {
        query.value.scopeRef = refs[0];
        search();
    },
});

const editDialog = ref<{ visible: boolean; data: AccessPolicy | null }>({ visible: false, data: null });
const explainVisible = ref(false);
// 判定诊断带上搜索栏已选的条件：排查「这条策略为什么没生效」时不用把作用域再选一遍
const explainSeed = computed<AccessExplainSeed>(() => ({
    scopeType: query.value.scopeType,
    scopeRef: query.value.scopeRef,
    objectKind: query.value.objectKind,
}));

// 搜索栏的对象种类按已选资源类型收窄：新增表单只列可挂载的种类，
// 筛选却列出全量会让用户选出永远不可能存在的组合（如库名作用域下的 mongo.collection）。
const queryKinds = computed(() => (query.value.scopeType ? kinds.value.filter((item) => item.parent.includes(query.value.scopeType!)) : kinds.value));

// 筛选栏的可选资源类型与新增弹窗同源：kinds 的 parent 并集（无对象种类的类型不出现）。
// 走插槽渲染而不是 SearchItem.select 内置控件：DataTable 只在水合时取一次 searchItems，
// 内置控件的静态 options 拿不到 kinds 异步加载后的结果。
const scopeTypeFilterOptions = computed(() => scopeTypeOptionsFromKinds(kinds.value));

// 空态文案区分「还没有策略」与「过滤无结果」：后者复用前者会被误读成数据被删了
const hasActiveQuery = computed(
    () =>
        !!query.value.scopeType ||
        !!query.value.scopeRef ||
        !!query.value.objectKind ||
        !!query.value.effect ||
        !!query.value.subjectType ||
        query.value.status !== undefined ||
        !!query.value.keyword
);
const emptyText = computed(() => (hasActiveQuery.value ? t('tag.accessPolicy.emptyFiltered') : t('tag.accessPolicy.empty')));

// 搜索项与 DataTable 统一声明：输入/下拉类走内置控件，资源类型/作用域/种类需要动态选项走自定义插槽
const searchItems = [
    SearchItem.slot('scopeType', 'tag.accessPolicy.scopeType', 'scopeTypeFilter'),
    SearchItem.slot('scopeRef', 'tag.accessPolicy.scope', 'scopeRefFilter'),
    SearchItem.slot('objectKind', 'tag.accessPolicy.kind', 'kindFilter'),
    SearchItem.select('effect', 'tag.accessPolicy.effect').withOptions([
        { value: 'deny', label: 'tag.accessPolicy.effectDeny' },
        { value: 'allow', label: 'tag.accessPolicy.effectAllow' },
    ]),
    SearchItem.select('subjectType', 'tag.accessPolicy.subjectType').withOptions(SUBJECT_TYPE_OPTIONS),
    // 状态筛选项与列同源于一个枚举：两处各写一份取值就会在后端改枚举时静默错配
    SearchItem.select('status', 'common.status').withEnum(AccessPolicyStatusEnum),
    // 关键词框只写「关键词」不说它匹什么，用户会拿它去搜机器名
    SearchItem.input('keyword', 'tag.accessPolicy.searchKeyword').withPlaceholder('tag.accessPolicy.keywordPlaceholder'),
];

// 列声明同时驱动渲染与自适应列宽。本表不得用 setMinWidth：它会把 autoWidth 关掉（见
// TableColumn.setMinWidth），列从此不按内容计宽，表现为「长文本被截断、短内容列却留大片空白」。
// 插槽列用 setSlotText 提供计宽文本，图标等渲染占位由渲染后 DOM 实测回填。
const scopeColumn = reactive(
    TableColumn.new('scopeRefs', 'tag.accessPolicy.scope')
        .isSlot()
        // 计宽文本与单元格同源：首个路径（内联渲染的就是它）+ 多节点时的计数标记
        .setSlotText((row: AccessPolicy) => scopeHeaderText(row))
        .setAutoWidthLimit(420)
        .setFlexible()
);

function scopeHeaderText(row: AccessPolicy) {
    const refs = row.scopeRefs || [];
    const first = refs[0] ?? '';
    return refs.length > 1 ? `${first} ${t('tag.accessPolicy.scopeNodeCount', { count: refs.length })}` : first;
}

// 标签名异步到货后由组件回量真实内容宽（离线估算量不到段图标与分隔箭头）。
// 合帧写入：每行一个 loaded 事件，直接写列宽会让表格按行数重排；取帧内最大值写一次即可
// （refineMinWidthByDom 本身只向上修，不会因晚到的窄值回退）
let pendingScopeWidth = 0;
let scopeWidthScheduled = false;

let scopeWidthRaf = 0;

function onScopePathLoaded(width: number) {
    if (width <= pendingScopeWidth) {
        return;
    }
    pendingScopeWidth = width;
    if (scopeWidthScheduled) {
        return;
    }
    scopeWidthScheduled = true;
    scopeWidthRaf = requestAnimationFrame(() => {
        scopeWidthScheduled = false;
        scopeWidthRaf = 0;
        scopeColumn.refineMinWidthByDom(pendingScopeWidth);
    });
}

onBeforeUnmount(() => {
    if (scopeWidthRaf) {
        cancelAnimationFrame(scopeWidthRaf);
        scopeWidthRaf = 0;
    }
});

const columns = ref([
    scopeColumn,
    TableColumn.new('objectKind', 'tag.accessPolicy.kind').setFormatFunc((data: AccessPolicy) => kindLabel(data.objectKind)),
    // 作用域与对象名模式是内容驱动的长文本，两列作为弹性列吸收容器富余，其余列贴内容紧凑固化
    TableColumn.new('pattern', 'tag.accessPolicy.pattern').setFlexible(),
    TableColumn.new('filter', 'tag.accessPolicy.filter'),
    TableColumn.new('subject', 'tag.accessPolicy.subject')
        .isSlot()
        .setSlotText((row: AccessPolicy) => subjectLabel(row)),
    // 效果列渲染为 el-tag，边框与内边距不在文本里，按定宽占位预留（同 typeTag 列的 TAG_CHROME_WIDTH 口径）
    TableColumn.new('effect', 'tag.accessPolicy.effect')
        .isSlot()
        .setSlotText((row: AccessPolicy) => effectLabel(row.effect))
        .setAddWidth(22),
    // 状态列用枚举标签（与账号/角色列表同形）：禁用是「不再生效但配置还在」，
    // 得一眼看出它不同于「删掉了」
    TableColumn.new('status', 'common.status').typeTag(AccessPolicyStatusEnum),
    TableColumn.new('actions', 'tag.accessPolicy.actions')
        .isSlot()
        .setSlotText((row: AccessPolicy) => actionsText(row.actions)),
    TableColumn.new('remark', 'tag.accessPolicy.remark'),
    TableColumn.new('action', 'common.operation')
        .setActions<AccessPolicy>([
            { key: 'edit', label: 'common.edit', type: 'primary', perm: 'access:policy:save', onClick: (row) => openEdit(row) },
            // 启用/禁用互斥（同组只占一格宽度）：禁用的规则不参与裁决但配置保留，
            // 比删掉可逆——排查「这条规则是不是误伤了正当访问」时先停而不是先删
            {
                key: 'disable',
                label: 'common.disable',
                type: 'danger',
                group: 'status',
                perm: 'access:policy:save',
                show: (row) => row.status !== AccessPolicyStatusEnum.Disable.value,
                onClick: (row) => changeStatus(row, AccessPolicyStatusEnum.Disable.value),
            },
            {
                key: 'enable',
                label: 'common.enable',
                type: 'success',
                group: 'status',
                perm: 'access:policy:save',
                show: (row) => row.status === AccessPolicyStatusEnum.Disable.value,
                onClick: (row) => changeStatus(row, AccessPolicyStatusEnum.Enable.value),
            },
            // 复制是「同一条规则罩更多资源 / 换个对象写法」最快的路径：不必从资源类型开始重填八个字段
            { key: 'copy', label: 'common.copy', type: 'warning', perm: 'access:policy:save', onClick: (row) => openCopy(row) },
            { key: 'delete', label: 'common.delete', type: 'danger', perm: 'access:policy:del', onClick: (row) => remove(row) },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
]);

// TagCodePath 的 path / code 两条入口互斥：路径型引用（含 "/"）直接按层级渲染，
// 历史编码型交给 code 由组件反查路径。
// 两条形态可能在同一规则里共存（迁移来的编码型规则编辑时新增了路径型节点）：各自分流，
// 不能把路径整串塞进 code（按编码查不到会把节点从列表显示里吞掉）。
// 路径型必须传行对象上的原数组：新建数组会让组件的 path watch 每轮渲染都重拉一次标签信息；
// 混合场景下的路径子集按原数组缓存，保持引用稳定。
const scopePathCache = new WeakMap<string[], string[]>();
function scopePathRefs(row: AccessPolicy): string[] | undefined {
    const refs = row.scopeRefs;
    if (!refs?.length) {
        return undefined;
    }
    if (refs.every(isPathRef)) {
        return refs;
    }
    const paths = refs.filter(isPathRef);
    if (!paths.length) {
        return undefined;
    }
    let cached = scopePathCache.get(refs);
    if (!cached) {
        cached = paths;
        scopePathCache.set(refs, cached);
    }
    return cached;
}

function scopeCodeRefs(row: AccessPolicy): string {
    const refs = row.scopeRefs;
    if (!refs?.length) {
        return '';
    }
    if (refs.every((ref) => !isPathRef(ref))) {
        return refs.join(',');
    }
    return refs.filter((ref) => !isPathRef(ref)).join(',');
}

function isPathRef(ref: string) {
    return ref.includes('/');
}

function effectLabel(effect: string) {
    return effect === 'deny' ? t('tag.accessPolicy.effectDeny') : t('tag.accessPolicy.effectAllow');
}

// 内置动作有译文，模块自声明的动作原样展示（与编辑弹窗同一口径）
function actionText(action: string) {
    const key = actionLabelKey(action);
    return key ? t(key) : action;
}

function actionsText(actions: string[] | undefined) {
    return (actions || []).map(actionText).join(', ');
}

function subjectTypeLabel(type: string) {
    const key = subjectTypeLabelKey(type);
    return key ? t(key) : '';
}

function subjectLabel(row: AccessPolicy) {
    const type = String(row.subjectType || '').trim();
    if (type === 'all') {
        return t('tag.accessPolicy.subjectAll');
    }
    const typeLabel = subjectTypeLabel(type);
    const names = (row.subjectIds || []).map((id) => subjectName(type, id)).join(', ');
    return typeLabel ? `${typeLabel}: ${names}` : names || '-';
}

function subjectName(type: string, id: number) {
    return subjectNameMap.value.get(type)?.get(id) || String(id);
}

// 主体名需要映射（账号/角色/团队清单），作用域名交给 TagCodePath 自己按层级解析
async function loadNames(policyList: AccessPolicy[]) {
    const subjectTypes = [...new Set(policyList.map((item) => item.subjectType).filter((item) => item !== 'all'))];
    await Promise.all(
        subjectTypes.map(async (type) => {
            // 名称映射只是展示增强：它拉失败不能拖挂整张列表（decoratePage 抛错会留在上一页数据上且无任何提示），
            // 退化成显示 id 也比看不到策略好
            const options = await fetchSubjectOptions(type).catch(() => []);
            subjectNameMap.value.set(type, new Map(options.map((item) => [item.id, item.label])));
        })
    );
}

// DataTable 取回分页后的二次加工：先把列表要展示的映射名补全再交给表格渲染
async function decoratePage(page: { list?: AccessPolicy[]; total?: number }) {
    await loadNames(page.list || []);
    return page;
}

function openCreate() {
    if (!canSave.value) return;
    editDialog.value = { visible: true, data: null };
}

// 编辑复用同一个保存接口（后端 Save 按 id upsert）：只删不编会逼用户「删了重建」，
// 而策略 id 是诊断面/审计里追溯一条规则的主键。
function openEdit(row: AccessPolicy) {
    if (!canSave.value) return;
    editDialog.value = { visible: true, data: row };
}

// 复制不带 id：后端按 id 是否为 0 区分新增/更新，这里必须落回新增，否则会把原规则改掉
function openCopy(row: AccessPolicy) {
    if (!canSave.value) return;
    editDialog.value = { visible: true, data: { ...row, id: 0 } };
}

async function remove(row: AccessPolicy) {
    if (!canDelete.value) return;
    // 删的是整条规则（含它挂的全部节点），确认文案必须说清影响面，否则用户以为只去掉一个节点
    const scopes = row.scopeRefs?.length || 1;
    if (
        !(await useI18nConfirm(scopes > 1 ? 'tag.accessPolicy.deleteConfirmMulti' : 'tag.accessPolicy.deleteConfirm', {
            pattern: row.pattern,
            count: scopes,
        }))
    ) {
        return;
    }
    try {
        await accessPolicyApi.remove.request({ id: row.id });
        Msg.deleteSuccess();
        search();
    } catch {
        // 请求层已提示失败，保留当前列表
    }
}

// 启停以整组为单位（后端一条 UPDATE 写完同组所有行）：不弹确认，与账号/角色/脱敏规则的启停同形，
// 且一步就能改回。报错时不重查：接口报错后库里的状态未知（可能已写入也可能没有），
// 保留当前列表比编一个「操作成功」更诚实
async function changeStatus(row: AccessPolicy, status: number) {
    if (!canSave.value) return;
    try {
        await accessPolicyApi.changeStatus.request({ id: row.id, status });
        Msg.operateSuccess();
        search();
    } catch {
        // 请求层已提示失败，不重查（接口报错后库里的状态未知）
    }
}

// 换了资源类型后原来的资源引用必然不成立：清掉并重查
function onQueryScopeTypeChange() {
    query.value.scopeRef = undefined;
    // 种类下拉已按类型收窄，旧种类的选中值同样不再成立
    query.value.objectKind = undefined;
    search();
}

// 搜索/刷新统一入口：重置页码后交给 DataTable 重新取数（它持有 queryForm 与分页状态）
function search() {
    query.value.pageNum = 1;
    void dataTableRef.value?.search();
}

onMounted(async () => {
    // 会话缓存在一次页面访问内复用（抽屉与诊断不重复拉全树），跨访问必须作废：
    // 标签/账号在其它页面新增或改名后，策略页不能永远选不到、也显旧名
    clearAccessPolicyCaches();
    // 种类注册表随进程静态：只在挂载时取一次（列表请求由 DataTable 统一发起）
    try {
        kinds.value = await ensureKindsLoaded();
    } catch {
        // 取不到种类时下拉为空，列表层仍可查看与管理
    }
});
</script>

<style scoped>
/* 统一路径组件 + 节点计数标记：计数不参与路径折叠，不能被挤掉 */
.scope-cell {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
}

.scope-count {
    flex-shrink: 0;
    white-space: nowrap;
    color: var(--el-text-color-secondary);
    font-size: var(--font-size-xs);
}
</style>
