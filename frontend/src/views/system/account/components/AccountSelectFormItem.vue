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
            <el-option v-for="item in accounts" :key="item.id" :label="`${item.username} [${item.name}]`" :value="item.id"> </el-option>
        </el-select>
    </el-form-item>
</template>

<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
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

const focusSelect = (el: unknown) => {
    if (!props.focus || !el) {
        return;
    }
    const select = el as { focus?: () => void };
    if (typeof select.focus === 'function') {
        select.focus();
    }
};

const accountId = defineModel<number | number[] | null>('modelValue');

const accounts = ref<Account[]>([]);
const loading = ref(false);
let accountReqSeq = 0;

const loadAccounts = async (params: { ids?: number | number[]; username?: string }) => {
    const seq = ++accountReqSeq;
    loading.value = true;
    try {
        const res = await accountApi.querySimple.request(params);
        if (seq === accountReqSeq) {
            accounts.value = res?.list ?? [];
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

onMounted(() => {
    // 如果初始化时有accountId，则需要获取对应用户信息，用于回显用户名等信息
    if (accountId.value) {
        void loadAccounts({ ids: accountId.value });
    }
});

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
