<template>
    <!-- 两列栅格；备注 textarea 单独占整行；状态与资源分组同行（编辑态可直接切换，新增态固定启用） -->
    <auto-form ref="autoFormRef" v-model="form" :items="items" :cols="2" label-position="top">
        <template #resourceType>
            <el-select
                :model-value="typeValue"
                class="w-full"
                :disabled="isEdit"
                :placeholder="$t('common.pleaseSelect', { label: $t('resource.type') })"
                data-testid="resource-type-select"
                @update:model-value="(val: number) => (typeValue = val)"
            >
                <!-- 选中态与下拉项都带类型图标：与资源页签/列表同形，纯文字列表认型效率低 -->
                <template #label="{ label, value }">
                    <span v-if="value" class="inline-flex items-center gap-1">
                        <SvgIcon :name="iconOf(Number(value)).name" :color="iconOf(Number(value)).color" :size="14" />
                        {{ label }}
                    </span>
                </template>
                <el-option v-for="t in typeOptions" :key="t.type" :label="$t(t.label)" :value="t.type">
                    <span class="inline-flex items-center gap-1.5">
                        <SvgIcon :name="iconOf(t.type).name" :color="iconOf(t.type).color" :size="14" />
                        {{ $t(t.label) }}
                    </span>
                </el-option>
            </el-select>
        </template>
        <template #tags="{ form: formData }">
            <el-tree-select
                v-model="formData.tags"
                :data="tagOptions"
                :default-expanded-keys="expandedTagKeys"
                multiple
                show-checkbox
                check-strictly
                filterable
                clearable
                :loading="tagLoading"
                :placeholder="$t('resource.tagsPlaceholder')"
                class="w-full"
            />
        </template>
        <!-- 状态是 t_resource 公共列（全类型一致）：编辑态直接切换（提交时走启停接口），新增态固定启用 -->
        <template #status="{ form: formData }">
            <div class="flex items-center gap-2 h-[32px]">
                <el-switch
                    v-model="formData.status"
                    :active-value="1"
                    :inactive-value="-1"
                    inline-prompt
                    :disabled="!isEdit"
                    :active-text="$t('common.enable')"
                    :inactive-text="$t('common.disable')"
                    class="app-status-switch"
                />
                <span v-if="!isEdit" class="text-xs text-(--el-text-color-secondary)">{{ $t('resource.statusCreateTip') }}</span>
            </div>
        </template>
    </auto-form>
</template>

<script lang="ts" setup>
import { computed, onMounted, ref, useTemplateRef } from 'vue';
import { tagApi } from '@/views/ops/tag/api';
import type { TagTreeNode } from '@/views/ops/tag/types';
import SvgIcon from '@/components/svg-icon/index.vue';
import { AutoForm, defineFormItems, type AutoFormInstance } from '@/components/auto-form';
import { Rules } from '@/common/rule';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { relateTagItem } from '@/views/ops/component';
import { getResourceTypeDesc, resourceTypeIcon } from '../model/useResourceTypes';
import type { ResourceFormModel, ResourceTypeDesc } from '../types';
import { toAncestorTagPaths } from '@/views/ops/tag/codePath';

/**
 * 公共分组：资源类型（仅新增时展示，统一创建入口内选择）/ 名称 / 备注 / 标签 /
 * 状态（全类型一致；编辑态可直接切换，提交时走启停接口；新增态固定启用）
 */
const props = defineProps<{
    desc?: ResourceTypeDesc;
    /** 新增时可选资源类型清单；编辑态不传，用当前类型渲染只读选项 */
    types?: ResourceTypeDesc[];
    /** 编辑态：类型不可切换、状态可编辑 */
    isEdit?: boolean;
}>();

/** 表单模型与当前选中资源类型（由抽屉经 v-model 传入） */
const form = defineModel<ResourceFormModel>('form', { required: true });
const typeValue = defineModel<number>('type', { default: 0 });

/** 类型选项：新增态用全量可视图列表，编辑态只用当前类型（下拉禁用仅作只读展示） */
const typeOptions = computed<ResourceTypeDesc[]>(() => props.types ?? (props.desc ? [props.desc] : []));

// 资源分组字段声明（label / 必填规则等）统一走 relateTagItem 工厂，不在此重复硬编码
const tagItem = relateTagItem<ResourceFormModel>();

const items = defineFormItems<ResourceFormModel>([
    { slot: 'resourceType', type: 'custom', label: 'resource.type', required: true, when: () => typeOptions.value.length > 0 },
    {
        prop: 'name',
        label: 'common.name',
        required: true,
        rules: { whitespace: true, message: Rules.requiredInput('common.name').message },
        props: { maxlength: 255 },
    },
    { prop: 'remark', label: 'common.remark', type: 'textarea', rows: 2, span: 24 },
    { ...tagItem, prop: 'tags' },
    { prop: 'status', label: 'common.status', type: 'custom' },
]);

/** 类型图标：注册表下发优先，回退枚举元数据，与列表/页签同一取源 */
const iconOf = (type: number) => resourceTypeIcon(getResourceTypeDesc(type));

interface TagSelectOption {
    value: string;
    label: string;
    children: TagSelectOption[];
}

const tagOptions = ref<TagSelectOption[]>([]);
const tagLoading = ref(false);

// 选中分组的祖先路径默认展开（含多层），不依赖选项是否已异步加载；
// 用签名稳定数组引用，勾选其它分组时不会把用户手动收起的祖先重新展开
const expandedTagKeySig = computed(() => toAncestorTagPaths(form.value.tags).sort().join('\n'));
const expandedTagKeys = computed(() => (expandedTagKeySig.value ? expandedTagKeySig.value.split('\n') : []));

/** 分组选项：只保留标签节点；资源叶子的 codePath 含资源自身段（1|code/），
 *  被选中当成「分组」保存后会让后端把资源节点再追加一次，产生重复路径。
 *  节点按树层级展示，label 只取自身名称，不拼接祖先路径 */
const flattenTags = (nodes: TagTreeNode[]): TagSelectOption[] => {
    const out: TagSelectOption[] = [];
    for (const node of nodes ?? []) {
        if (node.type !== TagResourceTypeEnum.Tag.value) {
            continue;
        }
        out.push({ value: node.codePath, label: node.name, children: flattenTags(node.children ?? []) });
    }
    return out;
};

onMounted(async () => {
    tagLoading.value = true;
    try {
        const tags = await tagApi.getTagTrees.request();
        tagOptions.value = flattenTags(tags ?? []);
    } catch {
        // 失败由统一请求层 toast；标签选项为空不阻塞表单其余字段
    } finally {
        tagLoading.value = false;
    }
});

const autoFormRef = useTemplateRef<AutoFormInstance>('autoFormRef');

const validate = async () => {
    await autoFormRef.value?.validate();
};

/** 单字段校验（测试连接只校验名称等必填子集时使用） */
const validateField = async (fields?: string | string[]) => {
    await autoFormRef.value?.validateField?.(fields);
};

defineExpose({ validate, validateField });
</script>
