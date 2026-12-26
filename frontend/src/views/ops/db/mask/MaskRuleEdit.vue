<template>
    <div class="mask-rule-edit">
        <auto-form-drawer
            v-model:visible="dialogVisible"
            :title="title"
            :items="items"
            :data="editData"
            :confirm-api="btnOk"
            @opened="onOpened"
            @submitted="emit('val-change')"
            @cancel="emit('cancel')"
        />
    </div>
</template>

<script lang="ts" setup>
import { Rules } from '@/common/rule';
import { deepClone } from '@/common/utils/object';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { computed, type PropType } from 'vue';
import { dbMaskApi } from '../api';
import { DbMaskRuleStatusEnum } from '../enums';
import type { DbMaskRule, DbMaskRuleSaveForm } from '../types';
import { maskAlgorithmOptions } from './maskOptions';
import { useI18n } from 'vue-i18n';

const { t } = useI18n();

const props = defineProps({
    data: {
        type: Object as PropType<DbMaskRule | null>,
        default: null,
    },
    title: {
        type: String,
    },
});

// visible 由下方 defineModel 声明并自动派发 update:visible，此处不再重复登记
const emit = defineEmits<{
    /** 取消编辑，父级关闭弹窗 */
    cancel: [];
    /** 数据变更需刷新列表；由 auto-form 的 submitted 转发时不带表单，故 payload 可选 */
    'val-change': [form?: DbMaskRuleSaveForm];
}>();

const dialogVisible = defineModel<boolean>('visible', { default: false });

/** 表单声明（defineFormItems<DbMaskRuleSaveForm>） */
const items = defineFormItems<DbMaskRuleSaveForm>([
    { prop: 'name', label: 'db.maskRuleName', required: true },
    {
        prop: 'matchType',
        label: 'db.maskMatchType',
        type: 'radio',
        required: true,
        span: 12,
        options: [
            { label: 'db.maskMatchTypeRegex', value: 1 },
            { label: 'db.maskMatchTypeExact', value: 2 },
            { label: 'db.maskMatchTypePrefix', value: 3 },
        ],
    },
    {
        prop: 'weight',
        label: 'db.maskWeight',
        type: 'number',
        span: 12,
        tooltip: 'db.maskWeightTips',
    },
    {
        prop: 'pattern',
        label: 'db.maskPattern',
        required: true,
        placeholder: 'db.maskPatternPlaceholder',
        rules: [Rules.requiredInput('db.maskPattern')],
    },
    {
        prop: 'algorithm',
        label: 'db.maskAlgorithm',
        type: 'select',
        required: true,
        options: maskAlgorithmOptions,
        rules: [Rules.requiredSelect('db.maskAlgorithm')],
    },
    {
        prop: 'params',
        label: 'db.maskParams',
        type: 'textarea',
        placeholder: 'db.maskParamsPlaceholder',
        tooltip: 'db.maskParamsPlaceholder',
    },
    {
        prop: 'status',
        label: 'common.status',
        type: 'switch',
        span: 12,
        props: {
            inlinePrompt: true,
            activeText: t('common.enable'),
            inactiveText: t('common.disable'),
            activeValue: DbMaskRuleStatusEnum.Enabled.value,
            inactiveValue: DbMaskRuleStatusEnum.Disabled.value,
        },
    },
    { prop: 'remark', label: 'common.remark', type: 'textarea' },
]);

const basicFormData: DbMaskRuleSaveForm = {
    name: '',
    matchType: 1,
    pattern: '',
    algorithm: 'full',
    status: DbMaskRuleStatusEnum.Enabled.value,
    weight: 100,
};

// 宿主抽屉的内部表单在 @opened 接管（提交前按 id 分新增/更新）
const { onOpened, requireForm } = useAutoFormModel<DbMaskRuleSaveForm>();

/** 新建态用默认值，编辑态深拷贝行数据回填 */
const editData = computed<DbMaskRuleSaveForm | null>(() => {
    if (props.data?.id) {
        return deepClone(props.data);
    }
    return { ...basicFormData };
});

const btnOk = async () => {
    const reqForm = { ...requireForm() };
    if (reqForm.id) {
        await dbMaskApi.updateMaskRule.request(reqForm);
    } else {
        await dbMaskApi.saveMaskRule.request(reqForm);
    }
};
</script>
