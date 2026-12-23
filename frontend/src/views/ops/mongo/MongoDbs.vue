<template>
    <div>
        <el-dialog v-model="visible" width="860px" :title="$t('mongo.dbList')" :before-close="close">
            <div class="mb-2 flex items-center gap-2">
                <el-button v-auth="perms.ddlSave" type="primary" icon="plus" size="small" @click="openCreateDb">
                    {{ $t('mongo.createDbAndColl') }}
                </el-button>
                <el-button size="small" icon="refresh" :loading="loading" @click="showDatabases">{{ $t('common.refresh') }}</el-button>
                <span class="text-xs text-muted-foreground">{{ $t('mongo.collLocateTip') }}</span>
            </div>
            <el-alert v-if="loadError" :title="$t('mongo.dbListFailed')" :description="loadError" type="warning" show-icon :closable="false" class="mb-2" />

            <!-- 集合就地展开在所属库下面：旧实现是「库弹窗 → 集合弹窗 → 统计弹窗」三层嵌套，
                 关掉一层就忘了自己在哪，而集合统计/索引已经归到操作视图的集合信息面板里 -->
            <el-table v-loading="loading" :data="databases" :max-height="480" row-key="name" @expand-change="onExpandChange">
                <el-table-column type="expand">
                    <template #default="{ row }">
                        <div class="px-8 py-2">
                            <div class="mb-2 flex items-center gap-2">
                                <el-button v-auth="perms.ddlSave" size="small" icon="plus" @click="openCreateCollection(row.name)">
                                    {{ $t('mongo.createColl') }}
                                </el-button>
                            </div>
                            <el-table v-loading="Boolean(collLoading[row.name])" :data="collectionsOf(row.name)" size="small" max-height="240">
                                <el-table-column min-width="200" prop="name" :label="$t('common.name')" show-overflow-tooltip />
                                <el-table-column min-width="90" :label="$t('common.type')">
                                    <template #default="{ row: coll }">
                                        {{ coll.type === 'collection' ? $t('mongo.coll') : coll.type }}
                                    </template>
                                </el-table-column>
                                <el-table-column min-width="180" :label="$t('common.operation')">
                                    <template #default="{ row: coll }">
                                        <el-button link type="primary" @click="onOpenData(row.name, coll)">
                                            {{ $t('mongo.openData') }}
                                        </el-button>
                                        <el-button
                                            v-auth="perms.ddlDel"
                                            link
                                            type="danger"
                                            :loading="deleting === 'coll:' + row.name + '.' + coll.name"
                                            @click="onDeleteCollection(row.name, coll.name)"
                                        >
                                            {{ $t('common.delete') }}
                                        </el-button>
                                    </template>
                                </el-table-column>
                                <template #empty>
                                    <span v-if="collectionError(row.name)" class="text-sm text-warning-readable">{{ collectionError(row.name) }}</span>
                                    <span v-else class="text-sm text-muted-foreground">{{ $t('mongo.noColl') }}</span>
                                </template>
                            </el-table>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column min-width="180" prop="name" :label="$t('common.name')" show-overflow-tooltip />
                <el-table-column min-width="100" :label="$t('mongo.dbSize')">
                    <template #default="{ row }">{{ formatByteSize(row.sizeOnDisk) }}</template>
                </el-table-column>
                <el-table-column min-width="80" :label="$t('mongo.isEmpty')">
                    <template #default="{ row }">{{ row.empty ? $t('common.yes') : $t('common.no') }}</template>
                </el-table-column>
                <el-table-column min-width="150" :label="$t('common.operation')">
                    <template #default="{ row }">
                        <el-button link type="success" :loading="dbStatsDialog.loadingDatabase === row.name" @click="showDatabaseStats(row.name)">
                            {{ $t('mongo.dbStats') }}
                        </el-button>
                        <el-button
                            v-auth="perms.ddlDel"
                            link
                            type="danger"
                            :loading="deleting === 'db:' + row.name"
                            @click="onDeleteDb(row.name)"
                        >
                            {{ $t('common.delete') }}
                        </el-button>
                    </template>
                </el-table-column>
                <template #empty>
                    <span class="text-sm text-muted-foreground">{{ loadError ? $t('mongo.dbListFailed') : $t('mongo.noDb') }}</span>
                </template>
            </el-table>
        </el-dialog>

        <el-dialog v-model="dbStatsDialog.visible" width="700px" :title="dbStatsDialog.database ? $t('mongo.dbStatsTitle', { database: dbStatsDialog.database }) : ''">
            <el-descriptions :column="3" border>
                <el-descriptions-item v-for="item in statsItems(dbStatsDialog.data)" :key="item.label" :label="item.label" label-align="right" align="center">
                    {{ item.value }}
                </el-descriptions-item>
            </el-descriptions>
        </el-dialog>

        <el-dialog v-model="createDbDialog.visible" width="420px" :title="$t('mongo.createDbAndColl')" destroy-on-close :close-on-click-modal="false">
            <auto-form v-model="createDbDialog.form" :items="createDbItems" label-width="auto" />
            <template #footer>
                <el-button :disabled="createDbDialog.submitting" @click="createDbDialog.visible = false">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="createDbDialog.submitting" @click="onCreateDb">{{ $t('common.confirm') }}</el-button>
            </template>
        </el-dialog>

        <el-dialog v-model="createCollDialog.visible" width="420px" :title="$t('mongo.createColl')" destroy-on-close :close-on-click-modal="false">
            <auto-form v-model="createCollDialog.form" :items="createCollItems" label-width="auto" />
            <template #footer>
                <el-button :disabled="createCollDialog.submitting" @click="createCollDialog.visible = false">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="createCollDialog.submitting" @click="onCreateCollection">{{ $t('common.confirm') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { reactive, toRefs, watch } from 'vue';

import { formatByteSize } from '@/common/utils/format';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { Msg } from '@/hooks/useI18n';
import { mongoApi } from './api';
import { confirmByName } from './confirm';
import { openMongoCollection } from './resource';
import { perms } from './perms';
import type { MongoCollection, MongoDatabase } from './types';

const props = defineProps<{ code: string; name: string }>();

const visible = defineModel<boolean>('visible', { default: false });

const state = reactive({
    loading: false,
    loadError: '',
    databases: [] as MongoDatabase[],
    /** 集合按库名缓存：展开哪个库就取哪个，全量预取会让「上千集合」的实例一次卡住 */
    collections: {} as Record<string, MongoCollection[]>,
    /** 每个库独立的加载态/错误：并发展开多个库时互不覆盖 */
    collLoading: {} as Record<string, boolean>,
    collErrors: {} as Record<string, string>,
    /** 正在执行的删除动作键（db:<name> / coll:<db>.<coll>），防重复提交 */
    deleting: '',
    dbStatsDialog: { visible: false, database: '', data: {} as Record<string, unknown>, loadingDatabase: '' },
    createDbDialog: { visible: false, submitting: false, form: { dbName: '', collectionName: '' } },
    /** 新建集合归属的库，展开行里的按钮带进来 */
    createCollDialog: { visible: false, submitting: false, database: '', form: { collection: '' } },
});

const { loading, loadError, collLoading, deleting, dbStatsDialog, createDbDialog, createCollDialog, databases } = toRefs(state);

/** 库列表与集合加载的请求代际：迟到的旧响应不得覆盖新一轮数据 */
let databasesSeq = 0;
const collectionSeq = new Map<string, number>();

/** 建库&建集合表单声明：Mongo 的库在首个集合创建时才真正存在，因此两个名称一起收集 */
const createDbItems: AutoFormItem[] = [
    { prop: 'dbName', label: 'mongo.dbName', required: true },
    { prop: 'collectionName', label: 'mongo.collName', required: true },
];

const createCollItems: AutoFormItem[] = [{ prop: 'collection', label: 'mongo.collName', required: true }];

// immediate 是必需的：经资源树浮层通道（showResourceOpOverlay）打开时，组件是「以可见态直接
// 挂载」的，visible 不会经历 false→true，不带 immediate 就永不触发，弹窗打开就是一片空
//（el-dialog 的 @open 同理不会派发，不能拿它当取数时机）
watch(
    visible,
    (open) => {
        if (open) {
            void showDatabases();
        }
    },
    { immediate: true }
);

function close() {
    visible.value = false;
}

async function showDatabases() {
    const seq = ++databasesSeq;
    state.loading = true;
    state.loadError = '';
    try {
        const list = (await mongoApi.databases.request({ code: props.code })) ?? [];
        if (seq !== databasesSeq) {
            return;
        }
        state.databases = list;
        // 换了一轮库列表就把集合缓存丢掉：集合可能被别人增删，留着会显示已经不存在的名
        state.collections = {};
        state.collLoading = {};
        state.collErrors = {};
        collectionSeq.clear();
    } catch (e) {
        if (seq !== databasesSeq) {
            return;
        }
        // 请求层已 toast；保留上一轮列表并由告警条说明失败原因，避免把「拉取失败」看成「没有库」
        state.loadError = e instanceof Error ? e.message : String(e);
    } finally {
        if (seq === databasesSeq) {
            state.loading = false;
        }
    }
}

function collectionsOf(database: string): MongoCollection[] {
    return state.collections[database] ?? [];
}

function collectionError(database: string): string {
    return state.collErrors[database] ?? '';
}

async function loadCollections(database: string) {
    const seq = (collectionSeq.get(database) ?? 0) + 1;
    collectionSeq.set(database, seq);
    const listSeq = databasesSeq;
    state.collLoading[database] = true;
    delete state.collErrors[database];
    try {
        const colls = (await mongoApi.collections.request({ code: props.code, database })) ?? [];
        if (seq !== collectionSeq.get(database) || listSeq !== databasesSeq) {
            return;
        }
        state.collections[database] = colls;
    } catch (e) {
        if (seq !== collectionSeq.get(database) || listSeq !== databasesSeq) {
            return;
        }
        // 请求层已 toast；错误留在该库的展开行里，不与「该库暂无集合」混淆
        state.collErrors[database] = e instanceof Error ? e.message : String(e);
    } finally {
        if (seq === collectionSeq.get(database)) {
            delete state.collLoading[database];
        }
    }
}

/**
 * 展开某个库时才取它的集合。
 *
 * 每次展开都重取：集合是别人可能刚改过的东西，缓存到上一轮会显示已删除的集合名；
 * 集合数上千的实例也不会因为打开这个弹窗就把全部集合拉一遍。
 */
function onExpandChange(row: MongoDatabase, expandedRows: MongoDatabase[]) {
    if ((expandedRows ?? []).some((item) => item.name === row.name)) {
        void loadCollections(row.name);
    }
}

async function showDatabaseStats(database: string) {
    if (state.dbStatsDialog.loadingDatabase) {
        return;
    }
    state.dbStatsDialog.loadingDatabase = database;
    try {
        const res = await mongoApi.runCommand.request({ code: props.code, database, command: { dbStats: 1 } });
        state.dbStatsDialog.data = res ?? {};
        state.dbStatsDialog.database = database;
        state.dbStatsDialog.visible = true;
    } catch {
        // 请求层已 toast 服务端原因（权限不足等），失败时不打开空统计弹窗
    } finally {
        state.dbStatsDialog.loadingDatabase = '';
    }
}

/**
 * 统计读数。
 *
 * 按 dbStats 的字节类字段统一格式化，其余原样显示：逐字段写死一版布局会随服务端版本漏字段，
 * 这里按返回内容渲染反而稳定。集合级统计不走这里，它在集合信息面板里与索引同进退。
 */
function statsItems(data: Record<string, unknown>) {
    const byteFields = [
        'sizeOnDisk',
        'size',
        'storageSize',
        'freeStorageSize',
        'totalSize',
        'dataSize',
        'indexSize',
        'fsTotalSize',
        'fsUsedSize',
        'totalIndexSize',
    ];
    return Object.keys(data ?? {})
        .filter((key) => typeof data[key] === 'number' || typeof data[key] === 'string')
        .map((key) => ({
            label: key,
            value: byteFields.includes(key) ? formatByteSize(Number(data[key])) : String(data[key]),
        }));
}

function onOpenData(database: string, coll: MongoCollection) {
    // 打开失败由调用层提示，捕获拒绝避免未处理的 Promise rejection
    void openMongoCollection({ code: props.code, instName: props.name, database, collection: coll.name, readOnly: coll.readOnly }).catch(() => undefined);
    close();
}

async function onDeleteCollection(database: string, collection: string) {
    if (state.deleting) {
        return;
    }
    state.deleting = `coll:${database}.${collection}`;
    try {
        if (!(await confirmByName(collection))) {
            return;
        }
        await mongoApi.dropCollection.request({ code: props.code, database, collection, confirmName: collection });
        Msg.deleteSuccess();
        await loadCollections(database);
    } catch {
        // 请求层已 toast；列表保持原样
    } finally {
        state.deleting = '';
    }
}

async function onDeleteDb(database: string) {
    if (state.deleting) {
        return;
    }
    state.deleting = `db:${database}`;
    try {
        if (!(await confirmByName(database))) {
            return;
        }
        await mongoApi.dropDatabase.request({ code: props.code, database, confirmName: database });
        Msg.deleteSuccess();
        await showDatabases();
    } catch {
        // 请求层已 toast；列表保持原样
    } finally {
        state.deleting = '';
    }
}

function openCreateCollection(database: string) {
    state.createCollDialog.database = database;
    state.createCollDialog.form = { collection: '' };
    state.createCollDialog.visible = true;
}

async function onCreateCollection() {
    if (state.createCollDialog.submitting) {
        return;
    }
    const collection = state.createCollDialog.form.collection.trim();
    const database = state.createCollDialog.database;
    if (!collection) {
        Msg.error('mongo.collNameRequired');
        return;
    }
    state.createCollDialog.submitting = true;
    try {
        await mongoApi.createCollection.request({ code: props.code, database, collection });
        Msg.saveSuccess();
        state.createCollDialog.visible = false;
        await loadCollections(database);
    } catch {
        // 请求层已 toast（重名、权限不足等）；弹窗保留输入便于修改
    } finally {
        state.createCollDialog.submitting = false;
    }
}

function openCreateDb() {
    state.createDbDialog.form = { dbName: '', collectionName: '' };
    state.createDbDialog.visible = true;
}

async function onCreateDb() {
    if (state.createDbDialog.submitting) {
        return;
    }
    const dbName = state.createDbDialog.form.dbName.trim();
    const collectionName = state.createDbDialog.form.collectionName.trim();
    if (!dbName || !collectionName) {
        Msg.error('mongo.dbNameRequired');
        return;
    }
    state.createDbDialog.submitting = true;
    try {
        // Mongo 没有 createDatabase 命令，库在首次写入时才存在，因此以「在新库下建集合」实现
        await mongoApi.createCollection.request({ code: props.code, database: dbName, collection: collectionName });
        Msg.saveSuccess();
        state.createDbDialog.visible = false;
        await showDatabases();
    } catch {
        // 请求层已 toast；弹窗保留输入便于修改
    } finally {
        state.createDbDialog.submitting = false;
    }
}
</script>
