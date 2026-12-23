<template>
    <el-popover :show-after="500" placement="right-start" :title="$t('common.detail')" trigger="hover" :width="250">
        <template #reference>
            <SvgIcon :name="icon" :color="color" :size="size" />
        </template>

        <template #default>
            <el-descriptions :column="1" size="small" label-width="90">
                <el-descriptions-item v-for="field in fields" :key="field.label" :label="field.label">
                    {{ field.value }}
                </el-descriptions-item>
            </el-descriptions>
        </template>
    </el-popover>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';

/**
 * 资源树实例节点的悬停详情：图标触发 + 单列描述列表。
 * 各资源类型节点只在图标与字段清单上不同，弹层触发方式、宽度与描述列宽必须同源
 */
export interface ResourceNodeField {
    label: string;
    value?: unknown;
}

withDefaults(
    defineProps<{
        icon: string;
        color?: string;
        size?: number;
        fields: ResourceNodeField[];
    }>(),
    {
        color: '',
        // 与 TreeNodeRow 默认节点图标同径
        size: 13
    }
);
</script>
