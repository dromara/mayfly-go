<template>
    <div class="h-full">
        <data-table ref="dataTableRef" :page-api="alertInhibitionApi.list" :search-items="searchItems" v-model:query-form="query" :columns="columns">
            <template #tableHeader>
                <el-button v-auth="'alert:inhibition:save'" type="primary" icon="plus" @click="onAdd">{{ $t('alert.addInhibition') }}</el-button>
            </template>

            <template #status="{ data }">
                <enum-tag :enums="AlertRuleStatusEnum" :value="data.status" />
            </template>

            <template #sourceMatch="{ data }">
                <LabelTags :labels="data.sourceMatch" />
            </template>

            <template #targetMatch="{ data }">
                <LabelTags :labels="data.targetMatch" />
            </template>

            <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
        </data-table>

        <auto-form-dialog
            v-model:visible="dialogVisible"
            :title="$t(editTitle)"
            :items="formItems"
            :data="editData"
            width="640px"
            :confirm-api="onConfirm"
            @opened="onOpened"
            @submitted="onSubmitted"
        >
            <template #sourceMatch="{ form }">
                <LabelAssociation v-model="form.sourceMatch" />
            </template>
            <template #targetMatch="{ form }">
                <LabelAssociation v-model="form.targetMatch" />
            </template>
            <template #equalLabels>
                <el-input v-model="equalLabelsText" :placeholder="$t('alert.equalLabelsPlaceholder')" />
            </template>
        </auto-form-dialog>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref, useTemplateRef, watch } from 'vue';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { AutoFormDialog, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { alertInhibitionApi } from '../api';
import { createAlertRowHandlers, createAlertStatusActions } from '../alertListActions';
import { AlertRuleStatusEnum } from '../enums';
import type { AlertInhibitionVO, AlertInhibitionForm } from '../types';
import LabelAssociation from '@/views/ops/label/components/LabelAssociation.vue';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { LabelTags } from '@/components/label-tags';
import { useLabelColors } from '@/hooks/useLabelFill';

// 加载标签颜色（抑制规则的 sourceMatch/targetMatch 已随列表返回，无需 fill）
useLabelColors();

const searchItems = computed(() => [
    SearchItem.input('name', 'alert.inhibitionName').withPlaceholder('common.keyword'),
    SearchItem.select('status', 'alert.status').withOptions(Object.values(AlertRuleStatusEnum).map((e) => ({ value: e.value, label: e.label }))),
]);

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');

const query = ref({
    name: '',
    status: undefined as number | undefined,
    pageNum: 1,
    pageSize: 0,
});

// ---- 表单配置 ----
const dialogVisible = ref(false);
const editTitle = ref('');
const editRow = ref<AlertInhibitionVO | null>(null);
const equalLabelsText = ref('');

const formItems = defineFormItems<AlertInhibitionForm>([
    { prop: 'name', label: 'alert.inhibitionName', required: true },
    {
        prop: 'sourceMatch',
        label: 'alert.sourceMatch',
        type: 'custom',
        required: true,
        tooltip: 'alert.sourceMatchTips',
    },
    {
        prop: 'targetMatch',
        label: 'alert.targetMatch',
        type: 'custom',
        required: true,
        tooltip: 'alert.targetMatchTips',
    },
    {
        prop: 'equalLabels',
        label: 'alert.equalLabels',
        type: 'custom',
        tooltip: 'alert.equalLabelsTips',
    },
    { prop: 'remark', label: 'alert.remark', type: 'textarea', rows: 3 },
]);

const defaultForm: AlertInhibitionForm = {
    name: '',
    status: 1,
    sourceMatch: '',
    targetMatch: '',
    equal: '',
    remark: '',
};

// 宿主内部表单在 @opened 接管（提交组装基于它）
const { onOpened, requireForm } = useAutoFormModel<AlertInhibitionForm>();

const editData = computed<AlertInhibitionForm>(() => {
    const row = editRow.value;
    if (!row) {
        return { ...defaultForm };
    }
    return {
        id: row.id,
        name: row.name,
        status: row.status,
        sourceMatch: row.sourceMatch || '',
        targetMatch: row.targetMatch || '',
        equal: row.equal || '',
        remark: row.remark || '',
    };
});

// 弹窗打开时解析 equal 标签为逗号分隔文本
watch(dialogVisible, (visible) => {
    if (visible) {
        const equal = editRow.value?.equal;
        if (equal) {
            try {
                const arr = JSON.parse(equal);
                equalLabelsText.value = Array.isArray(arr) ? arr.join(',') : equal;
            } catch {
                equalLabelsText.value = equal;
            }
        } else {
            equalLabelsText.value = '';
        }
    }
});

const onAdd = () => {
    editRow.value = null;
    editTitle.value = 'alert.addInhibition';
    dialogVisible.value = true;
};

const onEdit = (row: AlertInhibitionVO) => {
    editRow.value = row;
    editTitle.value = 'alert.editInhibition';
    dialogVisible.value = true;
};

const onConfirm = async () => {
    const form = requireForm();
    // 序列化 equal 标签（编辑态用逗号分隔文本承载，存储为 JSON 数组）
    const equalArr = equalLabelsText.value
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
    form.equal = equalArr.length ? JSON.stringify(equalArr) : '[]';
    await alertInhibitionApi.save.request(form);
};

const onSubmitted = () => {
    void dataTableRef.value?.search();
};

const { onToggleStatus, onDelete } = createAlertRowHandlers<AlertInhibitionVO>({
    changeStatus: (params) => alertInhibitionApi.changeStatus.request(params),
    remove: (params) => alertInhibitionApi.del.request(params),
    refresh: () => void dataTableRef.value?.search(),
});

const columns = [
    TableColumn.new('name', 'alert.inhibitionName'),
    TableColumn.new('sourceMatch', 'alert.sourceMatch').isSlot().setMinWidth(160),
    TableColumn.new('targetMatch', 'alert.targetMatch').isSlot().setMinWidth(160),
    TableColumn.new('equal', 'alert.equalLabels'),
    TableColumn.new('status', 'alert.status').isSlot().alignCenter(),
    TableColumn.new('remark', 'alert.remark'),
    TableColumn.new('action', 'common.operation')
        .setActions<AlertInhibitionVO>(
            createAlertStatusActions<AlertInhibitionVO>({
                savePerm: 'alert:inhibition:save',
                delPerm: 'alert:inhibition:del',
                onEdit,
                onToggleStatus,
                onDelete,
            })
        )
        .fixedRight()
        .alignCenter(),
];
</script>
