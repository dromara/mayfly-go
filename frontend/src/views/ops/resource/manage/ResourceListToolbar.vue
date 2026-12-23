<template>
    <div class="flex items-center gap-2 flex-wrap">
        <!-- 创建主按钮与全站其它列表页同口径（实心 primary），不另开 plain 形态 -->
        <el-button v-if="canCreate" type="primary" icon="plus" data-testid="resource-create" @click="emit('create')">
            {{ t('common.create') }}
        </el-button>
        <el-button
            v-if="canDeleteAny"
            type="danger"
            plain
            icon="delete"
            :loading="batchDeleting"
            :disabled="selectionCount < 1"
            data-testid="resource-batch-delete"
            @click="emit('batch-delete')"
        >
            {{ t('common.delete') }}
        </el-button>
        <template v-for="action in inlineActions" :key="action.key">
            <el-button
                v-if="actionVisible(action)"
                :type="action.type === 'default' ? undefined : action.type"
                plain
                :icon="action.icon"
                :disabled="!!action.disabled?.()"
                :data-testid="`resource-toolbar-${action.key}`"
                @click="emit('action', action)"
            >
                {{ t(action.labelKey) }}
            </el-button>
        </template>
        <!--
            类型专属动作折进带文字的分组：中英文按钮宽度差很多（「批量执行命令」vs
            「Batch Run Command」），全摊开时英文态必然换行、工具条形态与中文不一致。
            分组标题写明是哪一类工具（不是无内容的「更多」），组内仍是图标 + 文字。
        -->
        <el-dropdown v-for="group in groups" :key="group.id" trigger="click" @command="onPickGroupCommand">
            <el-button plain :icon="group.icon" :data-testid="`resource-toolbar-group-${group.id}`" class="toolbar-group-trigger">
                {{ t(group.labelKey) }}
                <SvgIcon name="ArrowDown" class="text-2xs ml-0.5" />
            </el-button>
            <template #dropdown>
                <el-dropdown-menu>
                    <el-dropdown-item
                        v-for="action in group.actions"
                        :key="action.key"
                        :command="action.key"
                        :icon="action.icon"
                        :disabled="!!action.disabled?.()"
                        :data-testid="`resource-toolbar-${action.key}`"
                    >
                        {{ t(action.labelKey) }}
                    </el-dropdown-item>
                </el-dropdown-menu>
            </template>
        </el-dropdown>
    </div>
</template>

<script lang="ts" setup>
import { useI18n } from 'vue-i18n';
import SvgIcon from '@/components/svg-icon/index.vue';
import type { ResourceAction } from '../contracts';
import type { ToolbarActionGroup } from './toolbarGroups';

/**
 * 资源列表工具条（创建 / 批量删除 / 类型专属动作 / 带文字的动作分组）。
 *
 * 纯展示组件：只负责按钮与分组渲染与事件上抛；
 * 权限与可见性判定仍由宿主传入的 actionVisible 与动作自身 show/perm 决定。
 * 分组逻辑（layoutToolbarActions）留在宿主侧——工具条是否折组属于布局策略，不属于渲染。
 */
const { t } = useI18n();

defineProps<{
    canCreate: boolean;
    canDeleteAny: boolean;
    batchDeleting: boolean;
    selectionCount: number;
    inlineActions: ResourceAction[];
    groups: ToolbarActionGroup[];
    actionVisible: (action: ResourceAction) => boolean;
}>();

const emit = defineEmits<{
    create: [];
    'batch-delete': [];
    action: [action: ResourceAction];
    'group-command': [key: string];
}>();

const onPickGroupCommand = (cmd: string | number | object) => emit('group-command', String(cmd));
</script>
