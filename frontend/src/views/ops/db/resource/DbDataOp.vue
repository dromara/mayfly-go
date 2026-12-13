<template>
    <div class="db-sql-exec h-full flex flex-col">
        <div id="data-exec" ref="dataExecRef" class="flex-1 min-h-0 overflow-visible flex flex-col">
            <Tabs v-model="activeTabKey" :tabs="tabList" class="flex-1 min-h-0" content-class="overflow-hidden" @close="onRemoveTab" @change="onTabChange">
                <!--
                    库工作区级动作 + 实例读数，挂在页签条右侧空带（Tabs 的 #extra）。
                    此处原先是一条独立的 el-descriptions 信息行（约 44px）：其中「标签」在左侧树的分组路径可见、
                    「库名/实例名」与上层资源页签标题（实例名/库名）逐字重复、「实例 id」不驱动任何判断，
                    故一并删除；只留 host —— 同名实例与「连的是哪个环境」只能靠它现场区分（树悬浮卡需先悬停）。
                -->
                <template #extra>
                    <div class="flex items-center gap-1">
                        <span v-if="nowDbInst.host" class="text-2xs text-(--app-text-meta) whitespace-nowrap" :title="$t('db.host')">
                            {{ nowDbInst.host }}
                        </span>
                        <el-divider v-if="nowDbInst.host" direction="vertical" />
                        <!-- 与树侧「右键库 → 新建查询」同为入口；带文字而非纯图标，不让主入口靠猜 -->
                        <el-button
                            :disabled="!canNewQuery"
                            type="primary"
                            link
                            icon="Plus"
                            :title="$t('db.newQuery')"
                            @click="onNewQuery"
                        >
                            {{ $t('db.newQuery') }}
                        </el-button>
                        <el-button v-if="!dbConfig.locationTreeNode" @click="locationNowTreeNode(null)" :title="$t('db.locationTagTree')" icon="Location" link />
                        <!--
                            数据库展示配置：两项开关一律用布尔（DbThemeConfig 默认值即布尔，消费侧也全是真值判断），
                            不写 true-value=1 / false-value=0 —— 那样首次打开时 modelValue 是 true 而勾选框比对的是 1，
                            两项都显示未勾选却实际生效，且 1 传给声明为 boolean 的 prop 会触发 Vue 类型告警。
                        -->
                        <el-popover
                            popper-style="max-height: 550px; overflow: auto; max-width: 450px"
                            placement="bottom"
                            width="auto"
                            :title="$t('db.dbShowSetting')"
                            trigger="click"
                        >
                            <el-row>
                                <el-checkbox v-model="dbConfig.showColumnComment" :label="$t('db.showFieldComments')" size="small" />
                            </el-row>

                            <el-row>
                                <el-checkbox v-model="dbConfig.locationTreeNode" :label="$t('db.autoLocationTagTree')" size="small" />
                            </el-row>

                            <template #reference>
                                <el-link type="primary" icon="setting" underline="never"></el-link>
                            </template>
                        </el-popover>
                    </div>
                </template>

                <!--
                    空态自带「新建查询」：页签全关时页签条连同 #extra 一起不渲染，
                    不能让工作区入口跟着消失（否则用户必须先随便点一张表才能开 SQL 控制台）。
                    树侧的「右键库 → 新建查询」是同一能力的第二个入口（见 commands.ts 的 db.query.new）。
                -->
                <template #empty>
                    <div class="flex flex-col items-center gap-2">
                        <SvgIcon name="Box" :size="32" class="text-(--app-text-meta)" />
                        <span class="text-sm text-(--el-text-color-regular)">{{ $t('components.tabsEmpty.title') }}</span>
                        <span class="text-xs text-(--app-text-meta)">{{ $t('components.tabsEmpty.desc') }}</span>
                        <el-button type="primary" plain icon="Plus" class="mt-1" @click="onNewQuery">{{ $t('db.newQuery') }}</el-button>
                    </div>
                </template>

                <!--
                    未保存的查询页签打点：关闭有确认，但先得让人看见哪个页签里有货。
                    覆盖 #label 后需自带省略号行为（组件默认标签的那份不会跟着过来）。
                -->
                <template #label="{ tab }">
                    <span class="tab-label-text" :title="tab.title || tab.label">{{ tab.label }}</span>
                    <span v-if="dirtyTabKeys.has(tab.key)" class="tab-dirty-dot" :title="$t('db.tabUnsavedTip')" :aria-label="$t('db.tabUnsavedTip')"></span>
                </template>

                <template #default="{ tab: dt }">
                    <db-table-data-op
                        v-if="dt.type === TabType.TableData"
                        :db-id="dt.dbId"
                        :db-name="dt.db"
                        :table-name="dt.params.table ?? ''"
                        :readonly="!!dt.params.readonly"
                        :ref="(el) => setTabComponentRef(dt, el)"
                    ></db-table-data-op>

                    <db-sql-editor
                        v-if="dt.type === TabType.Query"
                        :db-id="dt.dbId"
                        :db-name="dt.db"
                        :db-code="(dt.params.dbCode as string) ?? ''"
                        :db-type="dbInfo.type ?? ''"
                        :sql-name="dt.params.sqlName"
                        @save-sql-success="reloadSqls"
                        @dirty-change="(dirty: boolean) => (dt.dirty = dirty)"
                        @editor-ready="(editorUri: string) => onEditorReady(dt, editorUri)"
                        :ref="(el) => setTabComponentRef(dt, el)"
                    >
                    </db-sql-editor>

                    <db-session-panel v-if="dt.type === TabType.Session" :db-id="dt.dbId" :db-name="dt.db"></db-session-panel>

                    <db-tables-op
                        v-if="dt.type == TabType.TablesOp"
                        @open-diagnostics="openSessionTab(dbInfo, dt.params.db ?? '')"
                        :db-id="dt.params.id"
                        :db="dt.params.db ?? ''"
                        :db-type="dt.params.type"
                        :height="state.tablesOpHeight"
                    />
                </template>
            </Tabs>
        </div>

        <db-table-op
            :title="tableCreateDialog.title"
            :active-name="tableCreateDialog.activeName"
            :dbId="tableCreateDialog.dbId"
            :db="tableCreateDialog.db"
            :dbType="tableCreateDialog.dbType"
            :version="tableCreateDialog.version"
            :data="tableCreateDialog.data"
            v-model:visible="tableCreateDialog.visible"
            @submit-sql="onSubmitEditTableSql"
        />

        <el-dialog width="55%" :title="`'${state.chooseTableName}' DDL`" v-model="state.ddlDialog.visible" append-to-body>
            <monaco-editor height="400px" language="sql" v-model="state.ddlDialog.ddl" :options="{ readOnly: true }" />
        </el-dialog>

        <el-dialog width="42%" :title="`${state.propsDialog.name} - ${$t('db.objectProps')}`" v-model="state.propsDialog.visible" append-to-body>
            <el-descriptions :column="1" border label-width="100">
                <el-descriptions-item :label="$t('db.seqDataType')">{{ state.propsDialog.attrs.dataType }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqStartValue')">{{ state.propsDialog.attrs.startValue }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqIncrementBy')">{{ state.propsDialog.attrs.incrementBy }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqMinValue')">{{ state.propsDialog.attrs.minValue }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqMaxValue')">{{ state.propsDialog.attrs.maxValue }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqCacheSize')">{{ state.propsDialog.attrs.cacheSize }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqLastValue')">{{ state.propsDialog.attrs.lastValue || '-' }}</el-descriptions-item>
                <el-descriptions-item :label="$t('db.seqCycle')">{{
                    state.propsDialog.attrs.isCycle === 'true' ? $t('common.yes') : $t('common.no')
                }}</el-descriptions-item>
            </el-descriptions>
            <template #footer>
                <el-button @click="state.propsDialog.visible = false">{{ $t('common.close') }}</el-button>
                <el-button type="primary" @click="onPropsViewDdl">{{ $t('db.viewDdl') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import { Tabs } from '@/components/tabs';
import { Msg, useI18nConfirm, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { treeEvents } from '@/views/ops/resource/tree';
import { useEventListener, useStorage } from '@vueuse/core';
import { computed, defineAsyncComponent, onActivated, onBeforeUnmount, onMounted, reactive, toRef, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { dbApi } from '../api';
import { DbInst, DbThemeConfig } from '../db';
// SQL 联想经惰性作用域注册：静态引入 completion 会把整份编辑器（约 3.9M）拖进标签页容器的首屏
import { createSqlCompletionScope } from '../completion/lazy';
import { TabInfo, TabType, type TabComponentRef } from './TabInfo';
import type { DbTreeNodeData, TableOpData } from '../types';
import type { DbOpTabApi } from './helpers';
import { useDbTabs } from './composables/useDbTabs';
import { useTableOperations } from './composables/useTableOperations';

const DbTableOp = defineAsyncComponent(() => import('../table-editor/DbTableOp.vue'));
const DbSqlEditor = defineAsyncComponent(() => import('../sql-editor/DbSqlEditor.vue'));
const DbTableDataOp = defineAsyncComponent(() => import('../data-grid/DbTableDataOp.vue'));
const DbTablesOp = defineAsyncComponent(() => import('../table-editor/DbTablesOp.vue'));
const DbSessionPanel = defineAsyncComponent(() => import('./DbSessionPanel.vue'));
// DDL 查看是低频动作，编辑器主体随弹窗首次打开才加载
const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const { t } = useI18n();

const props = defineProps<{
    dbInfo: DbTreeNodeData;
    db: string;
}>();

/** 标签页状态：增删切换的纯状态逻辑在 useDbTabs，本组件只负责切换后的副作用 */
const { tabs, activeTabKey, tabList, activeTab, activateTab, addTab, closeTab, clearTabs, dirtyCountOf } = useDbTabs();

const state = reactive({
    defaultExpendKey: [] as string[],
    /**
     * 当前操作的数据库实例
     */
    nowDbInst: {} as DbInst,
    db: '', // 当前操作的数据库
    tablesOpHeight: '600',
    dbServerInfo: {
        loading: true,
        version: '',
    },
    tableCreateDialog: {
        visible: false,
        title: '',
        activeName: '',
        dbId: 0,
        version: '',
        db: '',
        dbType: '',
        data: null as TableOpData | null,
        parentKey: '',
    },
    chooseTableName: '',
    ddlDialog: {
        visible: false,
        ddl: '',
    },
    // 序列等对象的属性面板（序列无行数据，展示定义属性而非原始 DDL）
    propsDialog: {
        visible: false,
        name: '',
        attrs: {} as Record<string, unknown>,
        args: null as null | { id: number; db: string; type: string; schema?: string; kind: string; name: string },
    },
});

const { nowDbInst, tableCreateDialog } = toRefs(state);

const chooseTableName = toRef(state, 'chooseTableName');
const ddlDialogRef = toRef(state, 'ddlDialog');
const propsDialogRef = toRef(state, 'propsDialog');

/**
 * 局部重载资源树节点（右击刷新与建表/改表/改名/删表/复制表的成功回调共用）。
 *
 * 重载即「以最新库结构为准」：表清单等节点数据直连接口重拉，不经过 DbInst.loadTables，
 * 若不同时失效客户端元数据缓存，会出现「树已显示新结构、SQL 补全仍给旧表清单/旧列」的不一致。
 * 页签未就绪时实例 id 与库名可能为空，由 DbInst.invalidateSchema 兜为 no-op。
 */
const reloadNode = (nodeKey: string) => {
    DbInst.invalidateSchema(state.nowDbInst?.id, state.db);
    treeEvents.emit('node:invalidate', { key: nodeKey });
};

/** 表/对象操作回调（编辑表、删除表、DDL查看、重命名、复制等） */
const { onEditTable, onDeleteTable, onGenDdl, onGenObjectDdl, onShowObjectProps, onPropsViewDdl, onRenameTable, onCopyTable, onSubmitEditTableSql } =
    useTableOperations({
        nowDbInst,
        tableCreateDialog,
        ddlDialog: ddlDialogRef,
        propsDialog: propsDialogRef,
        chooseTableName,
        reloadNode,
    });

/** 设置 tab 的组件 ref（模板 ref 回调，el 为子组件实例或 null） */
const setTabComponentRef = (dt: TabInfo, el: unknown) => {
    dt.componentRef = el as TabComponentRef | null;
};

const dbConfig = useStorage('dbConfig', DbThemeConfig);

/**
 * 历史存值归一：这两项开关早期以 1/0 写入 localStorage（勾选框当时写死 true-value=1），
 * 而消费侧全为真值判断、下发给 DbTableData 的 prop 声明是 boolean。数字 1 会同时造成
 * 「开关生效但勾选框显示未勾选」与「Invalid prop: type check failed」两处残留，
 * 故读到非布尔就就地改写（本组件是这两项配置的唯一编辑入口，且先于其所有消费方挂载）。
 * 已为布尔时不写，避免每次挂载多一次无谓的 storage 写入。
 */
if (typeof dbConfig.value.showColumnComment !== 'boolean' || typeof dbConfig.value.locationTreeNode !== 'boolean') {
    dbConfig.value = {
        ...dbConfig.value,
        showColumnComment: Boolean(dbConfig.value.showColumnComment),
        locationTreeNode: Boolean(dbConfig.value.locationTreeNode),
    };
}

/**
 * 本组件的 SQL 联想使用方作用域。
 *
 * 注册放在容器而非编辑器组件里，是因为补全上下文需要「当前激活 tab」的库信息：
 * 标签页容器不销毁非活跃面板，多个查询编辑器实例共存，provider 按 editorUri 路由，
 * 各 tab 的编辑器在 @ready 时上报 editorUri，切 tab 时 promote 回落目标（见 onTabChange）。
 */
const sqlCompletion = createSqlCompletionScope();

// 申领与释放成对：本页是 keep-alive 路由页，回到前台时 provider 可能已被其他页面（同步任务表单等）
// 申领走，需重新指回当前 tab；卸载时交还给上一个存活的使用方
onActivated(() => sqlCompletion.refresh());
onBeforeUnmount(() => sqlCompletion.release());

/**
 * 编辑器就绪回调：DbSqlEditor 的 monaco 编辑器初始化完成后上报 editorUri，
 * 登记到补全作用域使 provider 按编辑器路由（多编辑器共存时避免跨库串扰）。
 */
const onEditorReady = (tab: TabInfo, editorUri: string) => {
    tab.editorUri = editorUri;
    sqlCompletion.setEditorUri(editorUri);
};

onMounted(() => {
    changeDb(props.dbInfo, props.db);
    setHeight();
    // 监听浏览器窗口大小变化,更新对应组件高度
    useEventListener(window, 'resize', setHeight);
});

const dataExecRef = useTemplateRef<HTMLElement>('dataExecRef');

/**
 * 设置editor高度和数据表高度（基于容器位置计算，兼容全屏模式）
 */
const setHeight = () => {
    const el = document.getElementById('data-exec');
    if (el) {
        const rect = el.getBoundingClientRect();
        state.tablesOpHeight = window.innerHeight - rect.top - 60 + 'px';
    } else {
        state.tablesOpHeight = window.innerHeight - 225 + 'px';
    }
};

// 选择数据库,改变当前正在操作的数据库信息
const changeDb = (db: DbTreeNodeData, dbName: string) => {
    state.nowDbInst = DbInst.getOrNewInst(db);
    state.nowDbInst.databases = db.databases ?? [];
    state.db = dbName;
};

// 加载选中的表数据，即新增表数据操作tab
const loadTableData = async (db: DbTreeNodeData, dbName: string, tableName: string, readonly = false, title?: string) => {
    if (tableName == '') {
        return;
    }
    changeDb(db, dbName);

    const key = `tableData:${db.id}.${dbName}.${tableName}`;
    // 如果存在该表tab，则只激活不重复创建
    if (activateTab(key)) {
        return;
    }
    const tab = new TabInfo();
    tab.label = tableName;
    // 悬浮提示带上表备注（与资源树节点提示同源），无备注时回落到表名
    tab.title = title?.trim() || undefined;
    tab.key = key;
    tab.treeNodeKey = db.nodeKey ?? '';
    tab.dbId = db.id;
    tab.db = dbName;
    tab.type = TabType.TableData;
    tab.params = {
        ...getNowDbInfo(),
        table: tableName,
        readonly,
    };
    addTab(tab);
    // 同名表消歧 + 上限淘汰：两者都是「打开一张表」这个动作的后续整理
    syncTableTabLabels();
    enforceTableTabLimit();
};

/**
 * 新建查询的可用条件：有激活页签时看它所属的库，页签全关时回落到本工作区的库（props）。
 */
const canNewQuery = computed(() => !!(state.db || props.db) && !!(state.nowDbInst.id || props.dbInfo.id));

/**
 * 页签条与空态共用的「新建查询」。
 *
 * nodeKey 取 sql-menu 节点（而非表/库叶子），使新页签的树定位与保存 SQL 后的局部刷新打到同一个节点。
 * 页签全关时 state 被 onTabChange 清空，故库名与实例 id 都回落到 props（本工作区自持的库），
 * 否则会把查询开到一个空库名上。
 */
const onNewQuery = () => {
    const dbName = state.db || props.db;
    addQueryTab(
        { id: state.nowDbInst.id || props.dbInfo.id, dbs: state.nowDbInst.databases ?? props.dbInfo.databases, nodeKey: getSqlMenuNodeKey(dbName) },
        dbName
    );
};

// 新建查询tab
const addQueryTab = async (db: DbTreeNodeData, dbName: string, sqlName: string = '') => {
    if (!dbName || !db.id) {
        Msg.warning('db.noDbInstMsg');
        return;
    }
    changeDb(db, dbName);

    const dbId = db.id;
    let label;
    let key;
    // 存在sql模板名，则该模板名只允许一个tab
    if (sqlName) {
        label = `${t('db.query')}-${sqlName}`;
        key = `query:${dbId}.${dbName}.${sqlName}`;
    } else {
        let count = 1;
        tabs.forEach((v) => {
            if (v.type == TabType.Query && !v.params.sqlName) {
                count++;
            }
        });
        label = `${t('db.nQuery')}-${count}`;
        key = `query:${count}.${dbId}.${dbName}`;
    }
    if (activateTab(key)) {
        return;
    }
    const tab = new TabInfo();
    tab.key = key;
    tab.label = label;
    tab.treeNodeKey = db.nodeKey ?? '';
    tab.dbId = dbId;
    tab.db = dbName;
    tab.type = TabType.Query;
    tab.params = {
        ...getNowDbInfo(),
        // 库的资源编码：getNowDbInfo 取的是实例级信息、调用点传的内联节点对象也不带 code，
        // 只能从本容器对应的库节点参数取（与 getSqlMenuNodeKey 同源）；
        // 被触发策略拦下时提单要靠它才能解析出审批流程
        dbCode: db.dbCode ?? props.dbInfo.dbCode ?? '',
        sqlName: sqlName,
        dbs: db.dbs,
    };
    addTab(tab);
    // 注册当前sql编辑框提示词
    sqlCompletion.register(tab.dbId, tab.db, tab.params.dbs, nowDbInst.value.type);
};

/**
 * 添加数据操作tab
 * @param inst
 */
const addTablesOpTab = async (db: DbTreeNodeData) => {
    const dbName = db.db ?? '';
    if (!db || !db.id) {
        Msg.warning('db.noDbInstMsg');
        return;
    }
    changeDb(db, dbName);

    const dbId = db.id;
    const key = `tablesOp:${dbId}.${dbName}`;
    if (activateTab(key)) {
        return;
    }
    const tab = new TabInfo();
    tab.key = key;
    tab.label = `${t('db.tableOp')}-${dbName}`;
    tab.treeNodeKey = db.nodeKey ?? '';
    tab.dbId = dbId;
    tab.db = dbName;
    tab.type = TabType.TablesOp;
    tab.params = {
        ...getNowDbInfo(),
        id: db.id,
        db: dbName,
        type: db.type ?? '',
    };
    addTab(tab);
};

// 打开活动会话页签：同一库只开一个（与表数据页签同样按 key 复用），避免多次右键开出多份轮询
const openSessionTab = async (db: DbTreeNodeData, dbName: string) => {
    if (!db.id || !dbName) {
        Msg.warning('db.noDbInstMsg');
        return;
    }
    changeDb(db, dbName);

    const key = `session:${db.id}.${dbName}`;
    if (activateTab(key)) {
        return;
    }
    const tab = new TabInfo();
    tab.key = key;
    tab.label = `${t('db.sessionList')}-${dbName}`;
    tab.treeNodeKey = db.nodeKey ?? '';
    tab.dbId = db.id;
    tab.db = dbName;
    tab.type = TabType.Session;
    tab.params = {
        ...getNowDbInfo(),
        id: db.id,
        db: dbName,
    };
    addTab(tab);
};

/**
 * 含未保存 SQL 的页签 key 集合。
 *
 * #label 插槽的 tab 形参是通用契约 TabItem（不含业务字段），在此按 key 回查业务态，
 * 而不是在模板里 `tab as TabInfo` 断言 —— 断言会把「契约与实现漂移」从编译期抹掉。
 */
const dirtyTabKeys = computed(() => new Set([...tabs.values()].filter((tab) => tab.dirty).map((tab) => tab.key)));

/**
 * 关闭一批页签：本批含未保存 SQL 时只问一次，否决则一个都不关。
 *
 * 计数必须是本批口径：按全工作区计数会让「单独关一个」也问「确定全部关闭吗」，而实际只关掉一个。
 */
const closeTabKeys = async (keys: string[]) => {
    const dirtyCount = dirtyCountOf(keys);
    if (dirtyCount && !(await askDirtyClose(dirtyCount))) {
        return;
    }
    keys.forEach((key) => {
        // 只有关闭的是当前激活 tab 时才会切换激活项，此时才需要补做切换副作用
        if (closeTab(key)) {
            onTabChange();
        }
    });
    // 关掉同名表后剩下的页签可能不再需要前缀消歧，立即复原而不是等下次开表
    syncTableTabLabels();
};

const askDirtyClose = (count: number) => useI18nConfirm(count > 1 ? 'db.tabUnsavedCloseMany' : 'db.tabUnsavedClose', { n: count });

// 同一轮里的多次 close 收拢成一批（右键「关闭其它/右侧/全部」是同步逐个回吐），避免连环弹框
let pendingCloseKeys: string[] = [];
let closeBatchScheduled = false;

const onRemoveTab = (targetName: string) => {
    pendingCloseKeys.push(targetName);
    if (closeBatchScheduled) {
        return;
    }
    closeBatchScheduled = true;
    queueMicrotask(() => {
        closeBatchScheduled = false;
        const keys = [...new Set(pendingCloseKeys)];
        pendingCloseKeys = [];
        void closeTabKeys(keys);
    });
};

/**
 * 表数据页签上限：超出即关掉最早打开且无未保存内容的表数据页签。
 *
 * 只动表数据页签：查询/表管理/会话页签里有用户写的 SQL 或正在跑的轮询，静默关掉比页签溢出更伤。
 * 激活页签不参与：用户刚点开的表不能因淘汰而当场消失。
 */
const MAX_TABLE_DATA_TABS = 12;

const enforceTableTabLimit = () => {
    const tableTabs = [...tabs.values()].filter((tab) => tab.type === TabType.TableData);
    // 超限量从「全部表数据页签」算，候选只从「可淘汰的」里挑：把排除项写进限额会让实际上限变成 max + 1
    const overflow = tableTabs.length - MAX_TABLE_DATA_TABS;
    if (overflow <= 0) {
        return;
    }
    const candidates = tableTabs.filter((tab) => !tab.dirty && tab.key !== activeTabKey.value);
    const closing = candidates.slice(0, overflow);
    if (!closing.length) {
        // 超出部分全是未保存/激活页签：宁可不淘汰，也不静默丢掉用户的 SQL
        return;
    }
    closing.forEach((tab) => onRemoveTab(tab.key));
    Msg.info('db.tabLimitClosed', { max: MAX_TABLE_DATA_TABS });
};

/**
 * 同名表页签的标签消歧。
 *
 * 一个库工作区可以容纳同一库的多个 schema 分支（见 findDbWorkspaceTabKey），pg 下
 * public.users 与 report.users 的页签标签都是裸表名，用户无法分辨在看哪张。
 * 两边同时加前缀，不留「一个裸名一个带前缀」的不对称形态；无 schema 层的方言不处理
 * （mysql 同库不可能同名，跨库则分属不同工作区）。
 */
const syncTableTabLabels = () => {
    const tableTabs = [...tabs.values()].filter((tab) => tab.type === TabType.TableData);
    const nameCount = new Map<string, number>();
    for (const tab of tableTabs) {
        const name = String(tab.params.table ?? '');
        nameCount.set(name, (nameCount.get(name) ?? 0) + 1);
    }
    for (const tab of tableTabs) {
        const name = String(tab.params.table ?? '');
        const schema = tab.db.includes('/') ? tab.db.slice(tab.db.indexOf('/') + 1) : '';
        tab.label = nameCount.get(name)! > 1 && schema ? `${schema}.${name}` : name;
    }
};

const onTabChange = () => {
    const nowTab = activeTab.value;
    if (!nowTab) {
        state.nowDbInst = {} as DbInst;
        state.db = '';
        return;
    }

    state.nowDbInst = nowTab.getNowDbInst();
    state.db = nowTab.db;

    if (nowTab.type == TabType.Query) {
        // 注册sql提示（携带 editorUri 使 provider 按编辑器路由，避免多编辑器共存时跨库串扰）
        sqlCompletion.register(nowTab.dbId, nowTab.db, nowTab.params.dbs, nowDbInst.value.type, nowTab.editorUri);
    }

    // 激活当前tab（需要调用DbTableData组件的active，否则表头与数据会出现错位，暂不知为啥，先这样处理）
    nowTab.componentRef?.active?.();

    if (dbConfig.value.locationTreeNode) {
        locationNowTreeNode(nowTab);
    }
};

// 标签条（含右键关闭当前/其它/右侧/全部）与内容面板的常驻挂载保活均由 Tabs 托管，本页只按 tab 提供内容

/**
 * 定位至当前树节点
 */
const locationNowTreeNode = (nowTab: TabInfo | null = null) => {
    if (!nowTab) {
        nowTab = activeTab.value ?? null;
    }
    // 定位事件：容器负责展开祖先并滚动选中（目标未水合时由容器水合后重试）
    const key = nowTab?.treeNodeKey ?? '';
    if (key) {
        treeEvents.emit('node:locate', { key });
    }
};

const reloadSqls = (dbId: number, db: string) => {
    treeEvents.emit('node:invalidate', { key: getSqlMenuNodeKey(db) });
};

const deleteSql = async (dbId: number, db: string, sqlName: string) => {
    try {
        if (!(await useI18nDeleteConfirm(sqlName))) {
            return;
        }
        await dbApi.deleteDbSql.request({ id: dbId, db: db, name: sqlName });
        Msg.deleteSuccess();
        reloadSqls(dbId, db);
    } catch (err) {
        //
    }
};

// sql-menu 树节点 key 必须与 contributors.buildMenuChildren 生成的完全一致：`${instCode}.${dbCode}.${db}.sql-menu`。
// 早期用 `${dbId}.${db}` 拼（数字实例 id + 库名），与真实 key（实例 code + 库 code + 库名）对不上，
// 导致保存/删除 SQL 后 invalidate 打到不存在的节点、SQL 菜单不刷新。instCode/dbCode 由 getDbOpTab 透传。
const getSqlMenuNodeKey = (db: string) => {
    return `${props.dbInfo.instCode}.${props.dbInfo.dbCode}.${db}.sql-menu`;
};

/**
 * 获取当前操作的数据库信息
 */
const getNowDbInfo = () => {
    const di = state.nowDbInst;
    return {
        tagPath: di.tagPath,
        id: di.id,
        name: di.name,
        type: di.type,
        host: di.host,
        dbName: state.db,
    };
};

const onRefresh = async () => {
    // 刷新会清空全部页签，等价于一次批量关闭：含未保存内容时先确认，否决则什么都不动
    const dirtyCount = dirtyCountOf([...tabs.keys()]);
    if (dirtyCount && !(await askDirtyClose(dirtyCount))) {
        return false;
    }
    clearTabs();
};

/** 外层资源页签关闭本工作区：否决时返回 false，宿主会保留该页签（组件卸载即丢 SQL，不能静默） */
const onClose = async () => {
    const dirtyCount = dirtyCountOf([...tabs.keys()]);
    return dirtyCount ? await askDirtyClose(dirtyCount) : true;
};

defineExpose({
    onRefresh,
    onClose,
    onChangeDb: changeDb,
    loadTableData,
    onCopyTable,
    onEditTable,
    onDeleteTable,
    onGenDdl,
    onGenObjectDdl,
    onShowObjectProps,
    onRenameTable,
    onRemoveTab,
    addQueryTab,
    addTablesOpTab,
    openSessionTab,
    reloadSqls,
    deleteSql,
    reloadNode,
} satisfies DbOpTabApi);
</script>

<style scoped>
.db-sql-exec .update_field_active {
  background-color: var(--el-color-success);
}

/* 覆盖页签默认标签后自己撑省略号：长表名不能把页签撑成无限宽 */
.tab-label-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 未保存点用可读档黄（EP 原 #e6a23c 在页签条底色上不足 3:1），明暗两档自动适配 */
.tab-dirty-dot {
  width: 6px;
  height: 6px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--app-color-warning-readable);
}
</style>
