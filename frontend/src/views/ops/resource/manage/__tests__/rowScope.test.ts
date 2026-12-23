import { beforeAll, describe, expect, it } from 'vitest';
import { mergeLiveColumns, mergeRowActions, mergeToolbarActions } from '../rowScope';
import { registerResource } from '../../resourceRegistry';
import { ensureAllResourceModules } from '../../resourceModules';
import type { ResourceVO } from '../../types';

/**
 * 类型差异的行级解析契约（见 manage/rowScope.ts）。
 *
 * 判据对着真实缺陷写：统一列表曾按「筛选类型」解析，导致「全部类型」视图下机器的
 * SSH/文件入口与运行状态列整片消失。这里钉住三条：按行类型门禁、跨类型取并集、
 * 运行态列只喂本类型的行。
 *
 * 过滤语义用合成类型（99）验证，避免测试触达真实运行态接口。
 */
const MACHINE = 1;
const DB = 2;
const SYNTH = 99;

const machineRow = { type: MACHINE, code: 'm1', name: 'aliyun', variant: 'ssh' } as ResourceVO;
const dbRow = { type: DB, code: 'd1', name: 'local', variant: 'mysql' } as ResourceVO;
const synthRow = { type: SYNTH, code: 'c1' } as ResourceVO;

/** 合成 live 列收到过的行集合（断言过滤生效） */
const fedRows: ResourceVO[][] = [];

beforeAll(async () => {
    // 资源模块入口改为按需加载：显式加载全部模块，触发 ResourceConfig 注册（类型差异声明的唯一来源）
    await ensureAllResourceModules();
    registerResource(SYNTH, {
        resourceType: SYNTH,
        list: {
            toolbarActions: [{ key: 'synthBatch', labelKey: 'resource.probe', handler: () => {} }],
            rowActions: [{ key: 'synthRow', labelKey: 'resource.probe', handler: () => {} }],
            liveColumns: [
                {
                    key: 'probe',
                    labelKey: 'resource.probe',
                    loader: async (rows) => {
                        fedRows.push(rows);
                        return Object.fromEntries(rows.map((row) => [row.code, `v-${row.code}`]));
                    },
                },
            ],
        },
    });
});

describe('mergeRowActions 行级门禁', () => {
    it('跨类型并集同时含机器与数据库的运行期入口', () => {
        const keys = mergeRowActions([MACHINE, DB]).map((a) => a.key);
        expect(keys).toContain('terminal');
        expect(keys).toContain('dbDataOp');
        // 库记录配置入口（与树右键命令共用同一实现）
        expect(keys).toContain('dbManage');
    });

    it('动作只在本类型的行上显示，不给别的类型挂错入口', () => {
        const actions = mergeRowActions([MACHINE, DB]);
        const terminal = actions.find((a) => a.key === 'terminal')!;
        const dbManage = actions.find((a) => a.key === 'dbManage')!;
        expect(terminal.show?.(machineRow)).toBe(true);
        expect(terminal.show?.(dbRow)).toBe(false);
        expect(dbManage.show?.(dbRow)).toBe(true);
        expect(dbManage.show?.(machineRow)).toBe(false);
    });

    it('原有 show 条件与类型门禁求与（rdp 仍按子类型收窄，不会因并集而放宽）', () => {
        const rdp = mergeRowActions([MACHINE, DB]).find((a) => a.key === 'rdp')!;
        expect(rdp, '机器应声明 rdp 入口').toBeTruthy();
        expect(rdp.show?.(machineRow)).toBe(false);
        expect(rdp.show?.({ ...machineRow, variant: 'rdp' })).toBe(true);
    });

    it('每行可见动作恰好等于该行类型的声明集（跨类型不串味）', () => {
        const merged = mergeRowActions([MACHINE, DB]);
        const visibleFor = (row: ResourceVO) => merged.filter((a) => a.show?.(row)).map((a) => a.key);
        const dbVisible = visibleFor(dbRow);
        expect(dbVisible).toEqual(expect.arrayContaining(['dbDataOp', 'dbManage']));
        expect(dbVisible).not.toContain('terminal');
        expect(dbVisible).not.toContain('file');
        const machineVisible = visibleFor(machineRow);
        expect(machineVisible).toContain('terminal');
        expect(machineVisible).not.toContain('dbManage');
    });

    it('同 key 跨类型只保留首个声明（避免撞名出现两个同名按钮）', () => {
        const keys = mergeRowActions([MACHINE, DB, SYNTH]).map((a) => a.key);
        expect(keys.filter((key) => key === 'synthRow')).toHaveLength(1);
    });

    it('空类型集合返回空集，不抛错', () => {
        expect(mergeRowActions([])).toEqual([]);
        expect(mergeLiveColumns([])).toEqual([]);
        expect(mergeToolbarActions([])).toEqual([]);
    });
});

describe('mergeToolbarActions 批量动作', () => {
    it('不带行数据时不被类型门禁吞掉（可用性由页面置灰，解析层不隐藏功能）', () => {
        const batch = mergeToolbarActions([SYNTH, MACHINE]).find((a) => a.key === 'synthBatch')!;
        expect(batch.show?.()).toBe(true);
    });

    it('跨类型视图仍能取到机器的批量入口', () => {
        const keys = mergeToolbarActions([MACHINE, DB]).map((a) => a.key);
        expect(keys.length, '机器声明了批量工具栏入口，并集不应为空').toBeGreaterThan(0);
    });
});

describe('mergeLiveColumns 运行态列按类型分桶', () => {
    it('列 key 前缀类型号，不同模块同名 key 不会串数据', () => {
        const cols = mergeLiveColumns([SYNTH]);
        expect(cols).toHaveLength(1);
        expect(cols[0].key).toBe(`${SYNTH}_probe`);
    });

    it('loader 只收到本类型的行', async () => {
        fedRows.length = 0;
        const [col] = mergeLiveColumns([SYNTH]);
        const res = await col.loader([machineRow, dbRow, synthRow]);
        expect(fedRows).toHaveLength(1);
        expect(fedRows[0].map((row) => row.code)).toEqual(['c1']);
        expect(res).toEqual({ c1: 'v-c1' });
    });

    it('本页无该类型行时零请求返回空映射（不为无关行打接口）', async () => {
        fedRows.length = 0;
        const [col] = mergeLiveColumns([SYNTH]);
        await expect(col.loader([machineRow, dbRow])).resolves.toEqual({});
        expect(fedRows, '无本类型行时不应调用原 loader').toEqual([]);
    });
});
