import { onBeforeUnmount, ref } from 'vue';

/**
 * 日志弹窗通用轮询：实时模式下按固定间隔刷新，关闭/卸载时停表。
 * 数据同步与数据库迁移的运行日志弹窗共用
 */
export function useLogPolling(refresh: () => void | Promise<void>, intervalMs = 1000) {
    const polling = ref(false);
    let timer: ReturnType<typeof setInterval> | null = null;

    const stop = () => {
        if (!polling.value) return;
        polling.value = false;
        if (timer) {
            clearInterval(timer);
            timer = null;
        }
    };

    const start = () => {
        if (polling.value) return;
        polling.value = true;
        timer = setInterval(() => {
            // 轮询刷新可能返回 rejected Promise（如请求失败），吞掉避免未处理的 Promise rejection
            void Promise.resolve(refresh()).catch(() => undefined);
        }, intervalMs);
    };

    const watchPolling = (enabled: boolean) => {
        if (enabled) {
            start();
        } else {
            stop();
        }
    };

    onBeforeUnmount(stop);

    return { polling, watchPolling, stop };
}
