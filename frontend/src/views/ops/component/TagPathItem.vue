<template>
    <span v-for="(item, idx) in path" :key="`${item.code}-${idx}`" :class="['tag-path-segment', { 'tag-path-segment-end': item.isEnd }]">
        <SvgIcon
            :name="EnumValue.getEnumByValue(TagResourceTypeEnum, item.type)?.extra.icon"
            :color="EnumValue.getEnumByValue(TagResourceTypeEnum, item.type)?.extra.iconColor"
            class="mr-0.5"
            :size="iconSize"
        />
        <span :class="textClass"> {{ item.name ? item.name : item.code }}</span>

        <SvgIcon v-if="!item.isEnd" color="var(--el-text-color-placeholder)" :size="iconSize" :class="arrowMarginClass" name="arrow-right" />
    </span>
</template>

<script lang="ts" setup>
import { TagResourceTypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { computed, type PropType } from 'vue';

interface TagPathSegment {
    type: number | string;
    code: string;
    codePath?: string;
    name: string;
    isEnd?: boolean;
}

const props = defineProps({
    // 路径数据
    path: {
        type: Array as PropType<TagPathSegment[]>,
        required: true,
        default: () => [],
    },
    // 尺寸: normal(默认) | small | xs（正文附属信息的次行路径）
    size: {
        type: String,
        default: 'small',
    },
});

const iconSize = computed(() => {
    if (props.size === 'xs') {
        return 12;
    }
    return props.size === 'small' ? 14 : 15;
});

const textClass = computed(() => {
    if (props.size === 'xs') {
        return 'text-xs';
    }
    return props.size === 'small' ? 'text-sm' : '';
});

const arrowMarginClass = computed(() => {
    return props.size === 'small' ? 'mx-0.5' : 'mx-1';
});
</script>
