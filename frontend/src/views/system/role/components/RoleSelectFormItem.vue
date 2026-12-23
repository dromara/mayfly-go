<template>
    <el-form-item :label="displayLabel">
        <el-select v-model="roleId" filterable :loading="loading" v-bind="$attrs" :ref="focusSelect">
            <el-option v-for="item in roles" :key="item.id" :label="`${item.name} [${item.code}]`" :value="item.id"> </el-option>
        </el-select>
    </el-form-item>
</template>

<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { roleApi } from '../../api';
import type { SysRole } from '../../types';

const props = defineProps({
    // 是否获取焦点
    focus: {
        type: Boolean,
        default: false,
    },
    // 未显式传入时默认显示「角色」；传空串表示不要 label
    label: {
        type: String,
        default: undefined,
    },
});

const { t } = useI18n();

const displayLabel = computed(() => props.label ?? t('common.role'));

const focusSelect = (el: unknown) => {
    if (!props.focus || !el) {
        return;
    }
    const select = el as { focus?: () => void };
    if (typeof select.focus === 'function') {
        select.focus();
    }
};

onMounted(() => {
    void getRole();
});

const roleId = defineModel('modelValue');

const roles = ref<SysRole[]>([]);
const loading = ref(false);

const getRole = async () => {
    loading.value = true;
    try {
        const res = await roleApi.list.request();
        roles.value = res?.list ?? [];
    } catch {
        roles.value = [];
    } finally {
        loading.value = false;
    }
};
</script>
