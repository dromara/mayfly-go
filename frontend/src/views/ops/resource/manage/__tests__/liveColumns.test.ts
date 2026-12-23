import { describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { loadLiveColumnValues } from '../liveColumns';
import type { ResourceVO } from '../../types';

const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');

const row = (code: string): ResourceVO => ({
    type: 1,
    code,
    name: code,
    variant: 'ssh',
    host: '10.0.0.1',
    port: 22,
    sshTunnelMachineCode: '',
    status: 1,
    remark: '',
    // 契约类型（generated/api-types.ts）按 Go json 语义把这些非 omitempty 字段标为必填
    secretsConfigured: [],
    schemaVersion: 0,
    tags: [],
    authCerts: [],
});

describe('运行态列批量取数', () => {
    it('空列或空行直接返回空结果，不调用 loader', async () => {
        const loader = vi.fn(async () => ({}));
        await expect(loadLiveColumnValues([], [row('a')])).resolves.toEqual({ values: {}, failed: {} });
        await expect(loadLiveColumnValues([{ key: 'k', labelKey: 'l', loader }], [])).resolves.toEqual({ values: {}, failed: {} });
        expect(loader).not.toHaveBeenCalled();
    });

    it('按列并发调用 loader，结果按列 key 与资源 code 归档', async () => {
        const first = vi.fn(async (rows: ResourceVO[]) => Object.fromEntries(rows.map((r) => [r.code, 'online'])));
        const second = vi.fn(async () => ({ a: 1 }));
        const result = await loadLiveColumnValues(
            [
                { key: 'status', labelKey: 'x', loader: first },
                { key: 'disk', labelKey: 'y', loader: second },
            ],
            [row('a'), row('b')]
        );
        expect(first).toHaveBeenCalledTimes(1);
        expect(second).toHaveBeenCalledTimes(1);
        expect(result.values.status).toEqual({ a: 'online', b: 'online' });
        expect(result.values.disk).toEqual({ a: 1 });
        expect(result.failed).toEqual({});
    });

    it('单列失败只标记该列 failed，不影响其它列', async () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const result = await loadLiveColumnValues(
            [
                { key: 'bad', labelKey: 'x', loader: async () => Promise.reject(new Error('boom')) },
                { key: 'good', labelKey: 'y', loader: async () => ({ a: 'ok' }) },
            ],
            [row('a')]
        );
        expect(result.failed).toEqual({ bad: true });
        expect(result.values).toEqual({ good: { a: 'ok' } });
        expect(warn).toHaveBeenCalledTimes(1);
        warn.mockRestore();
    });
});

/**
 * 刷新期间不得抹掉运行态读数（真机观测）：切换属性筛选会让列表重查，
 * 若在取数回调里直接 `liveData = 空`，两列会先变 '-' 再等 1~2s 回填（空白约 1.56s），表现为「页面闪一下」。
 */
describe('运行态列刷新不闪烁', () => {
    it('handleData 不重置 liveData（保留上一次读数给刷新期间显示）', () => {
        const page =
            read('views/ops/resource/manage/ResourceListPage.vue') + '\n' + read('views/ops/resource/manage/useResourceListLive.ts');
        const fn = page.match(/const handleData = \(res: ResourcePageResult\) => \{[\s\S]*?\n\s*\};/)?.[0] ?? '';
        expect(fn, '没扫到 handleData，判据已失效').not.toBe('');
        expect(fn, '刷新时清空 liveData 会让整列先变 - 再回填').not.toMatch(/liveData\.value =/);
        // 真正该清空的时机：当前类型没有运行态列；清空同时递增代次作废上一类型的在途取数
        const load = page.match(/const loadLive = async \(list: ResourceVO\[\]\) => \{[\s\S]*?\n\s*\};/)?.[0] ?? '';
        expect(load).toMatch(/if \(!cols\.length\) \{[\s\S]*?loadSeq\+\+;[\s\S]*?liveData\.value = \{ values: \{\}, failed: \{\} \};/);
    });

    it('单元格与无组件列都不把 loading 当无数据，而是淡化保留', () => {
        const page = read('views/ops/resource/manage/ResourceListPage.vue');
        expect(page).toMatch(/<span v-else :class="\{ 'opacity-60': liveLoading \}">/);
        for (const rel of ['views/ops/machine/component/MachineLiveStatsCell.vue', 'views/ops/machine/component/MachineLiveFsCell.vue']) {
            const cell = read(rel);
            expect(cell, `${rel} 不应把 loading 当作空值条件`).not.toMatch(/v-if="[^"]*loading \|\|/);
            expect(cell).toMatch(/:class="\{ 'opacity-60': loading \}"/);
        }
    });
});
