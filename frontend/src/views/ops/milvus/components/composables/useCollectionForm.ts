/**
 * Milvus Collection 表单状态管理 composable
 * 职责：表单状态、字段操作、动态字段管理、索引操作、校验、提交、数据转换
 * 通过 provide/inject 与子组件 (SchemaFieldEditor / FieldConfigPanel) 共享状态
 */
import { Rules } from '@/common/rule';
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import type { AutoFormData } from '@/components/auto-form';
import { Msg } from '@/hooks/useI18n';
import type { FormInstance } from 'element-plus';
import { computed, inject, provide, ref, type InjectionKey, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { milvusApi } from '../../api';
import { buildAlterPayload, buildCreatePayload, validateFieldsForSubmit } from '../collection/collectionPayload';
import { DEFAULT_CONSISTENCY_LEVEL, DataTypeMap, consistencyNameOf } from '../collection/constants';
import type { ApiCollection, CollectionField, DynamicFieldIndex } from '../collection/types';
import {
    canBePrimaryKey,
    cloneCollectionField,
    findIndexTemplate,
    formatFieldType,
    getFieldIndexConfig,
    getIndexesByGroup,
    getMetricOptions,
    isArrayType,
    isClockType,
    isGeometryType,
    isInt64Type,
    isVarCharType,
    isVectorType,
    supportsIndex,
    transformApiFieldToForm,
    uniqueFieldName,
} from './collectionFieldMeta';

export interface UseCollectionFormOptions {
    milvusCode: string;
    mode?: 'create' | 'edit' | 'copy';
    editData?: ApiCollection | null;
    visible: Ref<boolean>;
    onSuccess: () => void;
}

interface SubmitResult {
    kind: 'alter' | 'create';
    data: Record<string, unknown>;
}

export function useCollectionForm(options: UseCollectionFormOptions) {
    const { milvusCode, visible, onSuccess } = options;
    // 使用闭包捕获 props 值（mode/editData 在 drawer 打开期间不变）
    const getMode = () => options.mode;
    const getEditData = () => options.editData;

    const { t } = useI18n();

    const formRef = ref<FormInstance>();
    const loading = ref(false);
    // 同步提交/预览锁：校验是异步的，在 loading 置位前拦住连点（不触发按钮转圈）
    let submitting = false;
    const activeTab = ref('properties');
    const selectedFieldIndex = ref<number>(-1);
    const fieldTypePopoverVisible = ref(false);
    const selectedCategory = ref<string>('vector');
    const dynamicFieldEnabled = ref(false);

    // 动态字段
    const dynamicField = ref<{
        indexes: DynamicFieldIndex[];
        selectedIdx: number;
    }>({
        indexes: [], // 多个索引
        selectedIdx: 0, // 当前选中的索引
    });

    const form = ref({
        name: '',
        description: '',
        shardsNum: 1,
        consistency_level: DEFAULT_CONSISTENCY_LEVEL,
        fields: [] as CollectionField[],
    });

    // 编辑模式下记录原始 collection 名称
    const originalName = ref('');

    const rules = {
        name: [Rules.requiredInput('common.name')],
    };

    // 计算属性：普通字段列表
    const normalFields = computed(() => {
        return form.value.fields || [];
    });

    // 是否选中动态字段
    const isDynamicFieldSelected = computed(() => selectedFieldIndex.value === -2);

    // 计算抽屉标题
    const drawerTitle = computed(() => {
        if (getMode() === 'edit') return t('milvus.editCollection');
        if (getMode() === 'copy') return t('milvus.copyCollection');
        return t('milvus.createCollection');
    });

    // 是否为编辑模式
    const isEditMode = computed(() => getMode() === 'edit');

    // 当前选中的字段
    const selectedField = computed(() => {
        if (selectedFieldIndex.value >= 0 && selectedFieldIndex.value < form.value.fields.length) {
            return form.value.fields[selectedFieldIndex.value];
        }
        return null;
    });

    // ---- 索引相关 ----

    const getPrimaryKeyField = () => {
        return form.value.fields.find((f) => f.isPrimaryKey);
    };

    // 添加索引到字段
    const handleAddIndex = (field: CollectionField) => {
        const config = getFieldIndexConfig(field.dataType);
        if (!config) return;

        const firstIndexKey = Object.keys(config.indexes)[0];
        const firstIndex = config.indexes[firstIndexKey];

        field.indexType = firstIndexKey;
        field.metricType = config.metrics?.[0] || '';
        field.indexParams = { ...firstIndex.params };
    };

    // 删除字段索引
    const handleRemoveIndex = (field: CollectionField) => {
        field.indexType = undefined;
        field.metricType = undefined;
        field.indexParams = {};
    };

    // 切换索引类型：按新索引类型的模板重置参数，度量类型不在选项内时同步回落首个
    const handleIndexTypeChange = (field: CollectionField | null) => {
        if (!field) return;
        const template = findIndexTemplate(field.dataType, field.indexType);
        const metrics = getMetricOptions(field.dataType);
        if (metrics.length > 0) {
            field.metricType = metrics.includes(field.metricType || '') ? field.metricType : metrics[0];
        } else {
            field.metricType = undefined;
        }
        if (template) {
            field.indexParams = { ...template.params };
        }
    };

    // 切换字段类型：同步清理不再适用的主键/维度/长度/数组配置与索引配置
    const handleDataTypeChange = (field: CollectionField | null) => {
        if (!field) return;
        if (!canBePrimaryKey(field.dataType)) {
            field.isPrimaryKey = false;
            field.autoID = false;
        } else if (!isInt64Type(field.dataType)) {
            field.autoID = false;
        }
        if (isVectorType(field.dataType)) {
            if (!field.dim) field.dim = 768;
        } else {
            field.dim = undefined;
        }
        if (isVarCharType(field.dataType)) {
            if (!field.maxLength) field.maxLength = 65535;
        } else {
            field.maxLength = undefined;
        }
        if (isArrayType(field.dataType)) {
            if (!field.elementType) field.elementType = DataTypeMap.Int64;
            if (!field.maxCapacity) field.maxCapacity = 1024;
        } else {
            field.elementType = undefined;
            field.maxCapacity = undefined;
        }
        if (field.indexType && !findIndexTemplate(field.dataType, field.indexType)) {
            handleRemoveIndex(field);
        }
    };

    // ---- 动态字段操作 ----

    const selectDynamicField = () => {
        selectedFieldIndex.value = -2;
        activeTab.value = 'properties';
    };

    // 动态字段开关切换
    const handleDynamicFieldToggle = (val: boolean) => {
        if (val) {
            if (!dynamicField.value.indexes) {
                dynamicField.value.indexes = [];
            }
            return;
        }
        // 关闭动态字段后不能继续停留在动态字段编辑态
        if (selectedFieldIndex.value === -2) {
            selectedFieldIndex.value = -1;
        }
    };

    // 删除动态字段
    const handleDeleteDynamicField = () => {
        dynamicFieldEnabled.value = false;
        dynamicField.value = {
            indexes: [],
            selectedIdx: 0,
        };
        selectedFieldIndex.value = -1;
    };

    // 添加动态字段索引
    const handleAddDynamicIndex = () => {
        dynamicField.value.indexes.push({
            indexName: '',
            indexType: 'AUTOINDEX',
            json_path: '$meta["key_name"]',
            json_cast_type: 'varchar',
            json_cast_function: '',
            field_name: '',
        });
        dynamicField.value.selectedIdx = dynamicField.value.indexes.length - 1;
    };

    // 删除动态字段索引
    const handleDeleteDynamicIndex = (index: number) => {
        dynamicField.value.indexes.splice(index, 1);
        if (dynamicField.value.selectedIdx >= dynamicField.value.indexes.length) {
            dynamicField.value.selectedIdx = Math.max(0, dynamicField.value.indexes.length - 1);
        }
    };

    // ---- 字段操作 ----

    // 选择字段
    const selectField = (index: number) => {
        selectedFieldIndex.value = index;
        activeTab.value = 'properties';
    };

    // 添加字段
    const handleAddField = (dataType: number, name?: string) => {
        if (!dataType) return;
        const isVector = isVectorType(dataType);
        const isFirst = form.value.fields.length === 0;
        const isAutoPrimary = isFirst && isInt64Type(dataType);
        const baseName = isAutoPrimary ? 'id' : name || `field${form.value.fields.length + 1}`;
        const newField: CollectionField = {
            name: uniqueFieldName(form.value.fields, baseName),
            dataType: dataType,
            isPrimaryKey: isAutoPrimary,
            autoID: isAutoPrimary,
            description: '',
            dim: isVector ? 768 : undefined,
            elementType: isArrayType(dataType) ? DataTypeMap.Int64 : undefined,
            isDynamic: false,
            isPartitionKey: false,
            isClusteringKey: false,
            // 编辑模式新增字段 Milvus 要求必须为 nullable，默认勾选减少提交失败
            nullable: getMode() === 'edit',
            mmap: false,
            defaultValue: '',
            maxLength: isVarCharType(dataType) ? 65535 : undefined,
            maxCapacity: isArrayType(dataType) ? 1024 : undefined,
            // 默认不添加索引
            indexType: undefined,
            metricType: undefined,
            indexParams: {},
        };

        form.value.fields.push(newField);
        selectedFieldIndex.value = form.value.fields.length - 1;
        activeTab.value = 'properties';
    };

    // 删除字段
    const handleDeleteField = (index: number) => {
        const field = form.value.fields[index];
        if (!field) return;
        if (field.isPrimaryKey && field.autoID) {
            Msg.warning('milvus.cannotDeletePrimaryKey');
            return;
        }
        form.value.fields.splice(index, 1);
        if (selectedFieldIndex.value === index) {
            selectedFieldIndex.value = Math.min(index, form.value.fields.length - 1);
        } else if (selectedFieldIndex.value > index) {
            // 删除的是当前选中字段之前的项，选中下标需同步前移
            selectedFieldIndex.value -= 1;
        }
    };

    // 复制字段：完整保留字段类型/维度/长度/索引等配置并生成唯一字段名
    const handleCopyField = (index: number) => {
        const field = form.value.fields[index];
        if (!field) return;
        form.value.fields.push(cloneCollectionField(field, form.value.fields));
        selectedFieldIndex.value = form.value.fields.length - 1;
        activeTab.value = 'properties';
    };

    // 选择字段类型
    const handleSelectFieldType = (dataType: number) => {
        handleAddField(dataType);
        fieldTypePopoverVisible.value = false;
    };

    // ---- 表单提交 ----

    const handleClose = () => {
        if (loading.value || submitting) return;
        visible.value = false;
    };

    const getFormData = async (): Promise<SubmitResult | null> => {
        if (!formRef.value) return null;
        const valid = await Promise.resolve(formRef.value.validate())
            .then(() => true)
            .catch(() => false);
        if (!valid) return null;
        if (!form.value.name.trim()) {
            Msg.warning('common.pleaseInput', { label: t('common.name') });
            return null;
        }
        const isAlter = getMode() === 'edit';
        const issue = validateFieldsForSubmit(form.value.fields, dynamicFieldEnabled.value, dynamicField.value.indexes, isAlter);
        if (issue) {
            Msg.warning(issue.key, issue.params);
            return null;
        }
        const base = {
            name: form.value.name,
            originalName: originalName.value,
            description: form.value.description,
            shardsNum: form.value.shardsNum,
            consistencyLevel: form.value.consistency_level,
        };
        if (isAlter) {
            return { kind: 'alter', data: buildAlterPayload(base, form.value.fields) };
        }
        return {
            kind: 'create',
            data: buildCreatePayload(base, form.value.fields, dynamicFieldEnabled.value, dynamicField.value.indexes),
        };
    };

    // 提交表单
    const handleSubmit = async () => {
        if (submitting || loading.value) return;
        submitting = true;
        try {
            const result = await getFormData();
            if (!result) return;
            loading.value = true;
            if (result.kind === 'alter') {
                await milvusApi.alterCollection(milvusCode, originalName.value, result.data);
                Msg.success('milvus.updatedSuccess');
            } else {
                await milvusApi.createCollection(milvusCode, result.data);
                Msg.success('milvus.createdSuccess');
            }
            visible.value = false;
            onSuccess();
        } catch {
            // 失败提示已由请求层统一 toast
        } finally {
            submitting = false;
            loading.value = false;
        }
    };

    const handlePreview = async () => {
        if (submitting || loading.value) return;
        submitting = true;
        try {
            const result = await getFormData();
            if (!result) return;
            MonacoEditorBox({
                content: JSON.stringify(result.data, null, 2),
                title: t('milvus.jsonPreview'),
                language: 'json',
                canChangeLang: false,
                useDrawer: true,
                options: { wordWrap: 'on', tabSize: 2, readOnly: true }, // 自动换行
            });
        } finally {
            submitting = false;
        }
    };

    // ---- 数据转换与初始化 ----

    // 重置表单
    const resetForm = () => {
        form.value = {
            name: '',
            description: '',
            shardsNum: 1,
            consistency_level: DEFAULT_CONSISTENCY_LEVEL,
            fields: [],
        };
        originalName.value = '';
        selectedFieldIndex.value = -1;
        activeTab.value = 'properties';
        dynamicFieldEnabled.value = false;
        dynamicField.value = {
            indexes: [],
            selectedIdx: 0,
        };
        if (formRef.value) {
            formRef.value?.clearValidate();
        }
    };

    /**
     * 抽屉打开后初始化表单（target 为 AutoFormDrawer 内部表单引用，直接接管为唯一数据源，
     * 由 CollectionsCreate 的 @opened 回调触发，替代原先的 watch(visible) 初始化）
     */
    const initForm = (target: AutoFormData) => {
        resetForm();
        // resetForm 写入的默认值（name/description/shardsNum/consistency_level/fields）
        const defaults = { ...form.value };
        // 接管 AutoFormDrawer 内部表单为唯一数据源（强类型断言，后续 Object.assign 会回填完整结构）
        form.value = target as typeof form.value;
        // 接管的对象只含表单声明里的字段，不含本模块自有的 fields 集合：
        // 不补齐的话，新增模式初始化默认字段时 handleAddField 访问 form.value.fields 会直接抛错，
        // 抽屉停在关闭态（TypeError: Cannot read properties of undefined）
        Object.assign(form.value, defaults);
        const editData = getEditData();
        const mode = getMode();

        if ((mode === 'edit' || mode === 'copy') && editData) {
            const schema: NonNullable<ApiCollection['Schema']> = editData.Schema || editData.schema || {};
            const srcName = editData.Name || editData.name || '';
            const isCopy = mode === 'copy';
            if (!isCopy) {
                originalName.value = srcName;
            }
            Object.assign(target, {
                name: isCopy ? (srcName ? `${srcName}_copy` : '') : srcName,
                description: schema.Description || editData.description || '',
                shardsNum: editData.ShardNum || 1,
                consistency_level: consistencyNameOf(editData.ConsistencyLevel),
                fields: (schema.Fields || []).map((f) => ({
                    ...transformApiFieldToForm(f),
                    // 编辑模式下现有字段只读；复制模式可编辑
                    readonly: !isCopy,
                })),
            });
            // 处理动态字段
            if (schema.EnableDynamicField) {
                dynamicFieldEnabled.value = true;
            }
        } else {
            // 新增模式：默认添加一个主键字段和一个向量字段
            handleAddField(DataTypeMap.Int64);
            handleAddField(DataTypeMap.FloatVector, 'vector');
        }
    };

    return {
        // state
        formRef,
        loading,
        activeTab,
        selectedFieldIndex,
        fieldTypePopoverVisible,
        selectedCategory,
        dynamicFieldEnabled,
        dynamicField,
        form,
        rules,
        // computed
        normalFields,
        isDynamicFieldSelected,
        drawerTitle,
        isEditMode,
        selectedField,
        // type helpers
        isVectorType,
        isGeometryType,
        isClockType,
        isArrayType,
        isVarCharType,
        isInt64Type,
        canBePrimaryKey,
        formatFieldType,
        // index helpers
        getPrimaryKeyField,
        supportsIndex,
        getIndexesByGroup,
        getMetricOptions,
        handleAddIndex,
        handleRemoveIndex,
        handleIndexTypeChange,
        handleDataTypeChange,
        // dynamic field ops
        selectDynamicField,
        handleDynamicFieldToggle,
        handleDeleteDynamicField,
        handleAddDynamicIndex,
        handleDeleteDynamicIndex,
        // field ops
        selectField,
        handleAddField,
        handleDeleteField,
        handleCopyField,
        handleSelectFieldType,
        // form lifecycle
        initForm,
        handleClose,
        handleSubmit,
        handlePreview,
    };
}

export type CollectionFormContext = ReturnType<typeof useCollectionForm>;

export const CollectionFormKey: InjectionKey<CollectionFormContext> = Symbol('CollectionFormContext');

export const provideCollectionForm = (ctx: CollectionFormContext) => provide(CollectionFormKey, ctx);

export const useCollectionFormInject = (): CollectionFormContext => {
    const ctx = inject(CollectionFormKey);
    if (!ctx) throw new Error('useCollectionFormInject must be used within CollectionsCreate');
    return ctx;
};
