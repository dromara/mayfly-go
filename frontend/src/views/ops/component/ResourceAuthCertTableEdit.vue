<template>
    <div class="auth-cert-manage h-[200px]">
        <data-table
            :data="rows"
            :columns="columns"
            :pageable="false"
            :card="false"
            :tool-button="false"
            :search-items="[]"
            size="small"
            stripe
        >
            <template #tableHeader>
                <el-button v-auth="'authcert:save'" type="primary" circle size="small" icon="Plus" @click="edit(null)"> </el-button>
            </template>
            <template #username="{ data }">
                {{ usernameOf(data) }}
            </template>
            <template #ciphertextType="{ data }">
                <EnumTag :value="data.ciphertextType" :enums="AuthCertCiphertextTypeEnum" />
            </template>
            <template #type="{ data }">
                <EnumTag :value="data.type" :enums="AuthCertTypeEnum" />
            </template>
        </data-table>

        <ResourceAuthCertEdit
            v-model:visible="state.dvisible"
            :auth-cert="state.form"
            :resource-type="props.resourceType"
            @confirm="btnOk"
            @cancel="cancelEdit"
            :disable-type="[AuthCertTypeEnum.Public.value]"
            :disable-ciphertext-type="props.disableCiphertextType"
        />
    </div>
</template>

<script lang="ts" setup>
import DataTable from '@/components/data-table/DataTable.vue';
import { TableColumn, toTableRows } from '@/components/data-table';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { Msg } from '@/hooks/useI18n';
import { fetchAllPages } from '@/common/utils/pageFetch';
import { computed, onMounted, reactive } from 'vue';
import { resourceAuthCertApi } from '../tag/api';
import { authCertUsername, refreshPublicAuthCerts } from '../tag/authCertDisplay';
import { AuthCertCiphertextTypeEnum, AuthCertTypeEnum } from '../tag/enums';
import ResourceAuthCertEdit from './ResourceAuthCertEdit.vue';
import type { ResourceAuthCert } from '@/types/common';

const props = defineProps({
    resourceType: { type: [Number, String] },
    resourceCode: { type: String },
    disableCiphertextType: {
        type: Array,
    },
    testConnBtnLoading: { type: Boolean },
});

const authCerts = defineModel<ResourceAuthCert[]>('modelValue', { required: true, default: () => [] });
const emit = defineEmits<{ testConn: [row: ResourceAuthCert] }>();

const state = reactive({
    dvisible: false,
    form: null as Partial<ResourceAuthCert> | null,
    idx: -1,
});

/** DataTable 静态数据入参（保持响应式：authCerts 变化时重算行数据；行形状桥接只走 toTableRows） */
const rows = computed(() => toTableRows(authCerts.value));

const idxOf = (row: ResourceAuthCert) => authCerts.value.indexOf(row);

/** 公共引用行的 username 存的是被引用公共凭证编码，展示时按共享索引翻译为可读用户名 */
const usernameOf = (cert: ResourceAuthCert) => authCertUsername(cert) || '-';

const columns = [
    // 操作列居右与全站列表同位；纯图标格需求宽很小，但无弹性列时 DataTable 退回全员均摊，
    // 会把操作列撑成大片空白——备注列声明弹性，富余空间集中给它，其余列贴内容
    TableColumn.new('action', 'common.operation')
        .alignCenter()
        .setActions<ResourceAuthCert>([
            {
                key: 'edit',
                label: 'common.edit',
                icon: 'edit',
                iconOnly: true,
                perm: 'authcert:save',
                onClick: (row) => edit(row, idxOf(row)),
            },
            {
                key: 'del',
                label: 'common.delete',
                icon: 'delete',
                iconOnly: true,
                type: 'danger',
                perm: 'authcert:del',
                onClick: (row) => deleteRow(idxOf(row)),
            },
            {
                key: 'testConn',
                label: 'ac.testConn',
                icon: 'Link',
                iconOnly: true,
                loading: (row) => !!props.testConnBtnLoading && idxOf(row) === state.idx,
                disabled: () => !!props.testConnBtnLoading,
                onClick: (row) => testConn(row, idxOf(row)),
            },
        ]),
    TableColumn.new('username', 'common.username')
        .isSlot()
        .setSlotText<ResourceAuthCert>((row) => usernameOf(row)),
    TableColumn.new('ciphertextType', 'ac.ciphertextType')
        .isSlot('ciphertextType')
        .setSlotText<ResourceAuthCert>((row) => String(row.ciphertextType ?? '')),
    TableColumn.new('type', 'ac.credentialType')
        .isSlot('type')
        .setSlotText<ResourceAuthCert>((row) => String(row.type ?? '')),
    TableColumn.new('remark', 'common.remark').setFlexible(),
];

onMounted(() => {
    // 失败由统一请求层 toast；避免 onMounted 里产生未处理 Promise rejection
    void getAuthCerts().catch(() => undefined);
    void refreshPublicAuthCerts();
});

const getAuthCerts = async () => {
    if (!props.resourceCode || !props.resourceType) {
        return;
    }
    // 循环翻页取全：保存时凭证列表以本页为准，截断等于把其余凭证从资源上摘掉
    const all = await fetchAllPages<ResourceAuthCert>(
        (pageNum, pageSize) => resourceAuthCertApi.listByQuery.request({
            resourceCode: props.resourceCode,
            resourceType: props.resourceType as number,
            pageNum,
            pageSize,
        }),
        100,
    );
    // 接口按最新在前返回，表格按录入顺序展示
    authCerts.value = all.reverse();
};

const testConn = async (row: ResourceAuthCert, idx: number) => {
    state.idx = idx;
    emit('testConn', row);
};

const edit = (form: ResourceAuthCert | null, idx = -1) => {
    state.idx = idx;
    if (form) {
        state.form = form;
    } else {
        state.form = { ciphertextType: AuthCertCiphertextTypeEnum.Password.value, type: AuthCertTypeEnum.Private.value, extra: {} };
    }
    state.dvisible = true;
};

const deleteRow = (idx: number) => {
    if (idx < 0) {
        return;
    }
    authCerts.value = authCerts.value.filter((_, i) => i !== idx);
};

const cancelEdit = () => {
    state.dvisible = false;
};

const btnOk = async (authCert: ResourceAuthCert) => {
    const isEdit = authCert.id;

    if (isEdit || state.idx >= 0) {
        authCerts.value = authCerts.value.map((item, i) => (i === state.idx ? authCert : item));
        cancelEdit();
        return;
    }

    // 空用户名（如纯密码凭证）不视为重名，否则无法在同一资源下录入多条无用户名凭证
    if (authCert.username && authCerts.value.filter((x: ResourceAuthCert) => x.username == authCert.username).length > 0) {
        Msg.error('ac.usernameExist');
        return;
    }

    authCerts.value = [...authCerts.value, authCert];
    cancelEdit();
};
</script>
