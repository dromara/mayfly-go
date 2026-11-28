<template>
    <!-- 浮层本体即面板：不再自带边框/圆角/阴影，避免与 el-popover 的玻璃描边叠成双层框 -->
    <div class="user-news flex flex-col overflow-hidden rounded-[11px] text-[var(--el-text-color-regular)]">
        <header class="user-news__header flex items-center justify-between gap-[12px] border-b border-[var(--el-border-color-lighter)] px-[16px] py-[11px]">
            <div class="user-news__heading flex min-w-0 items-center gap-[7px]">
                <SvgIcon name="Bell" :size="15" class="user-news__heading-icon text-[var(--el-text-color-secondary)]" />
                <span class="user-news__title text-[14px] font-semibold tracking-[0.01em] text-[var(--el-text-color-primary)]">{{ $t('layout.user.newTitle') }}</span>
                <span v-if="unreadCount > 0" class="user-news__count inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full px-[5px] text-[11px] font-semibold leading-none tabular-nums">{{ unreadCount > 99 ? '99+' : unreadCount }}</span>
            </div>
            <el-button v-if="unreadCount > 0" link type="primary" size="small" class="user-news__read-all shrink-0 text-[12px]" @click="onRead()">
                <SvgIcon name="Check" :size="12" class="mr-1" />
                {{ $t('layout.user.newBtn') }}
            </el-button>
        </header>

        <el-scrollbar height="360px">
            <!-- 首屏骨架：加载态不整块空白，也不把列表挤成跳变 -->
            <div v-if="loadingMsgs && msgs.length === 0" class="user-news__skeleton px-[16px] py-[4px]">
                <div v-for="i in 3" :key="i" class="user-news__skeleton-row py-[12px]">
                    <el-skeleton animated>
                        <template #template>
                            <div class="flex items-center gap-2">
                                <el-skeleton-item variant="text" style="width: 44px; height: 18px" />
                                <el-skeleton-item variant="text" class="ml-auto!" style="width: 96px; height: 12px" />
                            </div>
                            <el-skeleton-item variant="text" class="mt-2!" style="width: 100%; height: 14px" />
                        </template>
                    </el-skeleton>
                </div>
            </div>

            <template v-else-if="msgs.length > 0">
                <ul class="user-news__list m-0 list-none p-0">
                    <li
                        v-for="v in msgs"
                        :key="v.id"
                        class="user-news__item flex cursor-default items-start gap-[9px] px-[16px] py-[10px] transition-colors duration-150 ease-out motion-reduce:transition-none"
                        :class="{ 'is-unread cursor-pointer': isUnread(v) }"
                        :role="isUnread(v) ? 'button' : undefined"
                        :tabindex="isUnread(v) ? 0 : undefined"
                        @click="onRead(v)"
                        @keydown.enter.prevent="onRead(v)"
                        @keydown.space.prevent="onRead(v)"
                    >
                        <span class="user-news__dot mt-[7px] h-1.5 w-1.5 shrink-0 rounded-full bg-transparent" aria-hidden="true"></span>
                        <div class="user-news__main min-w-0 flex-1">
                            <div class="user-news__meta flex min-h-[20px] items-center gap-[8px]">
                                <el-tag
                                    v-if="metaOf(v)"
                                    size="small"
                                    round
                                    effect="light"
                                    :type="metaOf(v)?.extra?.notifyType || 'info'"
                                >
                                    {{ $t(metaOf(v)?.label || '') }}
                                </el-tag>
                                <time class="user-news__time ml-auto shrink-0 text-[11px] leading-none tabular-nums text-[var(--el-text-color-regular)]" :datetime="v.createTime">{{ formatDate(v.createTime) }}</time>
                            </div>
                            <div class="user-news__body mt-[3px] text-[var(--el-text-color-regular)] [overflow-wrap:anywhere]">
                                <MessageRenderer :content="v.msg" size="small" />
                            </div>
                        </div>
                    </li>
                </ul>

                <div v-if="!loadMoreDisable" class="user-news__more border-t border-[var(--el-border-color-lighter)] px-0 pb-[10px] pt-[8px] text-center">
                    <el-button link type="primary" size="small" :loading="loadingMsgs" @click="loadMsgs()">
                        {{ $t('common.loadMore') }}
                        <SvgIcon name="ArrowDown" :size="12" class="ml-1" />
                    </el-button>
                </div>
            </template>

            <div v-else class="user-news__empty flex flex-col items-center justify-center gap-[8px] px-[16px] py-[64px]">
                <SvgIcon name="ChatLineRound" :size="30" class="user-news__empty-icon text-[var(--el-text-color-placeholder)]" />
                <p class="user-news__empty-text m-0 text-[13px] text-[var(--el-text-color-regular)]">{{ $t('layout.user.newDesc') }}</p>
            </div>
        </el-scrollbar>
    </div>
</template>

<script lang="ts" setup>
import { MsgSubtypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { formatDate } from '@/common/utils/format';
import { MessageRenderer } from '@/components/message/message';
import { personApi } from '@/views/personal/api';
import type { Msg } from '@/types/common';
import { useIntervalFn } from '@vueuse/core';
import { onMounted, ref, watchEffect } from 'vue';

/** 未读数变化（含首次加载与定时刷新），父级用它渲染铃铛角标 */
const emit = defineEmits<{ 'update:count': [count: number] }>();

const msgQuery = ref({
    pageNum: 1,
    pageSize: 10,
});

const loadMoreDisable = ref(true);
const loadingMsgs = ref(true);
const msgs = ref<Msg[]>([]);
const unreadCount = ref(0);

onMounted(() => {
    useIntervalFn(
        () => {
            // 定时更新未读消息数
            personApi.getUnreadMsgCount.request().then((res) => {
                unreadCount.value = res;
            });
        },
        10 * 1000,
        { immediate: true, immediateCallback: true }
    );
});

watchEffect(() => {
    emit('update:count', unreadCount.value);
});

/** 后端 MsgStatusUnRead = -1，其余状态一律视为已读 */
const isUnread = (msg: Msg) => msg.status === -1;

/** 子类型元数据。后端新增子类型而前端枚举未跟上时返回 null，此时不渲染空标签 */
const metaOf = (msg: Msg) => EnumValue.getEnumByValue(MsgSubtypeEnum, msg.subtype);

const loadMsgs = async (research: boolean = false) => {
    if (research) {
        msgQuery.value.pageNum = 1;
        msgs.value = [];
    }

    const msgList = await getMsgs();
    if (!msgList) {
        return;
    }
    msgs.value.push(...msgList.list);
    msgQuery.value.pageNum += 1;

    loadMoreDisable.value = msgList.total <= msgs.value.length;
};

const getMsgs = async () => {
    try {
        loadingMsgs.value = true;
        return await personApi.getMsgs.request(msgQuery.value);
    } catch (e) {
        //
    } finally {
        loadingMsgs.value = false;
    }
};

const onRead = async (msg: Msg | null = null) => {
    if (msg && !isUnread(msg)) {
        return;
    }

    await personApi.readMsg.request({ id: msg?.id || 0 });

    if (!msg) {
        loadMsgs(true);
        // 如果是全部已读，重置未读消息数
        unreadCount.value = 0;
    } else {
        msg.status = 1;
        // 如果是单条已读，减少未读消息数
        unreadCount.value = Math.max(unreadCount.value - 1, 0);
    }
};

defineExpose({
    loadMsgs,
    clearMsg: function () {
        msgQuery.value.pageNum = 1;
        msgs.value = [];
        loadingMsgs.value = true;
    },
});
</script>

<style scoped>
/* 浮层：清掉 el-popover 的 12px 内边距，让面板铺满柔光描边；
   圆角取 11px（外层 12px 减去 1px 描边）才是同心圆角，不会在四角露出白边 */
:global(.user-news-popover.el-popover) {
    padding: 0 !important;
    border-radius: 12px !important;
}

.user-news__count {
    background: color-mix(in srgb, var(--el-color-primary) 12%, transparent);
    /* 纯主色在浅色衬底上只有 2.5:1，掺入正文色后才能保住 4.5:1 以上的小字号可读性 */
    color: color-mix(in srgb, var(--el-color-primary) 50%, var(--el-text-color-primary));
}

.user-news__read-all {
    /* EP 默认 link 用纯主色（白底 2.8:1），这里只在弹层内提深一档；hover 继续加深而不是提亮 */
    --el-link-text-color: color-mix(in srgb, var(--el-color-primary) 50%, var(--el-text-color-primary));
    --el-link-hover-text-color: color-mix(in srgb, var(--el-color-primary) 35%, var(--el-text-color-primary));
}

/* 行：整行通栏，靠发丝分隔线与悬浮底表达分组，不再给每条消息套一层圆角卡片 */
.user-news__item + .user-news__item {
    border-top: 1px solid var(--el-border-color-lighter);
}

.user-news__item.is-unread {
    /* 5% 在清透玻璃面板上几乎不可见（合成后只差 5 个色阶），7% 才能让未读区一眼扫到，仍不抢正文 */
    background: color-mix(in srgb, var(--el-color-primary) 7%, transparent);
}

.user-news__item:hover {
    background: var(--el-fill-color-light);
}

.user-news__item.is-unread:hover {
    background: color-mix(in srgb, var(--el-color-primary) 12%, transparent);
}

.user-news__item:focus-visible {
    outline: 2px solid var(--el-color-primary);
    outline-offset: -2px;
}

.user-news__item.is-unread .user-news__dot {
    background: var(--el-color-primary);
}

/* 暗底上同一 alpha 蓝衬的感知差别远小于亮底（深色面板合成后只差 2~3 个色阶），提一档保持两种主题同一可见度。
   选择器整体包在 :global() 里：Vue 的 scoped 编译器只认这种形态，写成 :global(html.dark) .x 会把后代段整段丢掉 */
:global(html.dark .user-news__item.is-unread) {
    background: color-mix(in srgb, var(--el-color-primary) 9%, transparent);
}

/* 消息体里的 <error-text> 走 ElText danger（纯语义色，白底仅 3.4:1），同档提深保证可读 */
.user-news__body :deep(.el-text.el-text--danger) {
    --el-text-color: color-mix(in srgb, var(--el-color-danger) 65%, var(--el-text-color-primary));
}

.user-news__item.is-unread .user-news__body {
    color: var(--el-text-color-primary);
}

.user-news__skeleton-row + .user-news__skeleton-row {
    border-top: 1px solid var(--el-border-color-lighter);
}

:deep(.el-tag) {
    border: none;
}

/* 类型标签同样只在弹层内提深文字：EP 浅色标签的正文就是纯语义色，11~12px 下不足 3:1 */
:deep(.el-tag.el-tag--primary) {
    --el-tag-text-color: color-mix(in srgb, var(--el-color-primary) 50%, var(--el-text-color-primary));
}
:deep(.el-tag.el-tag--success) {
    --el-tag-text-color: color-mix(in srgb, var(--el-color-success) 50%, var(--el-text-color-primary));
}
:deep(.el-tag.el-tag--danger) {
    --el-tag-text-color: color-mix(in srgb, var(--el-color-danger) 50%, var(--el-text-color-primary));
}
:deep(.el-tag.el-tag--warning) {
    --el-tag-text-color: color-mix(in srgb, var(--el-color-warning) 50%, var(--el-text-color-primary));
}
:deep(.el-tag.el-tag--info) {
    --el-tag-text-color: var(--el-text-color-regular);
}
</style>