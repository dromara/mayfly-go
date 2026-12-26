<template>
    <el-drawer v-model="visible" :size="'56%'" :destroy-on-close="true" append-to-body class="db-manage-drawer">
        <template #header>
            <DrawerHeader :header="$t('db.manageDbTitle', { instName: instanceName || '-' })" :back="() => (visible = false)" />
        </template>

        <div class="ops-dialog-table">
            <data-table
                ref="dataTableRef"
                :page-api="dbApi.dbs"
                :before-query-fn="beforeQuery"
                :columns="columns"
                :search-items="searchItems"
                :card="false"
                scrollbar-always-on
            >
                <!-- 动作放工具条（不另起一行）：唯一新增入口带文字，藏进图标下拉等于没有 -->
                <template #tableHeader>
                    <div class="flex flex-wrap items-center gap-2">
                        <el-button v-if="canSave" type="primary" size="small" icon="plus" @click="openEdit(null)">{{ $t('db.addDbTitle') }}</el-button>
                    </div>
                </template>
                <template #empty>
                    <div class="py-10 text-center">
                        <div class="text-sm text-(--el-text-color-primary)">{{ $t('common.empty') }}</div>
                        <div class="mt-1 text-xs text-(--el-text-color-secondary)">{{ $t('db.noDbRecordTip') }}</div>
                    </div>
                </template>
                <!-- 库记录只存凭证标识（code），展示为可读用户名（公共引用解析被引用凭证，不回退内部编码） -->
                <template #authCertCode="{ data }">
                    {{ certLabel(data.authCertCode) }}
                </template>
            </data-table>
        </div>

        <DbRecordEdit v-model:visible="edit.visible" :instance-code="instanceCode" :record="edit.record" @saved="reload" />
    </el-drawer>
</template>

<script lang="ts" setup>
import { computed, reactive, ref, useTemplateRef, watch } from 'vue';
import DrawerHeader from '@/components/drawer-header/DrawerHeader.vue';
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import { hasPerm } from '@/components/auth/auth';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { fetchAllPages } from '@/common/utils/pageFetch';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { resourceAuthCertApi } from '@/views/ops/tag/api';
import { authCertUsername, resolvePublicAuthCertMap } from '@/views/ops/tag/authCertDisplay';
import type { ResourceAuthCert } from '@/types/common';
import { dbApi } from '../api';
import { DbGetDbNamesMode } from '../enums';
import DbRecordEdit from './DbRecordEdit.vue';
import { openSchemaDiff, openSqlExecLog, type DbRecordOpParams } from './dbManage';
import type { Db } from '../types';

/**
 * 库记录管理抽屉（实例下的「数据库」增删改）
 *
 * 统一资源列表只管到实例（t_resource），库是实例的子资源（t_db）。列表直接走 DataTable 的
 * `page-api` 形态：统一分页组件、统一工具条（搜索/重置/列设置）、按内容自适应列宽，
 * 不在抽屉里另配一套静态表格。入口由 db 模块自己声明（树命令 + 列表行内动作），公共页不参与。
 */
const props = defineProps<{
    instanceCode: string;
    instanceName?: string;
}>();

const visible = defineModel<boolean>('visible', { default: false });

const edit = reactive<{ visible: boolean; record: Partial<Db> | null }>({ visible: false, record: null });
const dataTableRef = useTemplateRef<{ search: () => void }>('dataTableRef');

const canSave = computed(() => hasPerm('db:save'));

/** 凭证标识 → 可读用户名/备注（库记录只持久化凭证 code；未加载或用户名为空时展示占位，不回退内部编码） */
const certCodeMap = ref<Record<string, string>>({});
const certLabel = (code?: string) => (code ? certCodeMap.value[code] ?? '-' : '-');
// 凭证映射加载序号：快速切换实例/关闭重开时丢弃旧响应
let certsSeq = 0;
const loadAuthCerts = async () => {
    if (!props.instanceCode) {
        return;
    }
    const seq = ++certsSeq;
    try {
        // 循环翻页取全：只取首页会让超过单页上限的凭证映射缺失
        const list = await fetchAllPages<ResourceAuthCert>(
            (pageNum, pageSize) =>
                resourceAuthCertApi.listByQuery.request({
                    resourceCode: props.instanceCode,
                    resourceType: TagResourceTypeEnum.DbInstance.value,
                    pageNum,
                    pageSize,
                }),
            100
        );
        if (seq !== certsSeq) {
            return;
        }
        const publicCerts = await resolvePublicAuthCertMap(list);
        if (seq !== certsSeq) {
            return;
        }
        const map: Record<string, string> = {};
        for (const c of list) {
            map[c.code] = authCertUsername(c, publicCerts) || '-';
        }
        certCodeMap.value = map;
    } catch {
        // 凭证列表取不到不影响库记录本身展示
        if (seq === certsSeq) {
            certCodeMap.value = {};
        }
    }
};

watch(
    () => [visible.value, props.instanceCode],
    ([v]) => {
        if (v) {
            void loadAuthCerts();
        }
    },
    { immediate: true }
);

// 实例归属由 props 注入，不进搜索表单（用户在这个抽屉里只该看见本实例的库）
const beforeQuery = (query: Record<string, unknown>) => ({ ...query, instanceCode: props.instanceCode });

// 不提供搜索项：后端 DbQuery 只有 code 精确匹配、无名称模糊字段，摆个不生效的搜索框比没有更糟；
// 工具条的统一入口（重置 / 列设置 / 分页）照常由 DataTable 提供
const searchItems: SearchItem[] = [];

const columns = computed<TableColumn[]>(() => [
    TableColumn.new('name', 'common.name'),
    TableColumn.new('authCertCode', 'db.acName')
        .isSlot('authCertCode')
        .setSlotText<Db>((row) => certLabel(row.authCertCode)),
    TableColumn.new('getDatabaseMode', 'db.getDbMode').typeTag(DbGetDbNamesMode),
    // 指定库名可能很长（空格分隔多个），溢出交给 tooltip，不撑破抽屉
    TableColumn.new('database', 'DB').setAutoWidthLimit(240),
    TableColumn.new('remark', 'common.remark').setAutoWidthLimit(200),
    TableColumn.new('action', 'common.operation')
        .fixedRight()
        .alignCenter()
        .setActions<Db>([
            { key: 'edit', label: 'common.edit', type: 'primary', perm: 'db:save', onClick: (row) => openEdit(row) },
            // 审计与比对视图：旧「数据库列表页」的行内入口，页面下线后靠这里保留可达（与树命令同一实现）
            { key: 'sqlRecord', label: 'db.sqlRecord', type: 'primary', perm: 'db:sqlscript:run', onClick: (row) => openSqlExecLog(recordOps(row)) },
            { key: 'schemaDiff', label: 'db.schemaDiff', type: 'primary', perm: 'db:sqlscript:run', onClick: (row) => openSchemaDiff(recordOps(row)) },
            { key: 'del', label: 'common.delete', type: 'danger', perm: 'db:save', onClick: (row) => removeRecord(row) },
        ]),
]);

/** 库记录行 → 浮层入参（与树节点侧同形，取同一批字段） */
const recordOps = (row: Db): DbRecordOpParams => ({
    dbCode: row.code,
    name: row.name,
    getDatabaseMode: row.getDatabaseMode,
    database: row.database,
    authCertCode: row.authCertCode,
});

const reload = () => dataTableRef.value?.search();

const openEdit = (record: Partial<Db> | null) => {
    edit.record = record;
    edit.visible = true;
};

const deletingCodes = new Set<string>();
const removeRecord = async (record: Db) => {
    // 防连点：确认框打开期间与请求期间都不允许同一条记录重复进入
    if (deletingCodes.has(record.code)) {
        return;
    }
    deletingCodes.add(record.code);
    try {
        if (!(await useI18nDeleteConfirm(record.name))) {
            return;
        }
        await dbApi.deleteDb.request({ dbCode: record.code });
        Msg.deleteSuccess();
        reload();
    } catch {
        // 取消确认或请求失败（后者由请求层 toast）均无需额外处理，避免未处理的 Promise rejection
    } finally {
        deletingCodes.delete(record.code);
    }
};
</script>

<style>
/* 与其它资源抽屉同口径的紧凑头（EP 默认 header 下边距会顶出一段死区） */
.db-manage-drawer .el-drawer__header {
  margin-bottom: 0;
  padding: 0 20px;
}
.db-manage-drawer .el-drawer__header .el-page-header {
  padding: 10px 0;
}
.db-manage-drawer .el-drawer__body {
  padding: 10px 20px;
}
</style>
