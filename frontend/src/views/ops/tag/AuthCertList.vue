<template>
    <div class="h-full">
        <data-table
            ref="dataTableRef"
            :page-api="resourceAuthCertApi.listByQuery"
            :search-items="state.searchItems"
            v-model:query-form="query"
            :columns="state.columns"
        >
            <template #tableHeader>
                <el-button v-auth="'authcert:save'" type="primary" icon="plus" @click="onEdit(false)">{{ $t('common.create') }}</el-button>
            </template>

            <template #username="{ data }">
                {{ usernameOf(data) }}
            </template>

            <template #resourceCode="{ data }">
                <SvgIcon
                    v-if="resourceTypeOf(data)?.extra?.icon"
                    :name="resourceTypeOf(data)?.extra?.icon"
                    :color="resourceTypeOf(data)?.extra?.iconColor"
                />
                {{ data.resourceCode }}
            </template>

            <!-- 行内操作由表格统一渲染（见 columns 里的 setActions），列宽与按钮同源 -->
        </data-table>

        <ResourceAuthCertEdit
            :title="editor.title"
            v-model:visible="editor.visible"
            :auth-cert="editor.authcert"
            :confirm-loading="editor.saving"
            @confirm="onConfirmSave"
            @cancel="editor.authcert = null"
            :disable-type="state.disableAuthCertType"
            :disable-ciphertext-type="state.disableAuthCertCiphertextType"
            :resource-edit="false"
        />
    </div>
</template>

<script lang="ts" setup>
import { ResourceTypeEnum, TagResourceTypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { TableColumn } from '@/components/data-table';
import DataTable from '@/components/data-table/DataTable.vue';
import { SearchItem } from '@/components/data-table/SearchForm';
import SvgIcon from '@/components/svg-icon/index.vue';
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import { onMounted, reactive, toRefs, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import { ResourceAuthCertEdit } from '@/views/ops/component/ui';
import { resourceAuthCertApi } from './api';
import { authCertDisplayName, authCertUsername, refreshPublicAuthCerts } from './authCertDisplay';
import { AuthCertCiphertextTypeEnum, AuthCertTypeEnum } from './enums';
import type { ResourceAuthCert } from '@/types/common';

const dataTableRef = useTemplateRef<InstanceType<typeof DataTable>>('dataTableRef');
const { t } = useI18n();
/** 公共引用行的 username 存的是被引用公共凭证编码，展示时按共享索引翻译为可读用户名 */
const usernameOf = (cert: ResourceAuthCert) => authCertUsername(cert) || '-';
/** 凭证归属资源的类型枚举：资源编号列用它取图标与配色，未知类型不渲染图标 */
const resourceTypeOf = (cert: ResourceAuthCert) => EnumValue.getEnumByValue(TagResourceTypeEnum, cert.resourceType);

const state = reactive({
    query: {
        pageNum: 1,
        pageSize: 0,
        resourceCode: null,
        resourceType: null,
        type: null,
        ciphertextType: null,
    },
    searchItems: [
        SearchItem.input('resourceCode', 'ac.resourceCode'),
        SearchItem.select('resourceType', 'ac.resourceType').withEnum(ResourceTypeEnum),
        SearchItem.select('type', 'ac.credentialType').withEnum(AuthCertTypeEnum),
        SearchItem.select('ciphertextType', 'ac.ciphertextType').withEnum(AuthCertCiphertextTypeEnum),
    ],
    columns: [
        TableColumn.new('type', 'ac.credentialType').typeTag(AuthCertTypeEnum),
        TableColumn.new('username', 'common.username')
            .isSlot()
            .setSlotText<ResourceAuthCert>((row) => usernameOf(row)),
        TableColumn.new('ciphertextType', 'ac.ciphertextType').typeTag(AuthCertCiphertextTypeEnum),
        TableColumn.new('resourceCode', 'ac.resourceCode').isSlot(),
        TableColumn.new('remark', 'common.remark'),
        TableColumn.new('creator', 'common.creator'),
        TableColumn.new('createTime', 'common.createTime').isTime(),
        TableColumn.new('modifier', 'common.modifier'),
        TableColumn.new('updateTime', 'common.updateTime').isTime(),
        TableColumn.new('action', 'common.operation')
            .fixedRight()
            .setActions<ResourceAuthCert>([
                { key: 'edit', label: 'common.edit', type: 'primary', perm: 'authcert:save', onClick: (row) => onEdit(row) },
                { key: 'del', label: 'common.delete', type: 'danger', perm: 'authcert:del', onClick: (row) => onDeleteAc(row) },
            ])
            .alignCenter(),
    ],
    editor: {
        title: '',
        visible: false,
        saving: false,
        authcert: null as Partial<ResourceAuthCert> | null,
    },
    disableAuthCertType: [] as number[],
    disableAuthCertCiphertextType: [] as number[],
});

const { query, editor } = toRefs(state);

onMounted(() => {
    void refreshPublicAuthCerts();
});

const search = () => {
    void dataTableRef.value?.search();
};

const onEdit = (data: ResourceAuthCert | false) => {
    state.disableAuthCertType = [];
    state.disableAuthCertCiphertextType = [];
    if (data) {
        state.editor.title = useI18nEditTitle('ac.ac');
        state.editor.authcert = data;
        //  如果数据为公共授权凭证，则不允许修改凭证类型
        if (data.type == AuthCertTypeEnum.Public.value) {
            state.disableAuthCertType = [AuthCertTypeEnum.Private.value, AuthCertTypeEnum.PrivateDefault.value, AuthCertTypeEnum.Privileged.value];
            state.disableAuthCertCiphertextType = [AuthCertCiphertextTypeEnum.Public.value];
        } else {
            // 如果非公共凭证，也无法修改为公共凭证
            state.disableAuthCertType = [AuthCertTypeEnum.Public.value];
        }
    } else {
        state.editor.title = useI18nCreateTitle('ac.ac');
        // 凭证页只新建公共凭证；资源私有凭证在资源编辑页签发
        state.disableAuthCertType = [
            AuthCertTypeEnum.Private.value,
            AuthCertTypeEnum.PrivateDefault.value,
            AuthCertTypeEnum.Privileged.value,
        ];
        state.editor.authcert = {
            type: AuthCertTypeEnum.Public.value,
            ciphertextType: AuthCertCiphertextTypeEnum.Password.value,
            extra: {},
        };
    }

    state.editor.visible = true;
};

const onConfirmSave = async (authCert: ResourceAuthCert) => {
    if (state.editor.saving) {
        return;
    }
    state.editor.saving = true;
    try {
        await resourceAuthCertApi.save.request(authCert);
        Msg.saveSuccess();
        state.editor.visible = false;
        void refreshPublicAuthCerts();
        search();
    } catch {
        // 失败提示由请求层统一弹出：保留弹窗让用户修正后重试，不让拒绝冒泡成未处理异常
    } finally {
        state.editor.saving = false;
    }
};

const onDeleteAc = async (data: ResourceAuthCert) => {
    if (!(await useI18nDeleteConfirm(authCertDisplayName(data) || t('ac.ac')))) {
        return;
    }
    try {
        await resourceAuthCertApi.delete.request({ id: data.id });
        Msg.deleteSuccess();
        void refreshPublicAuthCerts();
        search();
    } catch {
        // 失败提示由请求层统一弹出
    }
};
</script>
