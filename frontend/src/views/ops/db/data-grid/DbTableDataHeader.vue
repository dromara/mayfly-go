<template>
    <div
        v-for="(column, i) in columns"
        :key="i"
        :style="{
            width: `${column.width}px`,
            height: '100%',
            textAlign: 'center',
            borderRight: 'var(--el-table-border)',
            borderTop: 'var(--el-table-border)',
        }"
    >
        <!-- 行号列 -->
        <div v-if="column.key === rowNoColumnKey" class="header-column-title">
            <b class="el-text" tag="b"> {{ column.title }} </b>
        </div>

        <!-- 字段名列 -->
        <div v-else style="position: relative" @mouseenter="showColumnAction(column)" @mouseleave="hideColumnAction">
            <!-- 字段列的数据类型 -->
            <div class="column-type">
                <span v-if="column.dataTypeSubscript === 'icon-clock'">
                    <SvgIcon :size="9" name="Clock" style="cursor: unset" />
                </span>
                <!-- 类型下标 8px 微型上标为观感例外：勿按对比度计算值放大 -->
                <span class="text-[8px]!" v-else>{{ column.dataTypeSubscript }}</span>
            </div>

            <!-- 两行表头走 header-stacked：列名行不再占满单行时的 30px，否则两行之间空 9px、备注顶在表头底边 -->
            <div v-if="showColumnTip" :class="{ 'header-stacked': showColumnComment }">
                <div class="header-column-title">
                    <b :title="column.remark" class="el-text cursor-pointer">
                        {{ column.title }}
                    </b>
                </div>

                <!-- 字段备注信息：走 2xs 微型档而非 xs，xs 与数据行同尺寸会让辅助行跟列名抢层次 -->
                <div v-if="showColumnComment" class="header-column-comment text-2xs el-text is-truncated">
                    {{ column.columnComment }}
                </div>
            </div>

            <div v-else class="header-column-title">
                <b class="el-text"> {{ column.title }} </b>
            </div>

            <!-- 字段列右部分内容 -->
            <div class="column-right">
                <el-dropdown
                    @command="handleColumnCommand(column, $event)"
                    @visibleChange="onColumnActionVisibleChange(column, $event)"
                    trigger="click"
                    v-if="column.key !== rowNoColumnKey"
                    size="small"
                    placement="bottom-start"
                >
                    <span class="column-actions-trigger">
                        <!-- 参与排序的列都挂箭头：多列排序下只显一个等于把其余排序键藏起来 -->
                        <template v-if="sortedOf(column.key) && !showColumnActions[column.key] && !columnActionVisible[column.key]">
                            <SvgIcon :color="'var(--el-color-primary)'" :name="sortedOf(column.key)!.order === 'asc' ? 'top' : 'bottom'" :size="14" />
                        </template>
                        <!-- 更多操作图标 -->
                        <SvgIcon
                            v-if="columnActionVisible[column.key] || showColumnActions[column.key]"
                            name="MoreFilled"
                            :size="14"
                            :color="'var(--el-color-primary)'"
                            class="column-more-icon"
                            :class="{ 'column-more-icon-visible': columnActionVisible[column.key] || showColumnActions[column.key] }"
                        />
                    </span>
                    <template #dropdown>
                        <el-dropdown-menu>
                            <el-dropdown-item v-if="showColumnActionSort" command="sort-asc">
                                <SvgIcon name="top" class="mr-1" />
                                {{ $t('db.asc') }}
                            </el-dropdown-item>
                            <el-dropdown-item v-if="showColumnActionSort" command="sort-desc">
                                <SvgIcon name="bottom" class="mr-1" />
                                {{ $t('db.desc') }}
                            </el-dropdown-item>
                            <!-- 多列排序下没有「再点一次同列就取消」这种隐式手势，取消必须是个显式动作 -->
                            <el-dropdown-item v-if="showColumnActionSort && sortedOf(column.key)" command="sort-none">
                                <SvgIcon name="Close" class="mr-1" />
                                {{ $t('db.cancelSort') }}
                            </el-dropdown-item>
                            <el-dropdown-item v-if="showColumnActionFixed && !column.fixed" command="fix">
                                <SvgIcon name="Paperclip" class="mr-1" />
                                {{ $t('db.fixed') }}
                            </el-dropdown-item>
                            <el-dropdown-item v-if="showColumnActionFixed && column.fixed" command="unfix">
                                <SvgIcon name="Minus" class="mr-1" />
                                {{ $t('db.cancelFiexd') }}
                            </el-dropdown-item>
                        </el-dropdown-menu>
                    </template>
                </el-dropdown>
                <!-- 生效序号放在触发区外：触发区是 16px 圆形热区，塞进去会把圆形撑成胶囊并改变悬浮观感 -->
                <span v-if="sortedOf(column.key) && sorts.length > 1" class="column-sort-order">{{ sortOrderIndex(sorts, column.key) }}</span>
            </div>
        </div>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import type { VirtualTableColumn } from '@/components/virtual-table/adapters';
import { ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ColumnSort, SortAction } from './sortModel';
import { sortOrderIndex } from './sortModel';

const { t } = useI18n();

const props = defineProps<{
    columns: VirtualTableColumn[];
    rowNoColumnKey: string;
    showColumnTip: boolean;
    showColumnComment: boolean;
    /** 有序多列排序列表：顺序即 SQL 里 ORDER BY 的先后 */
    sorts: ColumnSort[];
    showColumnActionSort: boolean;
    showColumnActionFixed: boolean;
}>();

const emit = defineEmits<{
    sortChange: [sort: { key: string; order: SortAction }];
    fixChange: [column: VirtualTableColumn, fixed: boolean];
}>();

/** 该列当前的排序方向；未参与排序返回 null */
function sortedOf(column: VirtualTableColumn | string) {
    const key = typeof column === 'string' ? column : column.key;
    return props.sorts.find((item) => item.key === key) ?? null;
}

// 用于控制列操作按钮的显示
const showColumnActions = ref<Record<string, boolean>>({});
const columnActionVisible = ref<Record<string, boolean>>({});

const showColumnAction = (column: VirtualTableColumn) => {
    showColumnActions.value[column.key] = true;
};

const hideColumnAction = () => {
    showColumnActions.value = {};
};

const handleColumnCommand = (column: VirtualTableColumn, command: string) => {
    switch (command) {
        case 'sort-asc':
            emit('sortChange', { key: column.key, order: 'asc' });
            break;
        case 'sort-desc':
            emit('sortChange', { key: column.key, order: 'desc' });
            break;
        case 'sort-none':
            emit('sortChange', { key: column.key, order: 'none' });
            break;
        case 'fix':
            emit('fixChange', column, true);
            break;
        case 'unfix':
            emit('fixChange', column, false);
            break;
    }
    // 点击了取消固定等操作后，可能更多的icon还是显示在列上，所以需要重新置为空对象
    columnActionVisible.value = {};
};

const onColumnActionVisibleChange = (column: VirtualTableColumn, visible: boolean) => {
    columnActionVisible.value = {}; // 只显示一个列的更多icon
    columnActionVisible.value[column.key] = visible;
};
</script>
