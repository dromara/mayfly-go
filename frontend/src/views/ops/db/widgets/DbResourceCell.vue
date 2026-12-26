<template>
    <!-- 资源路径按稳定 dbCode 实时展示；第二行给方言图标 + 库名/表名，避免只看到路径不知道目标 -->
    <div class="flex min-w-0 flex-col gap-[4px]">
        <div v-if="dbCode" class="min-w-0 truncate">
            <tag-code-path :code="dbCode" @loaded="$emit('path-loaded', $event)" />
        </div>
        <span v-else class="block truncate">{{ dbName }}</span>
        <span class="block truncate">
            <SvgIcon v-if="dbType" :name="getDbDialect(dbType).getInfo().icon" :size="16" />
            {{ displayName ?? dbName }}
        </span>
    </div>
</template>
<script lang="ts" setup>
/** 同步/迁移任务列表的「库」单元格：资源路径 + 方言图标/名称两行展示 */
import SvgIcon from '@/components/svg-icon/index.vue';
import { TagCodePath } from '@/views/ops/component/ui';
import { getDbDialect } from '../dialect';

defineProps<{
    /** 资源稳定 code；为空时退回普通文本展示库名 */
    dbCode?: string;
    dbName?: string;
    /** 数据库方言类型（决定第二行图标） */
    dbType?: string;
    /** 第二行主文本（缺省为库名；目标表场景传「库名.表名」） */
    displayName?: string;
}>();

defineEmits<{
    /** 路径文本按 DOM 量得宽度后回传，供列宽自适应修正（refineMinWidthByDom） */
    'path-loaded': [width: number];
}>();
</script>
