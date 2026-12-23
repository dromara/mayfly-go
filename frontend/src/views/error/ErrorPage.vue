<template>
    <div class="error-page">
        <div class="error-page__flex">
            <div class="error-page__left">
                <div class="error-page__item">
                    <div class="error-page__anim error-page__num">{{ code }}</div>
                    <div class="error-page__anim error-page__title">{{ title }}</div>
                    <div class="error-page__anim error-page__msg">{{ msg }}</div>
                    <div class="error-page__anim error-page__btn">
                        <el-button type="primary" @click="$emit('action')">
                            {{ actionText }}
                        </el-button>
                    </div>
                </div>
            </div>
            <div class="error-page__right">
                <slot name="image" />
            </div>
        </div>
    </div>
</template>

<script lang="ts" setup>
/**
 * 错误页骨架：左侧状态码 + 标题 + 说明 + 动作按钮，右侧插画。
 * 401（重新登录）与 404（返回首页）共用同一份版式与入场动画
 */
withDefaults(
    defineProps<{
        code: string | number;
        title: string;
        msg?: string;
        actionText: string;
    }>(),
    {
        msg: '',
    }
);

defineEmits<{
    (e: 'action'): void;
}>();
</script>

<style scoped>
.error-page {
  height: 100%;
  background-color: var(--bg-main-color);
  display: flex;
}
.error-page__flex {
  margin: auto;
  display: flex;
  height: 350px;
  width: 900px;
}
.error-page__left {
  flex: 1;
  height: 100%;
  align-items: center;
  display: flex;
}
.error-page__anim {
  opacity: 0;
  animation-name: error-num;
  animation-duration: 0.5s;
  animation-fill-mode: forwards;
}
.error-page__num {
  /* 55px 大字号也需 ≥3:1：原 #d6e0f6 仅 1.3:1；向页面底混 20% 保留幽灵数字感且明暗都达标 */
  color: color-mix(in srgb, var(--app-color-primary-readable) 80%, var(--bg-main-color));
  font-size: var(--font-size-display);
}
.error-page__title {
  font-size: var(--font-size-dense);
  margin: 15px 0 5px 0;
  animation-delay: 0.1s;
}
.error-page__msg {
  color: var(--app-text-meta);
  font-size: var(--font-size-xs);
  margin-bottom: 30px;
  animation-delay: 0.2s;
}
.error-page__btn {
  animation-delay: 0.2s;
}
.error-page__right {
  flex: 1;
  opacity: 0;
  animation-name: error-img;
  animation-duration: 2s;
  animation-fill-mode: forwards;
}
.error-page__right :deep(img) {
  width: 100%;
  height: 100%;
}
</style>
