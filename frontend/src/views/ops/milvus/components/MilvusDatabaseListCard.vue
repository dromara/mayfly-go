<template>
    <el-col :span="span">
        <el-card shadow="never" :body-style="{ padding: '0' }">
            <el-alert :closable="false" type="primary">{{ $t('milvus.databaseManagement') }}</el-alert>
            <div class="p-2.5">
                <el-input v-model="filterText" :placeholder="$t('common.search')" clearable size="small" class="mb-2.5" />
                <div class="max-h-[300px] overflow-y-auto">
                    <!-- 所有数据库选项 -->
                    <div
                        role="button"
                        tabindex="0"
                        class="db-row px-3 py-0.5 cursor-pointer rounded mb-1"
                        :class="{ 'db-row-selected': selectedDatabase === '*' }"
                        @click="$emit('select', '*')"
                        @keydown.enter="$emit('select', '*')"
                    >
                        <div class="flex items-center justify-between">
                            <span><strong>{{ $t('milvus.allDatabases') }} (*)</strong></span>
                            <el-tag v-if="isAuthorized('*')" size="small" type="success">
                                {{ $t('milvus.authorized') }}
                            </el-tag>
                        </div>
                    </div>
                    <!-- 数据库列表 -->
                    <div
                        v-for="db in filteredDatabases"
                        :key="db.name"
                        role="button"
                        tabindex="0"
                        class="db-row px-3 py-0.5 cursor-pointer rounded mb-1"
                        :class="{ 'db-row-selected': selectedDatabase === db.name }"
                        @click="$emit('select', db.name)"
                        @keydown.enter="$emit('select', db.name)"
                    >
                        <div class="flex items-center justify-between">
                            <span>{{ db.name }}</span>
                            <el-tag v-if="isAuthorized(db.name)" size="small" type="success">
                                {{ $t('milvus.authorized') }}
                            </el-tag>
                        </div>
                    </div>
                </div>
            </div>
        </el-card>
    </el-col>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import type { IDatabase } from '../types';

/**
 * Milvus 数据库范围选择卡：搜索过滤 + 全部库/单库列表 + 当前选中高亮 + 已授权标记。
 * 角色授权弹窗里「数据库权限」单列展示与「集合/自定义权限」左侧栏共用同一张卡
 */
const props = withDefaults(
    defineProps<{
        databases: IDatabase[];
        selectedDatabase: string;
        isAuthorized: (dbName: string) => boolean;
        /** 外层 el-col 占位（单列 24，左右分栏 12） */
        span?: number;
    }>(),
    {
        span: 24
    }
);

defineEmits<{
    (e: 'select', dbName: string): void;
}>();

const filterText = ref('');

const filteredDatabases = computed(() => {
    if (!filterText.value) return props.databases;
    const keyword = filterText.value.toLowerCase();
    return props.databases.filter((db) => db.name.toLowerCase().includes(keyword));
});
</script>

<style scoped>
.db-row {
    background-color: transparent;
    transition: background-color 0.2s var(--ease-out-quart);
}
.db-row:hover {
    background-color: var(--el-fill-color-light);
}
.db-row-selected,
.db-row-selected:hover {
    background-color: var(--el-color-primary-light-9);
}
</style>
