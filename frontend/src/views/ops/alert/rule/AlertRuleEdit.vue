<template>
    <div>
        <auto-form-drawer
            v-model:visible="dialogVisible"
            :title="title"
            :items="items"
            :data="editData"
            size="50%"
            :confirm-api="onConfirm"
            @opened="onOpened"
            @cancel="emit('cancel')"
        >
            <!-- 告警条件自定义 -->
            <template #condition="{ form }">
                <AlertConditionEdit v-model="form.condition" :resource-type="form.resourceType" />
            </template>

            <!-- 范围值：标签路径多选；编辑单资源规则时先说明其当前范围 -->
            <template #scopeValue="{ form }">
                <div v-if="preservedScope && !tagPathValue.length" class="mb-2 text-xs text-[var(--el-text-color-secondary)]">
                    {{ $t('alert.scopeResourceKept', { code: preservedScope.scopeValue }) }}
                </div>
                <TagTreeCheck
                    :key="form.resourceType"
                    height-mode="fixed"
                    height="200px"
                    :tag-type="`${form.resourceType}`"
                    :model-value="tagPathValue"
                    @update:model-value="(val: string[]) => onTagPathChange(form, val)"
                />
            </template>

            <!-- 规则标签 -->
            <template #labels="{ form }">
                <LabelAssociation v-model="form.labels" />
            </template>
        </auto-form-drawer>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref, type PropType, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { AutoFormDrawer, defineFormItems } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import { alertRuleApi } from '../api';
import type { AlertCondition, AlertRuleForm, AlertRuleVO } from '../types';
import { AlertPriorityEnum } from '../enums';
import { parseLabelJson, supportedResourceTypes } from '../utils';
import AlertConditionEdit from '../components/AlertConditionEdit.vue';
import LabelAssociation from '@/views/ops/label/components/LabelAssociation.vue';
import { TagTreeCheck } from '@/views/ops/component/ui';

const props = defineProps({
    data: {
        type: Object as PropType<AlertRuleVO | null>,
        default: null,
    },
    title: {
        type: String,
    },
});

const dialogVisible = defineModel<boolean>('visible', { default: false });
const emit = defineEmits<{
    cancel: [];
    'val-change': [form: AlertRuleForm];
}>();

// props 里的字段会原样透传给底层组件，渲染器只翻译 label/tooltip，
// 故 placeholder 必须在此处取值翻译，直接把 i18n 键写进去会让界面显示裸键名。
const { t } = useI18n();

// 标签路径值（数组形式，用于 TagTreeCheck 多选）
const tagPathValue = ref<string[]>([]);

// 编辑「指定资源」规则时保留的原范围（scopeType=1）：范围控件只渲染标签路径，
// 若不保留原值，提交会把单资源规则静默改成标签路径规则（或直接卡在校验上无法保存）
const preservedScope = ref<{ scopeType: number; scopeValue: string } | null>(null);

// 捕获 slot 中的 form 引用，用于将 tagPathValue 同步到 form.scopeValue（required 校验需要感知值）
const formRef = ref<Record<string, unknown> | null>(null);

function onTagPathChange(form: Record<string, unknown>, val: string[]) {
    formRef.value = form;
    tagPathValue.value = val;
    form.scopeValue = JSON.stringify(val);
}

// 抽屉打开时从行数据还原标签路径；放在 watch 里而不是 computed，避免 computed 副作用覆盖用户选择
watch(
    () => [dialogVisible.value, props.data] as const,
    ([visible, rule]) => {
        if (!visible) {
            return;
        }
        if (rule && rule.scopeType !== 1 && rule.scopeValue) {
            try {
                const parsed: unknown = JSON.parse(rule.scopeValue);
                tagPathValue.value = Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : [];
            } catch {
                tagPathValue.value = [];
            }
        } else {
            tagPathValue.value = [];
        }
        preservedScope.value = rule?.scopeType === 1 ? { scopeType: 1, scopeValue: rule.scopeValue } : null;
    },
    { immediate: true }
);

/**
 * 表单配置。
 *
 * 数值区间与 server 侧 alert_rule.go 的校验常量保持一致
 * （minEvalInterval/maxEvalInterval、minLimitCount/maxLimitCount），避免前端填得出、后端存不下
 */
const items = defineFormItems<AlertRuleForm>([
    { prop: 'name', label: 'alert.ruleName', required: true },
    {
        prop: 'resourceType',
        label: 'alert.resourceType',
        type: 'select',
        required: true,
        // 可选项来自后端已注册评估器的资源类型：无评估器的类型规则不会被任何评估周期处理
        options: async () => supportedResourceTypes.value,
        // 资源类型决定可用指标与范围语义，变更后原有条件/范围不再成立，需清空避免残留脏值
        onChange: (_value, form) => {
            form.condition = { operator: 'and', items: [] };
            form.scopeValue = '';
            tagPathValue.value = [];
            preservedScope.value = null;
        },
    },
    {
        prop: 'scopeValue',
        label: 'alert.scopeValue',
        type: 'custom',
        required: true,
        tooltip: 'alert.scopeValueTips',
        validate: () => {
            // TagTreeCheck 多选：至少选一个标签路径；编辑既有单资源规则时未改范围也视为已填
            return tagPathValue.value.length > 0 || !!preservedScope.value ? true : 'alert.scopeValueRequired';
        },
    },
    {
        prop: 'priority',
        label: 'alert.priority',
        type: 'enum',
        enums: AlertPriorityEnum,
        required: true,
    },
    {
        prop: 'condition',
        label: 'alert.condition',
        type: 'custom',
        required: true,
        tooltip: 'alert.conditionTips',
        validate: (value) => {
            const condition = value as AlertCondition | undefined;
            const conditionItems = condition?.items ?? [];
            if (!conditionItems.length) {
                return 'alert.conditionRequired';
            }
            // 指标或比较方式留空时后端会拒绝保存，这里提前给出定位到行的提示
            return conditionItems.every((item) => item.metric && item.compare) ? true : 'alert.conditionRequired';
        },
    },
    {
        prop: 'notifyConfig.groupWait',
        label: 'alert.groupWait',
        type: 'number',
        span: 8,
        min: 0,
        max: 3600,
        suffix: 's',
        tooltip: 'alert.groupWaitTips',
        props: { placeholder: t('alert.groupWaitPlaceholder') },
    },
    {
        prop: 'notifyConfig.groupInterval',
        label: 'alert.groupInterval',
        type: 'number',
        span: 8,
        min: 0,
        max: 86400,
        suffix: 's',
        tooltip: 'alert.groupIntervalTips',
        props: { placeholder: t('alert.groupIntervalPlaceholder') },
    },
    {
        prop: 'notifyConfig.repeatInterval',
        label: 'alert.repeatInterval',
        type: 'number',
        span: 8,
        min: 0,
        max: 86400,
        suffix: 's',
        tooltip: 'alert.repeatIntervalTips',
        props: { placeholder: t('alert.repeatIntervalPlaceholder') },
    },
    {
        prop: 'evalInterval',
        label: 'alert.evalInterval',
        type: 'number',
        span: 8,
        min: 10,
        max: 86400,
        suffix: 's',
        tooltip: 'alert.evalIntervalTips',
    },
    {
        prop: 'triggerCount',
        label: 'alert.triggerCount',
        type: 'number',
        span: 8,
        min: 1,
        max: 1000,
        tooltip: 'alert.triggerCountTips',
    },
    {
        prop: 'recoveryCount',
        label: 'alert.recoveryCount',
        type: 'number',
        span: 8,
        min: 1,
        max: 1000,
        tooltip: 'alert.recoveryCountTips',
        props: { placeholder: t('alert.recoveryCountPlaceholder') },
    },
    {
        prop: 'labels',
        label: 'alert.ruleLabels',
        type: 'custom',
        slot: 'labels',
        // 后端以 map[string]string 解析该字段，非法 JSON 会让静默规则永不命中且无任何报错
        validate: (value) => (parseLabelJson(String(value ?? '')) ? true : 'alert.labelsInvalidJson'),
    },
    { prop: 'remark', label: 'alert.remark', type: 'textarea', rows: 2 },
]);

const defaultForm: AlertRuleForm = {
    name: '',
    status: 1,
    priority: 2,
    remark: '',
    resourceType: 1,
    scopeType: 2,
    scopeValue: '',
    condition: { operator: 'and', items: [] },
    notifyConfig: {
        groupWait: 30,
        groupInterval: 300,
        repeatInterval: 300,
    },
    evalInterval: 60,
    triggerCount: 1,
    recoveryCount: 1,
    labels: '',
};

/** 宿主抽屉的内部表单在 @opened 接管（提交时序列化标签路径） */
const { onOpened, requireForm } = useAutoFormModel<AlertRuleForm>();

/** 回填数据（只取表单认识的字段，避免把 VO 展示字段写回保存体） */
const editData = computed<AlertRuleForm>(() => {
    const rule = props.data;
    if (!rule) {
        return { ...defaultForm };
    }
    return {
        id: rule.id,
        name: rule.name,
        status: rule.status,
        priority: rule.priority,
        remark: rule.remark,
        resourceType: rule.resourceType,
        scopeType: rule.scopeType,
        scopeValue: rule.scopeValue,
        condition: rule.condition || { operator: 'and', items: [] },
        notifyConfig: { ...defaultForm.notifyConfig, ...(rule.notifyConfig || {}) },
        evalInterval: rule.evalInterval,
        triggerCount: rule.triggerCount,
        recoveryCount: rule.recoveryCount,
        labels: rule.labels || '',
    };
});

const { execute: saveRuleExec } = alertRuleApi.save.useApi();

/** 提交 */
const onConfirm = async () => {
    const form = requireForm();
    if (tagPathValue.value.length) {
        // 选了标签路径：按标签路径模式序列化
        form.scopeType = 2;
        form.scopeValue = JSON.stringify(tagPathValue.value);
    } else if (preservedScope.value) {
        // 未动范围：保留规则原有的资源编码与范围类型，避免静默改写生效范围
        form.scopeType = preservedScope.value.scopeType;
        form.scopeValue = preservedScope.value.scopeValue;
    } else {
        form.scopeValue = JSON.stringify([]);
    }
    form.labels = String(form.labels ?? '').trim();
    await saveRuleExec(form);
    emit('val-change', form);
};
</script>
