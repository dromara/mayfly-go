import { describe, expect, it } from 'vitest';
import { waitFor } from '../waitFor';

describe('waitFor', () => {
    it('条件已成立时立即返回 true 且只求值一次', async () => {
        let calls = 0;
        const result = await waitFor(
            () => {
                calls++;
                return true;
            },
            { timeout: 1000 }
        );
        expect(result).toBe(true);
        expect(calls).toBe(1);
    });

    it('轮询直到条件成立', async () => {
        let ready = false;
        setTimeout(() => {
            ready = true;
        }, 30);
        await expect(waitFor(() => ready, { timeout: 500, interval: 5 })).resolves.toBe(true);
    });

    it('超时返回 false', async () => {
        await expect(waitFor(() => false, { timeout: 30, interval: 5 })).resolves.toBe(false);
    });

    it('已中止的信号立即返回 false 且不执行谓词', async () => {
        const controller = new AbortController();
        controller.abort();
        let calls = 0;
        const result = await waitFor(
            () => {
                calls++;
                return true;
            },
            { timeout: 1000, signal: controller.signal }
        );
        expect(result).toBe(false);
        expect(calls).toBe(0);
    });

    it('等待中被中止时提前退出', async () => {
        const controller = new AbortController();
        const startedAt = Date.now();
        setTimeout(() => controller.abort(), 20);
        const result = await waitFor(() => false, { timeout: 5000, interval: 5, signal: controller.signal });
        expect(result).toBe(false);
        expect(Date.now() - startedAt).toBeLessThan(1000);
    });
});
