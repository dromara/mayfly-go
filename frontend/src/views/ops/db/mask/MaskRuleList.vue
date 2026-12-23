<template>
    <div class="mask-rule-list flex h-full min-h-0 flex-col gap-[16px] p-[16px]">
        <el-tabs v-model="state.activeTab" class="mask-tabs flex min-h-0 flex-1 flex-col">
            <el-tab-pane :label="$t('db.maskRule')" name="rule" class="rule-pane flex min-h-0 flex-1 flex-col">
                <data-table
                    ref="ruleTableRef"
                    class="min-h-0 flex-1"
                    :page-api="dbMaskApi.maskRules"
                    :search-items="ruleSearchItems"
                    v-model:query-form="ruleQuery"
                    :columns="ruleColumns"
                >
                    <template #tableHeader>
                        <el-button v-auth="'db:mask:save'" type="primary" icon="plus" @click="editRule(false)">{{ $t('common.create') }}</el-button>
                    </template>

                    <template #algorithm="{ data }">
                        <span>{{ getAlgoLabel(data.algorithm) }}</span>
                    </template>

                    <template #status="{ data }">
                        <el-switch
                            :model-value="
                                data.status === DbMaskRuleStatusEnum.Enabled.value ? DbMaskRuleStatusEnum.Enabled.value : DbMaskRuleStatusEnum.Disabled.value
                            "
                            :disabled="!canSave"
                            @change="(val: number) => canSave && changeRuleStatus(data, val)"
                            inline-prompt
                            :active-text="$t('common.enable')"
                            :inactive-text="$t('common.disable')"
                            :active-value="DbMaskRuleStatusEnum.Enabled.value"
                            :inactive-value="DbMaskRuleStatusEnum.Disabled.value"
                        />
                    </template>
                </data-table>
            </el-tab-pane>

            <el-tab-pane :label="$t('db.maskColumnTag')" name="tag" class="tag-pane flex min-h-0 flex-1 flex-col">
                <data-table
                    ref="tagTableRef"
                    class="min-h-0 flex-1"
                    :page-api="dbMaskApi.maskColumns"
                    :before-query-fn="withTagInstanceFilter"
                    :search-items="tagSearchItems"
                    v-model:query-form="tagQuery"
                    :columns="tagColumns"
                >
                    <template #tableHeader>
                        <el-button v-auth="'db:mask:save'" type="primary" icon="plus" @click="editTag(false)">{{ $t('common.create') }}</el-button>
                    </template>

                    <template #tagDatabaseFilter>
                        <db-select-tree
                            v-model:db-code="tagQuery.dbCode"
                            v-model:inst-name="tagSelection.instName"
                            v-model:instance-code="tagSelection.instanceCode"
                            v-model:db-name="tagSelection.dbName"
                            v-model:db-type="tagSelection.dbType"
                            v-model:tag-path="tagSelection.tagPath"
                            :placeholder="$t('db.maskSelectDatabasePlaceholder')"
                            :node-key="tagSelection.nodeKey"
                            @select-db="onSelectTagDb"
                            database-only
                            clearable
                        />
                    </template>

                    <template #scope="{ data }">
                        <span>{{ formatTagScope(data) }}</span>
                    </template>

                    <template #instanceCode="{ data }">
                        <div class="flex min-w-0 flex-col gap-[4px]">
                            <tag-code-path v-if="data.dbCode" :code="data.dbCode" @loaded="instancePathColumn.refineMinWidthByDom($event)" />
                            <span v-else>{{ data.dbName || data.instanceCode || '-' }}</span>
                        </div>
                    </template>

                    <!-- 直接指定的算法（优先于绑定规则） -->
                    <template #algorithm="{ data }">
                        <span>{{ data.algorithm ? getAlgoLabel(data.algorithm) : '-' }}</span>
                    </template>
                </data-table>
            </el-tab-pane>
        </el-tabs>

        <mask-rule-edit v-model:visible="ruleEditDialog.visible" :title="ruleEditDialog.title" v-model:data="ruleEditDialog.data" @val-change="searchRules" />
        <mask-column-tag-edit
            v-model:visible="tagEditDialog.visible"
            :title="tagEditDialog.title"
            v-model:data="tagEditDialog.data"
            :initial-db="tagSelection"
            @val-change="searchTags"
        />
    </div>
</template>

<script lang="ts" setup>
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import { hasPerm } from '@/components/auth/auth';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { useI18n } from 'vue-i18n';
import { computed, defineAsyncComponent, reactive, ref, toRefs, useTemplateRef, watch } from 'vue';
import { dbApi, dbMaskApi } from '../api';
import { DbMaskMatchTypeEnum, DbMaskRuleStatusEnum, DbMaskTagActionEnum } from '../enums';
import type { DbMaskColumn, DbMaskColumnSaveForm, DbMaskRule, DbNodeParams } from '../types';
import DbSelectTree from '../widgets/DbSelectTree.vue';
import { TagCodePath } from '@/views/ops/component/ui';

const MaskRuleEdit = defineAsyncComponent(() => import('./MaskRuleEdit.vue'));
const MaskColumnTagEdit = defineAsyncComponent(() => import('./MaskColumnTagEdit.vue'));

const { t } = useI18n();

// 脱敏配置走菜单「数据脱敏」下的专用权限码：db:mask:save 保存/启停、db:mask:del 删除
const canSave = computed(() => hasPerm('db:mask:save'));
const canDelete = computed(() => hasPerm('db:mask:del'));

const ruleSearchItems = [SearchItem.input('name', 'common.name'), SearchItem.input('keyword', 'db.maskPattern')];

const tagSearchItems = [
    SearchItem.slot('dbCode', 'db.maskSelectDatabase', 'tagDatabaseFilter'),
    SearchItem.input('dbName', 'db.dbName'),
    SearchItem.input('tableName', 'db.tableName'),
    SearchItem.input('columnName', 'db.columnName'),
];

const ruleColumns = ref([
    TableColumn.new('name', 'db.maskRuleName').setMinWidth(110),
    TableColumn.new('matchType', 'db.maskMatchType').typeTag(DbMaskMatchTypeEnum).alignCenter(),
    TableColumn.new('pattern', 'db.maskPattern').setMinWidth(150),
    TableColumn.new('algorithm', 'db.maskAlgorithm').isSlot().setMinWidth(130),
    TableColumn.new('weight', 'db.maskWeight').alignCenter(),
    // 状态列插槽渲染定宽 el-switch（圆钮不在字段文本里，离线估算与只量溢出回填都量不到）：+20 预留圆钮占位
    TableColumn.new('status', 'common.status').isSlot().setAddWidth(20).alignCenter(),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('action', 'common.operation')
        .setActions<DbMaskRule>([
            { key: 'edit', label: 'common.edit', type: 'primary', perm: 'db:mask:save', onClick: (row) => editRule(row) },
            { key: 'del', label: 'common.delete', type: 'danger', perm: 'db:mask:del', onClick: (row) => delRule(row) },
        ])
        .fixedRight()
        .alignCenter(),
]);

const instancePathColumn = reactive(
    TableColumn.new('instanceCode', 'db.maskInstance')
        .isSlot()
        .setSlotText((row: DbMaskColumn) => row.dbName ?? '')
        .setFlexible()
);

/** 列标签生效范围文案：库名/表名/列名，留空为全部 */
const formatTagScope = (data: DbMaskColumn) => {
    const parts = [`${t('db.db')}: ${data.dbName || '*'}`, `${t('db.table')}: ${data.tableName || '*'}`, `${t('db.columnName')}: ${data.columnName || '*'}`];
    return parts.join(' / ');
};

const tagColumns = ref([
    instancePathColumn,
    TableColumn.new('scope', 'db.maskTagScope').isSlot().setSlotText(formatTagScope).setAutoWidthLimit(600).setFlexible(),
    TableColumn.new('action', 'db.maskAction').typeTag(DbMaskTagActionEnum).alignCenter(),
    TableColumn.new('algorithm', 'db.maskAlgorithm').isSlot().setMinWidth(130),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('action1', 'common.operation')
        .setActions<DbMaskColumn>([
            { key: 'edit', label: 'common.edit', type: 'primary', perm: 'db:mask:save', onClick: (row) => editTag(row) },
            { key: 'del', label: 'common.delete', type: 'danger', perm: 'db:mask:del', onClick: (row) => delTag(row) },
        ])
        .fixedRight()
        .alignCenter(),
]);

/** 算法标识 -> i18n key 尾段 */
const algoLabelKeys: Record<string, string> = {
    full: 'db.maskAlgoFull',
    partial: 'db.maskAlgoPartial',
    hash: 'db.maskAlgoHash',
    regexReplace: 'db.maskAlgoRegexReplace',
    phone: 'db.maskAlgoPhone',
    email: 'db.maskAlgoEmail',
    idcard: 'db.maskAlgoIdcard',
    bankCard: 'db.maskAlgoBankCard',
};

const getAlgoLabel = (algorithm: string) => {
    const key = algoLabelKeys[algorithm];
    return key ? t(key) : algorithm;
};

/** 选库结果由页面独立持有，作为可选筛选条件，不进入 DataTable.queryForm。 */
const tagSelection = reactive({
    dbCode: '',
    instanceCode: undefined as string | undefined,
    nodeKey: '',
    instName: '',
    dbName: '',
    dbType: '',
    tagPath: '',
});

const ruleTableRef = useTemplateRef<InstanceType<typeof DataTable>>('ruleTableRef');
const tagTableRef = useTemplateRef<InstanceType<typeof DataTable>>('tagTableRef');

const state = reactive({
    activeTab: 'rule',
    ruleQuery: {
        name: '',
        keyword: '',
        pageNum: 1,
        pageSize: 10,
    },
    tagQuery: {
        dbCode: '',
        dbName: '',
        tableName: '',
        columnName: '',
        pageNum: 1,
        pageSize: 10,
    },
    ruleEditDialog: {
        visible: false,
        data: null as DbMaskRule | null,
        title: '',
    },
    tagEditDialog: {
        visible: false,
        data: null as DbMaskColumn | DbMaskColumnSaveForm | null,
        title: '',
    },
});

const { ruleQuery, tagQuery, ruleEditDialog, tagEditDialog } = toRefs(state);

// 数据库筛选是查询项的一部分，重置查询时同步清掉页面持有的选择器状态。
watch(
    () => state.tagQuery.dbCode,
    (dbCode) => {
        if (!dbCode) {
            tagSelection.dbCode = '';
            tagSelection.instanceCode = undefined;
            tagSelection.nodeKey = '';
            tagSelection.instName = '';
            tagSelection.dbName = '';
            tagSelection.dbType = '';
            tagSelection.tagPath = '';
        }
    },
    { flush: 'sync' }
);

// 切换实例时清掉上一个实例的库/表/列条件，避免新实例沿用旧筛选而显示空结果。
watch(
    () => tagSelection.instanceCode,
    () => {
        state.tagQuery.dbName = '';
        state.tagQuery.tableName = '';
        state.tagQuery.columnName = '';
        state.tagQuery.pageNum = 1;
    }
);

const onSelectTagDb = (params: DbNodeParams) => {
    tagSelection.dbCode = params.dbCode;
    tagSelection.instanceCode = params.instCode;
    state.tagQuery.dbCode = params.dbCode;
    tagSelection.nodeKey = params.nodeKey ?? '';
};

const searchRules = () => {
    void ruleTableRef.value?.search();
};

const withTagInstanceFilter = (params: Record<string, unknown>) => {
    const query = { ...params };
    // dbCode 只用于资源树回显，不参与后端列标签查询。
    delete query.dbCode;
    return tagSelection.instanceCode ? { ...query, instanceCode: tagSelection.instanceCode } : query;
};

const searchTags = () => {
    void tagTableRef.value?.search();
};

const editRule = (data: DbMaskRule | false) => {
    if (!canSave.value) return;
    if (!data) {
        state.ruleEditDialog.data = null;
        state.ruleEditDialog.title = t('db.maskCreateRule');
    } else {
        state.ruleEditDialog.data = data;
        state.ruleEditDialog.title = t('db.maskEditRule');
    }
    state.ruleEditDialog.visible = true;
};

const editTag = (data: DbMaskColumn | false) => {
    if (!canSave.value) return;
    if (!data) {
        state.tagEditDialog.data =
            tagSelection.instanceCode && tagSelection.dbName
                ? { instanceCode: tagSelection.instanceCode, dbCode: tagSelection.dbCode, dbName: tagSelection.dbName }
                : null;
        state.tagEditDialog.title = t('db.maskCreateTag');
    } else {
        state.tagEditDialog.data = data;
        state.tagEditDialog.title = t('db.maskEditTag');
    }
    state.tagEditDialog.visible = true;
};

const changeRuleStatus = async (rule: DbMaskRule, status: number) => {
    if (!canSave.value) return;
    const prev = rule.status;
    rule.status = status;
    try {
        await dbMaskApi.updateMaskRule.request({ ...rule });
        Msg.operateSuccess();
    } catch {
        // 保存失败则回滚开关状态（错误已由请求层提示）
        rule.status = prev;
    }
};

const delRule = async (rule: DbMaskRule) => {
    if (!canDelete.value) return;
    try {
        if (!(await useI18nDeleteConfirm(rule.name))) {
            return;
        }
        await dbMaskApi.deleteMaskRule.request({ id: rule.id });
        Msg.deleteSuccess();
        searchRules();
    } catch {
        /* 请求层已提示 */
    }
};

const delTag = async (tag: DbMaskColumn) => {
    if (!canDelete.value) return;
    try {
        if (!(await useI18nDeleteConfirm(tag.columnName || tag.tableName || tag.dbName || String(tag.id)))) {
            return;
        }
        await dbMaskApi.deleteMaskColumn.request({ id: tag.id });
        Msg.deleteSuccess();
        searchTags();
    } catch {
        /* 请求层已提示 */
    }
};
</script>
<style scoped>
.mask-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
}

.mask-tabs :deep(.el-tab-pane) {
  height: 100%;
}
</style>
