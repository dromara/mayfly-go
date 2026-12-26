<template>
    <el-form-item :label="displayLabel">
        <el-select
            class="w-full"
            remote
            :remote-method="getAccount"
            :loading="loading"
            v-model="accountId"
            filterable
            :placeholder="$t('system.account.accountSearchPlaceholder')"
            v-bind="$attrs"
            :ref="focusSelect"
        >
            <el-option v-for="item in accountOptions" :key="item.id" :label="`${item.username} [${item.name}]`" :value="item.id"> </el-option>
        </el-select>
    </el-form-item>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useFocusSelect } from '@/hooks/useFocusSelect';
import { accountApi } from '../../api';
import type { Account } from '../../types';

const props = defineProps({
    // 是否获取焦点
    focus: {
        type: Boolean,
        default: false,
    },
    // 未显式传入时默认显示「账号」；传空串表示不要 label
    label: {
        type: String,
        default: undefined,
    },
});

const { t } = useI18n();

const displayLabel = computed(() => props.label ?? t('common.account'));

const focusSelect = useFocusSelect(() => props.focus);

const accountId = defineModel<number | number[] | null>('modelValue');

const accounts = ref<Account[]>([]);
const loading = ref(false);
let accountReqSeq = 0;

/** 已选账号 id（统一成数组，兼容单选/多选两种绑定形态） */
const selectedIds = computed<number[]>(() => {
    const value = accountId.value;
    const raw = Array.isArray(value) ? value : [value];
    return raw.map((item) => Number(item)).filter((id) => Number.isFinite(id) && id > 0);
});

/**
 * 账号信息缓存：远程搜索只保留最近一次结果，切换搜索词或外部回填后仍要能回显已选项的用户名，
 * 故所有返回的账号都按 id 缓存，下拉选项由「已选缓存 + 当前搜索结果」合并而来
 */
const accountCache = ref(new Map<number, Account>());

const rememberAccounts = (list: Account[]) => {
    if (!list.length) {
        return;
    }
    const next = new Map(accountCache.value);
    for (const item of list) {
        const id = Number(item?.id);
        if (Number.isFinite(id) && id > 0) {
            next.set(id, item);
        }
    }
    accountCache.value = next;
};

const accountOptions = computed<Account[]>(() => {
    const merged = new Map<number, Account>();
    for (const id of selectedIds.value) {
        const cached = accountCache.value.get(id);
        if (cached) {
            merged.set(id, cached);
        }
    }
    for (const item of accounts.value) {
        const id = Number(item.id);
        if (!merged.has(id)) {
            merged.set(id, item);
        }
    }
    return [...merged.values()];
});

const loadAccounts = async (params: { ids?: number | number[]; username?: string }) => {
    const seq = ++accountReqSeq;
    loading.value = true;
    try {
        const res = await accountApi.querySimple.request(params);
        const list = res?.list ?? [];
        // 无论响应是否最新都要入缓存：旧搜索/旧回填的结果仍可能是当前已选项的标签来源
        rememberAccounts(list);
        if (seq === accountReqSeq) {
            accounts.value = list;
        }
    } catch {
        if (seq === accountReqSeq) {
            accounts.value = [];
        }
    } finally {
        if (seq === accountReqSeq) {
            loading.value = false;
        }
    }
};

// 初始回填或外部改值时补齐缺失的账号信息，用于下拉回显用户名
watch(
    selectedIds,
    (ids) => {
        const missing = ids.filter((id) => !accountCache.value.has(id));
        if (missing.length) {
            void loadAccounts({ ids: missing });
        }
    },
    { immediate: true }
);

const getAccount = (username: string) => {
    if (username) {
        void loadAccounts({ username });
    } else {
        accountReqSeq++;
        loading.value = false;
        accounts.value = [];
    }
};
</script>
