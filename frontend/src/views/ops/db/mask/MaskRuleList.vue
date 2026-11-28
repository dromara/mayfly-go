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
                        <el-button type="primary" icon="plus" @click="editRule(false)">{{ $t('common.create') }}</el-button>
                    </template>

                    <template #algorithm="{ data }">
                        <span>{{ getAlgoLabel(data.algorithm) }}</span>
                    </template>

                    <template #status="{ data }">
                        <el-switch
                            :model-value="
                                data.status === DbMaskRuleStatusEnum.Enabled.value ? DbMaskRuleStatusEnum.Enabled.value : DbMaskRuleStatusEnum.Disabled.value
                            "
                            @change="(val: number) => changeRuleStatus(data, val)"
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
                        <el-button type="primary" icon="plus" @click="editTag(false)">{{ $t('common.create') }}</el-button>
                    </template>

                    <template #tagDatabaseFilter>
                        <db-select-tree
                            v-model:db-id="tagQuery.dbId"
                            v-model:code="tagSelection.code"
                            v-model:inst-name="tagSelection.instName"
                            v-model:instance-id="tagSelection.instanceId"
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

                    <template #instanceId="{ data }">
                        <div class="flex min-w-0 flex-col gap-[4px]">
                            <tag-code-path v-if="data.dbCode" :code="data.dbCode" @loaded="instancePathColumn.refineMinWidthByDom($event)" />
                            <span v-else>{{ data.dbName || String(data.instanceId) }}</span>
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
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { useI18n } from 'vue-i18n';
import { defineAsyncComponent, reactive, ref, toRefs, useTemplateRef, watch } from 'vue';
import { dbApi, dbMaskApi } from '../api';
import { DbMaskMatchTypeEnum, DbMaskRuleStatusEnum, DbMaskTagActionEnum } from '../enums';
import type { DbMaskColumn, DbMaskColumnSaveForm, DbMaskRule, DbNodeParams } from '../types';
import DbSelectTree from '../widgets/DbSelectTree.vue';
import TagCodePath from '../../component/TagCodePath.vue';

const MaskRuleEdit = defineAsyncComponent(() => import('./MaskRuleEdit.vue'));
const MaskColumnTagEdit = defineAsyncComponent(() => import('./MaskColumnTagEdit.vue'));

const { t } = useI18n();

const ruleSearchItems = [SearchItem.input('name', 'common.name'), SearchItem.input('keyword', 'db.maskPattern')];

const tagSearchItems = [
    SearchItem.slot('dbId', 'db.maskSelectDatabase', 'tagDatabaseFilter'),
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
            { key: 'edit', label: 'common.edit', type: 'primary', onClick: (row) => editRule(row) },
            { key: 'del', label: 'common.delete', type: 'danger', onClick: (row) => delRule(row) },
        ])
        .fixedRight()
        .alignCenter(),
]);

const instancePathColumn = reactive(
    TableColumn.new('instanceId', 'db.maskInstance')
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
            { key: 'edit', label: 'common.edit', type: 'primary', onClick: (row) => editTag(row) },
            { key: 'del', label: 'common.delete', type: 'danger', onClick: (row) => delTag(row) },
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
    dbId: undefined as number | undefined,
    instanceId: undefined as number | undefined,
    code: '',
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
        dbId: undefined as number | undefined,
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
    () => state.tagQuery.dbId,
    (dbId) => {
        if (!dbId) {
            tagSelection.dbId = undefined;
            tagSelection.instanceId = undefined;
            tagSelection.code = '';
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
    () => tagSelection.instanceId,
    () => {
        state.tagQuery.dbName = '';
        state.tagQuery.tableName = '';
        state.tagQuery.columnName = '';
        state.tagQuery.pageNum = 1;
    }
);

const onSelectTagDb = (params: DbNodeParams) => {
    tagSelection.dbId = params.id;
    state.tagQuery.dbId = params.id;
    tagSelection.nodeKey = params.nodeKey ?? '';
};

const searchRules = () => {
    ruleTableRef.value?.search();
};

const withTagInstanceFilter = (params: Record<string, unknown>) => {
    const query = { ...params };
    // dbId 只用于资源树回显，不参与后端列标签查询。
    delete query.dbId;
    return tagSelection.instanceId ? { ...query, instanceId: tagSelection.instanceId } : query;
};

const searchTags = () => {
    tagTableRef.value?.search();
};

const editRule = (data: DbMaskRule | false) => {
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
    if (!data) {
        state.tagEditDialog.data =
            tagSelection.instanceId && tagSelection.dbName
                ? { instanceId: tagSelection.instanceId, dbCode: tagSelection.code, dbName: tagSelection.dbName }
                : null;
        state.tagEditDialog.title = t('db.maskCreateTag');
    } else {
        state.tagEditDialog.data = data;
        state.tagEditDialog.title = t('db.maskEditTag');
    }
    state.tagEditDialog.visible = true;
};

const changeRuleStatus = async (rule: DbMaskRule, status: number) => {
    const prev = rule.status;
    rule.status = status;
    try {
        await dbMaskApi.updateMaskRule.request({ ...rule });
        Msg.operateSuccess();
    } catch (e) {
        // 保存失败则回滚开关状态
        rule.status = prev;
    }
};

const delRule = async (rule: DbMaskRule) => {
    try {
        if (!(await useI18nDeleteConfirm(rule.name))) {
            return;
        }
        await dbMaskApi.deleteMaskRule.request({ id: rule.id });
        Msg.deleteSuccess();
        searchRules();
    } catch (e) {
        //
    }
};

const delTag = async (tag: DbMaskColumn) => {
    try {
        if (!(await useI18nDeleteConfirm(tag.columnName || tag.tableName || tag.dbName || String(tag.id)))) {
            return;
        }
        await dbMaskApi.deleteMaskColumn.request({ id: tag.id });
        Msg.deleteSuccess();
        searchTags();
    } catch (e) {
        //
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
