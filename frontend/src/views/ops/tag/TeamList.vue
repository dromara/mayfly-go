<template>
    <div class="h-full">
        <data-table
            ref="dataTableRef"
            :page-api="tagApi.getTeams"
            :search-items="searchItems"
            v-model:query-form="query"
            :show-selection="true"
            v-model:selection-data="selectionData"
            :columns="columns"
        >
            <template #tableHeader>
                <el-button v-auth="'team:save'" type="primary" icon="plus" @click="onShowSaveTeamDialog(null)">{{ $t('common.create') }}</el-button>
                <el-button v-auth="'team:del'" :disabled="selectionData.length < 1" @click="onDeleteTeam()" type="danger" icon="delete">
                    {{ $t('common.delete') }}
                </el-button>
            </template>

            <template #tags="{ data }">
                <TagCodePath :path="data.tags" />
            </template>

            <template #validityDate="{ data }"> {{ formatValidity(data) }} </template>

            <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
        </data-table>

        <auto-form-drawer
            v-model:visible="addTeamDialog.visible"
            :title="addTeamDialog.title"
            :items="items"
            :data="addTeamDialog.form"
            size="40%"
            fill-body
            :confirm-api="onSaveTeam"
            @opened="onTeamFormOpened"
            @submitted="onTeamSaved"
            @cancel="onCancelSaveTeam"
        >
            <!-- 分配标签（TagTreeCheck 自定义控件走插槽；空串表示不按类型过滤，展示账号可见的完整标签树含资源路径） -->
            <template #codePaths="{ form }">
                <TagTreeCheck fill v-model="form.codePaths" :tag-type="''" />
            </template>
        </auto-form-drawer>

        <el-dialog @open="setMemebers" width="50%" :title="showMemDialog.title" v-model="showMemDialog.visible">
            <data-table
                ref="showMemDataTableRef"
                :page-api="tagApi.getTeamMem"
                :lazy="true"
                :search-items="showMemDialog.searchItems"
                v-model:query-form="showMemDialog.query"
                :columns="showMemDialog.columns"
                :card="false"
            >
                <template #tableHeader>
                    <el-button v-auth="'team:member:save'" @click="onShowAddMemberDialog()" type="primary" icon="plus">{{ $t('common.add') }}</el-button>
                </template>

                <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
            </data-table>

            <el-dialog width="400px" :title="$t('team.addMember')" :before-close="onCancelAddMember" v-model="showMemDialog.addVisible" append-to-body>
                <el-form :model="showMemDialog.memForm" label-width="auto">
                    <AccountSelectFormItem v-model="showMemDialog.memForm.accountIds" multiple focus />
                </el-form>
                <template #footer>
                    <el-button @click="onCancelAddMember()">{{ $t('common.cancel') }}</el-button>
                    <el-button @click="onAddMember" type="primary" :loading="addMemberSaving">{{ $t('common.confirm') }}</el-button>
                </template>
            </el-dialog>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import AccountSelectFormItem from '@/views/system/account/components/AccountSelectFormItem.vue';
import { reactive, ref, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { TagCodePath, TagTreeCheck } from '@/views/ops/component/ui';
import { tagApi } from './api';
import type { Team, TeamMember } from './types';

/** 团队编辑表单类型 */
interface TeamForm extends Partial<Team> {
    id?: number;
    validityDate?: string[];
    codePaths?: string[];
}

/** 团队成员表单类型 */
interface TeamMemberForm {
    accountIds?: number[];
    teamId?: number | null;
}

const { t } = useI18n();

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');
const showMemDataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('showMemDataTableRef');

/** 团队编辑表单声明（defineFormItems<TeamForm>，渲染 + 校验唯一数据源；codePaths 走插槽承载 TagTreeCheck） */
const items = defineFormItems<TeamForm>([
    {
        prop: 'name',
        label: 'common.name',
        required: true,
        disabled: (f) => (f.id ?? 0) > 0,
        // 长度上限与后端 dto.SaveTeam 校验一致，避免输入超长后提交才报错
        props: { maxlength: 36, showWordLimit: true },
    },
    {
        prop: 'validityDate',
        label: 'team.validity',
        type: 'date',
        // 非必填：留空表示长期有效（与后端 NULL 有效期语义一致）
        // datetimerange 等范围选择器属性经 props 透传覆盖默认 date 类型
        props: {
            type: 'datetimerange',
            startPlaceholder: t('team.effectiveStartTime'),
            endPlaceholder: t('team.effectiveEndTime'),
            format: 'YYYY-MM-DD HH:mm:ss',
            valueFormat: 'YYYY-MM-DD HH:mm:ss',
            dateFormat: 'YYYY-MM-DD',
            timeFormat: 'HH:mm:ss',
        },
    },
    { prop: 'remark', label: 'common.remark', props: { maxlength: 255, showWordLimit: true } },
    { prop: 'codePaths', label: 'common.tag', type: 'custom', fill: true },
]);

const searchItems = [SearchItem.input('name', 'common.name')];
const columns = [
    TableColumn.new('name', 'common.name'),
    TableColumn.new('tags', 'team.allocateTag').isSlot(),
    TableColumn.new('validityDate', 'team.validity').isSlot('validityDate').setMinWidth(310),
    TableColumn.new('remark', 'common.remark'),
    TableColumn.new('creator', 'common.creator'),
    TableColumn.new('createTime', 'common.createTime').isTime(),
    TableColumn.new('modifier', 'common.modifier'),
    TableColumn.new('updateTime', 'common.updateTime').isTime(),
    TableColumn.new('action', 'common.operation')
        .setActions<Team>([
            { key: 'member', label: 'team.member', type: 'primary', onClick: (row) => onShowMembers(row) },
            { key: 'edit', label: 'common.edit', type: 'warning', perm: 'team:save', onClick: (row) => onShowSaveTeamDialog(row) },
        ])
        .fixedRight()
        .noShowOverflowTooltip()
        .alignCenter(),
];

/** 团队表单初值（新增与取消编辑均回到该形状） */
const initialTeamForm: TeamForm = { id: 0, name: '', validityDate: ['', ''], validityStartDate: '', validityEndDate: '', remark: '', codePaths: [] };

/** 团队成员表单初值（teamId 按当前团队覆写） */
const initialMemberForm: TeamMemberForm = { accountIds: [], teamId: 0 };

const state = reactive({
    addTeamDialog: {
        title: '',
        visible: false,
        form: { ...initialTeamForm },
    },
    query: {
        pageNum: 1,
        pageSize: 0,
        name: null,
    },
    selectionData: [],
    showMemDialog: {
        searchItems: [SearchItem.input('username', 'common.username').withSpan(2)],
        columns: [
            TableColumn.new('name', 'team.accountName'),
            TableColumn.new('username', 'common.username'),
            TableColumn.new('createTime', 'team.joinTime').isTime(),
            TableColumn.new('creator', 'team.assigner'),
            TableColumn.new('action', 'common.operation')
                .setActions<TeamMember>([
                    {
                        key: 'remove',
                        label: 'common.delete',
                        type: 'danger',
                        icon: 'delete',
                        iconOnly: true,
                        perm: 'team:member:del',
                        onClick: (row) => onDeleteMember(row),
                    },
                ])
                .fixedRight()
                .alignCenter(),
        ],
        visible: false,
        query: {
            pageSize: 10,
            pageNum: 1,
            teamId: null as number | null,
            username: null,
        },
        title: '',
        addVisible: false,
        memForm: { ...initialMemberForm, accountIds: [] },
    },
});

const { query, addTeamDialog, selectionData, showMemDialog } = toRefs(state);

const addMemberSaving = ref(false);

const search = () => {
    void dataTableRef.value?.search();
};

/** 有效期展示：两端都空即长期有效（后端 NULL 语义），单端缺失用 '-' 占位 */
const formatValidity = (row: { validityStartDate?: string | null; validityEndDate?: string | null }): string => {
    const start = formatDate(row.validityStartDate ?? undefined);
    const end = formatDate(row.validityEndDate ?? undefined);
    if (!start && !end) {
        return t('team.longTermValid');
    }
    return `${start || '-'} ~ ${end || '-'}`;
};

const onShowSaveTeamDialog = (data: Team | null) => {
    if (data) {
        state.addTeamDialog.title = useI18nEditTitle('team.team');
        state.addTeamDialog.form = {
            id: data.id,
            name: data.name,
            validityDate: [data.validityStartDate || '', data.validityEndDate || ''],
            validityStartDate: '',
            validityEndDate: '',
            remark: data.remark,
            codePaths: data.tags?.map((tag) => tag.codePath) || [],
        };
    } else {
        state.addTeamDialog.title = useI18nCreateTitle('team.team');
        let end = new Date();
        end.setFullYear(end.getFullYear() + 10);
        state.addTeamDialog.form = {
            id: 0,
            name: '',
            validityDate: [formatDate(new Date()), formatDate(end)],
            validityStartDate: '',
            validityEndDate: '',
            remark: '',
            codePaths: [],
        };
    }

    state.addTeamDialog.visible = true;
};

// 宿主抽屉的内部表单在 @opened 接管（有效期区间拆分为起止字段后提交）
const { onOpened: onTeamFormOpened, requireForm } = useAutoFormModel<TeamForm>();

// confirmApi 提交动作：组装有效期后走统一提交；成功提示与关闭抽屉由组件内置逻辑处理
const onSaveTeam = async () => {
    const form = requireForm();
    form.validityStartDate = formatDate(form.validityDate?.[0]);
    form.validityEndDate = formatDate(form.validityDate?.[1]);
    await tagApi.saveTeam.request(form);
};

// 保存成功后刷新列表并关闭抽屉
const onTeamSaved = () => {
    search();
    onCancelSaveTeam();
};

const onCancelSaveTeam = () => {
    state.addTeamDialog.visible = false;
};

const onDeleteTeam = async () => {
    if (!(await useI18nDeleteConfirm(state.selectionData.map((x: Team) => x.name).join('、')))) {
        return;
    }
    try {
        await tagApi.delTeam.request({ id: state.selectionData.map((x: Team) => x.id).join(',') });
        Msg.deleteSuccess();
        search();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

/********** 团队成员相关 ***********/

const onShowMembers = (team: Team) => {
    state.showMemDialog.query.teamId = team.id;
    // 每次打开重置筛选与页码，避免沿用上一个团队的搜索条件
    state.showMemDialog.query.username = null;
    state.showMemDialog.query.pageNum = 1;
    state.showMemDialog.title = t('team.teamMember', { teamName: team.name });
    state.showMemDialog.visible = true;
};

const onDeleteMember = async (data: TeamMember) => {
    if (!(await useI18nDeleteConfirm(data.username || data.name || String(data.accountId)))) {
        return;
    }
    try {
        await tagApi.delTeamMem.request({ teamId: data.teamId, accountId: data.accountId });
        Msg.deleteSuccess();
        // 重新赋值成员列表
        setMemebers();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};

/**
 * 设置成员列表信息
 */
const setMemebers = () => {
    void showMemDataTableRef.value?.search();
};

const onShowAddMemberDialog = () => {
    state.showMemDialog.memForm = { ...initialMemberForm, accountIds: [], teamId: state.showMemDialog.query.teamId };
    state.showMemDialog.addVisible = true;
};

const onAddMember = async () => {
    if (addMemberSaving.value) {
        return;
    }
    const memForm = state.showMemDialog.memForm;
    if (!memForm.accountIds?.length) {
        Msg.warning(t('team.selectAccountTips'));
        return;
    }
    memForm.teamId = state.showMemDialog.query.teamId;
    addMemberSaving.value = true;
    try {
        await tagApi.saveTeamMem.request({ teamId: memForm.teamId, accountIds: memForm.accountIds });
        Msg.saveSuccess();
        setMemebers();
        onCancelAddMember();
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        addMemberSaving.value = false;
    }
};

const onCancelAddMember = () => {
    state.showMemDialog.memForm = { ...initialMemberForm, accountIds: [] };
    state.showMemDialog.addVisible = false;
};
</script>
