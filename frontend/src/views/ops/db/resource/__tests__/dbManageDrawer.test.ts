import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 库管理抽屉的列表必须复用 DataTable 的统一形态，而不是自配一套静态表。
 *
 * 真实返工：首版写成 `:data="dbs" :pageable="false" :tool-button="false"` + 名称列 `setFlexible()`，
 * 结果没有统一分页组件、没有统一工具条，且弹性列独占富余把名称撑到 470px、把 DB/备注挤瘪。
 * 项目约定（docs/frontend/component.md）：弹层内列表 `:card="false"`，其余一律走 page-api 形态。
 */
const SRC = join(process.cwd(), 'src/views/ops/db/resource/DbManageDrawer.vue');
const source = readFileSync(SRC, 'utf-8');

describe('库管理抽屉的列表形态', () => {
    it('走 page-api 统一分页（不用静态 data + pageable=false）', () => {
        expect(source).toMatch(/:page-api="dbApi\.dbs"/);
        expect(source).not.toMatch(/:pageable="false"/);
        expect(source).toMatch(/:before-query-fn="beforeQuery"/);
    });

    it('不设弹性列（弹性列会独占富余，把相邻列挤瘪）', () => {
        expect(source).not.toMatch(/setFlexible\(\)/);
    });

    it('遵守弹层列表约定：card=false + 高度由 .ops-dialog-table 承载 + 滚动条常驻', () => {
        expect(source).toMatch(/:card="false"/);
        expect(source).toMatch(/class="ops-dialog-table"/);
        expect(source).toMatch(/scrollbar-always-on/);
    });

    // 全局表格默认形态是「无纵向边框 + 默认字号」，border/size=small 只留给日志类高密度子面
    it('不越界使用 border / size=small（与全站列表默认形态一致）', () => {
        const tag = source.match(/<data-table[\s\S]*?>/)?.[0] ?? '';
        expect(tag, '库管理表格不该开纵向边框').not.toMatch(/\bborder\b/);
        expect(tag).not.toMatch(/:size="small"|\bsize="small"/);
    });

    it('新增入口放在表格工具条插槽内，不另起一行', () => {
        expect(source).toMatch(/<template #tableHeader>/);
        expect(source).toMatch(/db\.addDbTitle/);
    });
});
