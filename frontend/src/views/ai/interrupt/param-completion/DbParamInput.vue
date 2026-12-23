<template>
    <div class="db-param-input">
        <div class="db-param-input__hint">
            {{ t('ai.interrupt.paramCompletion.selectDbHint') }}
        </div>

        <!-- 使用 DbSelectTree 组件：单向传值 + 事件写回（不在对象属性上直接 v-model） -->
        <DbSelectTree
            :db-code="model.dbCode"
            :inst-name="model.instanceName"
            :db-name="model.dbName"
            :tag-path="model.tagPath"
            :db-type="model.dbType"
            :disabled="readonly || isConfirmed"
            @update:db-code="patch({ dbCode: $event })"
            @update:inst-name="patch({ instanceName: $event })"
            @update:db-name="patch({ dbName: $event })"
            @update:tag-path="patch({ tagPath: $event })"
            @update:db-type="patch({ dbType: $event })"
        />

        <!-- 已选中的数据库详细信息 -->
        <div v-if="model.dbCode" class="db-param-input__detail">
            <div class="db-param-input__detail-row">
                <SvgIcon :name="getDbDialect(model.dbType)?.getInfo().icon || 'DataLine'" :size="20" />
                <div class="db-param-input__detail-info">
                    <div class="db-param-input__detail-name">{{ model.instanceName }} - {{ model.dbName }}</div>
                    <div class="db-param-input__detail-meta">{{ t('ai.interrupt.paramCompletion.dbType') }}: {{ model.dbType }}</div>
                </div>
                <SvgIcon v-if="isConfirmed" name="check" class="text-success-readable" :size="20" />
            </div>
        </div>
    </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import SvgIcon from '@/components/svg-icon/index.vue';
import DbSelectTree from '@/views/ops/db/widgets/DbSelectTree.vue';
import { getDbDialect } from '@/views/ops/db/dialect';

interface DbParamValue {
    dbCode: string;
    dbName: string;
    dbType: string;
    instanceName: string;
    tagPath: string;
}

interface ParamDef {
    param: string;
    cacheable?: boolean;
}

interface Props {
    params: ParamDef[];
    readonly?: boolean;
    isConfirmed?: boolean;
    // modelValue 不在此声明：它由下面的 defineModel 拥有契约与默认值。
    // 两边各声明一次就是两份默认值，最终以哪份生效取决于编译器合并顺序（未定义行为面）
}

const props = withDefaults(defineProps<Props>(), {
    readonly: false,
    isConfirmed: false,
});

const { t } = useI18n();

const emptyDbValue = (): DbParamValue => ({
    dbCode: '',
    dbName: '',
    dbType: '',
    instanceName: '',
    tagPath: '',
});

// 使用 defineModel 实现双向绑定（default 会被提升到 setup 外，必须内联字面量，不能引用本地变量）
const dbValue = defineModel<DbParamValue>('modelValue', {
    default: (): DbParamValue => ({ dbCode: '', dbName: '', dbType: '', instanceName: '', tagPath: '' }),
});

/**
 * 归一化后的值：父层初值是 {}（paramInputValues 默认空对象），
 * 直接读 dbValue.value.dbCode 会得到 undefined，导致 `undefined !== ''` 误判有效
 */
const model = computed<DbParamValue>(() => ({ ...emptyDbValue(), ...(dbValue.value ?? {}) }));

/**
 * 以「整体替换值对象」的方式写回 model。
 *
 * 不用 `v-model:db-code="dbValue.dbCode"`：那是在原地 mutate 传入的对象属性，
 * update:modelValue 永不触发——父层的 paramInputValues 被就地改写、没有变更事件也没有
 * 回滚点，而它同时是另一个子组件的 v-model 目标（两个子组件共享同一个可变对象互写）
 */
const patch = (partial: Partial<DbParamValue>) => {
    if (props.readonly || props.isConfirmed) return;
    dbValue.value = { ...model.value, ...partial };
};

// 检查是否有效
const isValid = () => {
    return !!model.value.dbCode;
};

// 获取参数值：后端按 payload 顶层键合并工具入参（id/displayName/caches 为元数据），
// 因此 dbCode/dbName 必须平铺在顶层与 db 工具的参数名一致；params 保留完整展示快照
const getValues = () => {
    return {
        dbCode: model.value.dbCode,
        dbName: model.value.dbName,
        params: { ...model.value },
        displayName: `${model.value.instanceName} - ${model.value.dbName}`,
    };
};

// 获取需要缓存的参数名
const getCacheableParams = () => {
    return props.params.filter((p) => p.cacheable === true).map((p) => p.param);
};

defineExpose({
    isValid,
    getValues,
    getCacheableParams,
});
</script>

<style scoped>
.db-param-input {
    padding: 4px;
}

.db-param-input__hint {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    margin-bottom: 8px;
}

.db-param-input__detail {
    margin-top: 8px;
    padding: 8px;
    background: var(--el-color-primary-light-9);
    border-radius: 6px;
    border: 1px solid var(--el-color-primary-light-7);
}

.db-param-input__detail-row {
    display: flex;
    align-items: center;
    gap: 6px;
}

.db-param-input__detail-info {
    flex: 1;
}

.db-param-input__detail-name {
    font-size: var(--font-size-sm);
    font-weight: 500;
}

.db-param-input__detail-meta {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    margin-top: 2px;
}
</style>
