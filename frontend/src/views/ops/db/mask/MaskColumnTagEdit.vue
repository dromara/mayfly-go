<template>
    <div class="mask-column-tag-edit">
        <auto-form-drawer
            v-model:visible="dialogVisible"
            :title="title"
            :items="items"
            :data="editData"
            :confirm-api="btnOk"
            @submitted="emit('val-change')"
            @cancel="emit('cancel')"
            @opened="onOpened"
        >
            <!-- 实例/库选择：与数据迁移一致，采用资源树选择（标签分组→实例→库），选中库后自动回填 instanceId 与 dbName -->
            <template #instanceId="{ form }">
                <db-select-tree
                    v-model:db-id="selectState.dbId"
                    v-model:code="selectState.code"
                    v-model:inst-name="selectState.instName"
                    v-model:instance-id="selectState.instanceId"
                    v-model:db-name="selectState.dbName"
                    :node-key="selectState.nodeKey"
                    :node-label="selectState.nodeLabel"
                    database-only
                    @select-db="onSelectDb($event, form)"
                />
            </template>

            <!-- 表名/列名：选中库/表后联动加载选项，支持手输（留空匹配所有） -->
            <template #tableName="{ form }">
                <el-select
                    v-model="form.tableName"
                    filterable
                    clearable
                    allow-create
                    default-first-option
                    :loading="tableLoading"
                    :placeholder="$t('db.maskTableTips')"
                    @visible-change="(visible: boolean) => visible && loadTableOptions(form)"
                    @change="onTableChange(form)"
                >
                    <el-option v-for="tn in tableOptions" :key="tn" :label="tn" :value="tn" />
                </el-select>
            </template>
            <template #columnName="{ form }">
                <el-select
                    v-model="form.columnName"
                    filterable
                    clearable
                    allow-create
                    default-first-option
                    :loading="columnLoading"
                    :placeholder="$t('db.maskColumnTips')"
                    @visible-change="(visible: boolean) => visible && loadColumnOptions(form)"
                >
                    <el-option v-for="cn in columnOptions" :key="cn" :label="cn" :value="cn" />
                </el-select>
            </template>
        </auto-form-drawer>
    </div>
</template>

<script lang="ts" setup>
import { deepClone } from '@/common/utils/object';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { computed, reactive, ref, type PropType } from 'vue';
import { dbApi, dbMaskApi } from '../api';
import { buildDbNodeKey, buildDbResourceNodeKey } from '../resource/helpers';
import DbSelectTree from '../widgets/DbSelectTree.vue';
import type { DbMaskColumn, DbMaskColumnSaveForm, DbMaskRule, DbNodeParams } from '../types';

const props = defineProps({
    data: {
        type: Object as PropType<DbMaskColumn | DbMaskColumnSaveForm | null>,
        default: null,
    },
    initialDb: {
        type: Object as PropType<{ dbId?: number; code?: string; nodeKey?: string; instName?: string; instanceId?: number; dbName?: string } | null>,
        default: null,
    },
    title: {
        type: String,
    },
});

const emit = defineEmits<{
    /** 取消编辑，父级关闭弹窗 */
    cancel: [];
    /** 数据变更需刷新列表；由 auto-form 的 submitted 转发时不带表单，故 payload 可选 */
    'val-change': [form?: DbMaskColumnSaveForm];
}>();

const dialogVisible = defineModel<boolean>('visible', { default: false });

const rules = ref<DbMaskRule[]>([]);

/** 资源树选择的临时状态：dbId/code/instName 仅用于选择器展示与回填，不随表单保存 */
const selectState = reactive({
    dbId: undefined as number | undefined,
    code: '',
    instName: '',
    instanceId: undefined as number | undefined,
    dbName: '',
    nodeKey: undefined as string | undefined,
    nodeLabel: '',
});

/** 表名/列名下拉选项（选中库/表后联动加载，均支持手输通配） */
const tableOptions = ref<string[]>([]);
const columnOptions = ref<string[]>([]);
const tableLoading = ref(false);
const columnLoading = ref(false);
let editorSeq = 0;
let tableRequestSeq = 0;
let columnRequestSeq = 0;

// 算法选项 label 传 i18n key：AutoForm 内部对 option.label 做 $t()，此处预先 t() 会被二次翻译（控制台报缺 key，且切换语言后文案不随之更新）
const algorithmOptions = [
    { label: 'db.maskAlgoFull', value: 'full' },
    { label: 'db.maskAlgoPartial', value: 'partial' },
    { label: 'db.maskAlgoHash', value: 'hash' },
    { label: 'db.maskAlgoRegexReplace', value: 'regexReplace' },
    { label: 'db.maskAlgoPhone', value: 'phone' },
    { label: 'db.maskAlgoEmail', value: 'email' },
    { label: 'db.maskAlgoIdcard', value: 'idcard' },
    { label: 'db.maskAlgoBankCard', value: 'bankCard' },
];

/** 表单声明（defineFormItems<DbMaskColumnSaveForm>），绑定规则/算法仅在动作=绑定时展示；库名由资源树选择带出，不再单独表单项 */
const items = defineFormItems<DbMaskColumnSaveForm>([
    { prop: 'instanceId', label: 'db.maskInstance', type: 'select', required: true },
    {
        prop: 'tableName',
        label: 'db.tableName',
        type: 'custom',
        span: 12,
        tooltip: 'db.maskTableTips',
    },
    {
        prop: 'columnName',
        label: 'db.columnName',
        type: 'custom',
        span: 12,
        tooltip: 'db.maskColumnTips',
    },
    {
        prop: 'action',
        label: 'db.maskAction',
        type: 'radio',
        required: true,
        options: [
            { label: 'db.maskActionBind', value: 1 },
            { label: 'db.maskActionExempt', value: 2 },
        ],
    },
    {
        prop: 'ruleId',
        label: 'db.maskBindRule',
        type: 'select',
        span: 12,
        when: (f) => f.action === 1,
        required: (f) => f.action === 1 && !f.algorithm,
        // 选项异步加载脱敏规则库
        options: async () => {
            if (rules.value.length === 0) {
                try {
                    const res = await dbMaskApi.maskRules.request({ pageNum: 1, pageSize: 200 });
                    rules.value = res.list;
                } catch (e) {
                    //
                }
            }
            return rules.value.map((r) => ({ label: r.name, value: r.id }));
        },
    },
    {
        prop: 'algorithm',
        label: 'db.maskAlgorithm',
        type: 'select',
        span: 12,
        when: (f) => f.action === 1,
        required: (f) => f.action === 1 && !f.ruleId,
        tooltip: 'db.maskBindRuleTips',
        options: algorithmOptions,
    },
    {
        prop: 'params',
        label: 'db.maskParams',
        type: 'textarea',
        when: (f) => f.action === 1,
        placeholder: 'db.maskParamsPlaceholder',
        tooltip: 'db.maskParamsPlaceholder',
    },
    { prop: 'remark', label: 'common.remark', type: 'textarea' },
]);

/** 新建态的字段默认值（instanceId 待用户选择，刻意不给值，故为 Partial） */
const basicFormData: DbMaskColumnSaveForm = {
    instanceId: undefined,
    dbName: '',
    tableName: '',
    columnName: '',
    action: 1,
};

// 宿主抽屉的内部表单在 @opened 接管（表/列联动与提交均基于它）
const { openedWith, requireForm } = useAutoFormModel<DbMaskColumnSaveForm>();

/** 新建态用默认值，编辑态深拷贝行数据回填 */
const editData = computed<DbMaskColumnSaveForm | null>(() => {
    if (props.data?.id) {
        return deepClone(props.data);
    }
    return { ...basicFormData, ...(props.data ?? {}) };
});

/** 加载当前库下表名选项 */
const loadTableOptions = async (form: DbMaskColumnSaveForm, seq = editorSeq) => {
    const requestSeq = ++tableRequestSeq;
    if (!selectState.dbId || !form.dbName) {
        tableLoading.value = false;
        return;
    }
    tableLoading.value = true;
    try {
        const res = await dbApi.tableInfos.request({ id: selectState.dbId, db: form.dbName });
        if (seq !== editorSeq || requestSeq !== tableRequestSeq) return;
        tableOptions.value = res.map((x) => x.tableName);
    } catch (e) {
        //
    } finally {
        if (requestSeq === tableRequestSeq) tableLoading.value = false;
    }
};

/** 加载当前表下列名选项 */
const loadColumnOptions = async (form: DbMaskColumnSaveForm, seq = editorSeq) => {
    const requestSeq = ++columnRequestSeq;
    if (!selectState.dbId || !form.dbName || !form.tableName) {
        columnLoading.value = false;
        return;
    }
    columnLoading.value = true;
    try {
        const res = await dbApi.columnMetadata.request({ id: selectState.dbId, db: form.dbName, tableName: form.tableName });
        if (seq !== editorSeq || requestSeq !== columnRequestSeq) return;
        columnOptions.value = res.map((x) => x.columnName);
    } catch (e) {
        //
    } finally {
        if (requestSeq === columnRequestSeq) columnLoading.value = false;
    }
};

/** 切换库后重置表/列及其选项，并预加载表名选项 */
const onSelectDb = (params: DbNodeParams, form: DbMaskColumnSaveForm) => {
    editorSeq++;
    // 标签业务身份只由真实树节点写入，选择器的外部回填不能反向覆盖它。
    form.instanceId = params.instanceId;
    form.dbCode = params.dbCode ?? '';
    form.dbName = params.db;
    selectState.nodeKey = undefined;
    selectState.nodeLabel = '';
    form.tableName = '';
    form.columnName = '';
    tableOptions.value = [];
    columnOptions.value = [];
    void loadTableOptions(form, editorSeq);
};

/** 切换表后重置列并预加载列名选项 */
const onTableChange = (form: DbMaskColumnSaveForm) => {
    editorSeq++;
    form.columnName = '';
    columnOptions.value = [];
    void loadColumnOptions(form, editorSeq);
};

const onOpened = openedWith(async (form) => {
    const seq = ++editorSeq;
    tableRequestSeq++;
    columnRequestSeq++;
    tableLoading.value = false;
    columnLoading.value = false;
    selectState.dbId = undefined;
    selectState.code = form.dbCode ?? '';
    selectState.instName = '';
    selectState.instanceId = form.instanceId;
    selectState.dbName = form.dbName ?? '';
    selectState.nodeKey = undefined;
    selectState.nodeLabel = '';
    tableOptions.value = [];
    columnOptions.value = [];

    // 新增态优先沿用列表页已选数据库，避免用户在同一棵树里重复选择。
    if (!props.data?.id) {
        selectState.dbId = props.initialDb?.dbId;
        selectState.code = props.initialDb?.code ?? form.dbCode ?? '';
        selectState.instName = props.initialDb?.instName ?? '';
        selectState.instanceId = props.initialDb?.instanceId;
        selectState.dbName = props.initialDb?.dbName ?? form.dbName ?? '';
        selectState.nodeKey = props.initialDb?.nodeKey;
        selectState.nodeLabel = selectState.dbName;
        form.dbCode = props.initialDb?.code ?? form.dbCode ?? '';
        if (form.dbName) {
            await loadTableOptions(form, seq);
        }
        return;
    }

    // 编辑态直接按稳定 code 回查资源记录，不再用实例 id + 库名做兼容解析。
    if (form.dbCode) {
        try {
            const res = await dbApi.dbs.request({ code: form.dbCode });
            if (seq !== editorSeq) return;
            const db = res.list?.[0];
            if (db) {
                selectState.dbId = db.id;
                selectState.code = db.code;
                selectState.instName = db.name;
                selectState.instanceId = db.instanceId;
                selectState.dbName = form.dbName ?? '';
                if (db.instanceCode) {
                    selectState.nodeKey = form.dbName
                        ? buildDbNodeKey(db.instanceCode, db.code, form.dbName)
                        : buildDbResourceNodeKey(db.instanceCode, db.code);
                    selectState.nodeLabel = form.dbName || db.name;
                }
            }
        } catch {
            // 路径是展示增强；保留已存 code 与表单身份，用户可重新选择。
        }
    }

    // 已选库/表时预加载表/列选项
    if (seq !== editorSeq) return;
    await loadTableOptions(form, seq);
    if (seq !== editorSeq) return;
    await loadColumnOptions(form, seq);
});

const btnOk = async () => {
    const reqForm = { ...requireForm() };
    // 豁免动作不携带规则/算法
    if (reqForm.action !== 1) {
        reqForm.ruleId = 0;
        reqForm.algorithm = '';
    }
    if (reqForm.id) {
        await dbMaskApi.updateMaskColumn.request(reqForm);
    } else {
        await dbMaskApi.saveMaskColumn.request(reqForm);
    }
};
</script>
