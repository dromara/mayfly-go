<template>
    <div class="error">
        <div class="error-flex">
            <div class="left">
                <div class="left-item">
                    <div class="left-item-animation left-item-num">404</div>
                    <div class="left-item-animation left-item-title">{{ $t('layout.notFound.title') }}</div>
                    <div class="left-item-animation left-item-msg">{{ $t('layout.notFound.msg') }}</div>
                    <div class="left-item-animation left-item-btn">
                        <el-button type="primary" @click="onGoHome">
                            {{ $t('layout.notFound.backHomepage') }}
                        </el-button>
                    </div>
                </div>
            </div>
            <div class="right">
                <img src="@/assets/image/404.svg" />
            </div>
        </div>
    </div>
</template>

<script lang="ts">
import { useRouter } from 'vue-router';
export default {
    name: '404',
    setup() {
        const router = useRouter();
        const onGoHome = () => {
            router.push('/');
        };
        return {
            onGoHome,
        };
    },
};
</script>

<style scoped>
.error {
  height: 100%;
  background-color: var(--bg-main-color);
  display: flex;
}
.error .error-flex {
  margin: auto;
  display: flex;
  height: 350px;
  width: 900px;
}
.error .error-flex .left {
  flex: 1;
  height: 100%;
  align-items: center;
  display: flex;
}
.error .error-flex .left .left-item .left-item-animation {
  opacity: 0;
  animation-name: error-num;
  animation-duration: 0.5s;
  animation-fill-mode: forwards;
}
.error .error-flex .left .left-item .left-item-num {
  /* 55px 大字号也需 ≥3:1：原 #d6e0f6 仅 1.3:1；向页面底混 20% 保留幽灵数字感且明暗都达标 */
  color: color-mix(in srgb, var(--app-color-primary-readable) 80%, var(--bg-main-color));
  font-size: var(--font-size-display);
}
.error .error-flex .left .left-item .left-item-title {
  font-size: var(--font-size-dense);
  margin: 15px 0 5px 0;
  animation-delay: 0.1s;
}
.error .error-flex .left .left-item .left-item-msg {
  color: var(--app-text-meta);
  font-size: var(--font-size-xs);
  margin-bottom: 30px;
  animation-delay: 0.2s;
}
.error .error-flex .left .left-item .left-item-btn {
  animation-delay: 0.2s;
}
.error .error-flex .right {
  flex: 1;
  opacity: 0;
  animation-name: error-img;
  animation-duration: 2s;
  animation-fill-mode: forwards;
}
.error .error-flex .right img {
  width: 100%;
  height: 100%;
}
</style>
