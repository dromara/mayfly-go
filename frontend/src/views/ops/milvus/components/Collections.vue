<template>
    <div class="component-container gap-[8px]">
        <data-table :data="list" :pageable="false" :columns="columns" :card="false">
            <template #tableHeader>
                <el-space>
                    <el-tooltip :content="t('db.selectDbPlaceholder')" placement="top">
                        <el-select size="small" v-model="selectedDb" class="w-[150px]" @change="onChangeDb">
                            <el-option v-for="item in dbs" :key="item.name" :value="item.name">{{ item.name }}</el-option>
                        </el-select>
                    </el-tooltip>
                    <el-button v-auth="perms.dataSave" size="small" type="primary" @click="handleCreate" icon="plus">{{ $t('milvus.createCollection') }}</el-button>
                    <el-button size="small" text icon="refresh" @click="loadList" :loading="loading" />
                </el-space>
            </template>
            <template #name="{ data }">
                <el-link type="primary" underline="never" @click="handleDataOperation(data.name)">{{ data.name }}</el-link>
            </template>
            <template #loadStatus="{ data }">
                <el-tag
                    v-if="data.Loaded"
                    type="success"
                    :class="{ 'load-tag-clickable': canSave }"
                    @click="canSave && handleReleaseClick(data)"
                    >{{ $t('milvus.loaded') }}</el-tag
                >
                <el-tag v-else-if="data.LoadedPercentage > 0 && data.LoadedPercentage < 100" type="warning">
                    {{ $t('milvus.loading') }} {{ data.LoadedPercentage }}%
                </el-tag>
                <el-tag v-else type="info" :class="{ 'load-tag-clickable': canSave }" @click="canSave && handleLoadClick(data)">{{ $t('milvus.unloaded') }}</el-tag>
            </template>
            <template #aliases="{ data }">
                <div class="alias-container">
                    <el-tag
                        v-for="alias in data.aliases || []"
                        :key="alias"
                        size="small"
                        :closable="canDel"
                        @close="handleDeleteAlias(alias)"
                        class="alias-tag"
                    >
                        {{ alias }}
                    </el-tag>
                    <el-button v-auth="perms.dataSave" size="small" text @click="handleAddAlias(data)" icon="plus" class="add-alias-btn">
                        {{ $t('milvus.addAlias') }}
                    </el-button>
                </div>
            </template>
        </data-table>
    </div>

    <CollectionsCreate v-model:visible="createDrawerVisible" :milvus-code="milvusCode" :mode="drawerMode" :edit-data="editData" @success="loadList" />

    <el-dialog v-model="aliasDialogVisible" :title="$t('milvus.addAlias')" width="400px" :close-on-click-modal="false">
        <auto-form ref="aliasFormRef" v-model="aliasForm" :items="aliasItems" label-width="auto" />
        <template #footer>
            <el-button :disabled="aliasLoading" @click="aliasDialogVisible = false">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" v-auth="perms.dataSave" @click="submitAddAlias" :loading="aliasLoading">{{ $t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { hasPerm } from '@/components/auth/auth';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { ElSpace } from 'element-plus';
import { storeToRefs } from 'pinia';
import { computed, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { milvusApi, perms } from '../api';
import type { ICollection, IMilvusCollectionDetail } from '../types';
import CollectionsCreate from './CollectionsCreate.vue';

const { t } = useI18n();
const props = defineProps<{
    milvusCode: string;
    tabKey?: string;
}>();

const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');
const { dbs, selectedDb } = storeToRefs(milvusStore);
const emit = defineEmits(['changeTab']);

const list = ref<ICollection[]>([]);

// 结构写操作（建/改/加载释放/别名增删）按 milvus:data:save，销毁类按 milvus:data:del
const canSave = computed(() => hasPerm(perms.dataSave));
const canDel = computed(() => hasPerm(perms.dataDel));

// 声明式列：name/加载状态/别名走插槽；操作列由 setActions 统一渲染（text 外观 + 4 格全直显，保留原观感）
const columns = [
    TableColumn.new('name', 'common.name').isSlot('name').setSortable(),
    TableColumn.new('created_time', 'common.createTime').setSortable(),
    TableColumn.new('loadStatus', 'milvus.loadStatus').isSlot('loadStatus'),
    // 别名列不截断（多 tag 换行）：换行态 DOM 回填量不到溢出，故用 setSlotText 量真实 tag 文本 + setAddWidth 为「添加别名」按钮预留
    TableColumn.new('aliases', 'milvus.aliases')
        .isSlot('aliases')
        .noShowOverflowTooltip()
        .setSlotText((row: ICollection) => (row.aliases ?? []).join(' '))
        .setAddWidth(80),
    TableColumn.new('action', 'common.operation').setActions<ICollection>(
        [
            { key: 'edit', label: 'common.edit', type: 'warning', perm: perms.dataSave, onClick: (row) => handleEdit(row) },
            { key: 'copy', label: 'common.copy', type: 'primary', perm: perms.dataSave, onClick: (row) => handleCopy(row) },
            { key: 'detail', label: 'milvus.detail', onClick: (row) => handleDescribe(row) },
            {
                perm: perms.dataDel,
                key: 'delete',
                label: 'common.delete',
                type: 'danger',
                confirm: { title: 'milvus.confirmDeleteCollection', params: (row) => ({ name: row.name }) },
                onClick: (row) => dropCollection(row),
            },
        ],
        { appearance: 'text', maxInline: 4, size: 'small' }
    ),
];
const createDrawerVisible = ref(false);
const loading = ref(false);
const drawerMode = ref<'create' | 'edit' | 'copy'>('create');
const editData = ref<IMilvusCollectionDetail | null>(null);

// 别名相关
const aliasDialogVisible = ref(false);
const aliasForm = reactive({ name: '' });
/** 添加别名表单声明 */
const aliasItems: AutoFormItem[] = [{ prop: 'name', label: 'milvus.aliasName', required: true, placeholder: 'milvus.aliasPlaceholder' }];
const aliasLoading = ref(false);
const aliasFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('aliasFormRef');
const currentCollectionForAlias = ref<ICollection | null>(null);

// 轮询定时器
let pollingTimer: number | null = null;
let loadSeq = 0;

const loadList = async () => {
    const seq = ++loadSeq;
    loading.value = true;
    try {
        const res = (await milvusApi.listCollections(props.milvusCode)) ?? [];
        if (seq !== loadSeq) return;
        // 以name排序
        res.sort((a, b) => {
            return a.name.localeCompare(b.name);
        });
        list.value = res;
        milvusStore.setCollections(res.map((a) => a.name));

        // 加载每个集合的别名
        await loadAllAliases(seq);
        if (seq !== loadSeq) return;

        // 开始轮询加载中的集合
        startPolling();
    } catch {
        // 失败提示已由请求层统一 toast；吞掉拒绝避免挂载/监听/轮询调用产生未处理 Promise 拒绝
    } finally {
        if (seq === loadSeq) loading.value = false;
    }
};

// 加载所有集合的别名（过期请求的响应不再写回，避免旧刷新覆盖新列表的别名）
const loadAllAliases = async (seq: number) => {
    const targetList = list.value;
    const promises = targetList.map(async (item) => {
        try {
            const aliases = await milvusApi.listAliases(props.milvusCode, item.name);
            if (seq === loadSeq) item.aliases = aliases || [];
        } catch {
            if (seq === loadSeq) item.aliases = [];
        }
    });
    await Promise.all(promises);
};

// 轮询加载中的集合
const startPolling = () => {
    const loadingItems = list.value.filter((item) => (item.LoadedPercentage ?? 0) > 0 && (item.LoadedPercentage ?? 0) < 100);
    if (loadingItems.length === 0) {
        stopPolling();
        return;
    }
    if (pollingTimer !== null) return;

    pollingTimer = window.setInterval(() => {
        // 上一轮还在拉取时跳过本轮，避免轮询与手动刷新叠加
        if (loading.value) return;
        const stillLoading = list.value.filter((item) => (item.LoadedPercentage ?? 0) > 0 && (item.LoadedPercentage ?? 0) < 100);
        if (stillLoading.length === 0) {
            stopPolling();
            return;
        }

        // 刷新列表
        void loadList();
    }, 2000);
};

const stopPolling = () => {
    if (pollingTimer !== null) {
        globalThis.clearInterval(pollingTimer);
        pollingTimer = null;
    }
};

const handleCreate = () => {
    drawerMode.value = 'create';
    editData.value = null;
    createDrawerVisible.value = true;
};

// 同一行同一动作请求在途时防重（避免连点重复拉 describeCollection）
const describingKeys = new Set<string>();
const runDescribe = async (key: string, row: ICollection, onLoaded: (data: IMilvusCollectionDetail) => void) => {
    if (describingKeys.has(key)) return;
    describingKeys.add(key);
    try {
        const data = await milvusApi.describeCollection(props.milvusCode, row.name);
        onLoaded(data);
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        describingKeys.delete(key);
    }
};

const handleEdit = (row: ICollection) =>
    runDescribe(`edit:${row.name}`, row, (data) => {
        drawerMode.value = 'edit';
        editData.value = data;
        createDrawerVisible.value = true;
    });

const handleDataOperation = (name: string) => {
    milvusStore.setSelectedCollection(name);
    emit('changeTab', 'data');
};

// 为该 Collection 加载编辑数据（复制模式）
const handleCopy = (row: ICollection) =>
    runDescribe(`copy:${row.name}`, row, (data) => {
        drawerMode.value = 'copy';
        editData.value = data;
        createDrawerVisible.value = true;
    });

const handleDescribe = (row: ICollection) =>
    runDescribe(`detail:${row.name}`, row, (res) => {
        MonacoEditorBox({
            content: JSON.stringify(res, null, 2),
            title: t('milvus.collectionDetail'),
            language: 'json',
            showConfirmButton: false,
            canChangeLang: false,
            closeFn: () => {},
            useDrawer: true,
            drawerSize: '50%',
            options: {
                readOnly: true,
            },
        });
    });

// 行级操作防重集合：加载/释放/删除/别名删除在途时不重复提交
const busyOperations = new Set<string>();
const runCollectionOp = async (key: string, op: () => Promise<unknown>, successKey: string) => {
    if (busyOperations.has(key)) return;
    busyOperations.add(key);
    try {
        await op();
        Msg.success(successKey);
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        busyOperations.delete(key);
    }
};

// 点击加载状态 tag - 未加载时提示加载
const handleLoadClick = async (row: ICollection) => {
    if (!canSave.value || busyOperations.has(`load:${row.name}`)) return;
    if (!(await useI18nConfirm('milvus.confirmLoadCollection', { name: row.name }))) {
        return;
    }
    await handleLoad(row);
};

// 点击加载状态 tag - 已加载时提示释放
const handleReleaseClick = async (row: ICollection) => {
    if (!canSave.value || busyOperations.has(`release:${row.name}`)) return;
    if (!(await useI18nConfirm('milvus.confirmReleaseCollection', { name: row.name }))) {
        return;
    }
    await handleRelease(row);
};

const handleLoad = (row: ICollection) =>
    runCollectionOp(`load:${row.name}`, () => milvusApi.loadCollection(props.milvusCode, row.name), 'milvus.loadedSuccess');

const handleRelease = (row: ICollection) =>
    runCollectionOp(`release:${row.name}`, () => milvusApi.releaseCollection(props.milvusCode, row.name), 'milvus.releasedSuccess');

const dropCollection = (row: ICollection) =>
    runCollectionOp(`drop:${row.name}`, () => milvusApi.dropCollection(props.milvusCode, row.name), 'milvus.deletedSuccess');

// 别名操作
const handleAddAlias = (row: ICollection) => {
    if (!canSave.value) return;
    currentCollectionForAlias.value = row;
    aliasForm.name = '';
    aliasDialogVisible.value = true;
};

const submitAddAlias = async () => {
    if (aliasLoading.value || !currentCollectionForAlias.value) return;
    if (aliasFormRef.value) {
        const valid = await Promise.resolve(aliasFormRef.value.validate())
            .then(() => true)
            .catch(() => false);
        if (!valid) return;
    }
    const aliasName = aliasForm.name.trim();
    if (!aliasName) return;

    aliasLoading.value = true;
    try {
        await milvusApi.createAlias(props.milvusCode, currentCollectionForAlias.value.name, aliasName);
        Msg.success('milvus.addedAliasSuccess');
        aliasDialogVisible.value = false;
        await loadList();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        aliasLoading.value = false;
    }
};

const handleDeleteAlias = async (alias: string) => {
    if (!canDel.value) return;
    if (busyOperations.has(`alias:${alias}`)) return;
    if (!(await useI18nConfirm('milvus.confirmDeleteAlias', { name: alias }))) {
        return;
    }
    await runCollectionOp(`alias:${alias}`, () => milvusApi.dropAlias(props.milvusCode, alias), 'milvus.deletedAliasSuccess');
};

const onChangeDb = async (v: string) => {
    milvusStore.setSelectedDb(v);
    milvusApi.useDatabase(props.milvusCode, v);
    await loadList();
};

// 切换实例/凭证时的代际，避免前一次切换的刷新在等待完成后又触发一次过期的集合拉取
let switchSeq = 0;
/**
 * 加载数据库列表（needRefresh 为 true 或 store 中尚无库列表时）后再拉集合列表。
 * 直接从其他管理页签切过来时 store.dbs 可能为空，需要先补齐，否则库下拉为空且会查错库。
 */
const reloadCollections = async (needRefresh: boolean) => {
    const seq = ++switchSeq;
    stopPolling();
    list.value = [];
    if (needRefresh) {
        milvusStore.clear();
    }
    if (needRefresh || milvusStore.dbs.length === 0) {
        try {
            // refreshDbs 内部会把 selectedDb/后端当前库切到列表首个库（或保留仍存在的已选库），
            // 不能再硬编码切回 default，否则 store 选中项与后端当前库不一致，集合列表会查错库
            await milvusStore.refreshDbs(props.milvusCode);
        } catch {
            // 失败提示已由请求层统一 toast；失败时不再继续拉集合列表
            return;
        }
        if (seq !== switchSeq) return;
    }
    await loadList();
};

onMounted(() => void reloadCollections(false));

onBeforeUnmount(() => {
    stopPolling();
});

watch([() => props.milvusCode, () => milvusStore.authCertName], () => void reloadCollections(true));
</script>

<style scoped>
.alias-container {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
}

.alias-tag {
    margin-right: 4px;
}

.load-tag-clickable {
    cursor: pointer;
}

.add-alias-btn {
    padding: 0 4px;
    font-size: var(--font-size-xs);
}
</style>
