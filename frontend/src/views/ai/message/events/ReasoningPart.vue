<template>
    <div class="reasoning-part">
        <!-- 内容为空时：进行中显示思考中占位，已结束（无内容）不要永远显示「思考中...」 -->
        <div v-if="!content" class="reasoning-part--active">
            <BrainIcon class="reasoning-part__icon" :class="{ 'reasoning-part__icon--pulse': active }" />
            <span class="reasoning-part__label">{{ active ? t('ai.chat.thinkingActive') : t('ai.chat.thinking') }}</span>
        </div>

        <!-- 有内容：CollapsibleSection 折叠（CollapsibleSection header） -->
        <CollapsibleSection v-else :title="titleText">
            <template #icon>
                <BrainIcon class="reasoning-part__icon" :class="{ 'reasoning-part__icon--pulse': active }" />
            </template>
            <pre class="reasoning-part__content">{{ content }}</pre>
        </CollapsibleSection>
    </div>
</template>

<script setup lang="ts">
/**
 * ReasoningPart - 思考过程展示组件
 * ReasoningPart：CollapsibleSection 折叠展示，标题为内容摘要
 */
import { BrainIcon } from '@lucide/vue';
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import CollapsibleSection from '../CollapsibleSection.vue';
import { truncateByCodePoints } from '../text';

const props = defineProps<{
    content: string;
    active?: boolean;
}>();

const { t } = useI18n();

/** 标题摘要：取第一行或前 80 个**码点**（按 UTF-16 码元切会把 emoji 代理对劈开，显示半个字符） */
const titleText = computed(() => {
    const text = props.content.trim();
    const firstLine = text.split('\n')[0];
    return truncateByCodePoints(firstLine || text, 80);
});
</script>

<style scoped>
.reasoning-part {
    border-radius: 6px;
}

.reasoning-part--active {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 2px 6px;
    font-size: var(--font-size-xs);
    /* 思考中状态行是用户要读的内容，placeholder 灰在白底只 2.30:1 */
    color: var(--app-text-meta);
}

.reasoning-part__label {
    font-size: var(--font-size-xs);
    color: var(--app-text-meta);
}

.reasoning-part__icon {
    width: 13px;
    height: 13px;
    flex-shrink: 0;
}

/* 脉冲呼吸动画（animate-pulse） */
.reasoning-part__icon--pulse {
    animation: reasoning-pulse 1.5s var(--ease-pulse) infinite;
}

@keyframes reasoning-pulse {
    0%,
    100% {
        opacity: 1;
    }
    50% {
        opacity: 0.4;
    }
}

/* 底色由 CollapsibleSection 内容面板提供；过程性内容降一档字号（12px，11px/13px 正文的层级比例）。
   长思考面板内独立滚动（外层 CollapsibleSection 不再裁剪，滚动职责在内容面板自身） */
.reasoning-part__content {
    font-size: var(--font-size-xs);
    line-height: 1.55;
    color: var(--el-text-color-regular);
    white-space: pre-wrap;
    word-break: break-word;
    margin: 0;
    font-family: inherit;
    max-height: 200px;
    overflow-y: auto;
    overflow-x: hidden;
}
</style>
