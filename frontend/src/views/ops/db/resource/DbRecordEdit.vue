<template>
    <auto-form-drawer
        v-model:visible="visible"
        :title="title"
        :items="items"
        :data="record"
        size="46%"
        :confirm-api="saveRecord"
        @submitted="emit('saved')"
    >
        <!-- 凭证选项带名称/用户名/密文类型富信息（与实例编辑同形），纯文字下拉认不出选的是哪个账号 -->
        <template #authCertName="{ form: f }">
            <el-select
                v-model="f.authCertName"
                filterable
                class="w-full"
                :loading="loadingCerts"
                :placeholder="$t('common.pleaseSelect', { label: $t('db.acName') })"
                @change="onCertChange(f)"
            >
                <el-option v-for="c in authCerts" :key="c.name" :label="c.username ? `${c.name} · ${c.username}` : c.name" :value="c.name">
                    {{ c.name }}
                    <el-divider direction="vertical" border-style="dashed" />
                    {{ c.username }}
                    <el-divider direction="vertical" border-style="dashed" />
                    <EnumTag :value="c.ciphertextType" :enums="AuthCertCiphertextTypeEnum" />
                </el-option>
            </el-select>
        </template>

        <!-- 指定库名多选：只有「指定库名」且已选凭证时才有意义（实时获库由后端每次扫） -->
        <template #database="{ form: f }">
            <el-select
                :model-value="databaseNames(f.database)"
                multiple
                filterable
                clearable
                collapse-tags
                collapse-tags-tooltip
                allow-create
                class="w-full"
                :loading="loadingNames"
                :disabled="f.getDatabaseMode !== DbGetDbNamesMode.Assign.value || !f.authCertName"
                :placeholder="$t('db.selectDbPlacehoder')"
                @update:model-value="(v: string[]) => (f.database = v.join(' '))"
                @visible-change="(val: boolean) => val && loadNames(f.authCertName)"
            >
                <template #header>
                    <el-checkbox :model-value="isAllChecked(f)" :indeterminate="isIndeterminate(f)" @change="onCheckAll(!isAllChecked(f), f)">
                        {{ $t('db.allSelect') }}
                    </el-checkbox>
                </template>
                <el-option v-for="name in dbNames" :key="name" :label="name" :value="name" />
            </el-select>
        </template>
    </auto-form-drawer>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { AuthCertCiphertextTypeEnum } from '@/views/ops/tag/enums';
import { resourceAuthCertApi } from '@/views/ops/tag/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { fetchAllPages } from '@/common/utils/pageFetch';
import { dbApi } from '../api';
import { DbGetDbNamesMode } from '../enums';
import type { Db, DbForm } from '../types';
import type { ResourceAuthCert } from '@/types/common';

/**
 * 库记录编辑（实例下的「数据库」记录：用哪个凭证连、库名怎么取）
 *
 * 表单声明与提交都走 dbApi.saveDb（后端按 code 是否为空判新增/更新，`instanceCode` 必传）。
 * 库名候选统一取 `GET /instances/databases/{ac}`：后端由凭证反查实例，前端不再拼连接参数，
 * 少一份会漂移的入参真源。
 */
const props = defineProps<{
    /** 所属数据库实例 code（t_resource.code） */
    instanceCode: string;
    /** 编辑目标；null/undefined 表示新增 */
    record?: Partial<Db> | null;
}>();

const visible = defineModel<boolean>('visible', { default: false });

const emit = defineEmits<{ saved: [] }>();

const { t } = useI18n();

const title = computed(() => (props.record?.code ? t('db.editDbTitle') : t('db.addDbTitle')));

const authCerts = ref<ResourceAuthCert[]>([]);
const dbNames = ref<string[]>([]);
const loadingCerts = ref(false);
const loadingNames = ref(false);

/** 表单里的 database 是空格分隔串（与后端存储一致），选择器要数组 */
const databaseNames = (value?: string | null): string[] => (value ?? '').split(' ').filter(Boolean);

const items = defineFormItems<DbForm>([
    { prop: 'name', label: 'common.name', required: true },
    { prop: 'authCertName', label: 'db.acName', required: true },
    {
        prop: 'getDatabaseMode',
        label: 'db.getDbMode',
        type: 'enum',
        enums: DbGetDbNamesMode,
        required: true,
        defaultValue: DbGetDbNamesMode.Auto.value,
        // 切回实时获库时已选库名不再成立
        onChange: (_value, form) => {
            if (form.getDatabaseMode !== DbGetDbNamesMode.Assign.value) {
                form.database = '';
            }
        },
    },
    { prop: 'database', label: 'DB' },
    { prop: 'remark', label: 'common.remark', type: 'textarea', rows: 2 },
]);

// 请求序号：快速开关抽屉/切换凭证时丢弃迟到响应，避免旧候选回写
let certsSeq = 0;
let namesSeq = 0;

const loadCerts = async () => {
    const seq = ++certsSeq;
    loadingCerts.value = true;
    try {
        const certs = await fetchAllPages<ResourceAuthCert>(
            (pageNum, pageSize) => resourceAuthCertApi.listByQuery.request({
                resourceCode: props.instanceCode,
                resourceType: TagResourceTypeEnum.DbInstance.value,
                pageNum,
                pageSize,
            }),
            100,
        );
        if (seq === certsSeq) {
            authCerts.value = certs;
        }
    } catch {
        // 凭证加载失败由请求层 toast；清空候选避免展示上一个实例的残留凭证
        if (seq === certsSeq) {
            authCerts.value = [];
        }
    } finally {
        if (seq === certsSeq) {
            loadingCerts.value = false;
        }
    }
};

const loadNames = async (authCertName?: string) => {
    if (!authCertName || dbNames.value.length || loadingNames.value) {
        return;
    }
    const seq = ++namesSeq;
    loadingNames.value = true;
    try {
        const names = (await dbApi.getDbNamesByAc.request({ authCertName })) ?? [];
        if (seq === namesSeq) {
            dbNames.value = names;
        }
    } catch {
        // 失败由请求层 toast；候选留空，用户可重开下拉重试（失败被吞避免未处理的 Promise rejection）
        if (seq === namesSeq) {
            dbNames.value = [];
        }
    } finally {
        if (seq === namesSeq) {
            loadingNames.value = false;
        }
    }
};

/** 换凭证后原库名可能不属于新凭证，清空候选与已选，避免提交出一串连不上的库名 */
const onCertChange = (form: DbForm) => {
    // 作废进行中的旧凭证请求，并解除 loading 占用以便立即发起新请求
    namesSeq++;
    loadingNames.value = false;
    dbNames.value = [];
    form.database = '';
    void loadNames(form.authCertName);
};

const isAllChecked = (form: DbForm): boolean => {
    const selected = databaseNames(form.database);
    return dbNames.value.length > 0 && dbNames.value.every((name) => selected.includes(name));
};

const isIndeterminate = (form: DbForm): boolean => {
    const selected = databaseNames(form.database);
    const hit = dbNames.value.filter((name) => selected.includes(name)).length;
    return hit > 0 && hit < dbNames.value.length;
};

const onCheckAll = (checked: boolean, form: DbForm) => {
    form.database = checked ? [...dbNames.value].join(' ') : '';
};

const saveRecord = async (form: DbForm) => {
    const mode = form.getDatabaseMode ?? DbGetDbNamesMode.Auto.value;
    await dbApi.saveDb.request({
        ...form,
        code: props.record?.code ?? '',
        instanceCode: props.instanceCode,
        // 实时获库不存库名清单，存了也不会被读（后端每次现扫），清掉避免两处事实
        database: mode === DbGetDbNamesMode.Assign.value ? (form.database ?? '') : '',
    });
};

// 与库管理抽屉同理：浮层挂载即打开，@opened 不保证触发，故订阅可见性。
// 每次打开重取凭证（凭证可能在别处增删），库名候选等下拉展开时按需取
watch(
    visible,
    async (open) => {
        if (!open) {
            // 关闭时作废在飞请求并清空候选，避免重开后闪现旧数据
            namesSeq++;
            loadingNames.value = false;
            dbNames.value = [];
            return;
        }
        namesSeq++;
        loadingNames.value = false;
        dbNames.value = [];
        await loadCerts();
        if (props.record?.authCertName) {
            void loadNames(props.record.authCertName);
        }
    },
    { immediate: true }
);
</script>
