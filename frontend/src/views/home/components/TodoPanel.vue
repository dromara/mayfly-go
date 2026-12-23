<template>
    <HomeFeedPanel
        :title="$t('home.todoTasks')"
        icon="Tickets"
        :count="total"
        :loading="loading"
        :failed="failed"
        :has-items="tasks.length > 0"
        :viewable="viewable"
        @view-all="$emit('view-all')"
        @retry="$emit('retry')"
    >
        <HomeFeedItem
            v-for="task of tasks"
            :key="task.id"
            :time="formatFeedTime(task.createTime)"
            :clickable="viewable"
            @activate="$emit('view-all')"
        >
            <template #title>{{ task.nodeName || $t('home.todoTasks') }}</template>
            <template #meta>
                {{ task.bizKey || $t('home.taskFallback', { id: task.procinstId }) }}
                <template v-if="task.creator">
                    <span class="feed-item__sep">·</span>{{ task.creator }}
                </template>
            </template>
        </HomeFeedItem>

        <template #empty>
            <HomeEmpty icon="CircleCheckFilled" variant="compact" :title="$t('home.noTodo')" :desc="$t('home.noTodoDesc')" />
        </template>
    </HomeFeedPanel>
</template>

<script lang="ts" setup>
import type { ProcinstTask } from '@/views/flow/types';
import { formatFeedTime } from '../utils';
import HomeEmpty from './HomeEmpty.vue';
import HomeFeedItem from './HomeFeedItem.vue';
import HomeFeedPanel from './HomeFeedPanel.vue';

withDefaults(
    defineProps<{
        tasks: ProcinstTask[];
        total: number | null;
        loading?: boolean;
        failed?: boolean;
        /** 当前账号是否有待办菜单权限：无权限时只展示数据，不提供跳转入口 */
        viewable?: boolean;
    }>(),
    {
        loading: false,
        failed: false,
        viewable: true,
    }
);

defineEmits<{
    (e: 'view-all'): void;
    (e: 'retry'): void;
}>();
</script>
