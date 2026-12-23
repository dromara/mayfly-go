import { onBeforeUnmount, ref, watch } from 'vue';

/**
 * loading 期间的等待秒数：只在 loading 时计时，结束后清零（让「上次等了 20 秒」不残留到下一次），
 * 组件卸载时清理定时器。SQL 助手浮层与详情对话框共用同一份计时逻辑。
 */
export function useElapsedSeconds(source: () => boolean) {
    const elapsed = ref(0);
    let timer: ReturnType<typeof setInterval> | null = null;
    const stop = () => {
        if (timer) {
            clearInterval(timer);
            timer = null;
        }
    };
    watch(
        source,
        (loading) => {
            stop();
            if (!loading) {
                elapsed.value = 0;
                return;
            }
            const startedAt = Date.now();
            elapsed.value = 0;
            timer = setInterval(() => {
                elapsed.value = Math.floor((Date.now() - startedAt) / 1000);
            }, 1000);
        },
        { immediate: true }
    );
    onBeforeUnmount(stop);
    return elapsed;
}
