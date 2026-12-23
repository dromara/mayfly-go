<template>
    <div class="schema-left">
        <div class="schema-header">
            <span class="schema-title">{{ $t('milvus.fields') }}</span>
            <el-space>
                <!-- 动态字段开关 -->
                <el-tooltip :content="ctx.dynamicFieldEnabled.value ? $t('milvus.disableDynamicField') : $t('milvus.enableDynamicField')" placement="top">
                    <el-switch
                        v-model="ctx.dynamicFieldEnabled.value"
                        :disabled="ctx.isEditMode.value"
                        @change="ctx.handleDynamicFieldToggle"
                        active-text=""
                        inactive-text=""
                    >
                        <template #active-action>
                            <SvgIcon name="check" :size="14" />
                        </template>
                        <template #inactive-action>
                            <SvgIcon name="Close" :size="14" />
                        </template>
                    </el-switch>
                </el-tooltip>
                <el-popover
                    v-model:visible="ctx.fieldTypePopoverVisible.value"
                    placement="right-start"
                    :width="400"
                    trigger="click"
                    popper-class="field-type-popover"
                >
                    <template #reference>
                        <el-button type="primary" size="small">
                            {{ $t('common.add') }}{{ $t('milvus.field') }}
                            <SvgIcon name="ArrowDown" :size="14" class="el-icon--right" />
                        </el-button>
                    </template>

                    <div class="field-type-selector">
                        <!-- 左侧：分类列表 -->
                        <div class="category-list">
                            <div class="category-list-header">{{ $t('milvus.fieldCategory') }}</div>
                            <div class="category-list-body">
                                <div
                                    v-for="category in fieldTypeCategories"
                                    :key="category"
                                    class="category-item"
                                    :class="{ active: ctx.selectedCategory.value === category }"
                                    @mouseenter="ctx.selectedCategory.value = category"
                                >
                                    {{ $t(`milvus.fieldTypeCategory.${category}`) }}
                                </div>
                            </div>
                        </div>
                        <!-- 右侧：类型列表 -->
                        <div class="type-list">
                            <div class="type-list-header">{{ $t('milvus.fieldType') }}</div>
                            <div class="type-list-body">
                                <div
                                    v-for="type in fieldTypeGroups[ctx.selectedCategory.value] || []"
                                    :key="type.value"
                                    class="type-item"
                                    @click="ctx.handleSelectFieldType(type.value)"
                                >
                                    {{ type.label }}
                                </div>
                            </div>
                        </div>
                    </div>
                </el-popover>
            </el-space>
        </div>

        <div class="field-list">
            <!-- 普通字段列表 -->
            <div
                v-for="(field, index) in ctx.normalFields.value"
                :key="'normal-' + index"
                class="field-item"
                :class="{ active: ctx.selectedFieldIndex.value === index, readonly: ctx.isEditMode.value && field.readonly }"
                @click="ctx.selectField(index)"
            >
                <div class="field-icon">
                    <SvgIcon v-if="field.isPrimaryKey" name="Key" :size="14" />
                    <SvgIcon v-else-if="ctx.isVectorType(field.dataType)" name="TrendCharts" :size="14" />
                    <SvgIcon v-else-if="ctx.isGeometryType(field.dataType)" name="Location" :size="14" />
                    <SvgIcon v-else-if="ctx.isClockType(field.dataType)" name="Clock" :size="14" />
                    <SvgIcon v-else-if="ctx.isArrayType(field.dataType)" name="Memo" :size="14" />
                    <SvgIcon v-else name="Document" :size="14" />
                </div>
                <div class="field-info">
                    <div class="field-name">
                        <span class="field-name-text">{{ field.name }}</span>
                        <el-tag v-if="field.isPrimaryKey" size="small" type="primary">PK</el-tag>
                        <el-tag v-else-if="field.isPartitionKey" size="small" type="success">Partition Key</el-tag>
                        <el-tag v-if="field.readonly" size="small" type="info">{{ $t('milvus.readonly') }}</el-tag>
                    </div>
                    <div class="field-type">{{ ctx.formatFieldType(field) }}</div>
                </div>
                <div class="field-index-tag">
                    <el-tag v-if="field.indexType" size="small" type="success">{{ field.indexType }}</el-tag>
                    <el-tag v-else size="small" type="info">{{ $t('milvus.noIndex') }}</el-tag>
                </div>
                <div class="field-actions">
                    <el-space>
                        <el-button
                            text
                            size="small"
                            type="primary"
                            @click.stop="ctx.handleCopyField(index)"
                            :disabled="(field.isPrimaryKey && field.autoID) || (ctx.isEditMode.value && field.readonly)"
                        >
                            <SvgIcon name="CopyDocument" :size="14" />
                        </el-button>
                        <el-button
                            text
                            size="small"
                            type="danger"
                            @click.stop="ctx.handleDeleteField(index)"
                            :disabled="(field.isPrimaryKey && field.autoID) || (ctx.isEditMode.value && field.readonly)"
                        >
                            <SvgIcon name="Delete" :size="14" />
                        </el-button>
                    </el-space>
                </div>
            </div>

            <!-- 动态字段 -->
            <div
                v-if="ctx.dynamicFieldEnabled.value && ctx.dynamicField.value"
                class="field-item dynamic-field"
                :class="{ active: ctx.selectedFieldIndex.value === -2 }"
                @click="ctx.selectDynamicField"
            >
                <div class="field-icon">
                    <SvgIcon name="CirclePlus" :size="14" />
                </div>
                <div class="field-info">
                    <div class="field-name">
                        <span class="field-name-text">$meta</span>
                        <el-tag size="small" type="warning">{{ $t('milvus.dynamicField') }}</el-tag>
                    </div>
                    <div class="field-type">JSON</div>
                </div>
                <div class="field-index-tag">
                    <el-tag v-if="ctx.dynamicField.value.indexes && ctx.dynamicField.value.indexes.length > 0" size="small" type="success">
                        {{ ctx.dynamicField.value.indexes.length }} {{ $t('milvus.indexes') }}
                    </el-tag>
                    <el-tag v-else size="small" type="info">{{ $t('milvus.noIndex') }}</el-tag>
                </div>
                <div class="field-actions">
                    <el-space>
                        <el-button text size="small" type="danger" @click.stop="ctx.handleDeleteDynamicField" :disabled="ctx.isEditMode.value">
                            <SvgIcon name="Delete" :size="14" />
                        </el-button>
                    </el-space>
                </div>
            </div>
        </div>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import { fieldTypeCategories, fieldTypeGroups } from './constants';
import { useCollectionFormInject } from '../composables/useCollectionForm';

const ctx = useCollectionFormInject();
</script>

<style scoped>
/* Schema 字段列表与字段类型选择器：样式随标记归位到本组件（原先写在父组件 scoped 块里，子组件内的标记取不到，样式整体失效） */

.schema-left {
  flex: 0 0 400px;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--el-border-color);
  border-radius: 4px;
  overflow: hidden;
}

.schema-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 12px 16px;
  border-bottom: 1px solid var(--el-border-color);
  background: var(--el-fill-color-light);
}

.schema-title {
  font-weight: 600;
  font-size: var(--font-size-base);
}

.field-list {
  flex: 1;
  overflow-y: auto;
  padding: 8px;
}

.field-item {
  display: flex;
  align-items: center;
  padding: 6px;
  margin-bottom: 8px;
  border-radius: 4px;
  cursor: pointer;
  transition: background-color 0.2s var(--ease-out-quart);
  background: var(--el-fill-color-lighter);
}

.field-item:hover {
  background: var(--el-fill-color);
}

.field-item.active {
  background: var(--el-color-primary-light-9);
  border: 1px solid var(--el-color-primary-light-5);
}

.field-icon {
  margin-right: 12px;
  font-size: var(--font-size-xl);
  color: var(--el-text-color-regular);
}

.field-info {
  flex: 1;
  min-width: 0;
}

.field-name {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.field-name-text {
  font-weight: 500;
  font-size: var(--font-size-base);
}

.field-type {
  font-size: var(--font-size-xs);
  color: var(--el-text-color-secondary);
}

.field-actions {
  opacity: 0;
  transition: opacity 0.2s;
}

.field-item:hover .field-actions {
  opacity: 1;
}

/* 只读字段样式 */

.field-item.readonly {
  cursor: default;
  opacity: 0.75;
}

.field-item.readonly:hover {
  background: var(--el-fill-color-lighter);
}

/* 动态字段样式 */

.field-item.dynamic-field {
  background: var(--el-color-warning-light-9);
  border: 1px dashed var(--el-color-warning-light-5);
}

.field-item.dynamic-field:hover {
  background: var(--el-color-warning-light-8);
}

.field-item.dynamic-field.active {
  background: var(--el-color-warning-light-9);
  border: 1px solid var(--el-color-warning-light-5);
}

/* 字段索引标签 */

.field-index-tag {
  margin: 0 8px;
  flex-shrink: 0;
}

/* 字段类型选择器样式 */

.field-type-popover {
  padding: 0 !important;
}

.field-type-selector {
  display: flex;
  min-height: 300px;
  max-height: 400px;
}

.category-list {
  width: 140px;
  border-right: 1px solid var(--el-border-color-light);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
}

.type-list {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.category-list-header,
.type-list-header {
  padding: 12px 16px;
  font-size: var(--font-size-xs);
  color: var(--el-text-color-secondary);
  background: var(--el-fill-color-light);
  border-bottom: 1px solid var(--el-border-color-light);
  font-weight: 500;
}

.category-list-body,
.type-list-body {
  flex: 1;
  overflow-y: auto;
}

.category-item,
.type-item {
  padding: 10px 16px;
  cursor: pointer;
  transition:
    background-color 0.2s var(--ease-out-quart),
    color 0.2s var(--ease-out-quart);
  font-size: var(--font-size-base);
  color: var(--el-text-color-regular);
}

.category-item:hover {
  background: var(--el-fill-color);
}

.category-item.active {
  background: var(--el-color-primary-light-9);
  color: var(--app-color-primary-strong);
  font-weight: 500;
}

.type-item {
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.type-item:last-child {
  border-bottom: none;
}

.type-item:hover {
  background: var(--el-color-primary-light-9);
  color: var(--app-color-primary-strong);
}
</style>
