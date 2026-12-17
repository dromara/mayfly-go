<template>
    <el-card shadow="never" class="hero">
        <div class="hero__content">
            <div class="hero__main">
                <UserAvatarUpload :username="username" :name="name" :photo="photo" :size="48" />

                <div class="hero__intro">
                    <div class="hero__title-row">
                        <h1 class="hero__title">{{ greetingText }}</h1>
                        <span v-if="roleText" class="hero__role">{{ roleText }}</span>
                    </div>
                    <div class="hero__meta">
                        <span class="hero__meta-item">
                            <SvgIcon name="User" :size="13" />
                            {{ username }}
                        </span>
                        <span class="hero__meta-item">
                            <SvgIcon name="Calendar" :size="13" />
                            {{ dateText }}
                        </span>
                        <span v-if="lastLoginTime" class="hero__meta-item">
                            <SvgIcon name="Clock" :size="13" />
                            {{ $t('home.lastLogin') }} {{ formatDate(lastLoginTime, 'YYYY-MM-DD HH:mm') }}
                        </span>
                        <span v-if="lastLoginIp" class="hero__meta-item">
                            <SvgIcon name="Link" :size="13" />
                            {{ lastLoginIp }}
                        </span>
                    </div>
                </div>
            </div>

            <div class="hero__actions">
                <el-button :loading="refreshing" icon="Refresh" circle :title="$t('home.refresh')" @click="$emit('refresh')" />
                <el-button icon="User" @click="$emit('navigate-personal')">{{ $t('home.personalCenter') }}</el-button>
            </div>
        </div>
    </el-card>
</template>

<script lang="ts" setup>
import { formatDate } from '@/common/utils/format';
import SvgIcon from '@/components/svg-icon/index.vue';
import UserAvatarUpload from '@/components/user-avatar-upload/UserAvatarUpload.vue';
import dayjs from 'dayjs';
import { computed, onUnmounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { greetingKeyOf } from '../utils';

const props = defineProps<{
    name: string;
    username: string;
    photo?: string;
    roleText?: string;
    lastLoginIp?: string;
    lastLoginTime?: string;
    refreshing?: boolean;
}>();

defineEmits<{
    (e: 'refresh'): void;
    (e: 'navigate-personal'): void;
}>();

const { t, locale } = useI18n();

// 每 30s 走一次：问候语与时钟跟着真实时间切档，又不必为分钟级刷新付出每秒渲染成本
const now = ref(new Date());
const timer = window.setInterval(() => {
    now.value = new Date();
}, 30 * 1000);
onUnmounted(() => window.clearInterval(timer));

const greeting = computed(() => t(greetingKeyOf(now.value)));
// 用户信息尚未回填时不拼一个空名字（会显示成「下午好，」）
const greetingText = computed(() => (props.name ? t('home.greetingName', { greeting: greeting.value, name: props.name }) : greeting.value));
const dateText = computed(() => {
    const localeCode = locale.value === 'en' ? 'en-US' : 'zh-CN';
    const weekday = new Intl.DateTimeFormat(localeCode, { weekday: 'long' }).format(now.value);
    return `${dayjs(now.value).format('YYYY-MM-DD')} ${weekday}`;
});
</script>

<style scoped>
/* 紧凑单行 Hero：问候与身份 + 两个动作；大号时钟与副标语属于装饰信息，已移除 */
.hero {
  --el-card-border-radius: 16px;
}
.hero :deep(.el-card__body) {
  padding: 14px 18px;
}

.hero__content {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px 24px;
}

.hero__main {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  flex: 1;
}

.hero__intro {
  min-width: 0;
}

.hero__title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.hero__title {
  margin: 0;
  font-size: var(--font-size-xl);
  font-weight: 700;
  line-height: 1.3;
  letter-spacing: -0.01em;
  color: var(--el-text-color-primary);
}

.hero__role {
  max-width: 240px;
  padding: 2px 10px;
  font-size: var(--font-size-xs);
  font-weight: 600;
  line-height: 18px;
  color: var(--el-color-primary);
  background: color-mix(in srgb, var(--el-color-primary) 14%, transparent);
  border: 1px solid color-mix(in srgb, var(--el-color-primary) 24%, transparent);
  border-radius: 999px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.hero__meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 12px;
  margin-top: 6px;
}

.hero__meta-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
}

.hero__actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

@container (max-width: 560px) {
  .hero__main {
    align-items: flex-start;
  }
  .hero__actions {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
